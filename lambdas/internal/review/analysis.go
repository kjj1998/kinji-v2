package review

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// GroupBy is what Breakdown and CompareGroups split spending by.
type GroupBy string

const (
	ByCategory GroupBy = "category"
	ByMerchant GroupBy = "merchant"
)

// check rejects anything else: the SQL would treat it as merchant. The error leaves the value
// out, since it came from the LLM.
func (g GroupBy) check() error {
	if g != ByCategory && g != ByMerchant {
		return errors.New("unknown group by")
	}
	return nil
}

// Breakdown is spending under f per category or merchant, with Total's rules: at most 20 rows,
// each carrying the full number of groups. An empty GroupName is payments without a merchant.
func (s *Service) Breakdown(ctx context.Context, userID uuid.UUID, f Filter, by GroupBy) ([]db.SpendingBreakdownRow, error) {
	if err := by.check(); err != nil {
		return nil, err
	}

	rows, err := s.Store.SpendingBreakdown(ctx, db.SpendingBreakdownParams{
		GroupBy: string(by), UserID: userID, StartAt: f.Period.Start, EndAt: f.Period.End,
		Category: optionalText(f.Category), Merchant: merchantPattern(f.Merchant),
	})
	if err != nil {
		return nil, fmt.Errorf("spending breakdown: %w", err)
	}

	return rows, nil
}

// Compare is spending under f against the same filters in the earlier period, one row per
// currency. Postgres works out the difference and the percentage.
func (s *Service) Compare(ctx context.Context, userID uuid.UUID, f Filter, earlier Period) ([]db.CompareSpendingRow, error) {
	rows, err := s.Store.CompareSpending(ctx, db.CompareSpendingParams{
		UserID: userID, StartAt: f.Period.Start, EndAt: f.Period.End,
		EarlierStartAt: earlier.Start, EarlierEndAt: earlier.End,
		Category: optionalText(f.Category), Merchant: merchantPattern(f.Merchant),
	})
	if err != nil {
		return nil, fmt.Errorf("compare spending: %w", err)
	}

	return rows, nil
}

// CompareGroups is the categories or merchants that changed most between the earlier period and
// f's: at most 5 per currency, biggest change first.
func (s *Service) CompareGroups(ctx context.Context, userID uuid.UUID, f Filter, earlier Period, by GroupBy) ([]db.CompareSpendingGroupsRow, error) {
	if err := by.check(); err != nil {
		return nil, err
	}

	rows, err := s.Store.CompareSpendingGroups(ctx, db.CompareSpendingGroupsParams{
		GroupBy: string(by), UserID: userID, StartAt: f.Period.Start, EndAt: f.Period.End,
		EarlierStartAt: earlier.Start, EarlierEndAt: earlier.End,
		Category: optionalText(f.Category), Merchant: merchantPattern(f.Merchant),
	})
	if err != nil {
		return nil, fmt.Errorf("compare spending groups: %w", err)
	}

	return rows, nil
}

// Income is money coming in during p, per category: type "income" is earned, type "credit" is
// cashback and interest. Transfers never count.
func (s *Service) Income(ctx context.Context, userID uuid.UUID, p Period) ([]db.IncomeTotalRow, error) {
	rows, err := s.Store.IncomeTotal(ctx, db.IncomeTotalParams{UserID: userID, StartAt: p.Start, EndAt: p.End})
	if err != nil {
		return nil, fmt.Errorf("income total: %w", err)
	}

	return rows, nil
}
