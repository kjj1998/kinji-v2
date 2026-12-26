package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// Enrich attaches a bank message to a payment the user typed (design in
// docs/superpowers/specs/2026-12-25-duplicate-matching-design.md). The bot says so, and one tap
// undoes it.

const (
	toastSeparated        = "Kept as two"
	toastAlreadySeparated = "Already kept as two"
	toastPaymentDeleted   = "That payment was deleted"
)

// sendMatch tells the user about a match. nil also means there is nothing left to tell.
func (h *Handler) sendMatch(ctx context.Context, userID uuid.UUID, chatID int64, eventID uuid.UUID) error {
	match, err := h.Service.GetMatch(ctx, userID, eventID)
	if errors.Is(err, review.ErrNotFound) {
		h.Log.InfoContext(ctx, "matched payment not found", "event_id", eventID)
		return nil
	}
	if err != nil {
		return err
	}
	if match.Separated {
		h.Log.InfoContext(ctx, "match already separated", "event_id", eventID)
		return nil
	}

	notSame, err := button("Not the same", callback{Action: actNotSame, TxnID: eventID})
	if err != nil {
		return err
	}
	markup := &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{{notSame}}}
	if _, err := h.Sender.SendMessage(ctx, chatID, h.formatMatch(match), markup); err != nil {
		return fmt.Errorf("send match: %w", err)
	}
	return nil
}

func (h *Handler) formatMatch(m review.Match) string {
	text := "🔗 Matched with a payment you added\n" + formatPayment(m.Yours, h.Now())
	var bank []string
	for _, s := range []string{m.BankMerchant, m.BankCard} {
		if strings.TrimSpace(s) != "" {
			bank = append(bank, displayName(s))
		}
	}
	if len(bank) > 0 {
		text += "\nBank: " + strings.Join(bank, " · ")
	}
	return text
}

// tapNotSame saves the bank's payment by itself. Once that is done the popup says so, whatever
// happens to the messages.
func (h *Handler) tapNotSame(ctx context.Context, userID uuid.UUID, msg *telegram.Message, eventID uuid.UUID) (string, error) {
	h.Log.InfoContext(ctx, "not the same tapped", "event_id", eventID)

	bankID, err := h.Service.SeparateMatch(ctx, userID, eventID)
	switch {
	case errors.Is(err, review.ErrAlreadySeparated):
		return toastAlreadySeparated, h.redrawAgain(ctx, userID, msg, eventID)
	case errors.Is(err, review.ErrNotFound):
		return toastPaymentDeleted, nil
	case err != nil:
		return "", err
	}

	bank, err := h.Service.ReviewTransaction(ctx, userID, bankID)
	if err != nil {
		return toastSeparated, err
	}
	match, err := h.Service.GetMatch(ctx, userID, eventID)
	if err == nil {
		err = h.redrawSeparated(ctx, msg, match.Yours, &bank)
	}
	if bank.Status == "needs_review" {
		err = errors.Join(err, h.sendReviewCard(ctx, msg.Chat.ID, bank))
	}
	return toastSeparated, err
}

// redrawAgain is for a tap on a match that was separated before: that edit may have failed, or this
// is a second copy of the message.
func (h *Handler) redrawAgain(ctx context.Context, userID uuid.UUID, msg *telegram.Message, eventID uuid.UUID) error {
	match, err := h.Service.GetMatch(ctx, userID, eventID)
	if err != nil {
		return err
	}
	if match.BankID == uuid.Nil {
		return h.redrawSeparated(ctx, msg, match.Yours, nil)
	}
	bank, err := h.Service.ReviewTransaction(ctx, userID, match.BankID)
	if err != nil {
		return err
	}
	return h.redrawSeparated(ctx, msg, match.Yours, &bank)
}

// redrawSeparated makes the match's message show both payments, without the button. bank is nil when
// the bank's payment was deleted since.
func (h *Handler) redrawSeparated(ctx context.Context, msg *telegram.Message, yours review.Payment, bank *db.GetTransactionForReviewRow) error {
	text := "Kept as two payments\n" + formatPayment(yours, h.Now())
	if bank != nil {
		text += "\n\n" + formatPayment(bankPayment(*bank), h.Now())
	}
	return h.edit(ctx, msg, text, nil)
}

// bankPayment is a transaction as formatPayment shows it. Its notes are enrich's reasons for review,
// which the review card shows.
func bankPayment(row db.GetTransactionForReviewRow) review.Payment {
	p := review.Payment{OccurredAt: row.OccurredAt, Merchant: row.Merchant.String, AmountCents: row.AmountCents, Currency: row.Currency, Direction: row.Direction}
	if !row.Merchant.Valid {
		p.Merchant = row.MerchantRaw.String
	}
	if row.Category.Valid {
		p.Category = &row.Category.String
	}
	return p
}

func (h *Handler) sendReviewCard(ctx context.Context, chatID int64, txn db.GetTransactionForReviewRow) error {
	keyboard, err := cardKeyboard(txn)
	if err != nil {
		return err
	}
	return h.send(ctx, chatID, formatCard(txn), keyboard)
}
