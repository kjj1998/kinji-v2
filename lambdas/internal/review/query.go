package review

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// maxTopRows caps how many transactions a "highest/lowest" question returns.
const maxTopRows = 5

// Filter is a typed question's filters (row 23), already validated by the bot. Category and
// Merchant are optional (nil means no filter). Merchant is the text the user typed, matched
// case-insensitively as "contains" against transactions.merchant.
type Filter struct {
	Period   Period
	Category *string
	Merchant *string
}

// Total is spending under f, one row per currency, with the /spend rules: expense categories
// only, refunds net off.
func (s *Service) Total(ctx context.Context, userID uuid.UUID, f Filter) ([]db.SpendingTotalRow, error) {
	// TODO R23-1g: turn f.Category into a pgtype.Text (Valid only when not nil), like
	//   GetSpendingForPeriod does.
	// TODO R23-1h: turn f.Merchant into a pgtype.Text the same way, but escaped with
	//   escapeLike first, so "%" and "_" in what the user typed aren't wildcards.
	// TODO R23-1i: call s.Store.SpendingTotal with the user, the period's Start and End,
	//   and both filters. On error, wrap it ("spending total: %w").

	categoryFilter := optionalText(f.Category)
	merchantFilter := merchantPattern(f.Merchant)

	totalSpendingRows, err := s.Store.SpendingTotal(
		ctx,
		db.SpendingTotalParams{UserID: userID, StartAt: f.Period.Start, EndAt: f.Period.End, Category: categoryFilter, Merchant: merchantFilter},
	)
	if err != nil {
		return nil, fmt.Errorf("spending total: %w", err)
	}

	return totalSpendingRows, nil
}

// Top is the highest (or lowest) outflows in expense categories under f, at most limit rows.
func (s *Service) Top(ctx context.Context, userID uuid.UUID, f Filter, highest bool, limit int) ([]db.TopTransactionsRow, error) {
	// TODO R23-1j: clamp limit: below 1 becomes 1, above maxTopRows becomes maxTopRows.
	// TODO R23-1k: build the category and merchant filters as in Total (merchant escaped).
	// TODO R23-1l: call s.Store.TopTransactions with the user, period, filters, highest and
	//   the clamped limit. On error, wrap it ("top transactions: %w").

	if limit < 1 {
		limit = 1
	}
	if limit > maxTopRows {
		limit = maxTopRows
	}

	categoryFilter := optionalText(f.Category)
	merchantFilter := merchantPattern(f.Merchant)

	topTxnRows, err := s.Store.TopTransactions(
		ctx,
		db.TopTransactionsParams{
			UserID: userID, StartAt: f.Period.Start, EndAt: f.Period.End, Category: categoryFilter,
			Merchant: merchantFilter, Highest: highest, RowLimit: int32(limit)},
	)
	if err != nil {
		return nil, fmt.Errorf("top transactions: %w", err)
	}

	return topTxnRows, nil
}

// ExpenseCategories is every expense category with its description, for the question
// parser's prompt and its category list.
func (s *Service) ExpenseCategories(ctx context.Context) ([]db.ListExpenseCategoriesRow, error) {
	// TODO R23-1m: call s.Store.ListExpenseCategories. On error, wrap it
	//   ("list expense categories: %w").
	expenseCategoriesRow, err := s.Store.ListExpenseCategories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list expense categories: %w", err)
	}

	return expenseCategoriesRow, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// escapeLike makes s safe inside an ILIKE pattern that uses ESCAPE '\': the backslash itself,
// "%" and "_" each get a backslash in front.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}

// merchantPattern is the merchant filter for the queries' ILIKE, escaped so the user's text
// matches literally; NULL for nil. Not for exact-match filters: see optionalText.
func merchantPattern(m *string) pgtype.Text {
	if m == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: escapeLike(*m), Valid: true}
}

// optionalText is NULL for nil, otherwise the string.
func optionalText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}
