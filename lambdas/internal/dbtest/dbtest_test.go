// Package dbtest runs the bot's SQL on a real Postgres, logged in with only review_bot's
// permissions. Skipped unless scripts/with-db.sh provides the database.
package dbtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

var (
	decStart = time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC) // 1 Dec 2026, SGT
	decEnd   = time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	novStart = time.Date(2026, 10, 31, 16, 0, 0, 0, time.UTC)
	inDec    = time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)
	inNov    = time.Date(2026, 11, 10, 4, 0, 0, 0, time.UTC)
)

type env struct {
	t         *testing.T
	admin     *pgxpool.Pool
	bot       *pgxpool.Pool
	q         *db.Queries // as the bot
	me, other uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	botURL := os.Getenv("TEST_BOT_URL")
	if botURL == "" {
		t.Skip("TEST_BOT_URL is not set: run through scripts/with-db.sh")
	}
	e := &env{t: t, admin: pool(t, os.Getenv("TEST_ADMIN_URL")), bot: pool(t, botURL)}
	e.q = db.New(e.bot)
	e.me, e.other = e.user(), e.user()
	return e
}

func pool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// user adds a user; everything it owns goes with it when the test ends.
func (e *env) user() uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	e.exec(`INSERT INTO users (id, name, email) VALUES ($1, 'Test', $2)`, id, id.String()+"@example.com")
	e.t.Cleanup(func() {
		_, _ = e.admin.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, id)
	})
	return id
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.admin.Exec(e.t.Context(), sql, args...); err != nil {
		e.t.Fatal(err)
	}
}

type txn struct {
	user     uuid.UUID // me when zero
	at       time.Time // inDec when zero
	merchant string    // NULL when empty
	category string    // Food when empty
	currency string    // SGD when empty
	cents    int64     // negative is money coming in
}

func (e *env) seed(txns ...txn) {
	e.t.Helper()
	for _, x := range txns {
		if x.user == uuid.Nil {
			x.user = e.me
		}
		if x.at.IsZero() {
			x.at = inDec
		}
		if x.category == "" {
			x.category = "Food"
		}
		if x.currency == "" {
			x.currency = "SGD"
		}
		direction := "outflow"
		if x.cents < 0 {
			direction, x.cents = "inflow", -x.cents
		}
		e.exec(`INSERT INTO transactions (user_id, occurred_at, merchant, category, currency, amount_cents, direction)
			VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7)`,
			x.user, x.at, x.merchant, x.category, x.currency, x.cents, direction)
	}
}

func denied(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func equal[T comparable](t *testing.T, got, want []T) {
	t.Helper()
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// --- memory ---

func (e *env) turn(id int64, user uuid.UUID, at time.Time, answered bool) {
	e.t.Helper()
	e.exec(`INSERT INTO bot_turns (update_id, user_id, question, searches, created_at)
		VALUES ($1, $2, 'q', CASE WHEN $3::bool THEN '[]'::jsonb END, $4)`, id, user, answered, at)
}

// turnBase keeps update IDs apart between tests.
func turnBase() int64 { return time.Now().UnixNano() }

func TestClaimTurnOnce(t *testing.T) {
	e := newEnv(t)
	arg := db.ClaimTurnParams{UpdateID: turnBase(), UserID: e.me, Question: "how much"}
	for i, want := range []int64{1, 0} {
		n, err := e.q.ClaimTurn(t.Context(), arg)
		if err != nil || n != want {
			t.Errorf("claim %d = %d, %v; want %d", i+1, n, err, want)
		}
	}
}

func TestFinishTurn(t *testing.T) {
	e := newEnv(t)
	id := turnBase()
	if _, err := e.q.ClaimTurn(t.Context(), db.ClaimTurnParams{UpdateID: id, UserID: e.me, Question: "how much"}); err != nil {
		t.Fatal(err)
	}
	searches := []byte(`[{"tool": "spending_total"}]`)
	finish := func(user uuid.UUID, reply string) {
		t.Helper()
		err := e.q.FinishTurn(t.Context(), db.FinishTurnParams{UpdateID: id, UserID: user, Searches: searches, Reply: text(reply)})
		if err != nil {
			t.Fatal(err)
		}
	}
	finish(e.me, "mine")
	finish(e.other, "not mine")

	got, err := e.q.RecentTurns(t.Context(), db.RecentTurnsParams{UserID: e.me, Since: time.Now().Add(-time.Minute), RowLimit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Question != "how much" || got[0].Reply.String != "mine" || string(got[0].Searches) != string(searches) {
		t.Errorf("turns = %+v", got)
	}
}

func TestRecentTurns(t *testing.T) {
	e := newEnv(t)
	now, base := time.Now(), turnBase()
	for i := range int64(7) { // base is the newest, base+6 the oldest
		e.turn(base+i, e.me, now.Add(-time.Duration(i)*time.Minute), true)
	}
	e.turn(base+10, e.me, now, false)                     // never answered
	e.turn(base+11, e.other, now, true)                   // someone else's
	e.turn(base+12, e.me, now.Add(-31*time.Minute), true) // too old

	read := func(limit int32) []int64 {
		t.Helper()
		rows, err := e.q.RecentTurns(t.Context(), db.RecentTurnsParams{UserID: e.me, Since: now.Add(-30 * time.Minute), RowLimit: limit})
		if err != nil {
			t.Fatal(err)
		}
		ids := []int64{}
		for _, r := range rows {
			ids = append(ids, r.UpdateID-base)
		}
		return ids
	}
	equal(t, read(5), []int64{4, 3, 2, 1, 0})
	equal(t, read(50), []int64{6, 5, 4, 3, 2, 1, 0})
}

func TestDeleteOldTurns(t *testing.T) {
	e := newEnv(t)
	now, base := time.Now(), turnBase()
	old := now.Add(-31 * time.Minute)
	e.turn(base, e.me, old, true)
	e.turn(base+1, e.me, old, false)
	e.turn(base+2, e.me, now, true)
	e.turn(base+3, e.other, old, true)

	if err := e.q.DeleteOldTurns(t.Context(), db.DeleteOldTurnsParams{UserID: e.me, Before: now.Add(-30 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	rows, err := e.admin.Query(t.Context(), `SELECT update_id - $1::bigint FROM bot_turns WHERE user_id IN ($2, $3) ORDER BY 1`, base, e.me, e.other)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	left := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		left = append(left, id)
	}
	equal(t, left, []int64{2, 3})
}

func TestBotCannotRewriteQuestions(t *testing.T) {
	e := newEnv(t)
	_, err := e.bot.Exec(t.Context(), `UPDATE bot_turns SET question = 'x'`)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Errorf("err = %v, want permission denied (42501)", err)
	}
}

// --- searches ---

func (e *env) breakdown(by string, change func(*db.SpendingBreakdownParams)) []db.SpendingBreakdownRow {
	e.t.Helper()
	arg := db.SpendingBreakdownParams{UserID: e.me, StartAt: decStart, EndAt: decEnd, GroupBy: by}
	if change != nil {
		change(&arg)
	}
	rows, err := e.q.SpendingBreakdown(e.t.Context(), arg)
	if err != nil {
		e.t.Fatal(err)
	}
	return rows
}

func TestBreakdown(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{merchant: "Hawker", cents: 1000},
		txn{merchant: "Hawker", cents: -200}, // a friend paid back
		txn{cents: 300},                      // no merchant
		txn{merchant: "Shop", category: "Shopping", cents: 5000},
		txn{merchant: "Shop", category: "Shopping", currency: "USD", cents: 700},
		txn{merchant: "Job", category: "Income", cents: -90000},
		txn{merchant: "Bank", category: "Credit", cents: -90000},
		txn{merchant: "Me", category: "Transfer", cents: 90000},
		txn{merchant: "Hawker", at: decStart.Add(-time.Second), cents: 90000},
		txn{merchant: "Hawker", at: decEnd, cents: 90000},
		txn{user: e.other, merchant: "Hawker", cents: 90000},
	)
	type row = db.SpendingBreakdownRow
	equal(t, e.breakdown("category", nil), []row{
		{GroupName: "Shopping", Currency: "SGD", TotalCents: 5000, TxnCount: 1, GroupCount: 3},
		{GroupName: "Food", Currency: "SGD", TotalCents: 1100, TxnCount: 3, GroupCount: 3},
		{GroupName: "Shopping", Currency: "USD", TotalCents: 700, TxnCount: 1, GroupCount: 3},
	})
	equal(t, e.breakdown("merchant", nil), []row{
		{GroupName: "Shop", Currency: "SGD", TotalCents: 5000, TxnCount: 1, GroupCount: 4},
		{GroupName: "Hawker", Currency: "SGD", TotalCents: 800, TxnCount: 2, GroupCount: 4},
		{GroupName: "", Currency: "SGD", TotalCents: 300, TxnCount: 1, GroupCount: 4},
		{GroupName: "Shop", Currency: "USD", TotalCents: 700, TxnCount: 1, GroupCount: 4},
	})
	equal(t, e.breakdown("merchant", func(p *db.SpendingBreakdownParams) { p.Category = text("Food") }), []row{
		{GroupName: "Hawker", Currency: "SGD", TotalCents: 800, TxnCount: 2, GroupCount: 2},
		{GroupName: "", Currency: "SGD", TotalCents: 300, TxnCount: 1, GroupCount: 2},
	})
	equal(t, e.breakdown("category", func(p *db.SpendingBreakdownParams) { p.Merchant = text("hawk") }), []row{
		{GroupName: "Food", Currency: "SGD", TotalCents: 800, TxnCount: 2, GroupCount: 1},
	})
}

func TestBreakdownLimit(t *testing.T) {
	e := newEnv(t)
	for i := range 23 {
		e.seed(txn{merchant: fmt.Sprintf("Shop %02d", i), cents: int64(100 + i)})
	}
	rows := e.breakdown("merchant", nil)
	if len(rows) != 20 || rows[0].GroupCount != 23 || rows[0].GroupName != "Shop 22" {
		t.Errorf("%d rows, first %+v; want 20, group_count 23, Shop 22 first", len(rows), rows[0])
	}
}

// A trip with many shops must not push out the home currency.
func TestBreakdownLimitKeepsEveryCurrency(t *testing.T) {
	e := newEnv(t)
	for i := range 23 {
		e.seed(txn{merchant: fmt.Sprintf("Trip %02d", i), currency: "MYR", cents: int64(100 + i)})
	}
	e.seed(txn{merchant: "Home 1", cents: 50}, txn{merchant: "Home 2", cents: 40})
	rows := e.breakdown("merchant", nil)
	if len(rows) != 20 || rows[0].GroupName != "Trip 22" || rows[18].GroupName != "Home 1" || rows[19].GroupName != "Home 2" {
		t.Errorf("%d rows: %+v", len(rows), rows)
	}
}

func (e *env) compare(change func(*db.CompareSpendingParams)) []db.CompareSpendingRow {
	e.t.Helper()
	arg := db.CompareSpendingParams{UserID: e.me, StartAt: decStart, EndAt: decEnd, EarlierStartAt: novStart, EarlierEndAt: decStart}
	if change != nil {
		change(&arg)
	}
	rows, err := e.q.CompareSpending(e.t.Context(), arg)
	if err != nil {
		e.t.Fatal(err)
	}
	return rows
}

func TestCompare(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{cents: 42000}, txn{cents: -770}, // 412.30 in December
		txn{at: inNov, cents: 32810},
		txn{currency: "USD", cents: 500},
		txn{at: inNov, currency: "MYR", cents: 900},
		txn{category: "Shopping", merchant: "Shop", cents: 100},
		txn{at: inNov, category: "Transfer", cents: 90000},
		txn{user: e.other, cents: 90000},
		txn{at: novStart.Add(-time.Second), cents: 90000},
	)
	type row = db.CompareSpendingRow
	food := func(p *db.CompareSpendingParams) { p.Category = text("Food") }
	equal(t, e.compare(food), []row{
		{Currency: "MYR", LaterCents: 0, EarlierCents: 900, DiffCents: -900, HasPercent: true, Percent: -100, LaterCount: 0, EarlierCount: 1},
		{Currency: "SGD", LaterCents: 41230, EarlierCents: 32810, DiffCents: 8420, HasPercent: true, Percent: 26, LaterCount: 2, EarlierCount: 1},
		{Currency: "USD", LaterCents: 500, EarlierCents: 0, DiffCents: 500, LaterCount: 1},
	})
	equal(t, e.compare(func(p *db.CompareSpendingParams) { p.Merchant = text("shop") }), []row{
		{Currency: "SGD", LaterCents: 100, DiffCents: 100, LaterCount: 1},
	})
}

func TestCompareNoPercentWhenEarlierNotPositive(t *testing.T) {
	for _, earlier := range []int64{0, -500} {
		e := newEnv(t)
		e.seed(txn{cents: 1000}, txn{at: inNov, cents: earlier})
		rows := e.compare(nil)
		if len(rows) != 1 || rows[0].HasPercent || rows[0].Percent != 0 || rows[0].DiffCents != 1000-earlier {
			t.Errorf("earlier %d: rows = %+v, want no percent", earlier, rows)
		}
	}
}

func TestCompareGroups(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{merchant: "Same", cents: 700}, txn{at: inNov, merchant: "Same", cents: 700},
		// Shopping didn't change, so it must be missing from the categories below.
		txn{merchant: "Mall", category: "Shopping", cents: 600}, txn{at: inNov, merchant: "Mall", category: "Shopping", cents: 600},
		txn{at: inNov, merchant: "Gone", cents: 9000},
		txn{merchant: "New", cents: 8000},
		txn{merchant: "A", cents: 500}, txn{merchant: "B", cents: 400},
		txn{cents: 300}, txn{merchant: "D", cents: 200},
		txn{merchant: "Shop", currency: "USD", cents: 100},
		txn{user: e.other, merchant: "Theirs", cents: 99999},
	)
	arg := db.CompareSpendingGroupsParams{
		UserID: e.me, StartAt: decStart, EndAt: decEnd, EarlierStartAt: novStart, EarlierEndAt: decStart, GroupBy: "merchant",
	}
	rows, err := e.q.CompareSpendingGroups(t.Context(), arg)
	if err != nil {
		t.Fatal(err)
	}
	type row = db.CompareSpendingGroupsRow
	equal(t, rows, []row{
		{GroupName: "Gone", Currency: "SGD", EarlierCents: 9000, DiffCents: -9000},
		{GroupName: "New", Currency: "SGD", LaterCents: 8000, DiffCents: 8000},
		{GroupName: "A", Currency: "SGD", LaterCents: 500, DiffCents: 500},
		{GroupName: "B", Currency: "SGD", LaterCents: 400, DiffCents: 400},
		{GroupName: "", Currency: "SGD", LaterCents: 300, DiffCents: 300},
		{GroupName: "Shop", Currency: "USD", LaterCents: 100, DiffCents: 100},
	})

	arg.GroupBy = "category"
	rows, err = e.q.CompareSpendingGroups(t.Context(), arg)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, rows, []row{
		{GroupName: "Food", Currency: "SGD", LaterCents: 10100, EarlierCents: 9700, DiffCents: 400},
		{GroupName: "Food", Currency: "USD", LaterCents: 100, DiffCents: 100},
	})
}

func TestIncome(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{category: "Income", cents: -500000},
		txn{category: "Income", cents: 1000}, // a correction going out
		txn{category: "Credit", cents: -250},
		txn{category: "Transfer", cents: -90000},
		txn{category: "Food", cents: -90000},
		txn{user: e.other, category: "Income", cents: -90000},
		txn{at: inNov, category: "Income", cents: -90000},
	)
	rows, err := e.q.IncomeTotal(t.Context(), db.IncomeTotalParams{UserID: e.me, StartAt: decStart, EndAt: decEnd})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, rows, []db.IncomeTotalRow{
		{Category: "Income", Type: "income", Currency: "SGD", TotalCents: 499000, TxnCount: 2},
		{Category: "Credit", Type: "credit", Currency: "SGD", TotalCents: 250, TxnCount: 1},
	})
}

// Cents of different currencies can't be compared, so each currency has its own top payments.
func TestTopPerCurrency(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{merchant: "Laptop", cents: 90000},
		txn{merchant: "Snack", cents: 100},
		txn{merchant: "Coffee", currency: "IDR", cents: 5000000},
		txn{merchant: "Sweets", currency: "IDR", cents: 200000},
		txn{merchant: "Refund", cents: -95000},
		txn{user: e.other, merchant: "Car", cents: 9000000},
	)
	for _, tc := range []struct {
		highest bool
		limit   int32
		want    []string
	}{
		{true, 1, []string{"Coffee", "Laptop"}},
		{false, 1, []string{"Sweets", "Snack"}},
		{true, 5, []string{"Coffee", "Sweets", "Laptop", "Snack"}},
	} {
		rows, err := e.q.TopTransactions(t.Context(), db.TopTransactionsParams{
			UserID: e.me, StartAt: decStart, EndAt: decEnd, Highest: tc.highest, RowLimit: tc.limit})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range rows {
			got = append(got, r.Merchant.String)
		}
		equal(t, got, tc.want)
	}
}
