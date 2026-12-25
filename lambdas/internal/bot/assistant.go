package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/otp"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

const (
	maxQuestionRunes = 500
	questionTime     = 45 * time.Second // the Lambda's timeout is 60 s, which leaves time to reply
	typingTime       = 2 * time.Second  // "typing…" is only a hint: never wait long for it
	memoryTurns      = 5
	memoryAge        = 30 * time.Minute
)

const (
	codeText    = "That looks like a one-time code, so I didn't save or send it. If it was a question, try different words."
	tooLongText = "That's too long for me. Keep it under 500 characters."
)

// Assistant answers a typed question (internal/assistant).
type Assistant interface {
	Answer(ctx context.Context, userID uuid.UUID, q assistant.Question) (assistant.Answer, error)
}

// Turns is the bot's memory of typed questions (bot_turns).
type Turns interface {
	ClaimTurn(ctx context.Context, arg db.ClaimTurnParams) (int64, error)
	FinishTurn(ctx context.Context, arg db.FinishTurnParams) error
	RecentTurns(ctx context.Context, arg db.RecentTurnsParams) ([]db.RecentTurnsRow, error)
	DeleteOldTurns(ctx context.Context, arg db.DeleteOldTurnsParams) error
}

var (
	_ Assistant = (*assistant.Assistant)(nil)
	_ Turns     = (*db.Queries)(nil)
)

// answerQuestion answers a typed question, and sends a card for each payment in it (design.md section
// 3, stage 3). The question, the reply
// and the searches are never logged.
func (h *Handler) answerQuestion(ctx context.Context, userID uuid.UUID, chatID, updateID int64, text string, sent time.Time) error {
	// Refused before anything is stored or sent to the model.
	if otp.Looks([]byte(text)) {
		return h.send(ctx, chatID, codeText, nil)
	}
	if utf8.RuneCountInString(text) > maxQuestionRunes {
		return h.send(ctx, chatID, tooLongText, nil)
	}

	answer, claimed, err := h.think(ctx, userID, chatID, updateID, text, sent)
	if err != nil || !claimed {
		return err
	}
	if reply := formatAnswer(answer); reply != "" {
		err = h.send(ctx, chatID, reply, nil)
	}
	if err != nil {
		var refused *telegram.APIError
		if errors.As(err, &refused) {
			return err
		}
		// No reply from Telegram: the answer may have arrived, so don't follow it with failedText.
		h.Log.ErrorContext(ctx, "send answer", "update_id", updateID, "err", err)
	}

	// The cards that did arrive are remembered even when a later one fails.
	shown, cardErr := h.proposePayments(ctx, userID, chatID, answer.Payments)
	answer.Searches = onlyShown(answer.Searches, shown)
	if cardErr == nil && answer.Stats.OverLimit {
		cardErr = h.send(ctx, chatID, overLimitText, nil)
	}

	// A failure here only costs the next question its context.
	if err := h.remember(ctx, userID, updateID, answer); err != nil {
		h.Log.ErrorContext(ctx, "save turn", "update_id", updateID, "err", err)
	}
	return cardErr
}

// think is everything under the time limit, so there is always time left to send a reply. claimed
// is false when Telegram resent an update the bot already has.
func (h *Handler) think(ctx context.Context, userID uuid.UUID, chatID, updateID int64, text string, sent time.Time) (answer assistant.Answer, claimed bool, err error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, questionTime)
	defer cancel()

	rows, err := h.Turns.ClaimTurn(ctx, db.ClaimTurnParams{UpdateID: updateID, UserID: userID, Question: text})
	if err != nil {
		return assistant.Answer{}, false, fmt.Errorf("claim turn: %w", err)
	}
	if rows == 0 {
		h.Log.InfoContext(ctx, "question resent", "update_id", updateID)
		return assistant.Answer{}, false, nil
	}

	history, err := h.recall(ctx, userID)
	if err != nil {
		return assistant.Answer{}, true, err
	}

	answer, err = h.Assistant.Answer(ctx, userID, assistant.Question{
		Text:    text,
		At:      sent,
		History: history,
		Working: func(ctx context.Context) { h.showTyping(ctx, chatID, updateID) },
	})

	outcome := "answered"
	switch {
	case errors.Is(err, assistant.ErrLimit), err == nil && answer.Stats.HitLimit:
		outcome = "limit"
	case err != nil:
		outcome = "failed"
	case answer.Stats.Dropped:
		outcome = "dropped"
	}
	h.Log.InfoContext(ctx, "question", "update_id", updateID, "outcome", outcome,
		"tools", answer.Stats.Tools, "llm_calls", answer.Stats.LLMCalls, "payments", answer.Stats.Payments,
		"input_tokens", answer.Stats.InputTokens, "output_tokens", answer.Stats.OutputTokens,
		"ms", time.Since(started).Milliseconds())

	return answer, true, err
}

// recall deletes the user's expired turns and returns the rest, oldest first.
func (h *Handler) recall(ctx context.Context, userID uuid.UUID) ([]assistant.Turn, error) {
	since := h.Now().Add(-memoryAge)
	if err := h.Turns.DeleteOldTurns(ctx, db.DeleteOldTurnsParams{UserID: userID, Before: since}); err != nil {
		return nil, fmt.Errorf("delete old turns: %w", err)
	}
	rows, err := h.Turns.RecentTurns(ctx, db.RecentTurnsParams{UserID: userID, Since: since, RowLimit: memoryTurns})
	if err != nil {
		return nil, fmt.Errorf("recent turns: %w", err)
	}

	var history []assistant.Turn
	for _, r := range rows {
		turn := assistant.Turn{Question: r.Question, Reply: r.Reply.String}
		if err := json.Unmarshal(r.Searches, &turn.Searches); err != nil {
			return nil, errors.New("recent turns: bad searches") // the error could quote the row
		}
		history = append(history, turn)
	}
	return history, nil
}

// remember saves what a follow-up needs: the searches and the sentence, not the figures.
func (h *Handler) remember(ctx context.Context, userID uuid.UUID, updateID int64, answer assistant.Answer) error {
	searches := answer.Searches
	if searches == nil {
		searches = []assistant.Search{} // saved as [], because null means not answered
	}
	saved, err := json.Marshal(searches)
	if err != nil {
		return errors.New("encode searches")
	}
	return h.Turns.FinishTurn(ctx, db.FinishTurnParams{
		UpdateID: updateID,
		UserID:   userID,
		Searches: saved,
		Reply:    pgtype.Text{String: answer.Text, Valid: answer.Text != ""},
	})
}

func (h *Handler) showTyping(ctx context.Context, chatID, updateID int64) {
	ctx, cancel := context.WithTimeout(ctx, typingTime)
	defer cancel()
	if err := h.Sender.SendChatAction(ctx, chatID, "typing"); err != nil {
		h.Log.WarnContext(ctx, "show typing", "update_id", updateID, "err", err)
	}
}
