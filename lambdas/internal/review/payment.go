package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/daywindow"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/merchant"
)

// A payment typed to the bot waits as a draft, shown as a card, until the user taps Add. Only
// AddPayment writes a transaction.

// A draft's states.
const (
	DraftOpen      = "open"
	DraftAdded     = "added"
	DraftCancelled = "cancelled"
	DraftReplaced  = "replaced"
)

const (
	draftLife        = 24 * time.Hour   // how long a card can be added
	correctionWindow = 30 * time.Minute // how old a card a correction reaches, as long as the bot's memory
)

var (
	// ErrDraftClosed means the card was already added, cancelled or replaced.
	ErrDraftClosed  = errors.New("payment draft is closed")
	ErrDraftExpired = errors.New("payment draft has expired")
	// ErrNewMatches means a likely duplicate appeared since the card was drawn. Nothing is saved.
	ErrNewMatches = errors.New("payment has new likely duplicates")
	// ErrAlreadyAdded means a correction is for a payment that is already saved.
	ErrAlreadyAdded = errors.New("payment is already saved")
)

// Payment is a payment as the user typed it, checked by the caller.
type Payment struct {
	OccurredAt  time.Time
	Merchant    string
	AmountCents int64
	Currency    string // three capital letters
	Direction   string // "inflow" or "outflow"
	Category    *string
	Notes       *string
}

// Draft is a card: the payment, its state and what it looks like it duplicates.
type Draft struct {
	ID        uuid.UUID
	Payment   Payment
	State     string
	MessageID *int64                      // nil until the card is sent
	Matches   []db.SimilarTransactionsRow // at most 3, closest first; only for an open draft
	// MatchCount is how many there are in all. The card's Add button carries it back.
	MatchCount int64
	suggested  *string // the assistant's category
}

// ProposePayment stores a payment as an open draft. A category the user chose for this merchant
// wins over p's. With replaces, the latest card with that merchant is closed and returned too;
// ErrAlreadyAdded means it was saved already, and nothing is stored. Payments from one answer must
// share now, so a correction never replaces a card from its own answer. A correction that repeats
// the assistant's category keeps the one on the old card, which the user may have picked.
func (s *Service) ProposePayment(ctx context.Context, userID uuid.UUID, chatID int64, p Payment, replaces *string, now time.Time) (draft Draft, replaced *Draft, err error) {
	suggested := p.Category // by the assistant
	if p.Category, err = s.categoryFor(ctx, userID, p); err != nil {
		return Draft{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Draft{}, nil, fmt.Errorf("new draft id: %w", err)
	}

	err = s.Store.InTx(ctx, func(q TxQueries) error {
		if err := q.DeleteOldDrafts(ctx, db.DeleteOldDraftsParams{UserID: userID, Before: now.Add(-draftLife)}); err != nil {
			return fmt.Errorf("delete old drafts: %w", err)
		}
		if replaces != nil {
			if replaced, err = replaceDraft(ctx, q, userID, *replaces, now); err != nil {
				return err
			}
			if replaced != nil && replaced.Payment.Category != nil && replaced.Payment.Direction == p.Direction &&
				toText(replaced.suggested) == toText(suggested) {
				p.Category = replaced.Payment.Category
			}
		}

		matches, count, err := similar(ctx, q, userID, id, p)
		if err != nil {
			return err
		}
		err = q.CreateDraft(ctx, db.CreateDraftParams{
			ID: id, UserID: userID, ChatID: chatID,
			OccurredAt: p.OccurredAt, Merchant: p.Merchant, AmountCents: p.AmountCents, Currency: p.Currency,
			Direction: p.Direction, Category: toText(p.Category), Notes: toText(p.Notes),
			Matches: count, CreatedAt: now, LlmCategory: toText(suggested),
		})
		if isForeignKeyViolation(err) {
			return ErrUnknownCategory
		}
		if err != nil {
			return fmt.Errorf("create draft: %w", err)
		}
		draft = Draft{ID: id, Payment: p, State: DraftOpen, Matches: matches, MatchCount: count}
		return nil
	})
	if err != nil {
		return Draft{}, nil, err
	}
	return draft, replaced, nil
}

// CheckPayment is what a card for p should show, without saving anything: p with the category the user
// chose for this merchant before, the closest 3 transactions it may duplicate, and how many there are.
func (s *Service) CheckPayment(ctx context.Context, userID uuid.UUID, p Payment) (Payment, []db.SimilarTransactionsRow, int64, error) {
	var err error
	if p.Category, err = s.categoryFor(ctx, userID, p); err != nil {
		return Payment{}, nil, 0, err
	}
	matches, count, err := similar(ctx, s.Store, userID, uuid.Nil, p)
	if err != nil {
		return Payment{}, nil, 0, err
	}
	return p, matches, count, nil
}

// categoryFor is the category the user chose for this merchant before, if it fits the direction,
// or else the payment's own.
func (s *Service) categoryFor(ctx context.Context, userID uuid.UUID, p Payment) (*string, error) {
	remembered, err := s.Store.RememberedCategory(ctx, db.RememberedCategoryParams{
		UserID: userID,
		Name:   merchant.NormalizeRawName(p.Merchant),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return p.Category, nil
	}
	if err != nil {
		return nil, fmt.Errorf("remembered category: %w", err)
	}

	names, err := s.RetrieveCategoryNames(ctx, p.Direction)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(names, remembered) {
		return p.Category, nil
	}
	return &remembered, nil
}

// replaceDraft closes the card a correction is for. nil means there is none.
func replaceDraft(ctx context.Context, q TxQueries, userID uuid.UUID, merchantName string, now time.Time) (*Draft, error) {
	row, err := q.DraftToReplace(ctx, db.DraftToReplaceParams{
		UserID: userID, Merchant: merchantName, Since: now.Add(-correctionWindow), Before: now,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("draft to replace: %w", err)
	}
	if row.State == DraftAdded {
		return nil, ErrAlreadyAdded
	}

	if _, err := q.CloseDraft(ctx, db.CloseDraftParams{State: DraftReplaced, ID: row.ID, UserID: userID}); err != nil {
		return nil, fmt.Errorf("replace draft: %w", err)
	}
	old := toDraft(row)
	old.State = DraftReplaced
	return &old, nil
}

// SetDraftMessage records which Telegram message shows the draft.
func (s *Service) SetDraftMessage(ctx context.Context, userID, draftID uuid.UUID, messageID int64) error {
	err := s.Store.SetDraftMessage(ctx, db.SetDraftMessageParams{MessageID: messageID, ID: draftID, UserID: userID})
	if err != nil {
		return fmt.Errorf("set draft message: %w", err)
	}
	return nil
}

// GetDraft is the draft as its card should look now.
func (s *Service) GetDraft(ctx context.Context, userID, draftID uuid.UUID) (Draft, error) {
	row, err := s.Store.GetDraft(ctx, db.GetDraftParams{ID: draftID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, ErrNotFound
	}
	if err != nil {
		return Draft{}, fmt.Errorf("get draft: %w", err)
	}

	draft := toDraft(row)
	if draft.State == DraftOpen {
		if draft.Matches, draft.MatchCount, err = similar(ctx, s.Store, userID, draftID, draft.Payment); err != nil {
			return Draft{}, err
		}
	}
	return draft, nil
}

// AddPayment saves the draft as a transaction, once however often it is called. seen is the
// MatchCount of the card that was tapped: with more by now it returns ErrNewMatches. It comes from
// the button, not the database, so a double tap can't pass for having read the new warning.
func (s *Service) AddPayment(ctx context.Context, userID, draftID uuid.UUID, seen int64, now time.Time) error {
	return s.Store.InTx(ctx, func(q TxQueries) error {
		// A bank message being saved right now finishes first, so it is counted below.
		if err := q.LockUserPayments(ctx, userID); err != nil {
			return fmt.Errorf("lock user payments: %w", err)
		}
		row, err := lockOpenDraft(ctx, q, userID, draftID)
		if err != nil {
			return err
		}
		if now.Sub(row.CreatedAt) > draftLife {
			return ErrDraftExpired
		}
		if !row.Category.Valid {
			return ErrNoCategory
		}

		_, count, err := similar(ctx, q, userID, draftID, toDraft(row).Payment)
		if err != nil {
			return err
		}
		if count > seen {
			return ErrNewMatches
		}

		err = q.InsertTypedPayment(ctx, db.InsertTypedPaymentParams{
			ID: row.ID, UserID: userID, OccurredAt: row.OccurredAt,
			Merchant:    pgtype.Text{String: row.Merchant, Valid: true},
			AmountCents: row.AmountCents, Currency: row.Currency, Direction: row.Direction,
			Category: row.Category, Notes: row.Notes,
		})
		if err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}
		if _, err := q.CloseDraft(ctx, db.CloseDraftParams{State: DraftAdded, ID: draftID, UserID: userID}); err != nil {
			return fmt.Errorf("mark draft added: %w", err)
		}
		return nil
	})
}

// CancelPayment closes the draft without saving it.
func (s *Service) CancelPayment(ctx context.Context, userID, draftID uuid.UUID) error {
	return s.Store.InTx(ctx, func(q TxQueries) error {
		if _, err := lockOpenDraft(ctx, q, userID, draftID); err != nil {
			return err
		}
		if _, err := q.CloseDraft(ctx, db.CloseDraftParams{State: DraftCancelled, ID: draftID, UserID: userID}); err != nil {
			return fmt.Errorf("cancel draft: %w", err)
		}
		return nil
	})
}

// SetDraftCategory changes an open draft's category. ErrUnknownCategory means there is no such
// category for the payment's direction.
func (s *Service) SetDraftCategory(ctx context.Context, userID, draftID uuid.UUID, category string) error {
	// Read before the transaction, which holds a connection of its own. A direction never changes.
	draft, err := s.GetDraft(ctx, userID, draftID)
	if err != nil {
		return err
	}
	names, err := s.RetrieveCategoryNames(ctx, draft.Payment.Direction)
	if err != nil {
		return err
	}

	return s.Store.InTx(ctx, func(q TxQueries) error {
		if _, err := lockOpenDraft(ctx, q, userID, draftID); err != nil {
			return err
		}
		if !slices.Contains(names, category) {
			return ErrUnknownCategory
		}

		err := q.SetDraftCategory(ctx, db.SetDraftCategoryParams{Category: category, ID: draftID, UserID: userID})
		if isForeignKeyViolation(err) { // deleted since it was listed
			return ErrUnknownCategory
		}
		if err != nil {
			return fmt.Errorf("set draft category: %w", err)
		}
		return nil
	})
}

// PaymentCategories is every category, with its description and type.
func (s *Service) PaymentCategories(ctx context.Context) ([]db.ListCategoriesRow, error) {
	rows, err := s.Store.ListCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return rows, nil
}

func lockOpenDraft(ctx context.Context, q TxQueries, userID, draftID uuid.UUID) (db.PaymentDraft, error) {
	row, err := q.LockDraft(ctx, db.LockDraftParams{ID: draftID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.PaymentDraft{}, ErrNotFound
	}
	if err != nil {
		return db.PaymentDraft{}, fmt.Errorf("lock draft: %w", err)
	}
	if row.State != DraftOpen {
		return db.PaymentDraft{}, ErrDraftClosed
	}
	return row, nil
}

type similarQuery interface {
	SimilarTransactions(ctx context.Context, arg db.SimilarTransactionsParams) ([]db.SimilarTransactionsRow, error)
}

// similar is the transactions p may duplicate, from the Singapore day before to the day after:
// the closest 3, and how many there are.
func similar(ctx context.Context, q similarQuery, userID, draftID uuid.UUID, p Payment) ([]db.SimilarTransactionsRow, int64, error) {
	start, end := daywindow.Around(p.OccurredAt)
	rows, err := q.SimilarTransactions(ctx, db.SimilarTransactionsParams{
		OccurredAt: p.OccurredAt, UserID: userID, DraftID: draftID,
		AmountCents: p.AmountCents, Currency: p.Currency, Direction: p.Direction,
		StartAt: start, EndAt: end,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("similar transactions: %w", err)
	}
	if len(rows) == 0 {
		return nil, 0, nil
	}
	return rows, rows[0].MatchCount, nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation
}

func toDraft(row db.PaymentDraft) Draft {
	draft := Draft{ID: row.ID, State: row.State, suggested: fromText(row.LlmCategory), Payment: Payment{
		OccurredAt: row.OccurredAt, Merchant: row.Merchant, AmountCents: row.AmountCents,
		Currency: row.Currency, Direction: row.Direction,
		Category: fromText(row.Category), Notes: fromText(row.Notes),
	}}
	if row.MessageID.Valid {
		draft.MessageID = &row.MessageID.Int64
	}
	return draft
}

func toText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func fromText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}
