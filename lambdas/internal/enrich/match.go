package enrich

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/kjj1998/kinji-v2/lambdas/internal/daywindow"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// findMatch returns the payment the user typed that this bank message is about, or uuid.Nil. The
// caller holds the user's payments lock, so no one else can take it.
func findMatch(ctx context.Context, q TxQueries, p db.InsertTransactionParams) (uuid.UUID, error) {
	start, end := daywindow.Around(p.OccurredAt)
	id, err := q.FindMatch(ctx, db.FindMatchParams{
		UserID: p.UserID, AmountCents: p.AmountCents, Currency: p.Currency, Direction: p.Direction,
		StartAt: start, EndAt: end, OccurredAt: p.OccurredAt,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find match: %w", err)
	}
	return id, nil
}

// attach adds the bank's name and card to the typed payment, and keeps the bank's version (p, what
// would have been inserted) so the match can be undone.
func attach(ctx context.Context, q TxQueries, eventID, txnID uuid.UUID, p db.InsertTransactionParams) error {
	err := q.AttachBankDetails(ctx, db.AttachBankDetailsParams{
		MerchantRaw: p.MerchantRaw, Card: p.Card, ID: txnID, UserID: p.UserID,
	})
	if err != nil {
		return fmt.Errorf("attach bank details: %w", err)
	}

	err = q.InsertPaymentMatch(ctx, db.InsertPaymentMatchParams{
		CaptureEventID: eventID, UserID: p.UserID, TransactionID: txnID,
		OccurredAt: p.OccurredAt, MerchantRaw: p.MerchantRaw, Merchant: p.Merchant,
		AmountCents: p.AmountCents, Currency: p.Currency, Direction: p.Direction,
		Category: p.Category, LlmCategory: p.LlmCategory, Card: p.Card,
		Status: p.Status, Confidence: p.Confidence, Notes: p.Notes,
	})
	if err != nil {
		return fmt.Errorf("insert payment match: %w", err)
	}
	return nil
}
