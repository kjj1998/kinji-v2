// Package chat answers the iPhone app's questions (docs/superpowers/specs/2026-12-31-ios-chat-design.md).
// The web server calls it, after checking the login, with the user's ID and a shared secret. It runs
// the bot's assistant and returns cards made of text. It only reads: the app saves a payment through
// the web server.
//
// Nothing the user or the model wrote is logged or stored. The conversation lives in the app, which
// sends back what a follow-up needs.
package chat

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/otp"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// secretHeader is X-Kinji-Secret. Function URL events lowercase header names.
const secretHeader = "x-kinji-secret"

const (
	maxBodyBytes     = 512 << 10
	maxQuestionRunes = 500
	maxReplyRunes    = 700 // the assistant's own limit is 600
	maxTurns         = 5
	maxSearches      = 11      // the assistant's 6 searches and 5 payments
	maxArgsBytes     = 8 << 10 // a payment with a long note
	turnAge          = 30 * time.Minute
	questionTime     = 45 * time.Second // the web server waits 55 s
)

const (
	codeText      = "That looks like a one-time code, so I didn't send it to the assistant. If it was a question, try different words."
	noAnswerText  = "I couldn't work that out. Try asking in a different way."
	overLimitText = "I can take 5 payments at a time. Send the rest in another message."
)

// Assistant answers a typed question (internal/assistant).
type Assistant interface {
	Answer(ctx context.Context, userID uuid.UUID, q assistant.Question) (assistant.Answer, error)
}

// Payments looks at a typed payment without saving it.
type Payments interface {
	CheckPayment(ctx context.Context, userID uuid.UUID, p review.Payment) (review.Payment, []db.SimilarTransactionsRow, int64, error)
}

var (
	_ Assistant = (*assistant.Assistant)(nil)
	_ Payments  = (*review.Service)(nil)
)

// Handler is the Function URL's handler. Built once per cold start by cmd/chat.
type Handler struct {
	Assistant Assistant
	Payments  Payments
	Secret    string
	Now       func() time.Time
	Log       *slog.Logger
}

type question struct {
	UserID  uuid.UUID `json:"user_id"`
	Text    string    `json:"text"`
	History []turn    `json:"history"` // oldest first
}

// turn is what a follow-up needs of an earlier question. The app keeps it and sends it back, so it is
// checked like any other input. The worst a changed one can do is confuse its sender's own answer.
type turn struct {
	At       time.Time          `json:"at"`
	Question string             `json:"question"`
	Reply    string             `json:"reply"`
	Searches []assistant.Search `json:"searches"`
}

type reply struct {
	Text     *string   `json:"text"`
	Cards    []card    `json:"cards"`
	Payments []payment `json:"payments"`
	Turn     *turn     `json:"turn"` // null when a follow-up shouldn't build on this
}

// payment is a card to confirm. amount and occurredAt are for the form that saves it, the texts are to
// show.
type payment struct {
	Merchant   string    `json:"merchant"`
	Amount     string    `json:"amount"`
	AmountText string    `json:"amountText"`
	Currency   string    `json:"currency"`
	Direction  string    `json:"direction"`
	OccurredAt time.Time `json:"occurredAt"`
	DateText   string    `json:"dateText"`
	Category   *string   `json:"category"`
	Notes      *string   `json:"notes"`
	Similar    []similar `json:"similar"`
	Replaces   *string   `json:"replaces"` // the merchant on the card being corrected
}

type similar struct {
	Text string `json:"text"`
}

// Handle checks the secret before it looks at anything else.
func (h *Handler) Handle(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	if req.RequestContext.HTTP.Method != http.MethodPost {
		return status(http.StatusMethodNotAllowed), nil
	}
	if h.Secret == "" || subtle.ConstantTimeCompare([]byte(req.Headers[secretHeader]), []byte(h.Secret)) != 1 {
		h.Log.WarnContext(ctx, "wrong secret")
		return status(http.StatusUnauthorized), nil
	}
	q, err := parse(req)
	if err != nil {
		h.Log.WarnContext(ctx, "bad request", "err", err)
		return status(http.StatusBadRequest), nil
	}

	answer, err := h.answer(ctx, q)
	if err != nil {
		h.Log.ErrorContext(ctx, "answer", "err", err)
		return status(http.StatusServiceUnavailable), nil
	}
	body, err := json.Marshal(answer)
	if err != nil {
		h.Log.ErrorContext(ctx, "encode answer")
		return status(http.StatusServiceUnavailable), nil
	}
	return events.LambdaFunctionURLResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"},
		Body:       string(body),
	}, nil
}

func status(code int) events.LambdaFunctionURLResponse {
	return events.LambdaFunctionURLResponse{StatusCode: code}
}

// parse checks everything about a request. Its errors never quote the input.
func parse(req events.LambdaFunctionURLRequest) (question, error) {
	body := []byte(req.Body)
	if req.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return question{}, errors.New("body isn't base64")
		}
		body = decoded
	}
	if len(body) > maxBodyBytes {
		return question{}, errors.New("body is too large")
	}
	var q question
	if json.Unmarshal(body, &q) != nil {
		return question{}, errors.New("body isn't a question")
	}

	q.Text = strings.TrimSpace(q.Text)
	switch {
	case q.UserID == uuid.Nil:
		return question{}, errors.New("no user")
	case q.Text == "" || utf8.RuneCountInString(q.Text) > maxQuestionRunes:
		return question{}, errors.New("question is empty or too long")
	case len(q.History) > maxTurns:
		return question{}, errors.New("too many turns")
	}
	for _, t := range q.History {
		if utf8.RuneCountInString(t.Question) > maxQuestionRunes || utf8.RuneCountInString(t.Reply) > maxReplyRunes ||
			len(t.Searches) > maxSearches {
			return question{}, errors.New("a turn is too long")
		}
		for _, s := range t.Searches {
			var args map[string]json.RawMessage
			if !assistant.CanReplay(s) || len(s.Args) > maxArgsBytes || json.Unmarshal(s.Args, &args) != nil {
				return question{}, errors.New("a turn has a bad search")
			}
		}
	}
	return q, nil
}

func (h *Handler) answer(ctx context.Context, q question) (reply, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, questionTime)
	defer cancel()

	now := h.Now()
	if looksLikeCode(q) {
		h.Log.InfoContext(ctx, "question", "outcome", "code")
		return only(codeText), nil
	}

	var history []assistant.Turn
	for _, t := range q.History {
		if now.Sub(t.At) <= turnAge {
			history = append(history, assistant.Turn{Question: t.Question, Searches: t.Searches, Reply: t.Reply})
		}
	}
	a, err := h.Assistant.Answer(ctx, q.UserID, assistant.Question{Text: q.Text, At: now, History: history})

	outcome := "answered"
	switch {
	case errors.Is(err, assistant.ErrLimit), err == nil && a.Stats.HitLimit:
		outcome = "limit"
	case err != nil:
		outcome = "failed"
	case a.Stats.Dropped:
		outcome = "dropped"
	}
	h.Log.InfoContext(ctx, "question", "outcome", outcome,
		"tools", a.Stats.Tools, "llm_calls", a.Stats.LLMCalls, "payments", a.Stats.Payments,
		"input_tokens", a.Stats.InputTokens, "output_tokens", a.Stats.OutputTokens,
		"ms", time.Since(started).Milliseconds())
	if errors.Is(err, assistant.ErrLimit) {
		return only(noAnswerText), nil
	}
	if err != nil {
		return reply{}, err
	}

	r := reply{Cards: []card{}, Payments: []payment{},
		Turn: &turn{At: now.UTC(), Question: q.Text, Reply: a.Text, Searches: a.Searches}}
	if r.Turn.Searches == nil {
		r.Turn.Searches = []assistant.Search{}
	}
	for _, result := range a.Show {
		r.Cards = append(r.Cards, toCard(result, now))
	}
	for _, p := range a.Payments {
		shown, err := h.payment(ctx, q.UserID, p, now)
		if err != nil {
			return reply{}, err
		}
		r.Payments = append(r.Payments, shown)
	}

	text := a.Text
	if a.Stats.OverLimit {
		text = strings.TrimSpace(text + "\n\n" + overLimitText)
	}
	if text != "" {
		r.Text = &text
	}
	return r, nil
}

func only(text string) reply { return reply{Text: &text, Cards: []card{}, Payments: []payment{}} }

func looksLikeCode(q question) bool {
	if otp.Looks([]byte(q.Text)) {
		return true
	}
	for _, t := range q.History {
		if otp.Looks([]byte(t.Question)) {
			return true
		}
	}
	return false
}

func (h *Handler) payment(ctx context.Context, userID uuid.UUID, proposed assistant.Proposal, now time.Time) (payment, error) {
	p, matches, count, err := h.Payments.CheckPayment(ctx, userID, proposed.Payment)
	if err != nil {
		return payment{}, err
	}

	text := amount(p.AmountCents, p.Currency)
	if p.Direction == "inflow" {
		text = "+" + text
	}
	shown := payment{
		Merchant: p.Merchant, Amount: fmt.Sprintf("%d.%02d", p.AmountCents/100, p.AmountCents%100), AmountText: text,
		Currency: p.Currency, Direction: p.Direction, OccurredAt: p.OccurredAt.UTC(), DateText: day(p.OccurredAt, now),
		Category: p.Category, Notes: p.Notes, Similar: []similar{}, Replaces: proposed.Replaces,
	}
	for _, m := range matches {
		shown.Similar = append(shown.Similar, similar{
			day(m.OccurredAt, now) + ", " + name(m.Merchant.String) + ", " + amount(m.AmountCents, m.Currency)})
	}
	if more := count - int64(len(matches)); more > 0 {
		shown.Similar = append(shown.Similar, similar{fmt.Sprintf("and %d more", more)})
	}
	return shown, nil
}
