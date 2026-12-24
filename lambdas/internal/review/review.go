package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/merchant"
)

var (
	ErrAlreadyReviewed = errors.New("transaction already reviewed")
	ErrNotFound        = errors.New("transaction not found")
	ErrNoCategory      = errors.New("transaction has no category")
	// ErrUnknownCategory means the category was renamed or deleted since the picker was drawn.
	ErrUnknownCategory = errors.New("category does not exist")
)

// pageSize is how many review cards /review sends at once.
const pageSize = 5

// Service is the review bot's logic. Built once per cold start.
type Service struct {
	Store Store
}

type PendingPage struct {
	Items   []db.ListPendingReviewsRow
	Total   int64
	Page    int
	HasMore bool
}

func (s *Service) TransactionsPendingReview(ctx context.Context, userID uuid.UUID, page int) (PendingPage, error) {
	if page < 0 {
		return PendingPage{}, fmt.Errorf("page %d: must not be negative", page)
	}

	transactionsWithPendingReviews, err := s.Store.ListPendingReviews(ctx, db.ListPendingReviewsParams{
		UserID:     userID,
		PageOffset: int32(page * pageSize),
		PageSize:   pageSize,
	})
	if err != nil {
		return PendingPage{}, fmt.Errorf("list pending reviews: %w", err)
	}

	total, err := s.Store.CountPendingReviews(ctx, db.CountPendingReviewsParams{
		UserID:  userID,
		StartAt: time.Unix(0, 0),
		EndAt:   time.Now().Add(24 * time.Hour),
	})
	if err != nil {
		return PendingPage{}, fmt.Errorf("count pending: %w", err)
	}

	return PendingPage{
		Items:   transactionsWithPendingReviews,
		Total:   total,
		HasMore: int64((page+1)*pageSize) < total,
		Page:    page,
	}, nil
}

// Approve accepts the suggested category. Without one it returns ErrNoCategory: the transaction would
// leave the review list and still count in no total.
func (s *Service) Approve(ctx context.Context, userID, txnID uuid.UUID) error {
	txns, err := s.Store.ApproveTransaction(ctx, db.ApproveTransactionParams{
		ID:     txnID,
		UserID: userID,
	})
	if err != nil {
		return fmt.Errorf("approve: %w", err)
	}

	if txns > 0 {
		return nil
	}

	txn, err := s.ReviewTransaction(ctx, userID, txnID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil && txn.Status == "needs_review" && !txn.Category.Valid {
		return ErrNoCategory
	}

	return ErrAlreadyReviewed
}

// ReviewTransaction gets a userID's transaction for review
func (s *Service) ReviewTransaction(ctx context.Context, userID, txnID uuid.UUID) (db.GetTransactionForReviewRow, error) {
	txn, err := s.Store.GetTransactionForReview(ctx, db.GetTransactionForReviewParams{
		UserID: userID,
		ID:     txnID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetTransactionForReviewRow{}, ErrNotFound
	}
	if err != nil {
		return db.GetTransactionForReviewRow{}, fmt.Errorf("get transaction: %w", err)
	}

	return txn, nil
}

// foreignKeyViolation is Postgres's code for a reference to a missing row.
const foreignKeyViolation = "23503"

func (s *Service) ChangeCategory(ctx context.Context, userID, txnID uuid.UUID, category string, remember bool) error {
	return s.Store.InTx(ctx, func(q TxQueries) error {
		txn, err := q.GetTransactionForReview(ctx, db.GetTransactionForReviewParams{
			UserID: userID,
			ID:     txnID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get transaction: %w", err)
		}

		rows, err := q.CorrectCategory(ctx, db.CorrectCategoryParams{
			Category: category,
			ID:       txnID,
			UserID:   userID,
		})
		// The category is this statement's only foreign key that can fail.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
			return ErrUnknownCategory
		}
		if err != nil {
			return fmt.Errorf("correct category: %w", err)
		}
		// The row was there just now, so it was handled in the meantime, or before an old picker in
		// the chat was tapped.
		if rows == 0 {
			return ErrAlreadyReviewed
		}

		if remember && CanRememberMerchant(txn) {
			merchantName := txn.MerchantRaw.String
			if txn.Merchant.Valid {
				merchantName = txn.Merchant.String
			}

			err := q.RememberMerchant(ctx, db.RememberMerchantParams{
				UserID:   userID,
				RawName:  merchant.NormalizeRawName(txn.MerchantRaw.String),
				Merchant: merchantName,
				Category: category,
			})
			if err != nil {
				return fmt.Errorf("remember merchant: %w", err)
			}
		}

		return nil
	})
}

func CanRememberMerchant(txn db.GetTransactionForReviewRow) bool {
	if !txn.MerchantRaw.Valid {
		return false
	}

	normalizedName := merchant.NormalizeRawName(txn.MerchantRaw.String)
	return normalizedName != "" && !strings.HasPrefix(normalizedName, "GRAB*")
}

func (s *Service) RetrieveCategoryNames(ctx context.Context, direction string) ([]string, error) {
	categories, err := s.Store.ListCategoryNames(ctx)
	if err != nil {
		return []string{}, fmt.Errorf("list category names: %w", err)
	}

	categoryNames := make([]string, 0, len(categories))
	for _, category := range categories {
		if direction == "outflow" && category.Type != "expense" && category.Type != "transfer" {
			continue
		}
		categoryNames = append(categoryNames, category.Name)
	}

	return categoryNames, nil
}

type SpendingReport struct {
	Period     Period
	Totals     []db.SpendingTotalRow
	ByCategory []db.SpendingByCategoryRow
	Unreviewed int64
}

func (s *Service) GetSpendingForPeriod(ctx context.Context, userID uuid.UUID, p Period, category *string) (SpendingReport, error) {
	var categoryFilter pgtype.Text
	if category != nil {
		categoryFilter = pgtype.Text{String: *category, Valid: true}
	}

	totalSpendingForPeriod, err := s.Store.SpendingTotal(ctx, db.SpendingTotalParams{
		UserID:   userID,
		StartAt:  p.Start,
		EndAt:    p.End,
		Category: categoryFilter,
	})
	if err != nil {
		return SpendingReport{}, fmt.Errorf("spending total: %w", err)
	}

	var byCategory []db.SpendingByCategoryRow
	if category == nil {
		byCategory, err = s.Store.SpendingByCategory(ctx, db.SpendingByCategoryParams{
			UserID:  userID,
			StartAt: p.Start,
			EndAt:   p.End,
		})
		if err != nil {
			return SpendingReport{}, fmt.Errorf("spending by category: %w", err)
		}
	}

	numOfTxnsPendingReview, err := s.Store.CountPendingReviews(ctx, db.CountPendingReviewsParams{
		UserID:  userID,
		StartAt: p.Start,
		EndAt:   p.End,
	})
	if err != nil {
		return SpendingReport{}, fmt.Errorf("count pending reviews: %w", err)
	}

	return SpendingReport{Period: p, Totals: totalSpendingForPeriod, ByCategory: byCategory, Unreviewed: numOfTxnsPendingReview}, nil
}
