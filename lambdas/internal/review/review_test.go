package review

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

var (
	testUserID  = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	otherUserID = uuid.MustParse("00000000-0000-0000-0000-000000000002")
)

type fakeTxn struct {
	userID uuid.UUID
	row    db.GetTransactionForReviewRow
}

type aliasKey struct {
	userID  uuid.UUID
	rawName string
}

// draftTx keeps SimilarTransactions, which both interfaces have, from being ambiguous.
type draftTx struct{ DraftTxQueries }

type fakeStore struct {
	// Nil: payment drafts are tested on a real Postgres, in internal/dbtest.
	DraftQueries
	draftTx

	txns         map[uuid.UUID]fakeTxn
	aliases      map[aliasKey]db.RememberMerchantParams
	categories   []db.ListCategoryNamesRow
	byCategory   []db.SpendingByCategoryRow
	totals       []db.SpendingTotalRow
	spendingArgs []db.SpendingByCategoryParams
	totalArgs    []db.SpendingTotalParams
	countArgs    []db.CountPendingReviewsParams
	expenseCats  []db.ListExpenseCategoriesRow
	topRows      []db.TopTransactionsRow
	topArgs      []db.TopTransactionsParams
	listRows     []db.ListTransactionsRow
	listArgs     []db.ListTransactionsParams

	breakdownRows []db.SpendingBreakdownRow
	breakdownArgs []db.SpendingBreakdownParams
	compareRows   []db.CompareSpendingRow
	compareArgs   []db.CompareSpendingParams
	groupRows     []db.CompareSpendingGroupsRow
	groupArgs     []db.CompareSpendingGroupsParams
	incomeRows    []db.IncomeTotalRow
	incomeArgs    []db.IncomeTotalParams

	fail       map[string]error
	calls      []string
	committed  int
	rolledBack int
}

var (
	_ Store     = (*fakeStore)(nil)
	_ TxQueries = (*fakeStore)(nil)
)

var errBoom = errors.New("boom")

var baseTime = time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC)

func newFakeStore() *fakeStore {
	return &fakeStore{
		txns:    map[uuid.UUID]fakeTxn{},
		aliases: map[aliasKey]db.RememberMerchantParams{},
		categories: []db.ListCategoryNamesRow{
			{Name: "Credit", Type: "credit"},
			{Name: "Food", Type: "expense"},
			{Name: "Health", Type: "expense"},
			{Name: "Salary", Type: "income"},
			{Name: "Shopping", Type: "expense"},
			{Name: "Transfer", Type: "transfer"},
		},
		fail: map[string]error{},
	}
}

func (s *fakeStore) addTxn(user uuid.UUID, status string, change func(*db.GetTransactionForReviewRow)) uuid.UUID {
	row := db.GetTransactionForReviewRow{
		ID:          uuid.New(),
		OccurredAt:  baseTime.Add(time.Duration(len(s.txns)) * time.Minute),
		MerchantRaw: pgtype.Text{String: "MYACTIVESG PLUS", Valid: true},
		Merchant:    pgtype.Text{String: "MyActiveSG", Valid: true},
		AmountCents: 300,
		Currency:    "SGD",
		Direction:   "outflow",
		Category:    pgtype.Text{String: "Health", Valid: true},
		Confidence:  pgtype.Float4{Float32: 0.6, Valid: true},
		Status:      status,
	}
	if change != nil {
		change(&row)
	}
	s.txns[row.ID] = fakeTxn{userID: user, row: row}
	return row.ID
}

func (s *fakeStore) row(t *testing.T, id uuid.UUID) db.GetTransactionForReviewRow {
	t.Helper()
	txn, ok := s.txns[id]
	if !ok {
		t.Fatalf("transaction %v not in the store", id)
	}
	return txn.row
}

func (s *fakeStore) hit(name string) error {
	s.calls = append(s.calls, name)
	return s.fail[name]
}

func (s *fakeStore) called(name string) bool {
	return slices.Contains(s.calls, name)
}

func (s *fakeStore) owned(id, user uuid.UUID) (fakeTxn, bool) {
	txn, ok := s.txns[id]
	return txn, ok && txn.userID == user
}

func (s *fakeStore) ListPendingReviews(ctx context.Context, arg db.ListPendingReviewsParams) ([]db.ListPendingReviewsRow, error) {
	if err := s.hit("ListPendingReviews"); err != nil {
		return nil, err
	}

	var rows []db.GetTransactionForReviewRow
	for _, txn := range s.txns {
		if txn.userID == arg.UserID && txn.row.Status == "needs_review" {
			rows = append(rows, txn.row)
		}
	}
	slices.SortFunc(rows, func(a, b db.GetTransactionForReviewRow) int {
		if c := a.OccurredAt.Compare(b.OccurredAt); c != 0 {
			return c
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})

	lo := min(int(arg.PageOffset), len(rows))
	hi := min(lo+int(arg.PageSize), len(rows))

	out := []db.ListPendingReviewsRow{}
	for _, r := range rows[lo:hi] {
		out = append(out, db.ListPendingReviewsRow{
			ID: r.ID, OccurredAt: r.OccurredAt, MerchantRaw: r.MerchantRaw, Merchant: r.Merchant,
			AmountCents: r.AmountCents, Currency: r.Currency, Direction: r.Direction,
			Category: r.Category, Card: r.Card, Confidence: r.Confidence, Notes: r.Notes,
		})
	}
	return out, nil
}

func (s *fakeStore) CountPendingReviews(ctx context.Context, arg db.CountPendingReviewsParams) (int64, error) {
	s.countArgs = append(s.countArgs, arg)
	if err := s.hit("CountPendingReviews"); err != nil {
		return 0, err
	}

	var n int64
	for _, txn := range s.txns {
		at := txn.row.OccurredAt
		if txn.userID == arg.UserID && txn.row.Status == "needs_review" &&
			!at.Before(arg.StartAt) && at.Before(arg.EndAt) {
			n++
		}
	}
	return n, nil
}

func (s *fakeStore) GetTransactionForReview(ctx context.Context, arg db.GetTransactionForReviewParams) (db.GetTransactionForReviewRow, error) {
	if err := s.hit("GetTransactionForReview"); err != nil {
		return db.GetTransactionForReviewRow{}, err
	}

	txn, ok := s.owned(arg.ID, arg.UserID)
	if !ok {
		return db.GetTransactionForReviewRow{}, pgx.ErrNoRows
	}
	return txn.row, nil
}

func (s *fakeStore) ApproveTransaction(ctx context.Context, arg db.ApproveTransactionParams) (int64, error) {
	if err := s.hit("ApproveTransaction"); err != nil {
		return 0, err
	}

	txn, ok := s.owned(arg.ID, arg.UserID)
	if !ok || txn.row.Status != "needs_review" || !txn.row.Category.Valid {
		return 0, nil
	}

	now := time.Now().UTC()
	txn.row.Status = "provisional"
	txn.row.ReviewedAt = &now
	s.txns[arg.ID] = txn
	return 1, nil
}

func (s *fakeStore) ListCategoryNames(ctx context.Context) ([]db.ListCategoryNamesRow, error) {
	if err := s.hit("ListCategoryNames"); err != nil {
		return nil, err
	}
	return slices.Clone(s.categories), nil
}

func (s *fakeStore) SpendingByCategory(ctx context.Context, arg db.SpendingByCategoryParams) ([]db.SpendingByCategoryRow, error) {
	s.spendingArgs = append(s.spendingArgs, arg)
	if err := s.hit("SpendingByCategory"); err != nil {
		return nil, err
	}
	return slices.Clone(s.byCategory), nil
}

func (s *fakeStore) SpendingTotal(ctx context.Context, arg db.SpendingTotalParams) ([]db.SpendingTotalRow, error) {
	s.totalArgs = append(s.totalArgs, arg)
	if err := s.hit("SpendingTotal"); err != nil {
		return nil, err
	}
	return slices.Clone(s.totals), nil
}

func (s *fakeStore) ListExpenseCategories(ctx context.Context) ([]db.ListExpenseCategoriesRow, error) {
	if err := s.hit("ListExpenseCategories"); err != nil {
		return nil, err
	}
	return slices.Clone(s.expenseCats), nil
}

// TopTransactions records its params and returns topRows as set by the test; the SQL's
// filtering and ordering run in Postgres, not here.
func (s *fakeStore) TopTransactions(ctx context.Context, arg db.TopTransactionsParams) ([]db.TopTransactionsRow, error) {
	s.topArgs = append(s.topArgs, arg)
	if err := s.hit("TopTransactions"); err != nil {
		return nil, err
	}
	return slices.Clone(s.topRows), nil
}

// ListTransactions records its params and returns listRows as set by the test.
func (s *fakeStore) ListTransactions(ctx context.Context, arg db.ListTransactionsParams) ([]db.ListTransactionsRow, error) {
	s.listArgs = append(s.listArgs, arg)
	if err := s.hit("ListTransactions"); err != nil {
		return nil, err
	}
	return slices.Clone(s.listRows), nil
}

func (s *fakeStore) SpendingBreakdown(ctx context.Context, arg db.SpendingBreakdownParams) ([]db.SpendingBreakdownRow, error) {
	s.breakdownArgs = append(s.breakdownArgs, arg)
	if err := s.hit("SpendingBreakdown"); err != nil {
		return nil, err
	}
	return slices.Clone(s.breakdownRows), nil
}

func (s *fakeStore) CompareSpending(ctx context.Context, arg db.CompareSpendingParams) ([]db.CompareSpendingRow, error) {
	s.compareArgs = append(s.compareArgs, arg)
	if err := s.hit("CompareSpending"); err != nil {
		return nil, err
	}
	return slices.Clone(s.compareRows), nil
}

func (s *fakeStore) CompareSpendingGroups(ctx context.Context, arg db.CompareSpendingGroupsParams) ([]db.CompareSpendingGroupsRow, error) {
	s.groupArgs = append(s.groupArgs, arg)
	if err := s.hit("CompareSpendingGroups"); err != nil {
		return nil, err
	}
	return slices.Clone(s.groupRows), nil
}

func (s *fakeStore) IncomeTotal(ctx context.Context, arg db.IncomeTotalParams) ([]db.IncomeTotalRow, error) {
	s.incomeArgs = append(s.incomeArgs, arg)
	if err := s.hit("IncomeTotal"); err != nil {
		return nil, err
	}
	return slices.Clone(s.incomeRows), nil
}

func (s *fakeStore) InTx(ctx context.Context, fn func(TxQueries) error) error {
	if err := s.hit("InTx"); err != nil {
		return err
	}

	txns, aliases := maps.Clone(s.txns), maps.Clone(s.aliases)
	if err := fn(s); err != nil {
		s.txns, s.aliases = txns, aliases
		s.rolledBack++
		return err
	}
	s.committed++
	return nil
}

func (s *fakeStore) CorrectCategory(ctx context.Context, arg db.CorrectCategoryParams) (int64, error) {
	if err := s.hit("CorrectCategory"); err != nil {
		return 0, err
	}

	txn, ok := s.owned(arg.ID, arg.UserID)
	if !ok || txn.row.Status != "needs_review" {
		return 0, nil
	}
	if !slices.ContainsFunc(s.categories, func(c db.ListCategoryNamesRow) bool { return c.Name == arg.Category }) {
		return 0, &pgconn.PgError{Code: "23503", Message: "violates foreign key constraint"}
	}

	now := time.Now().UTC()
	txn.row.Category = pgtype.Text{String: arg.Category, Valid: true}
	txn.row.Status = "provisional"
	txn.row.ReviewedAt = &now
	s.txns[arg.ID] = txn
	return 1, nil
}

func (s *fakeStore) RememberMerchant(ctx context.Context, arg db.RememberMerchantParams) error {
	if err := s.hit("RememberMerchant"); err != nil {
		return err
	}
	s.aliases[aliasKey{userID: arg.UserID, rawName: arg.RawName}] = arg
	return nil
}

func newService() (*Service, *fakeStore) {
	s := newFakeStore()
	return &Service{Store: s}, s
}

func TestApprove(t *testing.T) {
	t.Run("approves a needs_review transaction", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)

		if err := svc.Approve(t.Context(), testUserID, id); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		row := s.row(t, id)
		if row.Status != "provisional" {
			t.Errorf("Status = %q, want provisional", row.Status)
		}
		if row.ReviewedAt == nil {
			t.Error("ReviewedAt = nil, want set")
		}
		if row.Category.String != "Health" {
			t.Errorf("Category = %q, want it unchanged", row.Category.String)
		}
	})

	t.Run("second approve is already reviewed", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)

		if err := svc.Approve(t.Context(), testUserID, id); err != nil {
			t.Fatalf("first Approve: %v", err)
		}
		if err := svc.Approve(t.Context(), testUserID, id); !errors.Is(err, ErrAlreadyReviewed) {
			t.Errorf("second Approve = %v, want ErrAlreadyReviewed", err)
		}
	})

	t.Run("provisional transaction is already reviewed", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "provisional", nil)

		if err := svc.Approve(t.Context(), testUserID, id); !errors.Is(err, ErrAlreadyReviewed) {
			t.Errorf("Approve = %v, want ErrAlreadyReviewed", err)
		}
		if s.row(t, id).ReviewedAt != nil {
			t.Error("ReviewedAt set on a row that wasn't approved")
		}
	})

	t.Run("without a category it stays in review", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)
		txn := s.txns[id]
		txn.row.Category = pgtype.Text{}
		s.txns[id] = txn

		if err := svc.Approve(t.Context(), testUserID, id); !errors.Is(err, ErrNoCategory) {
			t.Errorf("Approve = %v, want ErrNoCategory", err)
		}
		if row := s.row(t, id); row.Status != "needs_review" || row.ReviewedAt != nil {
			t.Errorf("Status %q, ReviewedAt %v; want needs_review, nil", row.Status, row.ReviewedAt)
		}
	})

	t.Run("another user's transaction is untouched", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(otherUserID, "needs_review", nil)

		if err := svc.Approve(t.Context(), testUserID, id); !errors.Is(err, ErrAlreadyReviewed) {
			t.Errorf("Approve = %v, want ErrAlreadyReviewed", err)
		}
		if row := s.row(t, id); row.Status != "needs_review" || row.ReviewedAt != nil {
			t.Errorf("Status %q, ReviewedAt %v; want needs_review, nil", row.Status, row.ReviewedAt)
		}
	})

	t.Run("unknown transaction is already reviewed", func(t *testing.T) {
		svc, _ := newService()

		if err := svc.Approve(t.Context(), testUserID, uuid.New()); !errors.Is(err, ErrAlreadyReviewed) {
			t.Errorf("Approve = %v, want ErrAlreadyReviewed", err)
		}
	})

	t.Run("store error is wrapped", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)
		s.fail["ApproveTransaction"] = errBoom

		err := svc.Approve(t.Context(), testUserID, id)
		if !errors.Is(err, errBoom) {
			t.Errorf("Approve = %v, want it to wrap errBoom", err)
		}
		if errors.Is(err, ErrAlreadyReviewed) {
			t.Error("a store error must not look like ErrAlreadyReviewed")
		}
	})
}

func TestChangeCategory(t *testing.T) {
	t.Run("needs_review becomes provisional with the new category", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", false); err != nil {
			t.Fatalf("ChangeCategory: %v", err)
		}
		row := s.row(t, id)
		if row.Category.String != "Food" || row.Status != "provisional" || row.ReviewedAt == nil {
			t.Errorf("Category %q, Status %q, ReviewedAt %v; want Food, provisional, set",
				row.Category.String, row.Status, row.ReviewedAt)
		}
		if s.called("RememberMerchant") || len(s.aliases) != 0 {
			t.Error("remembered a merchant with remember=false")
		}
		if s.committed != 1 {
			t.Errorf("committed = %d, want 1", s.committed)
		}
	})

	// An old picker in the chat, after the transaction was reviewed on the web.
	for _, status := range []string{"provisional", "confirmed", "flagged"} {
		t.Run(status+" row is already reviewed and stays as it is", func(t *testing.T) {
			svc, s := newService()
			id := s.addTxn(testUserID, status, nil)
			before := s.row(t, id)

			if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); !errors.Is(err, ErrAlreadyReviewed) {
				t.Errorf("ChangeCategory = %v, want ErrAlreadyReviewed", err)
			}
			if row := s.row(t, id); row != before {
				t.Errorf("row = %+v, want it untouched: %+v", row, before)
			}
			if len(s.aliases) != 0 {
				t.Error("remembered a merchant for a reviewed transaction")
			}
		})
	}

	t.Run("another user's transaction is not found", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(otherUserID, "needs_review", nil)

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); !errors.Is(err, ErrNotFound) {
			t.Errorf("ChangeCategory = %v, want ErrNotFound", err)
		}
		if row := s.row(t, id); row.Category.String != "Health" || row.Status != "needs_review" {
			t.Errorf("Category %q, Status %q; want it untouched", row.Category.String, row.Status)
		}
		if len(s.aliases) != 0 {
			t.Error("remembered a merchant for another user's transaction")
		}
	})

	t.Run("unknown transaction is not found", func(t *testing.T) {
		svc, _ := newService()

		if err := svc.ChangeCategory(t.Context(), testUserID, uuid.New(), "Food", false); !errors.Is(err, ErrNotFound) {
			t.Errorf("ChangeCategory = %v, want ErrNotFound", err)
		}
	})

	t.Run("remember stores a normalized user alias", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", func(r *db.GetTransactionForReviewRow) {
			r.MerchantRaw = pgtype.Text{String: " myactivesg  plus ", Valid: true}
		})

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); err != nil {
			t.Fatalf("ChangeCategory: %v", err)
		}
		got, ok := s.aliases[aliasKey{testUserID, "MYACTIVESG PLUS"}]
		if !ok {
			t.Fatalf("no alias under the normalized raw name; aliases = %v", s.aliases)
		}
		want := db.RememberMerchantParams{UserID: testUserID, RawName: "MYACTIVESG PLUS", Merchant: "MyActiveSG", Category: "Food"}
		if got != want {
			t.Errorf("alias = %+v, want %+v", got, want)
		}
	})

	t.Run("remember falls back to the raw name when merchant is NULL", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", func(r *db.GetTransactionForReviewRow) {
			r.MerchantRaw = pgtype.Text{String: "COS SG0002", Valid: true}
			r.Merchant = pgtype.Text{}
		})

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Shopping", true); err != nil {
			t.Fatalf("ChangeCategory: %v", err)
		}
		if got := s.aliases[aliasKey{testUserID, "COS SG0002"}].Merchant; got != "COS SG0002" {
			t.Errorf("alias Merchant = %q, want the raw name", got)
		}
	})

	t.Run("remember overwrites an existing alias", func(t *testing.T) {
		svc, s := newService()
		key := aliasKey{testUserID, "MYACTIVESG PLUS"}
		s.aliases[key] = db.RememberMerchantParams{UserID: testUserID, RawName: "MYACTIVESG PLUS", Merchant: "MyActiveSG", Category: "Health"}
		id := s.addTxn(testUserID, "needs_review", nil)

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); err != nil {
			t.Fatalf("ChangeCategory: %v", err)
		}
		if got := s.aliases[key].Category; got != "Food" {
			t.Errorf("alias Category = %q, want Food", got)
		}
	})

	t.Run("remember without a raw name still corrects", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", func(r *db.GetTransactionForReviewRow) {
			r.MerchantRaw = pgtype.Text{}
		})

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); err != nil {
			t.Fatalf("ChangeCategory: %v", err)
		}
		if row := s.row(t, id); row.Category.String != "Food" {
			t.Errorf("Category = %q, want Food", row.Category.String)
		}
		if s.called("RememberMerchant") {
			t.Error("RememberMerchant called for a transaction with no raw name")
		}
	})

	t.Run("failed remember rolls back the correction", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)
		s.fail["RememberMerchant"] = errBoom

		if err := svc.ChangeCategory(t.Context(), testUserID, id, "Food", true); !errors.Is(err, errBoom) {
			t.Errorf("ChangeCategory = %v, want it to wrap errBoom", err)
		}
		row := s.row(t, id)
		if row.Category.String != "Health" || row.Status != "needs_review" || row.ReviewedAt != nil {
			t.Errorf("Category %q, Status %q, ReviewedAt %v; want the correction rolled back",
				row.Category.String, row.Status, row.ReviewedAt)
		}
		if s.rolledBack != 1 || s.committed != 0 {
			t.Errorf("committed %d, rolled back %d; want 0, 1", s.committed, s.rolledBack)
		}
	})

	t.Run("a category that no longer exists is ErrUnknownCategory", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)

		err := svc.ChangeCategory(t.Context(), testUserID, id, "Gambling", false)
		if !errors.Is(err, ErrUnknownCategory) {
			t.Errorf("ChangeCategory = %v, want ErrUnknownCategory", err)
		}
		if row := s.row(t, id); row.Category.String != "Health" {
			t.Errorf("Category = %q, want it unchanged", row.Category.String)
		}
	})
}

func TestCanRememberMerchant(t *testing.T) {
	cases := []struct {
		name string
		raw  pgtype.Text
		want bool
	}{
		{"NULL", pgtype.Text{}, false},
		{"empty", pgtype.Text{String: "", Valid: true}, false},
		{"blank", pgtype.Text{String: "   ", Valid: true}, false},
		{"Grab changes every charge", pgtype.Text{String: "Grab* A-A4COVHCGXACJAV", Valid: true}, false},
		{"stable merchant", pgtype.Text{String: "MYACTIVESG PLUS", Valid: true}, true},
		{"stable merchant, messy spacing", pgtype.Text{String: " cos  sg0002 ", Valid: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanRememberMerchant(db.GetTransactionForReviewRow{MerchantRaw: tc.raw}); got != tc.want {
				t.Errorf("CanRememberMerchant(%q) = %v, want %v", tc.raw.String, got, tc.want)
			}
		})
	}
}

func TestTransactionsPendingReview(t *testing.T) {
	svc, s := newService()
	var ids []uuid.UUID
	for range 7 {
		ids = append(ids, s.addTxn(testUserID, "needs_review", nil))
	}
	s.addTxn(testUserID, "provisional", nil)
	s.addTxn(otherUserID, "needs_review", nil)

	cases := []struct {
		page        int
		wantIDs     []uuid.UUID
		wantHasMore bool
	}{
		{0, ids[:5], true},
		{1, ids[5:], false},
		{2, nil, false},
	}
	for _, tc := range cases {
		got, err := svc.TransactionsPendingReview(t.Context(), testUserID, tc.page)
		if err != nil {
			t.Fatalf("page %d: %v", tc.page, err)
		}
		var gotIDs []uuid.UUID
		for _, item := range got.Items {
			gotIDs = append(gotIDs, item.ID)
		}
		if !slices.Equal(gotIDs, tc.wantIDs) {
			t.Errorf("page %d: IDs = %v, want %v (oldest first)", tc.page, gotIDs, tc.wantIDs)
		}
		if got.Total != 7 || got.Page != tc.page || got.HasMore != tc.wantHasMore {
			t.Errorf("page %d: Total %d, Page %d, HasMore %v; want 7, %d, %v",
				tc.page, got.Total, got.Page, got.HasMore, tc.page, tc.wantHasMore)
		}
	}

	t.Run("negative page", func(t *testing.T) {
		svc, s := newService()
		if _, err := svc.TransactionsPendingReview(t.Context(), testUserID, -1); err == nil {
			t.Error("TransactionsPendingReview(-1) = nil error, want an error")
		}
		if s.called("ListPendingReviews") {
			t.Error("queried the store for a negative page")
		}
	})

	t.Run("store error", func(t *testing.T) {
		svc, s := newService()
		s.fail["ListPendingReviews"] = errBoom
		if _, err := svc.TransactionsPendingReview(t.Context(), testUserID, 0); !errors.Is(err, errBoom) {
			t.Errorf("TransactionsPendingReview = %v, want it to wrap errBoom", err)
		}
	})
}

func TestRetrieveCategoryNames(t *testing.T) {
	cases := []struct {
		direction string
		want      []string
	}{
		{"outflow", []string{"Food", "Health", "Shopping", "Transfer"}},
		{"inflow", []string{"Credit", "Food", "Health", "Salary", "Shopping", "Transfer"}},
	}
	for _, tc := range cases {
		t.Run(tc.direction, func(t *testing.T) {
			svc, _ := newService()
			got, err := svc.RetrieveCategoryNames(t.Context(), tc.direction)
			if err != nil {
				t.Fatalf("RetrieveCategoryNames: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("RetrieveCategoryNames(%q) = %v, want %v", tc.direction, got, tc.want)
			}
		})
	}

	t.Run("store error", func(t *testing.T) {
		svc, s := newService()
		s.fail["ListCategoryNames"] = errBoom
		if _, err := svc.RetrieveCategoryNames(t.Context(), "outflow"); !errors.Is(err, errBoom) {
			t.Errorf("RetrieveCategoryNames = %v, want it to wrap errBoom", err)
		}
	})
}

func TestGetSpendingForPeriod(t *testing.T) {
	p := ThisMonth(baseTime)

	t.Run("all categories", func(t *testing.T) {
		svc, s := newService()
		s.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 4230}}
		s.byCategory = []db.SpendingByCategoryRow{
			{Category: pgtype.Text{String: "Food", Valid: true}, Currency: "SGD", TotalCents: 4000, TxnCount: 3},
			{Category: pgtype.Text{String: "Health", Valid: true}, Currency: "SGD", TotalCents: 230, TxnCount: 1},
		}
		s.addTxn(testUserID, "needs_review", nil)
		s.addTxn(testUserID, "needs_review", nil)
		s.addTxn(testUserID, "provisional", nil)
		s.addTxn(otherUserID, "needs_review", nil)

		got, err := svc.GetSpendingForPeriod(t.Context(), testUserID, p, nil)
		if err != nil {
			t.Fatalf("GetSpendingForPeriod: %v", err)
		}
		if got.Period != p {
			t.Errorf("Period = %+v, want %+v", got.Period, p)
		}
		if !slices.Equal(got.Totals, s.totals) || !slices.Equal(got.ByCategory, s.byCategory) {
			t.Errorf("Totals %v, ByCategory %v; want the store's rows", got.Totals, got.ByCategory)
		}
		if got.Unreviewed != 2 {
			t.Errorf("Unreviewed = %d, want 2", got.Unreviewed)
		}

		if len(s.totalArgs) != 1 || len(s.spendingArgs) != 1 || len(s.countArgs) != 1 {
			t.Fatalf("calls: total %d, by category %d, count %d; want 1 each",
				len(s.totalArgs), len(s.spendingArgs), len(s.countArgs))
		}
		wantTotal := db.SpendingTotalParams{UserID: testUserID, StartAt: p.Start, EndAt: p.End}
		if s.totalArgs[0] != wantTotal {
			t.Errorf("SpendingTotal args = %+v, want %+v (NULL category)", s.totalArgs[0], wantTotal)
		}
		wantByCategory := db.SpendingByCategoryParams{UserID: testUserID, StartAt: p.Start, EndAt: p.End}
		if s.spendingArgs[0] != wantByCategory {
			t.Errorf("SpendingByCategory args = %+v, want %+v", s.spendingArgs[0], wantByCategory)
		}
		wantCount := db.CountPendingReviewsParams{UserID: testUserID, StartAt: p.Start, EndAt: p.End}
		if s.countArgs[0] != wantCount {
			t.Errorf("CountPendingReviews args = %+v, want the same period %+v", s.countArgs[0], wantCount)
		}
	})

	t.Run("one category", func(t *testing.T) {
		svc, s := newService()
		category := "Food"

		if _, err := svc.GetSpendingForPeriod(t.Context(), testUserID, p, &category); err != nil {
			t.Fatalf("GetSpendingForPeriod: %v", err)
		}
		if len(s.totalArgs) != 1 || s.totalArgs[0].Category != (pgtype.Text{String: "Food", Valid: true}) {
			t.Errorf("SpendingTotal args = %+v, want category Food", s.totalArgs)
		}
		if s.called("SpendingByCategory") {
			t.Error("SpendingByCategory called for a single category")
		}
	})

	t.Run("nothing spent", func(t *testing.T) {
		svc, _ := newService()

		got, err := svc.GetSpendingForPeriod(t.Context(), testUserID, p, nil)
		if err != nil {
			t.Fatalf("GetSpendingForPeriod: %v", err)
		}
		if len(got.Totals) != 0 || len(got.ByCategory) != 0 || got.Unreviewed != 0 {
			t.Errorf("report = %+v, want empty", got)
		}
	})

	for _, method := range []string{"SpendingTotal", "SpendingByCategory", "CountPendingReviews"} {
		t.Run(method+" fails", func(t *testing.T) {
			svc, s := newService()
			s.fail[method] = errBoom
			if _, err := svc.GetSpendingForPeriod(t.Context(), testUserID, p, nil); !errors.Is(err, errBoom) {
				t.Errorf("GetSpendingForPeriod = %v, want it to wrap errBoom", err)
			}
		})
	}
}

func TestReviewTransaction(t *testing.T) {
	t.Run("returns the user's row", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)

		got, err := svc.ReviewTransaction(t.Context(), testUserID, id)
		if err != nil {
			t.Fatalf("ReviewTransaction: %v", err)
		}
		want := s.row(t, id)
		if got.ID != want.ID || got.Direction != want.Direction || got.MerchantRaw != want.MerchantRaw {
			t.Errorf("got ID %v, Direction %q, MerchantRaw %v; want %v, %q, %v",
				got.ID, got.Direction, got.MerchantRaw, want.ID, want.Direction, want.MerchantRaw)
		}
	})

	t.Run("reviewed rows are still returned", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "provisional", nil)

		got, err := svc.ReviewTransaction(t.Context(), testUserID, id)
		if err != nil {
			t.Fatalf("ReviewTransaction: %v", err)
		}
		if got.Status != "provisional" {
			t.Errorf("Status = %q, want provisional", got.Status)
		}
	})

	t.Run("another user's transaction is not found", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(otherUserID, "needs_review", nil)

		if _, err := svc.ReviewTransaction(t.Context(), testUserID, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("unknown ID is not found", func(t *testing.T) {
		svc, _ := newService()

		if _, err := svc.ReviewTransaction(t.Context(), testUserID, uuid.New()); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("store error is wrapped", func(t *testing.T) {
		svc, s := newService()
		id := s.addTxn(testUserID, "needs_review", nil)
		s.fail["GetTransactionForReview"] = errBoom

		_, err := svc.ReviewTransaction(t.Context(), testUserID, id)
		if !errors.Is(err, errBoom) {
			t.Errorf("err = %v, want it to wrap errBoom", err)
		}
		if errors.Is(err, ErrNotFound) {
			t.Error("store error reported as ErrNotFound")
		}
	})
}
