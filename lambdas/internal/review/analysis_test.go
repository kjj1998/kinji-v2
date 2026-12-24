package review

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

func october(t *testing.T) Period {
	t.Helper()
	p, err := PeriodFromDates("2026-10-01", "2026-10-31")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// filtered is November with both filters set; "_" must be escaped for the merchant match only.
func filtered(t *testing.T) (Filter, pgtype.Text, pgtype.Text) {
	t.Helper()
	f := novemberFilter(t)
	f.Category, f.Merchant = ptr("Home_Office"), ptr("grab_")
	return f, pgtype.Text{String: "Home_Office", Valid: true}, pgtype.Text{String: `grab\_`, Valid: true}
}

func TestBreakdownPassesFilter(t *testing.T) {
	svc, s := newService()
	s.breakdownRows = []db.SpendingBreakdownRow{{GroupName: "Food", Currency: "SGD", TotalCents: 100}}
	f, category, merchant := filtered(t)

	got, err := svc.Breakdown(t.Context(), testUserID, f, ByMerchant)
	if err != nil || !slices.Equal(got, s.breakdownRows) {
		t.Errorf("Breakdown = %v, %v", got, err)
	}
	want := db.SpendingBreakdownParams{
		GroupBy: "merchant", UserID: testUserID, StartAt: f.Period.Start, EndAt: f.Period.End, Category: category, Merchant: merchant,
	}
	if !slices.Equal(s.breakdownArgs, []db.SpendingBreakdownParams{want}) {
		t.Errorf("args = %+v, want %+v", s.breakdownArgs, want)
	}
}

func TestComparePassesBothPeriods(t *testing.T) {
	svc, s := newService()
	s.compareRows = []db.CompareSpendingRow{{Currency: "SGD", DiffCents: 100}}
	f, category, merchant := filtered(t)
	earlier := october(t)

	got, err := svc.Compare(t.Context(), testUserID, f, earlier)
	if err != nil || !slices.Equal(got, s.compareRows) {
		t.Errorf("Compare = %v, %v", got, err)
	}
	want := db.CompareSpendingParams{
		UserID: testUserID, StartAt: f.Period.Start, EndAt: f.Period.End,
		EarlierStartAt: earlier.Start, EarlierEndAt: earlier.End, Category: category, Merchant: merchant,
	}
	if !slices.Equal(s.compareArgs, []db.CompareSpendingParams{want}) {
		t.Errorf("args = %+v, want %+v", s.compareArgs, want)
	}
}

func TestCompareGroupsPassesBy(t *testing.T) {
	svc, s := newService()
	s.groupRows = []db.CompareSpendingGroupsRow{{GroupName: "Food", Currency: "SGD", DiffCents: 100}}
	f, category, merchant := filtered(t)
	earlier := october(t)

	got, err := svc.CompareGroups(t.Context(), testUserID, f, earlier, ByCategory)
	if err != nil || !slices.Equal(got, s.groupRows) {
		t.Errorf("CompareGroups = %v, %v", got, err)
	}
	want := db.CompareSpendingGroupsParams{
		GroupBy: "category", UserID: testUserID, StartAt: f.Period.Start, EndAt: f.Period.End,
		EarlierStartAt: earlier.Start, EarlierEndAt: earlier.End, Category: category, Merchant: merchant,
	}
	if !slices.Equal(s.groupArgs, []db.CompareSpendingGroupsParams{want}) {
		t.Errorf("args = %+v, want %+v", s.groupArgs, want)
	}
}

func TestIncomePassesPeriod(t *testing.T) {
	svc, s := newService()
	s.incomeRows = []db.IncomeTotalRow{{Category: "Income", Type: "income", Currency: "SGD", TotalCents: 100}}
	p := october(t)

	got, err := svc.Income(t.Context(), testUserID, p)
	if err != nil || !slices.Equal(got, s.incomeRows) {
		t.Errorf("Income = %v, %v", got, err)
	}
	want := db.IncomeTotalParams{UserID: testUserID, StartAt: p.Start, EndAt: p.End}
	if !slices.Equal(s.incomeArgs, []db.IncomeTotalParams{want}) {
		t.Errorf("args = %+v, want %+v", s.incomeArgs, want)
	}
}

func TestUnknownGroupByRunsNoQuery(t *testing.T) {
	svc, s := newService()
	_, breakdownErr := svc.Breakdown(t.Context(), testUserID, novemberFilter(t), "card")
	_, compareErr := svc.CompareGroups(t.Context(), testUserID, novemberFilter(t), october(t), "card")
	for _, err := range []error{breakdownErr, compareErr} {
		if err == nil || strings.Contains(err.Error(), "card") {
			t.Errorf("err = %v, want an error without the value", err)
		}
	}
	if len(s.calls) != 0 {
		t.Errorf("queries ran: %v", s.calls)
	}
}

func TestAnalysisErrors(t *testing.T) {
	for _, name := range []string{"SpendingBreakdown", "CompareSpending", "CompareSpendingGroups", "IncomeTotal"} {
		t.Run(name, func(t *testing.T) {
			svc, s := newService()
			s.fail[name] = errBoom
			f := novemberFilter(t)
			var err error
			switch name {
			case "SpendingBreakdown":
				_, err = svc.Breakdown(t.Context(), testUserID, f, ByCategory)
			case "CompareSpending":
				_, err = svc.Compare(t.Context(), testUserID, f, f.Period)
			case "CompareSpendingGroups":
				_, err = svc.CompareGroups(t.Context(), testUserID, f, f.Period, ByCategory)
			case "IncomeTotal":
				_, err = svc.Income(t.Context(), testUserID, f.Period)
			}
			if !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want it to wrap errBoom", err)
			}
		})
	}
}
