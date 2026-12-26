package dbtest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// matched types a payment and matches a bank message to it.
func (e *env) matched(p review.Payment, ex llm.Extraction) (typed, event uuid.UUID) {
	e.t.Helper()
	typed, event = e.typed(p), e.event(inDec.Add(time.Hour))
	e.enrich(ex, event)
	if e.linked(event) != typed {
		e.t.Fatal("the bank message didn't match (the test setup is wrong)")
	}
	return typed, event
}

func (e *env) separate(event uuid.UUID) uuid.UUID {
	e.t.Helper()
	id, err := e.service().SeparateMatch(e.t.Context(), e.me, event)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

// row is a transaction's columns as text, without its ID and when it was written.
func (e *env) row(id uuid.UUID) string {
	e.t.Helper()
	var s string
	err := e.admin.QueryRow(e.t.Context(), `SELECT (to_jsonb(t) - 'id' - 'created_at' - 'updated_at')::text
		FROM transactions t WHERE id = $1`, id).Scan(&s)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *env) matchState(event uuid.UUID) string {
	e.t.Helper()
	var s string
	if err := e.admin.QueryRow(e.t.Context(), `SELECT state FROM payment_matches WHERE capture_event_id = $1`, event).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func TestGetMatch(t *testing.T) {
	e := newEnv(t)
	typed, ev := e.matched(dinner(nil), bank(nil))
	e.exec(`UPDATE transactions SET merchant = 'Dinner, edited' WHERE id = $1`, typed)

	m, err := e.service().GetMatch(t.Context(), e.me, ev)
	if err != nil {
		t.Fatal(err)
	}
	p := m.Yours
	if m.EventID != ev || m.TransactionID != typed || m.BankMerchant != "NOODLE HOUSE PTE LTD" || m.BankCard != "1234" || m.Separated ||
		!p.OccurredAt.Equal(inDec) || p.Merchant != "Dinner, edited" || p.AmountCents != 850 || p.Currency != "SGD" ||
		p.Direction != "outflow" || p.Category == nil || *p.Category != "Food" || p.Notes == nil || *p.Notes != "her birthday" {
		t.Errorf("match = %+v", m)
	}

	if m.BankID != uuid.Nil {
		t.Error("there is no separate bank payment yet")
	}

	id := e.separate(ev)
	if m, err := e.service().GetMatch(t.Context(), e.me, ev); err != nil || !m.Separated || m.BankID != id {
		t.Errorf("after separating: %+v, %v", m, err)
	}
	e.exec(`DELETE FROM transactions WHERE id = $1`, id)
	if m, err := e.service().GetMatch(t.Context(), e.me, ev); err != nil || !m.Separated || m.BankID != uuid.Nil {
		t.Errorf("after the bank's payment was deleted: %+v, %v", m, err)
	}
}

func TestSeparate(t *testing.T) {
	for name, ex := range map[string]llm.Extraction{
		"provisional":  bank(nil),
		"needs review": bank(func(ex *llm.Extraction) { ex.Category, ex.Confidence, ex.Card = nil, 0.2, nil }),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			alone := e.event(inDec.Add(time.Hour)) // with nothing to match
			e.enrich(ex, alone)
			before := e.typed(dinner(nil))
			was := e.row(before)
			ev := e.event(inDec.Add(time.Hour))
			e.enrich(ex, ev)
			if e.linked(ev) != before {
				t.Fatal("no match (the test setup is wrong)")
			}

			id := e.separate(ev)
			if got, want := e.row(id), e.row(e.linked(alone)); got != want {
				t.Errorf("the bank's payment differs from an unmatched one:\ngot  %s\nwant %s", got, want)
			}
			if got := e.row(before); got != was {
				t.Errorf("the typed payment changed:\ngot  %s\nwant %s", got, was)
			}
			if e.linked(ev) != id || e.matchState(ev) != "separated" || e.saved() != 3 {
				t.Errorf("state %s, %d payments, linked to the new one: %v", e.matchState(ev), e.saved(), e.linked(ev) == id)
			}
		})
	}
}

func TestSeparateTotals(t *testing.T) {
	e := newEnv(t)
	total := func() int64 {
		t.Helper()
		rows := e.breakdown("category", nil)
		if len(rows) != 1 {
			t.Fatalf("rows = %+v", rows)
		}
		return rows[0].TotalCents
	}
	_, ev := e.matched(dinner(nil), bank(nil))
	if got := total(); got != 850 {
		t.Errorf("after the match: %d cents, want 850", got)
	}
	e.separate(ev)
	if got := total(); got != 1700 {
		t.Errorf("after separating: %d cents, want 1700", got)
	}
}

// "How much at Noodle House?" must count a payment typed as "Dinner with mum" and matched to it.
func TestSearchByBankName(t *testing.T) {
	e := newEnv(t)
	e.matched(dinner(nil), bank(nil))
	e.seed(txn{merchant: "Other", cents: 100})
	for _, name := range []string{"noodle house", "dinner with"} {
		m := text(name)
		found := map[string]int{}
		total, err := e.q.SpendingTotal(t.Context(), db.SpendingTotalParams{UserID: e.me, StartAt: decStart, EndAt: decEnd, Merchant: m})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range total {
			found["total"] += int(r.TxnCount)
		}
		top, err := e.q.TopTransactions(t.Context(), db.TopTransactionsParams{UserID: e.me, StartAt: decStart, EndAt: decEnd, Merchant: m, Highest: true, RowLimit: 5})
		if err != nil {
			t.Fatal(err)
		}
		found["top"] = len(top)
		list, err := e.q.ListTransactions(t.Context(), db.ListTransactionsParams{UserID: e.me, StartAt: decStart, EndAt: decEnd, Merchant: m, RowLimit: 5})
		if err != nil {
			t.Fatal(err)
		}
		found["list"] = len(list)
		found["breakdown"] = len(e.breakdown("merchant", func(p *db.SpendingBreakdownParams) { p.Merchant = m }))
		found["compare"] = len(e.compare(func(p *db.CompareSpendingParams) { p.Merchant = m }))
		groups, err := e.q.CompareSpendingGroups(t.Context(), db.CompareSpendingGroupsParams{UserID: e.me, StartAt: decStart, EndAt: decEnd,
			EarlierStartAt: novStart, EarlierEndAt: decStart, GroupBy: "merchant", Merchant: m})
		if err != nil {
			t.Fatal(err)
		}
		found["groups"] = len(groups)
		for _, search := range []string{"total", "top", "list", "breakdown", "compare", "groups"} {
			if found[search] != 1 {
				t.Errorf("%s for %q found %d, want 1", search, name, found[search])
			}
		}
	}
}

func TestSeparateTwice(t *testing.T) {
	e := newEnv(t)
	_, ev := e.matched(dinner(nil), bank(nil))
	errs := make([]error, 10)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = e.service().SeparateMatch(context.Background(), e.me, ev) })
	}
	wg.Wait()
	done := 0
	for _, err := range errs {
		if err == nil {
			done++
		} else if !errors.Is(err, review.ErrAlreadySeparated) {
			t.Errorf("err = %v, want ErrAlreadySeparated", err)
		}
	}
	if done != 1 || e.saved() != 2 {
		t.Errorf("separated %d times, %d payments; want 1 and 2", done, e.saved())
	}
}

func TestSeparateAfterEdit(t *testing.T) {
	e := newEnv(t)
	typed, ev := e.matched(dinner(nil), bank(nil))
	e.exec(`UPDATE transactions SET merchant = 'Supper', amount_cents = 900, category = 'Shopping', reviewed_at = now() WHERE id = $1`, typed)
	id := e.separate(ev)
	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND merchant = 'Supper' AND amount_cents = 900
		AND category = 'Shopping' AND merchant_raw IS NULL AND card IS NULL`, typed); n != 1 {
		t.Error("the user's edits were lost, or the bank's details stayed")
	}
	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND merchant = 'Noodle House' AND amount_cents = 850
		AND category = 'Food' AND reviewed_at IS NULL`, id); n != 1 {
		t.Error("the bank's payment took the user's edits")
	}
}

// Once separated, the typed payment can match the bank message that is really about it.
func TestSeparatedCanMatchAgain(t *testing.T) {
	e := newEnv(t)
	typed, ev := e.matched(dinner(nil), bank(nil))
	e.separate(ev)
	next := e.event(inDec.Add(2 * time.Hour))
	e.enrich(bank(nil), next)
	if e.linked(next) != typed || e.saved() != 2 {
		t.Errorf("%d payments; want the next bank message on the typed one", e.saved())
	}
}

func TestSeparateRefused(t *testing.T) {
	e := newEnv(t)
	typed, ev := e.matched(dinner(nil), bank(nil))
	refused := func(what string, user, event uuid.UUID) {
		t.Helper()
		if _, err := e.service().SeparateMatch(t.Context(), user, event); !errors.Is(err, review.ErrNotFound) {
			t.Errorf("%s: separate err = %v, want ErrNotFound", what, err)
		}
		if _, err := e.service().GetMatch(t.Context(), user, event); !errors.Is(err, review.ErrNotFound) {
			t.Errorf("%s: get err = %v, want ErrNotFound", what, err)
		}
	}
	refused("someone else's", e.other, ev)
	refused("no such match", e.me, uuid.New())
	if e.matchState(ev) != "matched" || e.saved() != 1 {
		t.Error("a refused tap changed something")
	}
	e.exec(`DELETE FROM transactions WHERE id = $1`, typed)
	refused("deleted payment", e.me, ev)
	if e.saved() != 0 || e.count(`SELECT count(*) FROM transactions WHERE user_id = $1`, e.other) != 0 {
		t.Error("a payment was created for a deleted one")
	}
}

func TestSeparateCategoryGone(t *testing.T) {
	e := newEnv(t)
	name := "Test " + uuid.NewString()[:8]
	e.exec(`INSERT INTO categories (name, description, type) VALUES ($1, '', 'expense'), ($2, '', 'expense')`, name, name+" B")
	t.Cleanup(func() {
		_, _ = e.admin.Exec(context.Background(), `DELETE FROM transactions WHERE category LIKE $1 || '%'`, name)
		_, _ = e.admin.Exec(context.Background(), `DELETE FROM categories WHERE name LIKE $1 || '%'`, name)
	})
	ofCategory := func(c string) llm.Extraction { return bank(func(ex *llm.Extraction) { ex.Category = &c }) }

	_, renamed := e.matched(dinner(nil), ofCategory(name))
	e.exec(`DELETE FROM merchant_aliases WHERE user_id = $1`, e.me)
	_, gone := e.matched(dinner(nil), ofCategory(name+" B"))
	e.exec(`DELETE FROM merchant_aliases WHERE user_id = $1`, e.me)
	e.exec(`UPDATE categories SET name = $1 || ' C' WHERE name = $1`, name)
	e.exec(`DELETE FROM categories WHERE name = $1`, name+" B")

	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND category = $2 AND status = 'provisional'`, e.separate(renamed), name+" C"); n != 1 {
		t.Error("the renamed category didn't follow")
	}
	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND category IS NULL AND status = 'needs_review' AND notes = 'no category'`, e.separate(gone)); n != 1 {
		t.Error("a payment whose category was deleted must need review")
	}
}

// waitForLock returns once the bot is waiting for the user's payments lock.
func (e *env) waitForLock(what string) {
	e.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); e.count(`SELECT count(*) FROM pg_stat_activity
		WHERE usename = 'bot_test' AND wait_event_type = 'Lock' AND query LIKE '%pg_advisory_xact_lock%'`) == 0; {
		if time.Now().After(deadline) {
			e.t.Fatalf("%s didn't wait", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Add is tapped while a bank message for the same payment is still being saved.
func TestAddWaitsForMatching(t *testing.T) {
	e := newEnv(t)
	d := e.propose(dinner(nil))
	tx, err := e.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.New(tx).LockUserPayments(t.Context(), e.me); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO transactions (user_id, occurred_at, merchant_raw, amount_cents, direction)
		VALUES ($1, $2, 'NOODLE HOUSE', 850, 'outflow')`, e.me, inDec); err != nil {
		t.Fatal(err)
	}
	added := make(chan error, 1)
	go func() { added <- e.service().AddPayment(context.Background(), e.me, d.ID, 0, draftNow) }()
	e.waitForLock("Add")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-added; !errors.Is(err, review.ErrNewMatches) || e.saved() != 1 {
		t.Errorf("err = %v, %d payments; want ErrNewMatches and 1", err, e.saved())
	}
}

func TestSeparateWaitsForMatching(t *testing.T) {
	e := newEnv(t)
	_, ev := e.matched(dinner(nil), bank(nil))
	tx, err := e.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.New(tx).LockUserPayments(t.Context(), e.me); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := e.service().SeparateMatch(context.Background(), e.me, ev); done <- err }()
	e.waitForLock("Not the same")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// Whichever comes first, one purchase is never saved twice without a warning.
func TestAddAndBankMessageAtOnce(t *testing.T) {
	for range 15 {
		e := newEnv(t)
		d, ev := e.propose(dinner(nil)), e.event(inDec)
		var addErr error
		var wg sync.WaitGroup
		wg.Go(func() { addErr = e.service().AddPayment(context.Background(), e.me, d.ID, 0, draftNow) })
		wg.Go(func() { e.enrich(bank(nil), ev) })
		wg.Wait()
		if e.saved() != 1 || (addErr != nil && !errors.Is(addErr, review.ErrNewMatches)) {
			t.Fatalf("%d payments, Add err = %v; want 1, and nil or ErrNewMatches", e.saved(), addErr)
		}
	}
}

func TestBotMatchPermissions(t *testing.T) {
	e := newEnv(t)
	for _, sql := range []string{
		`UPDATE transactions SET amount_cents = 1`, `DELETE FROM transactions`,
		`UPDATE payment_matches SET amount_cents = 1`, `UPDATE payment_matches SET transaction_id = NULL`,
		`DELETE FROM payment_matches`, `DELETE FROM transaction_sources`,
		`INSERT INTO payment_matches (capture_event_id) VALUES (NULL)`, `INSERT INTO transaction_sources (capture_event_id) VALUES (NULL)`,
	} {
		if _, err := e.bot.Exec(t.Context(), sql); !denied(err) {
			t.Errorf("%s: err = %v, want permission denied", sql, err)
		}
	}
}
