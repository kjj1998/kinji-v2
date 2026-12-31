package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/money"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// Payments typed to the bot (design in docs/superpowers/specs/2026-12-25-bot-add-payments-design.md).
// Each is a draft in the database and a card in the chat. Only a tap on Add saves it.

const (
	alreadySavedText = "That one is already saved. Change it in the web app."
	unsureText       = "If you don't see a card above, send it again."
	overLimitText    = "I can take 5 payments at a time. Send the rest in another message."
)

const (
	toastAdded         = "Added"
	toastAlreadyAdded  = "Already added"
	toastCancelled     = "Cancelled"
	toastWasCancelled  = "This card was cancelled"
	toastWasReplaced   = "This card was replaced"
	toastExpired       = "This card has expired. Send it again."
	toastDuplicate     = "Looks like a duplicate. Tap Add again to save it."
	toastDraftNotFound = "This card is too old. Check the web app before sending it again." // perhaps it was added
)

const maxNoteRunes = 300 // of a note on a card

// proposePayments stores each payment as a draft and sends its card. shown says which ones got a
// card, also when it fails halfway.
func (h *Handler) proposePayments(ctx context.Context, userID uuid.UUID, chatID int64, payments []assistant.Proposal) (shown []bool, err error) {
	shown = make([]bool, len(payments))
	now := h.Now() // one time for all, so a correction can't replace a card from this answer
	for i, p := range payments {
		draft, replaced, err := h.Service.ProposePayment(ctx, userID, chatID, p.Payment, p.Replaces, now)
		if errors.Is(err, review.ErrUnknownCategory) { // deleted while the model was thinking
			p.Payment.Category = nil
			draft, replaced, err = h.Service.ProposePayment(ctx, userID, chatID, p.Payment, p.Replaces, now)
		}
		if errors.Is(err, review.ErrAlreadyAdded) {
			if err := h.send(ctx, chatID, alreadySavedText, nil); err != nil {
				return shown, err
			}
			continue
		}
		if err != nil {
			return shown, err
		}

		sendErr := h.sendDraft(ctx, userID, chatID, draft)
		if replaced != nil && replaced.MessageID != nil {
			// The old card's buttons no longer work, so failing to remove them does no harm.
			err := h.Sender.EditMessageText(ctx, chatID, *replaced.MessageID, formatDraft(*replaced, h.Now()), nil)
			if err != nil {
				h.Log.ErrorContext(ctx, "edit replaced card", "err", err)
			}
		}
		if sendErr != nil {
			return shown, sendErr
		}
		shown[i] = true
	}
	return shown, nil
}

func (h *Handler) sendDraft(ctx context.Context, userID uuid.UUID, chatID int64, draft review.Draft) error {
	markup, err := draftKeyboard(draft)
	if err != nil {
		return err
	}
	messageID, err := h.Sender.SendMessage(ctx, chatID, formatDraft(draft, h.Now()), markup)
	if err != nil {
		var refused *telegram.APIError
		if errors.As(err, &refused) {
			return fmt.Errorf("send card: %w", err)
		}
		// No reply from Telegram: the card may have arrived, and it works without its message ID.
		h.Log.ErrorContext(ctx, "send card", "err", err)
		if err := h.send(ctx, chatID, unsureText, nil); err != nil {
			h.Log.ErrorContext(ctx, "send card warning", "err", err)
		}
		return nil
	}
	if err := h.Service.SetDraftMessage(ctx, userID, draft.ID, messageID); err != nil {
		h.Log.ErrorContext(ctx, "store card message", "err", err)
	}
	return nil
}

// onlyShown leaves out the payments that got no card, so a follow-up doesn't build on them.
func onlyShown(searches []assistant.Search, shown []bool) []assistant.Search {
	var kept []assistant.Search
	next := 0
	for _, s := range searches {
		if s.Tool == assistant.AddPayment {
			next++
			if next > len(shown) || !shown[next-1] {
				continue
			}
		}
		kept = append(kept, s)
	}
	return kept
}

// --- taps ---

// tapDraft handles a tap on a payment's card. The button is logged, never what the card says.
func (h *Handler) tapDraft(ctx context.Context, userID uuid.UUID, msg *telegram.Message, cb callback) (toast string, err error) {
	h.Log.InfoContext(ctx, "payment card tapped", "action", cb.Action)

	switch cb.Action {
	case actAdd:
		toast, err = h.tapAdd(ctx, userID, msg, cb.TxnID, cb.Seen)
	case actDraftPick:
		toast, err = h.tapDraftPick(ctx, userID, msg, cb.TxnID)
	case actDraftSet:
		toast, err = h.tapDraftSet(ctx, userID, msg, cb.TxnID, cb.Category)
	case actCancel:
		if err = h.Service.CancelPayment(ctx, userID, cb.TxnID); err == nil {
			toast, err = toastCancelled, h.redrawDraft(ctx, userID, msg, cb.TxnID)
		}
	}

	if errors.Is(err, review.ErrDraftClosed) {
		return h.redrawClosed(ctx, userID, msg, cb.TxnID)
	}
	if errors.Is(err, review.ErrNotFound) {
		return toastDraftNotFound, nil
	}
	return toast, err
}

func (h *Handler) tapAdd(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID, seen int64) (string, error) {
	err := h.Service.AddPayment(ctx, userID, id, seen, h.Now())
	switch {
	case err == nil:
		// It is saved, whatever happens to the card.
		return toastAdded, h.redrawDraft(ctx, userID, msg, id)
	case errors.Is(err, review.ErrNewMatches):
		return toastDuplicate, h.redrawDraft(ctx, userID, msg, id)
	case errors.Is(err, review.ErrNoCategory):
		return toastNoCategory, h.showDraftPicker(ctx, userID, msg, id)
	case errors.Is(err, review.ErrDraftExpired):
		draft, err := h.Service.GetDraft(ctx, userID, id)
		if err != nil {
			return toastExpired, err
		}
		return toastExpired, h.edit(ctx, msg, formatPayment(draft.Payment, h.Now())+"\n\nExpired", nil)
	}
	return "", err
}

func (h *Handler) tapDraftPick(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID) (string, error) {
	return "", h.showDraftPicker(ctx, userID, msg, id)
}

func (h *Handler) tapDraftSet(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID, category string) (string, error) {
	err := h.Service.SetDraftCategory(ctx, userID, id, category)
	if errors.Is(err, review.ErrUnknownCategory) {
		return toastCategoryGone, h.showDraftPicker(ctx, userID, msg, id)
	}
	if err != nil {
		return "", err
	}
	return "", h.redrawDraft(ctx, userID, msg, id)
}

// showDraftPicker swaps the card's buttons for the categories that fit its direction.
func (h *Handler) showDraftPicker(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID) error {
	draft, err := h.Service.GetDraft(ctx, userID, id)
	if err != nil {
		return err
	}
	if draft.State != review.DraftOpen {
		return review.ErrDraftClosed
	}
	categories, err := h.Service.RetrieveCategoryNames(ctx, draft.Payment.Direction)
	if err != nil {
		return err
	}
	picker, err := pickerKeyboard(actDraftSet, id, categories)
	if err != nil {
		return err
	}
	return h.edit(ctx, msg, formatDraft(draft, h.Now())+"\n\nPick a category:", picker)
}

// redrawDraft makes the card show the draft as it is in the database now.
func (h *Handler) redrawDraft(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID) error {
	draft, err := h.Service.GetDraft(ctx, userID, id)
	if err != nil {
		return err
	}
	markup, err := draftKeyboard(draft)
	if err != nil {
		return err
	}
	return h.edit(ctx, msg, formatDraft(draft, h.Now()), markup)
}

// redrawClosed is for a tap on a card that was finished before.
func (h *Handler) redrawClosed(ctx context.Context, userID uuid.UUID, msg *telegram.Message, id uuid.UUID) (string, error) {
	draft, err := h.Service.GetDraft(ctx, userID, id)
	if err != nil {
		return "", err
	}
	toast := toastAlreadyAdded
	switch draft.State {
	case review.DraftCancelled:
		toast = toastWasCancelled
	case review.DraftReplaced:
		toast = toastWasReplaced
	}
	return toast, h.edit(ctx, msg, formatDraft(draft, h.Now()), nil)
}

func (h *Handler) edit(ctx context.Context, msg *telegram.Message, text string, markup *telegram.InlineKeyboardMarkup) error {
	if err := h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, text, markup); err != nil {
		return fmt.Errorf("edit card: %w", err)
	}
	return nil
}

// --- the card ---

// formatDraft is a payment's card. An open one asks, and warns about likely duplicates; a finished
// one says how it ended.
func formatDraft(d review.Draft, now time.Time) string {
	payment := formatPayment(d.Payment, now)
	switch d.State {
	case review.DraftAdded:
		return payment + "\n\n✅ Added"
	case review.DraftCancelled:
		return payment + "\n\nCancelled"
	case review.DraftReplaced:
		return payment + "\n\nReplaced"
	}

	card := "Add this payment?\n" + payment
	var similar []string
	for _, m := range d.Matches {
		similar = append(similar, formatDay(m.OccurredAt, now, "2 Jan")+"  "+displayName(m.Merchant.String)+"  "+money.Format(m.AmountCents, m.Currency))
	}
	switch len(similar) {
	case 0:
		return card
	case 1:
		return card + "\n⚠️ Looks like one you have: " + similar[0]
	}
	return card + "\n⚠️ Looks like ones you have:\n" + strings.Join(similar, "\n")
}

// formatPayment is what was paid, e.g.
//
//	<b>Dinner with mum</b>  $42.50
//	Thu 24 Dec · Food
//	Note: cash
func formatPayment(p review.Payment, now time.Time) string {
	amount := money.Format(p.AmountCents, p.Currency)
	if p.Direction == "inflow" {
		amount = "+" + amount
	}
	category := "no category"
	if p.Category != nil {
		category = displayName(*p.Category)
	}

	text := "<b>" + displayName(p.Merchant) + "</b>  " + amount + "\n" + formatDay(p.OccurredAt, now, "Mon 2 Jan") + " · " + category
	if p.Notes != nil {
		note := []rune(strings.Join(strings.Fields(*p.Notes), " "))
		if len(note) > maxNoteRunes {
			note = append(note[:maxNoteRunes], '…')
		}
		text += "\nNote: " + html.EscapeString(string(note))
	}
	return text
}

// formatDay is t's date in Singapore, with the year when it isn't this year.
func formatDay(t, now time.Time, layout string) string {
	t = t.In(sgt)
	if t.Year() != now.In(sgt).Year() {
		layout += " 2006"
	}
	return t.Format(layout)
}

// draftKeyboard is the buttons under an open card. Without a category there is nothing to add yet:
// the payment would count in no total.
func draftKeyboard(d review.Draft) (*telegram.InlineKeyboardMarkup, error) {
	if d.State != review.DraftOpen {
		return nil, nil
	}
	cancel, err := button("Cancel", callback{Action: actCancel, TxnID: d.ID})
	if err != nil {
		return nil, err
	}
	if d.Payment.Category == nil {
		pick, err := button("✏️ Pick a category", callback{Action: actDraftPick, TxnID: d.ID})
		if err != nil {
			return nil, err
		}
		return &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{{pick, cancel}}}, nil
	}

	add, err := button("✅ Add", callback{Action: actAdd, TxnID: d.ID, Seen: d.MatchCount})
	if err != nil {
		return nil, err
	}
	change, err := button("✏️ Change category", callback{Action: actDraftPick, TxnID: d.ID})
	if err != nil {
		return nil, err
	}
	return &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{{add, change}, {cancel}}}, nil
}
