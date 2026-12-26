package review

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// Enrich attaches a bank message to a payment the user typed, when they look like the same one, and
// keeps the bank's version in payment_matches. SeparateMatch undoes that.

const matchSeparated = "separated"

// ErrAlreadySeparated means the match was undone before.
var ErrAlreadySeparated = errors.New("payment match is already separated")

// Match is a bank message attached to a payment the user typed.
type Match struct {
	EventID       uuid.UUID
	TransactionID uuid.UUID
	Yours         Payment // as it is now
	BankMerchant  string  // the raw name, "" when the message had none
	BankCard      string
	Separated     bool
	BankID        uuid.UUID // the bank's own payment once separated; uuid.Nil if it was deleted
}

// GetMatch returns ErrNotFound when the user has no such match, or deleted the payment.
func (s *Service) GetMatch(ctx context.Context, userID, eventID uuid.UUID) (Match, error) {
	row, err := s.Store.GetPaymentMatch(ctx, db.GetPaymentMatchParams{CaptureEventID: eventID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Match{}, ErrNotFound
	}
	if err != nil {
		return Match{}, fmt.Errorf("get payment match: %w", err)
	}
	match := Match{
		EventID: row.CaptureEventID, TransactionID: row.TransactionID,
		Yours: Payment{
			OccurredAt: row.OccurredAt, Merchant: row.Merchant.String, AmountCents: row.AmountCents,
			Currency: row.Currency, Direction: row.Direction,
			Category: fromText(row.Category), Notes: fromText(row.Notes),
		},
		BankMerchant: row.MerchantRaw.String, BankCard: row.Card.String,
		Separated: row.State == matchSeparated,
	}
	if match.Separated && row.LinkedID.Valid {
		match.BankID = row.LinkedID.Bytes
	}
	return match, nil
}

// SeparateMatch saves the bank's payment by itself, as enrich would have without the match, and
// returns its ID. The user's payment goes back to how it was, keeping any edits since. It works
// once: ErrAlreadySeparated after that, and ErrNotFound as in GetMatch.
func (s *Service) SeparateMatch(ctx context.Context, userID, eventID uuid.UUID) (uuid.UUID, error) {
	var bankID uuid.UUID
	err := s.Store.InTx(ctx, func(q TxQueries) error {
		if err := q.LockUserPayments(ctx, userID); err != nil {
			return fmt.Errorf("lock user payments: %w", err)
		}
		m, err := q.LockPaymentMatch(ctx, db.LockPaymentMatchParams{CaptureEventID: eventID, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock payment match: %w", err)
		}
		if m.State == matchSeparated {
			return ErrAlreadySeparated
		}

		// Its category was deleted since the match.
		if !m.Category.Valid && m.Status != "needs_review" {
			m.Status, m.Notes = "needs_review", pgtype.Text{String: "no category", Valid: true}
		}
		bankID, err = q.InsertTransaction(ctx, db.InsertTransactionParams{
			UserID: userID, OccurredAt: m.OccurredAt, MerchantRaw: m.MerchantRaw, Merchant: m.Merchant,
			AmountCents: m.AmountCents, Currency: m.Currency, Direction: m.Direction,
			Category: m.Category, LlmCategory: m.LlmCategory, Card: m.Card,
			Status: m.Status, Confidence: m.Confidence, Notes: m.Notes,
		})
		if err != nil {
			return fmt.Errorf("insert bank payment: %w", err)
		}

		moved, err := q.MoveSource(ctx, db.MoveSourceParams{TransactionID: bankID, CaptureEventID: eventID})
		if err != nil {
			return fmt.Errorf("move source: %w", err)
		}
		if moved != 1 {
			return fmt.Errorf("move source: %d rows, want 1", moved)
		}
		// NULL for both: they came from the bank message.
		if err := q.AttachBankDetails(ctx, db.AttachBankDetailsParams{ID: m.TransactionID, UserID: userID}); err != nil {
			return fmt.Errorf("clear bank details: %w", err)
		}
		if err := q.MarkMatchSeparated(ctx, db.MarkMatchSeparatedParams{CaptureEventID: eventID, UserID: userID}); err != nil {
			return fmt.Errorf("mark match separated: %w", err)
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return bankID, nil
}
