package bot

import (
	"context"
	"errors"
	"fmt"
	"html"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// Toasts are the short popups shown after a tap (AnswerCallbackQuery text).
const (
	toastAlreadyReviewed = "Already reviewed"
	toastNoCategory      = "Pick a category first"
	toastCategoryGone    = "That category changed. Pick again."
	toastNotFound        = "Transaction not found"
	toastBadButton       = "This button no longer works"
	toastFailed          = "Something went wrong"
)

// handleTap answers a button tap from a linked user. q.Message is non-nil (route checked).
// Every path answers the query exactly once: Telegram shows a spinner on the button until
// it's answered.
func (h *Handler) handleTap(ctx context.Context, userID uuid.UUID, q *telegram.CallbackQuery) error {
	cb, err := parseCallback(q.Data)
	if err != nil {
		return h.Sender.AnswerCallbackQuery(ctx, q.ID, toastBadButton)
	}

	var toast string
	switch cb.Action {
	case actApprove:
		toast, err = h.tapApprove(ctx, userID, q.Message, cb)
	case actPick:
		toast, err = h.tapPick(ctx, userID, q.Message, cb)
	case actSet:
		toast, err = h.tapSet(ctx, userID, q.Message, cb)
	case actRemember:
		toast, err = h.tapRemember(ctx, userID, q.Message, cb)
	case actMore:
		toast, err = h.tapMore(ctx, userID, q.Message)
	case actAdd, actDraftPick, actDraftSet, actCancel:
		toast, err = h.tapDraft(ctx, userID, q.Message, cb)
	case actNotSame:
		toast, err = h.tapNotSame(ctx, userID, q.Message, cb.TxnID)
	}

	if err != nil && toast == "" { // a tap that worked but couldn't redraw its card says it worked
		toast = tapToast(err)
	}
	answerErr := h.Sender.AnswerCallbackQuery(ctx, q.ID, toast)

	if errors.Is(err, review.ErrAlreadyReviewed) || errors.Is(err, review.ErrNotFound) {
		err = nil
	}

	return errors.Join(err, answerErr)
}

// tapToast is the popup for an action error.
func tapToast(err error) string {
	if errors.Is(err, review.ErrAlreadyReviewed) {
		return toastAlreadyReviewed
	} else if errors.Is(err, review.ErrNotFound) {
		return toastNotFound
	}

	return toastFailed
}

// tapApprove approves the card's transaction and redraws it without buttons. With no category to
// approve it opens the picker instead: older cards in the chat still have the button.
func (h *Handler) tapApprove(ctx context.Context, userID uuid.UUID, msg *telegram.Message, cb callback) (string, error) {
	approveErr := h.Service.Approve(ctx, userID, cb.TxnID)
	if errors.Is(approveErr, review.ErrNoCategory) {
		if _, err := h.tapPick(ctx, userID, msg, cb); err != nil {
			return "", err
		}
		return toastNoCategory, nil
	}
	if approveErr != nil && !errors.Is(approveErr, review.ErrAlreadyReviewed) {
		return "", approveErr
	}

	txn, err := h.Service.ReviewTransaction(ctx, userID, cb.TxnID)
	if err != nil {
		return "", err
	}

	result := "Approved"
	if errors.Is(approveErr, review.ErrAlreadyReviewed) {
		result = toastAlreadyReviewed
	}

	message := formatResolved(txn, result)
	err = h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, message, nil)
	if err != nil {
		return "", fmt.Errorf("edit card: %w", err)
	}

	if approveErr != nil {
		return "", approveErr
	}
	return "Approved", nil
}

// tapPick swaps the card's buttons for the category picker.
func (h *Handler) tapPick(ctx context.Context, userID uuid.UUID, msg *telegram.Message, cb callback) (string, error) {
	txn, err := h.Service.ReviewTransaction(ctx, userID, cb.TxnID)
	if err != nil {
		return "", err
	}

	if txn.Status != "needs_review" {
		return "", h.redrawReviewed(ctx, msg, txn)
	}

	categories, err := h.Service.RetrieveCategoryNames(ctx, txn.Direction)
	if err != nil {
		return "", err
	}

	picker, err := categoryKeyboard(txn.ID, categories)
	if err != nil {
		return "", err
	}

	text := formatCard(txn) + "\n\nPick a category:"
	err = h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, text, picker)
	if err != nil {
		return "", fmt.Errorf("edit card: %w", err)
	}

	return "", nil
}

// redrawReviewed removes the buttons from a card that was handled elsewhere, e.g. on the web, and
// shows what it was saved as. Always returns an error: ErrAlreadyReviewed, or why the edit failed.
func (h *Handler) redrawReviewed(ctx context.Context, msg *telegram.Message, txn db.GetTransactionForReviewRow) error {
	message := formatResolved(txn, toastAlreadyReviewed)
	err := h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, message, nil)
	if err != nil {
		return fmt.Errorf("edit card: %w", err)
	}
	return review.ErrAlreadyReviewed
}

// tapSet handles a picked category: asks "Remember this merchant?" when that makes sense,
// otherwise applies the category straight away.
func (h *Handler) tapSet(ctx context.Context, userID uuid.UUID, msg *telegram.Message, cb callback) (string, error) {
	txn, err := h.Service.ReviewTransaction(ctx, userID, cb.TxnID)
	if err != nil {
		return "", err
	}

	if txn.Status != "needs_review" {
		return "", h.redrawReviewed(ctx, msg, txn)
	}

	if !review.CanRememberMerchant(txn) {
		return h.applyCategory(ctx, userID, msg, cb.TxnID, cb.Category, false)
	}

	buttons, err := rememberKeyboard(cb.TxnID, cb.Category)
	if err != nil {
		return "", err
	}

	text := formatCard(txn) + "\n\nUse <b>" + html.EscapeString(cb.Category) + "</b> for this merchant from now on?"
	err = h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, text, buttons)
	if err != nil {
		return "", fmt.Errorf("edit card: %w", err)
	}

	return "", nil
}

// tapRemember applies the category, remembering the merchant if the user said so.
func (h *Handler) tapRemember(ctx context.Context, userID uuid.UUID, msg *telegram.Message, cb callback) (string, error) {
	return h.applyCategory(ctx, userID, msg, cb.TxnID, cb.Category, cb.Remember)
}

// applyCategory changes the category and redraws the card as "✅ <category>", adding
// " (remembered)" when remember is true.
func (h *Handler) applyCategory(ctx context.Context, userID uuid.UUID, msg *telegram.Message, txnID uuid.UUID, category string, remember bool) (string, error) {
	changeErr := h.Service.ChangeCategory(ctx, userID, txnID, category, remember)
	if errors.Is(changeErr, review.ErrUnknownCategory) {
		if _, err := h.tapPick(ctx, userID, msg, callback{TxnID: txnID}); err != nil {
			return "", err
		}
		return toastCategoryGone, nil
	}
	if changeErr != nil && !errors.Is(changeErr, review.ErrAlreadyReviewed) {
		return "", changeErr
	}

	txn, err := h.Service.ReviewTransaction(ctx, userID, txnID)
	if err != nil {
		return "", err
	}

	if changeErr != nil {
		return "", h.redrawReviewed(ctx, msg, txn)
	}

	resultLine := category
	if remember {
		resultLine += " (remembered)"
	}

	err = h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, formatResolved(txn, resultLine), nil)
	if err != nil {
		return "", fmt.Errorf("edit card: %w", err)
	}

	return "Saved", nil
}

// tapMore removes the [More] button and sends the next batch of cards.
func (h *Handler) tapMore(ctx context.Context, userID uuid.UUID, msg *telegram.Message) (string, error) {
	err := h.Sender.EditMessageText(ctx, msg.Chat.ID, msg.MessageID, html.EscapeString(msg.Text), nil)
	if err != nil {
		return "", fmt.Errorf("edit footer: %w", err)
	}

	return "", h.cmdReview(ctx, userID, msg.Chat.ID)
}
