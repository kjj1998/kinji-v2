package review

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

func ptr(s string) *string { return &s }

func novemberFilter(t *testing.T) Filter {
	t.Helper()
	p, err := PeriodFromDates("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	return Filter{Period: p}
}

func TestEscapeLike(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Grab", "Grab"},
		{"50%_off\\", `50\%\_off\\`},
		{`a\%b`, `a\\\%b`}, // an existing backslash is doubled, not mistaken for an escape
		{"", ""},
	}
	for _, tt := range tests {
		if got := escapeLike(tt.in); got != tt.want {
			t.Errorf("escapeLike(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTotalPassesFilter(t *testing.T) {
	t.Run("category and merchant", func(t *testing.T) {
		svc, s := newService()
		s.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 41230, TxnCount: 18}}
		f := novemberFilter(t)
		f.Category = ptr("Food")
		f.Merchant = ptr("grab_")

		got, err := svc.Total(t.Context(), testUserID, f)
		if err != nil {
			t.Fatalf("Total: %v", err)
		}
		if !slices.Equal(got, s.totals) {
			t.Errorf("rows = %v, want the store's %v", got, s.totals)
		}

		want := db.SpendingTotalParams{
			UserID:   testUserID,
			StartAt:  f.Period.Start,
			EndAt:    f.Period.End,
			Category: pgtype.Text{String: "Food", Valid: true}, // exact match: not escaped
			Merchant: pgtype.Text{String: `grab\_`, Valid: true},
		}
		if len(s.totalArgs) != 1 || s.totalArgs[0] != want {
			t.Errorf("SpendingTotal args = %+v, want [%+v]", s.totalArgs, want)
		}
	})

	t.Run("no filters", func(t *testing.T) {
		svc, s := newService()
		f := novemberFilter(t)

		if _, err := svc.Total(t.Context(), testUserID, f); err != nil {
			t.Fatalf("Total: %v", err)
		}
		if len(s.totalArgs) != 1 {
			t.Fatalf("SpendingTotal called %d times, want 1", len(s.totalArgs))
		}
		if got := s.totalArgs[0]; got.Category.Valid || got.Merchant.Valid {
			t.Errorf("Category %+v, Merchant %+v; want both NULL", got.Category, got.Merchant)
		}
	})

	t.Run("store error", func(t *testing.T) {
		svc, s := newService()
		s.fail["SpendingTotal"] = errBoom

		if _, err := svc.Total(t.Context(), testUserID, novemberFilter(t)); !errors.Is(err, errBoom) {
			t.Errorf("err = %v, want it to wrap errBoom", err)
		}
	})
}

func TestTopClampsLimit(t *testing.T) {
	tests := []struct {
		limit int
		want  int32
	}{
		{-1, 1}, {0, 1}, {1, 1}, {3, 3}, {5, 5}, {6, 5}, {99, 5},
	}
	for _, tt := range tests {
		svc, s := newService()
		if _, err := svc.Top(t.Context(), testUserID, novemberFilter(t), true, tt.limit); err != nil {
			t.Fatalf("Top(limit %d): %v", tt.limit, err)
		}
		if len(s.topArgs) != 1 || s.topArgs[0].RowLimit != tt.want {
			t.Errorf("limit %d: RowLimit = %+v, want %d", tt.limit, s.topArgs, tt.want)
		}
	}
}

func TestTopPassesFilter(t *testing.T) {
	for _, highest := range []bool{true, false} {
		svc, s := newService()
		s.topRows = []db.TopTransactionsRow{{ID: uuid.New(), OccurredAt: time.Now().UTC(), AmountCents: 8990, Currency: "SGD"}}
		f := novemberFilter(t)
		f.Category = ptr("Home_Office") // "_" must reach the exact match unescaped
		f.Merchant = ptr("50%")

		got, err := svc.Top(t.Context(), testUserID, f, highest, 3)
		if err != nil {
			t.Fatalf("Top: %v", err)
		}
		if !slices.Equal(got, s.topRows) {
			t.Errorf("rows = %v, want the store's %v", got, s.topRows)
		}

		want := db.TopTransactionsParams{
			UserID:   testUserID,
			StartAt:  f.Period.Start,
			EndAt:    f.Period.End,
			Category: pgtype.Text{String: "Home_Office", Valid: true},
			Merchant: pgtype.Text{String: `50\%`, Valid: true},
			Highest:  highest,
			RowLimit: 3,
		}
		if len(s.topArgs) != 1 || s.topArgs[0] != want {
			t.Errorf("highest=%v: TopTransactions args = %+v, want [%+v]", highest, s.topArgs, want)
		}
	}

	t.Run("store error", func(t *testing.T) {
		svc, s := newService()
		s.fail["TopTransactions"] = errBoom

		if _, err := svc.Top(t.Context(), testUserID, novemberFilter(t), true, 1); !errors.Is(err, errBoom) {
			t.Errorf("err = %v, want it to wrap errBoom", err)
		}
	})
}

func TestExpenseCategories(t *testing.T) {
	svc, s := newService()
	s.expenseCats = []db.ListExpenseCategoriesRow{
		{Name: "Food", Description: "Meals, groceries, drinks"},
		{Name: "Shopping", Description: "Clothes, gadgets, household items"},
	}

	got, err := svc.ExpenseCategories(t.Context())
	if err != nil {
		t.Fatalf("ExpenseCategories: %v", err)
	}
	if !slices.Equal(got, s.expenseCats) {
		t.Errorf("rows = %v, want the store's %v", got, s.expenseCats)
	}

	s.fail["ListExpenseCategories"] = errBoom
	if _, err := svc.ExpenseCategories(t.Context()); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want it to wrap errBoom", err)
	}
}

func TestListClampsLimit(t *testing.T) {
	tests := []struct {
		limit int
		want  int32
	}{
		{-1, 1}, {0, 1}, {1, 1}, {20, 20}, {MaxListRows, MaxListRows}, {MaxListRows + 1, MaxListRows}, {500, MaxListRows},
	}
	for _, tt := range tests {
		svc, s := newService()
		if _, err := svc.List(t.Context(), testUserID, novemberFilter(t), tt.limit); err != nil {
			t.Fatalf("List(limit %d): %v", tt.limit, err)
		}
		if len(s.listArgs) != 1 || s.listArgs[0].RowLimit != tt.want {
			t.Errorf("limit %d: RowLimit = %+v, want %d", tt.limit, s.listArgs, tt.want)
		}
	}
	if MaxListRows != 100 {
		t.Errorf("MaxListRows = %d, want 100", MaxListRows)
	}
}

func TestListPassesFilter(t *testing.T) {
	svc, s := newService()
	s.listRows = []db.ListTransactionsRow{
		{ID: uuid.New(), OccurredAt: time.Now().UTC(), AmountCents: 680, Currency: "SGD", Direction: "outflow"},
		{ID: uuid.New(), OccurredAt: time.Now().UTC(), AmountCents: 1200, Currency: "SGD", Direction: "inflow"},
	}
	f := novemberFilter(t)
	f.Category = ptr("Home_Office") // "_" must reach the exact match unescaped
	f.Merchant = ptr("grab_")

	got, err := svc.List(t.Context(), testUserID, f, 20)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !slices.Equal(got, s.listRows) {
		t.Errorf("rows = %v, want the store's %v", got, s.listRows)
	}
	want := db.ListTransactionsParams{
		UserID:   testUserID,
		StartAt:  f.Period.Start,
		EndAt:    f.Period.End,
		Category: pgtype.Text{String: "Home_Office", Valid: true},
		Merchant: pgtype.Text{String: `grab\_`, Valid: true},
		RowLimit: 20,
	}
	if len(s.listArgs) != 1 || s.listArgs[0] != want {
		t.Errorf("ListTransactions args = %+v, want [%+v]", s.listArgs, want)
	}

	t.Run("no filters", func(t *testing.T) {
		svc, s := newService()
		if _, err := svc.List(t.Context(), testUserID, novemberFilter(t), 20); err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(s.listArgs) != 1 || s.listArgs[0].Category.Valid || s.listArgs[0].Merchant.Valid {
			t.Errorf("args = %+v, want Category and Merchant invalid", s.listArgs)
		}
	})
}

func TestListError(t *testing.T) {
	svc, s := newService()
	s.fail["ListTransactions"] = errBoom

	_, err := svc.List(t.Context(), testUserID, novemberFilter(t), 20)
	if !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want it to wrap errBoom", err)
	}
	if err == nil || !strings.Contains(err.Error(), "list transactions") {
		t.Errorf("err = %v, want it to say list transactions", err)
	}
}
