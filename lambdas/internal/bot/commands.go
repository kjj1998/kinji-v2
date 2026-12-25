package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// helpText is the reply to /start, /help and anything the bot doesn't understand.
const helpText = "<b>Kinji</b>\n" +
	"/review: transactions waiting for review\n" +
	"/spend: spending this month\n" +
	"/spend last-month: spending last month\n" +
	"Or just ask, e.g. did I spend more on food than last month?\n" +
	"To add a payment, type it, e.g. lunch 8.50 cash"

// failedText is sent when a command fails, so the user isn't left waiting.
const failedText = "Something went wrong. Try again in a bit."

// spendUsage is the reply to /spend with arguments it doesn't understand.
const spendUsage = "Usage: /spend or /spend last-month"

// parseCommand splits "/spend last-month" into ("/spend", ["last-month"]).
func parseCommand(text string) (string, []string) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return "", []string{}
	}

	first := strings.ToLower(words[0])
	command, _, _ := strings.Cut(first, "@")

	args := []string{}
	for _, word := range words[1:] {
		args = append(args, strings.ToLower(word))
	}

	return command, args
}

// handleMessage answers a typed message from a linked user in a private chat.
func (h *Handler) handleMessage(ctx context.Context, userID uuid.UUID, updateID int64, msg *telegram.Message) error {
	command, args := parseCommand(msg.Text)
	var err error

	switch command {
	case "/review":
		err = h.cmdReview(ctx, userID, msg.Chat.ID)
	case "/spend":
		err = h.cmdSpend(ctx, userID, msg.Chat.ID, args)
	default:
		// A typed question. Empty text (a photo, a sticker) and unknown
		// /commands get the help text.
		text := strings.TrimSpace(msg.Text)
		if text == "" || strings.HasPrefix(text, "/") {
			return h.send(ctx, msg.Chat.ID, helpText, nil)
		}
		sent := h.Now()
		if msg.Date > 0 {
			sent = time.Unix(msg.Date, 0)
		}
		err = h.answerQuestion(ctx, userID, msg.Chat.ID, updateID, text, sent)
	}

	if err != nil {
		sendErr := h.send(ctx, msg.Chat.ID, failedText, nil)
		return errors.Join(err, sendErr)
	}

	return nil
}

// cmdReview sends the /review header, one card per pending transaction, and a [More]
// footer when there is more than one page.
func (h *Handler) cmdReview(ctx context.Context, userID uuid.UUID, chatID int64) error {
	page, err := h.Service.TransactionsPendingReview(ctx, userID, 0)
	if err != nil {
		return err
	}

	header := formatReviewHeader(page.Total)
	err = h.send(ctx, chatID, header, nil)
	if err != nil {
		return err
	}

	if page.Total == 0 {
		return nil
	}

	for _, item := range page.Items {
		txnPendingReview := pendingRow(item)
		buttons, err := cardKeyboard(txnPendingReview)
		if err != nil {
			return err
		}

		err = h.send(ctx, chatID, formatCard(txnPendingReview), buttons)
		if err != nil {
			return err
		}
	}

	if !page.HasMore {
		return nil
	}

	footer := fmt.Sprintf("Showing %d of %d", len(page.Items), page.Total)
	return h.send(ctx, chatID, footer, moreKeyboard())
}

// cmdSpend sends this month's or last month's spending.
func (h *Handler) cmdSpend(ctx context.Context, userID uuid.UUID, chatID int64, args []string) error {
	var period review.Period

	if len(args) == 0 {
		period = review.ThisMonth(h.Now())
	} else if len(args) == 1 && args[0] == "last-month" {
		period = review.LastMonth(h.Now())
	} else {
		return h.send(ctx, chatID, spendUsage, nil)
	}

	report, err := h.Service.GetSpendingForPeriod(ctx, userID, period, nil)
	if err != nil {
		return err
	}

	return h.send(ctx, chatID, formatSpending(report), nil)
}

// send is SendMessage without the message ID, which commands don't need.
func (h *Handler) send(ctx context.Context, chatID int64, text string, markup *telegram.InlineKeyboardMarkup) error {
	_, err := h.Sender.SendMessage(ctx, chatID, text, markup)
	if err != nil {
		return fmt.Errorf("send message: %w", err)
	}

	return nil
}
