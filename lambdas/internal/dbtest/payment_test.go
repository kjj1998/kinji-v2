package dbtest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// store is review.Store on the bot's pool, as in cmd/bot.
type store struct {
	*db.Queries
	pool *pgxpool.Pool
}

func (s store) InTx(ctx context.Context, fn func(review.TxQueries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(db.New(tx)) })
}

func (e *env) service() *review.Service { return &review.Service{Store: store{e.q, e.bot}} }

func ptr[T any](v T) *T { return &v }

var draftNow = inDec.Add(time.Hour) // 10 Dec 2026, 13:00 SGT

func lunch(change func(*review.Payment)) review.Payment {
	p := review.Payment{OccurredAt: inDec, Merchant: "Lunch", AmountCents: 850, Currency: "SGD",
		Direction: "outflow", Category: ptr("Food"), Notes: ptr("cash")}
	if change != nil {
		change(&p)
	}
	return p
}

func (e *env) propose(p review.Payment) review.Draft {
	e.t.Helper()
	d, replaced, err := e.service().ProposePayment(e.t.Context(), e.me, 42, p, nil, draftNow)
	if err != nil || replaced != nil {
		e.t.Fatalf("ProposePayment: replaced %v, err %v", replaced, err)
	}
	return d
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.admin.QueryRow(e.t.Context(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) saved() int {
	e.t.Helper()
	return e.count(`SELECT count(*) FROM transactions WHERE user_id = $1`, e.me)
}

func (e *env) state(id uuid.UUID) string {
	e.t.Helper()
	d, err := e.service().GetDraft(e.t.Context(), e.me, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d.State
}

func TestProposePayment(t *testing.T) {
	e := newEnv(t)
	d := e.propose(lunch(nil))
	if err := e.service().SetDraftMessage(t.Context(), e.me, d.ID, 77); err != nil {
		t.Fatal(err)
	}

	got, err := e.service().GetDraft(t.Context(), e.me, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Payment
	if !p.OccurredAt.Equal(inDec) || p.Merchant != "Lunch" || p.AmountCents != 850 || p.Currency != "SGD" ||
		p.Direction != "outflow" || *p.Category != "Food" || *p.Notes != "cash" {
		t.Errorf("payment = %+v", p)
	}
	if got.State != review.DraftOpen || got.MessageID == nil || *got.MessageID != 77 || len(got.Matches) != 0 {
		t.Errorf("draft = %+v", got)
	}
	if e.saved() != 0 {
		t.Error("a payment was saved before the tap")
	}
}

func TestAddPayment(t *testing.T) {
	e := newEnv(t)
	d := e.propose(lunch(nil))
	if err := e.service().AddPayment(t.Context(), e.me, d.ID, 0, draftNow); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND user_id = $2 AND occurred_at = $3
		AND merchant = 'Lunch' AND merchant_raw IS NULL AND amount_cents = 850 AND currency = 'SGD'
		AND direction = 'outflow' AND category = 'Food' AND status = 'confirmed' AND notes = 'cash'`, d.ID, e.me, inDec); n != 1 {
		t.Error("the saved transaction isn't what the card showed")
	}
	if s := e.state(d.ID); s != review.DraftAdded {
		t.Errorf("state = %s", s)
	}
}

func TestAddPaymentTwice(t *testing.T) {
	e := newEnv(t)
	d := e.propose(lunch(nil))
	errs := make([]error, 10)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = e.service().AddPayment(context.Background(), e.me, d.ID, 0, draftNow) })
	}
	wg.Wait()

	added := 0
	for _, err := range errs {
		if err == nil {
			added++
		} else if !errors.Is(err, review.ErrDraftClosed) {
			t.Errorf("err = %v, want ErrDraftClosed", err)
		}
	}
	if added != 1 || e.saved() != 1 {
		t.Errorf("added %d times, %d saved; want 1 and 1", added, e.saved())
	}
}

func TestAddPaymentRefused(t *testing.T) {
	e := newEnv(t)
	for _, tc := range []struct {
		name  string
		setup func(d review.Draft)
		user  uuid.UUID
		p     review.Payment
		now   time.Time
		want  error
	}{
		{"another user", nil, e.other, lunch(nil), draftNow, review.ErrNotFound},
		{"cancelled", func(d review.Draft) { _ = e.service().CancelPayment(t.Context(), e.me, d.ID) }, e.me, lunch(nil), draftNow, review.ErrDraftClosed},
		{"expired", nil, e.me, lunch(nil), draftNow.Add(24*time.Hour + time.Second), review.ErrDraftExpired},
		{"no category", nil, e.me, lunch(func(p *review.Payment) { p.Category = nil }), draftNow, review.ErrNoCategory},
	} {
		d := e.propose(tc.p)
		if tc.setup != nil {
			tc.setup(d)
		}
		if err := e.service().AddPayment(t.Context(), tc.user, d.ID, 0, tc.now); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if n := e.count(`SELECT count(*) FROM transactions WHERE user_id IN ($1, $2)`, e.me, e.other); n != 0 {
		t.Errorf("%d transactions saved, want none", n)
	}
	d := e.propose(lunch(nil))
	if err := e.service().AddPayment(t.Context(), e.me, d.ID, 0, draftNow.Add(24*time.Hour)); err != nil {
		t.Errorf("at exactly a day: %v", err)
	}
}

func TestCancelPayment(t *testing.T) {
	e := newEnv(t)
	d := e.propose(lunch(nil))
	if err := e.service().CancelPayment(t.Context(), e.other, d.ID); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("another user: err = %v", err)
	}
	if err := e.service().CancelPayment(t.Context(), e.me, d.ID); err != nil {
		t.Fatal(err)
	}
	if s := e.state(d.ID); s != review.DraftCancelled {
		t.Errorf("state = %s", s)
	}
	if err := e.service().CancelPayment(t.Context(), e.me, d.ID); !errors.Is(err, review.ErrDraftClosed) {
		t.Errorf("twice: err = %v", err)
	}
}

func TestSimilar(t *testing.T) {
	e := newEnv(t)
	first := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC) // 9 Dec 00:00 SGT, the day before the payment
	end := first.AddDate(0, 0, 3)
	same := func(name string, at time.Time) txn { return txn{merchant: name, at: at, cents: 850} }
	e.seed(
		same("too early", first.Add(-time.Second)), same("too late", end),
		txn{merchant: "a cent more", cents: 851}, txn{merchant: "USD", cents: 850, currency: "USD"},
		txn{merchant: "money in", cents: -850}, txn{merchant: "someone else", user: e.other, cents: 850},
	)
	if d := e.propose(lunch(nil)); len(d.Matches) != 0 {
		t.Errorf("matches = %+v, want none", d.Matches)
	}

	e.seed(same("first moment", first), same("last moment", end.Add(-time.Second)), same("an hour after", inDec.Add(time.Hour)),
		same("same time", inDec))
	e.exec(`UPDATE transactions SET status = 'needs_review' WHERE merchant = 'same time' AND user_id = $1`, e.me)
	d := e.propose(lunch(nil))
	var names []string
	for _, m := range d.Matches {
		names = append(names, m.Merchant.String)
	}
	if !slices.Equal(names, []string{"same time", "an hour after", "last moment"}) {
		t.Errorf("matches = %v, want the 3 closest", names)
	}
}

func TestNewMatchNeedsAnotherTap(t *testing.T) {
	e := newEnv(t)
	e.seed(txn{merchant: "Known", cents: 850}, txn{merchant: "Known", cents: 850}, txn{merchant: "Known", cents: 850})
	d := e.propose(lunch(nil)) // shows 3
	if d.MatchCount != 3 {
		t.Fatalf("count = %d", d.MatchCount)
	}

	// However often the old card's button is tapped, it doesn't save.
	e.seed(txn{merchant: "Bank message", cents: 850})
	errs := make([]error, 5)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = e.service().AddPayment(context.Background(), e.me, d.ID, d.MatchCount, draftNow) })
	}
	wg.Wait()
	for _, err := range errs {
		if !errors.Is(err, review.ErrNewMatches) {
			t.Errorf("err = %v, want ErrNewMatches", err)
		}
	}
	if e.saved() != 4 {
		t.Error("saved despite the new match")
	}

	redrawn, err := e.service().GetDraft(t.Context(), e.me, d.ID)
	if err != nil || redrawn.MatchCount != 4 || len(redrawn.Matches) != 3 {
		t.Fatalf("redrawn = %+v, %v", redrawn, err)
	}
	if err := e.service().AddPayment(t.Context(), e.me, d.ID, redrawn.MatchCount, draftNow); err != nil {
		t.Errorf("the redrawn card's button: %v", err)
	}
}

func TestProposeReplaces(t *testing.T) {
	e := newEnv(t)
	s := e.service()
	change := func(replaces string, now time.Time) (review.Draft, *review.Draft, error) {
		return s.ProposePayment(t.Context(), e.me, 42, lunch(func(p *review.Payment) { p.AmountCents = 900 }), &replaces, now)
	}
	older, latest, dinner := e.propose(lunch(nil)), e.propose(lunch(nil)), e.propose(lunch(func(p *review.Payment) { p.Merchant = "Dinner" }))

	theirs, _, err := s.ProposePayment(t.Context(), e.other, 43, lunch(nil), nil, draftNow)
	if err != nil {
		t.Fatal(err)
	}

	fresh, replaced, err := change("lunch", draftNow.Add(30*time.Minute))
	if err != nil || replaced == nil || replaced.ID != latest.ID || replaced.State != review.DraftReplaced {
		t.Fatalf("replaced = %+v, err = %v; want the latest lunch", replaced, err)
	}
	if e.state(latest.ID) != review.DraftReplaced || e.state(older.ID) != review.DraftOpen || e.state(dinner.ID) != review.DraftOpen {
		t.Error("the wrong card was closed")
	}
	if d, err := s.GetDraft(t.Context(), e.other, theirs.ID); err != nil || d.State != review.DraftOpen {
		t.Errorf("another user's card: %+v, %v", d, err)
	}

	if err := s.AddPayment(t.Context(), e.me, fresh.ID, 0, draftNow); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE payment_drafts SET state = 'cancelled' WHERE id = $1`, older.ID)
	before := e.count(`SELECT count(*) FROM payment_drafts WHERE user_id = $1`, e.me)
	if _, _, err := change("Lunch", draftNow.Add(time.Hour)); !errors.Is(err, review.ErrAlreadyAdded) {
		t.Errorf("err = %v, want ErrAlreadyAdded", err)
	}
	if e.count(`SELECT count(*) FROM payment_drafts WHERE user_id = $1`, e.me) != before {
		t.Error("a card was made for a payment that is already saved")
	}

	if _, replaced, err := change("Dinner", draftNow.Add(30*time.Minute+time.Second)); err != nil || replaced != nil {
		t.Errorf("over 30 minutes old: replaced %v, err %v", replaced, err)
	}
	if _, replaced, err := change("Taxi", draftNow); err != nil || replaced != nil {
		t.Errorf("no such card: replaced %v, err %v", replaced, err)
	}
}

// One answer can correct two payments with one name: "make the coffees 6 and 7".
func TestProposeReplacesTwoWithOneName(t *testing.T) {
	e := newEnv(t)
	older, newer := e.propose(lunch(nil)), e.propose(lunch(nil))
	now := draftNow.Add(time.Minute + 123*time.Nanosecond) // finer than Postgres stores

	var fresh []uuid.UUID
	for i, want := range []review.Draft{newer, older} {
		p := lunch(func(p *review.Payment) { p.AmountCents = int64(600 + 100*i) })
		d, replaced, err := e.service().ProposePayment(t.Context(), e.me, 42, p, ptr("Lunch"), now)
		if err != nil {
			t.Fatal(err)
		}
		if replaced == nil || replaced.ID != want.ID {
			t.Errorf("correction %d replaced %+v, want card %s", i+1, replaced, want.ID)
		}
		fresh = append(fresh, d.ID)
	}
	for _, id := range fresh {
		if s := e.state(id); s != review.DraftOpen {
			t.Errorf("a corrected card is %s, want open", s)
		}
	}

	// The next message can correct them.
	_, replaced, err := e.service().ProposePayment(t.Context(), e.me, 42, lunch(nil), ptr("Lunch"), now.Add(time.Second))
	if err != nil || replaced == nil || replaced.ID != fresh[1] {
		t.Errorf("next message: replaced %+v, err %v; want the last card", replaced, err)
	}
}

// The assistant repeats its own category in a correction: it doesn't know what the user picked.
func TestProposeReplacesKeepsPickedCategory(t *testing.T) {
	food, shopping := ptr("Food"), ptr("Shopping")
	for name, tt := range map[string]struct {
		remembered string  // for the merchant, by an earlier choice
		first      *string // the assistant's
		pick       string
		second     *string // the assistant's, in the correction
		direction  string
		before     bool // the first card is from before llm_category
		want       string
	}{
		"picked":                        {first: food, pick: "Entertainment", second: food, want: "Entertainment"},
		"picked, had none":              {pick: "Entertainment", want: "Entertainment"},
		"picked over a remembered one":  {remembered: "Shopping", first: food, pick: "Entertainment", second: food, want: "Entertainment"},
		"not picked":                    {first: food, second: food, want: "Food"},
		"the correction changes it":     {first: food, pick: "Entertainment", second: shopping, want: "Shopping"},
		"money in instead":              {first: food, pick: "Entertainment", second: food, direction: "inflow", want: "Food"},
		"a card from before the column": {first: food, pick: "Entertainment", second: food, before: true, want: "Food"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			if tt.remembered != "" {
				e.exec(`INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin)
					VALUES ($1, 'LUNCH', 'Lunch', $2, 'user')`, e.me, tt.remembered)
			}
			card := e.propose(lunch(func(p *review.Payment) { p.Category = tt.first }))
			if tt.pick != "" {
				if err := e.service().SetDraftCategory(t.Context(), e.me, card.ID, tt.pick); err != nil {
					t.Fatal(err)
				}
			}
			if tt.before {
				e.exec(`UPDATE payment_drafts SET llm_category = NULL WHERE id = $1`, card.ID)
			}

			// Twice: a correction of the correction keeps it too.
			for i := range 2 {
				d, replaced, err := e.service().ProposePayment(t.Context(), e.me, 42, lunch(func(p *review.Payment) {
					p.AmountCents, p.Category = 900, tt.second
					if tt.direction != "" {
						p.Direction = tt.direction
					}
				}), ptr("Lunch"), draftNow.Add(time.Duration(i+1)*time.Minute))
				if err != nil || replaced == nil {
					t.Fatalf("replaced %v, err %v", replaced, err)
				}
				if d.Payment.Category == nil || *d.Payment.Category != tt.want {
					t.Errorf("correction %d: the card shows %v, want %s", i+1, d.Payment.Category, tt.want)
				}
				if n := e.count(`SELECT count(*) FROM payment_drafts WHERE id = $1 AND category = $2`, d.ID, tt.want); n != 1 {
					t.Errorf("correction %d: the draft isn't stored as %s", i+1, tt.want)
				}
			}
		})
	}
}

func TestProposeUsesRememberedCategory(t *testing.T) {
	e := newEnv(t)
	alias := func(user uuid.UUID, raw, merchant, category, origin string) {
		e.exec(`INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin) VALUES ($1, $2, $3, $4, $5)`,
			user, raw, merchant, category, origin)
	}
	alias(e.me, "KOPI PTE LTD", "Kopi Corner", "Entertainment", "user")
	alias(e.me, "GUESSED", "Guessed", "Shopping", "llm")
	alias(e.other, "THEIRS", "Theirs", "Shopping", "user")
	alias(e.me, "BOSS", "Boss", "Income", "user")

	for merchant, want := range map[string]string{
		"kopi  corner": "Entertainment", "Kopi Pte Ltd": "Entertainment", "Guessed": "Food", "Theirs": "Food",
		"Boss": "Food", // Income can't be money out
	} {
		if d := e.propose(lunch(func(p *review.Payment) { p.Merchant = merchant })); *d.Payment.Category != want {
			t.Errorf("%s: category = %s, want %s", merchant, *d.Payment.Category, want)
		}
	}
}

func TestProposeDeletesOldDrafts(t *testing.T) {
	e := newEnv(t)
	old, kept := e.propose(lunch(nil)), e.propose(lunch(nil))
	e.exec(`UPDATE payment_drafts SET created_at = $2 WHERE id = $1`, old.ID, draftNow.Add(-24*time.Hour-time.Second))
	theirs, _, err := e.service().ProposePayment(t.Context(), e.other, 43, lunch(nil), nil, draftNow.AddDate(0, 0, -5))
	if err != nil {
		t.Fatal(err)
	}
	e.propose(lunch(nil))
	if _, err := e.service().GetDraft(t.Context(), e.me, old.ID); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("old draft: err = %v, want ErrNotFound", err)
	}
	e.state(kept.ID)
	if _, err := e.service().GetDraft(t.Context(), e.other, theirs.ID); err != nil {
		t.Errorf("another user's draft was deleted: %v", err)
	}
}

func TestSetDraftCategory(t *testing.T) {
	e := newEnv(t)
	s := e.service()
	d := e.propose(lunch(func(p *review.Payment) { p.Category = nil }))
	for category, want := range map[string]error{"Nonsense": review.ErrUnknownCategory, "Income": review.ErrUnknownCategory, "Shopping": nil} {
		if err := s.SetDraftCategory(t.Context(), e.me, d.ID, category); !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", category, err, want)
		}
	}
	if got, _ := s.GetDraft(t.Context(), e.me, d.ID); got.Payment.Category == nil || *got.Payment.Category != "Shopping" {
		t.Errorf("category = %v", got.Payment.Category)
	}
	if err := s.SetDraftCategory(t.Context(), e.other, d.ID, "Food"); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("another user: err = %v", err)
	}
	if err := s.AddPayment(t.Context(), e.me, d.ID, 0, draftNow); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDraftCategory(t.Context(), e.me, d.ID, "Food"); !errors.Is(err, review.ErrDraftClosed) {
		t.Errorf("after adding: err = %v", err)
	}
}

// A category deleted on the web leaves the card without one.
func TestCategoryDeletedUnderACard(t *testing.T) {
	e := newEnv(t)
	name := "Tmp " + uuid.NewString()[:8]
	e.exec(`INSERT INTO categories (name, type, description) VALUES ($1, 'expense', '')`, name)
	d := e.propose(lunch(func(p *review.Payment) { p.Category = &name }))
	e.exec(`DELETE FROM categories WHERE name = $1`, name)
	if err := e.service().AddPayment(t.Context(), e.me, d.ID, 0, draftNow); !errors.Is(err, review.ErrNoCategory) {
		t.Errorf("err = %v, want ErrNoCategory", err)
	}
}

func TestBotStillCannotEditAmounts(t *testing.T) {
	e := newEnv(t)
	e.seed(txn{merchant: "Shop", cents: 100})
	for _, sql := range []string{
		`UPDATE transactions SET amount_cents = 1 WHERE user_id = $1`,
		`DELETE FROM transactions WHERE user_id = $1`,
		`INSERT INTO transactions (user_id, occurred_at, reviewed_at, amount_cents, direction) VALUES ($1, now(), now(), 1, 'outflow')`,
	} {
		if _, err := e.bot.Exec(t.Context(), sql, e.me); err == nil {
			t.Errorf("the bot was allowed to run: %s", sql)
		}
	}
}

func TestPaymentCategories(t *testing.T) {
	e := newEnv(t)
	rows, err := e.service().PaymentCategories(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, r := range rows {
		types[r.Name] = r.Type
	}
	if types["Food"] != "expense" || types["Income"] != "income" || types["Transfer"] != "transfer" || types["Credit"] != "credit" {
		t.Errorf("types = %v", types)
	}
}

func TestSimilarFromTheDayBefore(t *testing.T) {
	e := newEnv(t)
	first := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC) // 9 Dec 00:00 SGT
	e.seed(txn{merchant: "first moment", at: first, cents: 850}, txn{merchant: "too early", at: first.Add(-time.Second), cents: 850})
	if d := e.propose(lunch(nil)); len(d.Matches) != 1 || d.Matches[0].Merchant.String != "first moment" {
		t.Errorf("matches = %+v, want only the first moment of the day before", d.Matches)
	}
}

// Add is tapped while a cancel is still being saved: Add must wait, then see the card is closed.
func TestAddPaymentWaitsForAnotherTap(t *testing.T) {
	e := newEnv(t)
	d := e.propose(lunch(nil))
	cancel, err := e.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer cancel.Rollback(context.Background())
	if _, err := cancel.Exec(t.Context(), `UPDATE payment_drafts SET state = 'cancelled' WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}

	added := make(chan error, 1)
	go func() { added <- e.service().AddPayment(context.Background(), e.me, d.ID, 0, draftNow) }()
	for deadline := time.Now().Add(5 * time.Second); e.count(`SELECT count(*) FROM pg_stat_activity
		WHERE usename = 'bot_test' AND wait_event_type = 'Lock' AND query LIKE '%payment_drafts%'`) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("Add didn't wait for the cancel")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := cancel.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-added; !errors.Is(err, review.ErrDraftClosed) || e.saved() != 0 {
		t.Errorf("err = %v, %d saved; want ErrDraftClosed and none", err, e.saved())
	}
}
