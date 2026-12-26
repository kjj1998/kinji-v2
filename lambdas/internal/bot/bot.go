package bot

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// maxBodyBytes caps the webhook body. Telegram updates are a few KB.
const maxBodyBytes = 1 << 20

// secretHeader is X-Telegram-Bot-Api-Secret-Token. Function URL events lowercase header names.
const secretHeader = "x-telegram-bot-api-secret-token"

// Service is the part of review.Service the bot calls.
type Service interface {
	TransactionsPendingReview(ctx context.Context, userID uuid.UUID, page int) (review.PendingPage, error)
	ReviewTransaction(ctx context.Context, userID, txnID uuid.UUID) (db.GetTransactionForReviewRow, error)
	Approve(ctx context.Context, userID, txnID uuid.UUID) error
	ChangeCategory(ctx context.Context, userID, txnID uuid.UUID, category string, remember bool) error
	RetrieveCategoryNames(ctx context.Context, direction string) ([]string, error)
	GetSpendingForPeriod(ctx context.Context, userID uuid.UUID, p review.Period, category *string) (review.SpendingReport, error)

	ProposePayment(ctx context.Context, userID uuid.UUID, chatID int64, p review.Payment, replaces *string, now time.Time) (review.Draft, *review.Draft, error)
	SetDraftMessage(ctx context.Context, userID, draftID uuid.UUID, messageID int64) error
	GetDraft(ctx context.Context, userID, draftID uuid.UUID) (review.Draft, error)
	AddPayment(ctx context.Context, userID, draftID uuid.UUID, seen int64, now time.Time) error
	CancelPayment(ctx context.Context, userID, draftID uuid.UUID) error
	SetDraftCategory(ctx context.Context, userID, draftID uuid.UUID, category string) error

	GetMatch(ctx context.Context, userID, eventID uuid.UUID) (review.Match, error)
	SeparateMatch(ctx context.Context, userID, eventID uuid.UUID) (uuid.UUID, error)
}

// Sender is the part of the Telegram client the bot calls.
type Sender interface {
	SendMessage(ctx context.Context, chatID int64, text string, markup *telegram.InlineKeyboardMarkup) (int64, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string, markup *telegram.InlineKeyboardMarkup) error
	AnswerCallbackQuery(ctx context.Context, callbackQueryID, text string) error
	SendChatAction(ctx context.Context, chatID int64, action string) error
}

// Links finds the kinji user a Telegram account is linked to (telegram_links).
type Links interface {
	GetUserIDByTelegramID(ctx context.Context, telegramUserID int64) (uuid.UUID, error)
	GetTelegramIDByUserID(ctx context.Context, userID uuid.UUID) (int64, error)
}

// Fails to compile if a signature drifts.
var (
	_ Service = (*review.Service)(nil)
	_ Sender  = (*telegram.Client)(nil)
	_ Links   = (*db.Queries)(nil)
)

// Handler is the webhook. Built once per cold start by cmd/bot.
type Handler struct {
	Service   Service
	Sender    Sender
	Links     Links
	Linker    Linker
	Assistant Assistant        // answers typed questions
	Turns     Turns            // remembers them
	Secret    string           // the secret_token given to setWebhook
	Now       func() time.Time // time.Now in production; fixed in tests
	Log       *slog.Logger
}

// Handle is the Function URL entry point. Once the request is known to come from Telegram,
// it always returns 200: any other status makes Telegram retry the same update, which would
// repeat a failure forever and hold up every update behind it.
func (h *Handler) Handle(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	if req.RequestContext.HTTP.Method != http.MethodPost {
		resp := events.LambdaFunctionURLResponse{
			StatusCode: http.StatusMethodNotAllowed,
			Headers:    map[string]string{"Allow": "POST"},
		}
		return resp, nil
	}

	if !h.validSecret(req.Headers[secretHeader]) {
		resp := status(http.StatusUnauthorized)
		h.Log.WarnContext(ctx, "invalid webhook secret")
		return resp, nil
	}

	body, err := decodeBody(req)
	if err != nil {
		h.Log.ErrorContext(ctx, "decode body failure", "err", err)
		return ok(), nil
	}
	if len(body) > maxBodyBytes {
		h.Log.ErrorContext(ctx, "body length more than max bytes", "bytes", len(body))
		return ok(), nil
	}

	var update telegram.Update
	err = json.Unmarshal(body, &update)

	if err != nil {
		h.Log.ErrorContext(ctx, "unmarshal failure", "err", err)
		return ok(), nil
	}

	err = h.route(ctx, update)
	if err != nil {
		h.Log.ErrorContext(ctx, "route update", "update_id", update.UpdateID, "err", err)
	}

	return ok(), nil
}

// ok is the empty 200 Telegram expects.
func ok() events.LambdaFunctionURLResponse {
	return events.LambdaFunctionURLResponse{StatusCode: http.StatusOK}
}

// status is a helper function that adds the status code to
func status(code int) events.LambdaFunctionURLResponse {
	return events.LambdaFunctionURLResponse{StatusCode: code}
}

// decodeBody returns the raw body, base64-decoding it when the Function URL says so.
func decodeBody(req events.LambdaFunctionURLRequest) ([]byte, error) {
	if !req.IsBase64Encoded {
		return []byte(req.Body), nil
	}
	decodedBody, err := base64.StdEncoding.DecodeString(req.Body)
	if err != nil {
		return nil, fmt.Errorf("base64 body: %w", err)
	}

	return decodedBody, nil
}

// validSecret reports whether got matches h.Secret, in constant time.
func (h *Handler) validSecret(got string) bool {
	if h.Secret == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(got), []byte(h.Secret)) == 1
}

// route sends an update to the right handler. It returns nil for updates the bot ignores.
func (h *Handler) route(ctx context.Context, u telegram.Update) error {
	var (
		senderID int64
		chat     telegram.Chat
	)
	switch {
	case u.Message != nil && u.Message.From != nil:
		senderID = u.Message.From.ID
		chat = u.Message.Chat
	case u.CallbackQuery != nil:
		if u.CallbackQuery.Message == nil {
			return h.Sender.AnswerCallbackQuery(ctx, u.CallbackQuery.ID, "")
		}
		senderID = u.CallbackQuery.From.ID
		chat = u.CallbackQuery.Message.Chat
	default:
		return nil
	}

	if chat.Type != "private" {
		return nil
	}

	userID, ok, err := h.linkedUser(ctx, senderID)
	if err != nil {
		return err
	}
	if u.Message != nil {
		if code, found := linkCode(u.Message.Text); found {
			if ok {
				return h.send(ctx, chat.ID, alreadyLinkedText, nil)
			}
			return h.handleLinkCode(ctx, senderID, chat.ID, code)
		}
	}
	// Strangers get no reply.
	if !ok {
		if u.CallbackQuery != nil {
			return h.Sender.AnswerCallbackQuery(ctx, u.CallbackQuery.ID, "")
		}
		return nil
	}

	if u.Message != nil {
		return h.handleMessage(ctx, userID, u.UpdateID, u.Message)
	}
	return h.handleTap(ctx, userID, u.CallbackQuery)
}

// linkedUser maps a Telegram user ID to a kinji user ID. ok is false when not linked.
func (h *Handler) linkedUser(ctx context.Context, telegramID int64) (uuid.UUID, bool, error) {
	userID, err := h.Links.GetUserIDByTelegramID(ctx, telegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("telegram link: %w", err)
	}

	return userID, true, nil
}
