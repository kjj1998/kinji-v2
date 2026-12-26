package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// HandleAlerts consumes one batch from the review-alerts queue (design.md row 22): for each
// alert, it sends the same card /review shows to the user's Telegram chat, or says that a bank
// message was matched to a typed payment (matches.go).
//
// A record is a failure (retried, then the DLQ) only when retrying could help: a database
// or Telegram error. Everything else is acknowledged: a bad body, an unlinked user, a
// transaction that's gone or already reviewed. Never log the card text.
func (h *Handler) HandleAlerts(ctx context.Context, ev events.SQSEvent) events.SQSEventResponse {
	var resp events.SQSEventResponse

	for _, record := range ev.Records {
		var alert queue.ReviewAlert

		err := json.Unmarshal([]byte(record.Body), &alert)
		if err != nil {
			h.Log.WarnContext(ctx, "not valid JSON", "message_id", record.MessageId, "err", err)
			continue
		}
		if alert.UserID == uuid.Nil || alert.TransactionID == uuid.Nil {
			h.Log.WarnContext(ctx, "nil user/transaction ID", "message_id", record.MessageId)
			continue
		}

		if err := h.sendAlert(ctx, alert); err != nil {
			h.Log.ErrorContext(ctx, "review alert", "transaction_id", alert.TransactionID, "err", err)
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{
				ItemIdentifier: record.MessageId,
			})
		}
	}

	return resp
}

// sendAlert returns nil when sent or skipped, and an error only when a retry could help
func (h *Handler) sendAlert(ctx context.Context, alert queue.ReviewAlert) error {
	telegramID, err := h.Links.GetTelegramIDByUserID(ctx, alert.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		h.Log.InfoContext(ctx, "user isn't linked", "user_id", alert.UserID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("telegram link: %w", err)
	}

	if alert.MatchedEvent != nil {
		return h.sendMatch(ctx, alert.UserID, telegramID, *alert.MatchedEvent)
	}

	txnForReview, err := h.Service.ReviewTransaction(ctx, alert.UserID, alert.TransactionID)
	if errors.Is(err, review.ErrNotFound) {
		h.Log.InfoContext(ctx, "transaction not found", "transaction_id", alert.TransactionID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("transaction review: %w", err)
	}

	if txnForReview.Status != "needs_review" {
		h.Log.InfoContext(ctx, "transaction already reviewed", "transaction_id", alert.TransactionID)
		return nil
	}

	keyboard, err := cardKeyboard(txnForReview)
	if err != nil {
		h.Log.WarnContext(ctx, "card keyboard: %w", "err", err)
		return nil
	}

	_, err = h.Sender.SendMessage(ctx, telegramID, formatCard(txnForReview), keyboard)
	if err != nil {
		return fmt.Errorf("send message: %w", err)
	}

	return nil
}
