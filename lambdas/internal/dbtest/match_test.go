package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/enrich"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// enrichStore is enrich.Store on enrich's own role, as in cmd/enrich.
type enrichStore struct {
	*db.Queries
	pool *pgxpool.Pool
}

func (s enrichStore) InTx(ctx context.Context, fn func(enrich.TxQueries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return fn(db.New(tx)) })
}

type alerts struct {
	mu   sync.Mutex
	sent []queue.ReviewAlert
}

func (a *alerts) add(x queue.ReviewAlert) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sent = append(a.sent, x)
	return nil
}

func (a *alerts) SendReviewAlert(_ context.Context, user, txn uuid.UUID) error {
	return a.add(queue.ReviewAlert{UserID: user, TransactionID: txn})
}

func (a *alerts) SendMatchAlert(_ context.Context, user, txn, event uuid.UUID) error {
	return a.add(queue.ReviewAlert{UserID: user, TransactionID: txn, MatchedEvent: &event})
}

const bankText = "SGD 8.50 was charged to your card ending 1234 at NOODLE HOUSE PTE LTD"

// event stores a bank message about bank(nil)'s payment.
func (e *env) event(at time.Time) uuid.UUID {
	e.t.Helper()
	id, key := uuid.New(), make([]byte, 32)
	_, _ = rand.Read(key)
	payload, _ := json.Marshal(map[string]string{"text": bankText})
	e.exec(`INSERT INTO capture_events (id, user_id, source, payload, dedupe_key, received_at)
		VALUES ($1, $2, 'bank_sms', $3, $4, $5)`, id, e.me, payload, key, at)
	return id
}

func bank(change func(*llm.Extraction)) llm.Extraction {
	ex := llm.Extraction{Kind: llm.KindPurchase, Direction: "outflow", Amount: "8.50", Currency: "SGD", Card: ptr("1234"),
		MerchantRaw: ptr("NOODLE HOUSE PTE LTD"), Merchant: ptr("Noodle House"), Category: ptr("Food"), Confidence: 0.9}
	if change != nil {
		change(&ex)
	}
	return ex
}

func (e *env) enrichPool() *pgxpool.Pool {
	e.t.Helper()
	return pool(e.t, os.Getenv("TEST_ENRICH_URL"))
}

// enrich handles the events as the enrich Lambda would, and returns the alerts it sent.
func (e *env) enrich(ex llm.Extraction, ids ...uuid.UUID) []queue.ReviewAlert {
	e.t.Helper()
	p, sent := e.enrichPool(), &alerts{}
	h := &enrich.Handler{Store: enrichStore{db.New(p), p}, Extractor: &fake.Extractor{Result: ex}, Alerts: sent, Log: slog.New(slog.DiscardHandler)}
	var batch events.SQSEvent
	for i, id := range ids {
		batch.Records = append(batch.Records, events.SQSMessage{MessageId: fmt.Sprint(i), Body: fmt.Sprintf(`{"event_id":%q}`, id)})
	}
	resp, err := h.Handle(e.t.Context(), batch)
	if err != nil || len(resp.BatchItemFailures) != 0 {
		var why string
		_ = e.admin.QueryRow(e.t.Context(), `SELECT coalesce(string_agg(last_error, '; '), '') FROM capture_events WHERE user_id = $1`, e.me).Scan(&why)
		e.t.Fatalf("enrich: %v, failures %v: %s", err, resp.BatchItemFailures, why)
	}
	return sent.sent
}

// typed saves a payment as a tap on Add does.
func (e *env) typed(p review.Payment) uuid.UUID {
	e.t.Helper()
	d := e.propose(p)
	if err := e.service().AddPayment(e.t.Context(), e.me, d.ID, d.MatchCount, draftNow); err != nil {
		e.t.Fatal(err)
	}
	return d.ID
}

func dinner(change func(*review.Payment)) review.Payment {
	return lunch(func(p *review.Payment) {
		p.Merchant, p.Notes = "Dinner with mum", ptr("her birthday")
		if change != nil {
			change(p)
		}
	})
}

func (e *env) linked(event uuid.UUID) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	err := e.admin.QueryRow(e.t.Context(), `SELECT transaction_id FROM transaction_sources s
		JOIN capture_events c ON c.id = s.capture_event_id WHERE c.id = $1 AND c.status = 'done'`, event).Scan(&id)
	if err != nil {
		e.t.Fatalf("the event isn't done and linked: %v", err)
	}
	return id
}

func TestMatch(t *testing.T) {
	e := newEnv(t)
	id := e.typed(dinner(func(p *review.Payment) { p.Category = ptr("Shopping") }))
	at := inDec.Add(2 * time.Hour)
	ev := e.event(at)
	// The bank's version would need review: no category.
	sent := e.enrich(bank(func(ex *llm.Extraction) { ex.Category = nil }), ev)

	if n := e.count(`SELECT count(*) FROM transactions WHERE id = $1 AND user_id = $2 AND occurred_at = $3
		AND merchant = 'Dinner with mum' AND amount_cents = 850 AND currency = 'SGD' AND direction = 'outflow'
		AND category = 'Shopping' AND status = 'confirmed' AND notes = 'her birthday' AND confidence IS NULL
		AND llm_category IS NULL AND reviewed_at IS NULL
		AND merchant_raw = 'NOODLE HOUSE PTE LTD' AND card = '1234'`, id, e.me, inDec); n != 1 || e.saved() != 1 {
		t.Errorf("%d payments saved; the typed one must be the only one, unchanged but for the bank's name and card", e.saved())
	}
	if e.linked(ev) != id {
		t.Error("the bank message isn't linked to the typed payment")
	}
	if n := e.count(`SELECT count(*) FROM payment_matches WHERE capture_event_id = $1 AND transaction_id = $2 AND user_id = $3
		AND occurred_at = $4 AND merchant_raw = 'NOODLE HOUSE PTE LTD' AND merchant = 'Noodle House' AND amount_cents = 850
		AND currency = 'SGD' AND direction = 'outflow' AND category IS NULL AND llm_category IS NULL AND card = '1234'
		AND status = 'needs_review' AND confidence = 0.9::real AND notes = 'no category' AND state = 'matched'`, ev, id, e.me, at); n != 1 {
		t.Error("the bank's version isn't kept as it was")
	}
	if len(sent) != 1 || sent[0].MatchedEvent == nil || *sent[0].MatchedEvent != ev || sent[0].TransactionID != id || sent[0].UserID != e.me {
		t.Errorf("alerts = %+v, want one about the match", sent)
	}
}

func TestMatchRule(t *testing.T) {
	first := time.Date(2026, 12, 8, 16, 0, 0, 0, time.UTC) // 9 Dec 00:00 SGT, the day before the bank message
	end := first.AddDate(0, 0, 3)
	at := func(when time.Time) func(*review.Payment) {
		return func(p *review.Payment) { p.OccurredAt = when }
	}
	note := func(s *string) func(*review.Payment) { return func(p *review.Payment) { p.Notes = s } }
	for _, tc := range []struct {
		name   string
		change func(*review.Payment)
		want   bool
	}{
		{"the same", nil, true},
		{"no note", note(nil), true},
		{"cashback", note(ptr("cashback deal")), true},
		{"first moment", at(first), true},
		{"last moment", at(end.Add(-time.Second)), true},
		{"too early", at(first.Add(-time.Second)), false},
		{"too late", at(end), false},
		{"a cent more", func(p *review.Payment) { p.AmountCents++ }, false},
		{"USD", func(p *review.Payment) { p.Currency = "USD" }, false},
		{"money in", func(p *review.Payment) { p.Direction = "inflow" }, false},
		{"Cash", note(ptr("Cash")), false},
		{"paid cash", note(ptr("paid cash, no receipt")), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			id, ev := e.typed(dinner(tc.change)), e.event(inDec)
			e.enrich(bank(nil), ev)
			if got := e.linked(ev) == id; got != tc.want {
				t.Errorf("matched = %v, want %v", got, tc.want)
			}
			if want := map[bool]int{true: 1, false: 2}[tc.want]; e.saved() != want {
				t.Errorf("%d payments, want %d", e.saved(), want)
			}
		})
	}

	t.Run("someone else's", func(t *testing.T) {
		e := newEnv(t)
		e.seed(txn{user: e.other, merchant: "Theirs", cents: 850})
		e.enrich(bank(nil), e.event(inDec))
		if e.saved() != 1 || e.count(`SELECT count(*) FROM payment_matches WHERE user_id = $1`, e.me) != 0 {
			t.Error("matched another user's payment")
		}
	})
	t.Run("from a bank message", func(t *testing.T) {
		e := newEnv(t)
		// Without a merchant name, only its source shows where it came from.
		noName := bank(func(ex *llm.Extraction) { ex.MerchantRaw = nil })
		e.enrich(noName, e.event(inDec))
		e.enrich(noName, e.event(inDec))
		if e.saved() != 2 {
			t.Errorf("%d payments, want 2", e.saved())
		}
	})
	t.Run("raw name but no source", func(t *testing.T) {
		e := newEnv(t)
		e.seed(txn{merchant: "Old", cents: 850})
		e.exec(`UPDATE transactions SET merchant_raw = 'OLD' WHERE user_id = $1`, e.me)
		e.enrich(bank(nil), e.event(inDec))
		if e.saved() != 2 {
			t.Errorf("%d payments, want 2", e.saved())
		}
	})
}

func TestMatchClosest(t *testing.T) {
	e := newEnv(t)
	far := e.typed(dinner(func(p *review.Payment) { p.OccurredAt = inDec.Add(-20 * time.Hour) }))
	near := e.typed(dinner(func(p *review.Payment) { p.OccurredAt = inDec.Add(time.Hour) }))
	middle := e.typed(dinner(func(p *review.Payment) { p.OccurredAt = inDec.Add(-2 * time.Hour) }))
	for i, want := range []uuid.UUID{near, middle, far} {
		ev := e.event(inDec)
		e.enrich(bank(nil), ev)
		if got := e.linked(ev); got != want {
			t.Errorf("bank message %d took the wrong payment", i+1)
		}
	}
	e.enrich(bank(nil), e.event(inDec))
	if e.saved() != 4 {
		t.Errorf("%d payments, want 4: the fourth message has nothing left to match", e.saved())
	}
}

func TestMatchTwoAtOnce(t *testing.T) {
	for range 10 {
		e := newEnv(t)
		e.typed(dinner(nil))
		a, b := e.event(inDec), e.event(inDec)
		var wg sync.WaitGroup
		for _, ev := range []uuid.UUID{a, b} {
			wg.Go(func() { e.enrich(bank(nil), ev) })
		}
		wg.Wait()
		if n := e.count(`SELECT count(*) FROM payment_matches WHERE user_id = $1`, e.me); n != 1 || e.saved() != 2 || e.linked(a) == e.linked(b) {
			t.Fatalf("%d matches and %d payments; want 1 and 2", n, e.saved())
		}
	}
}

// Matching waits for whoever holds the user's lock, then sees what they saved.
func TestMatchWaitsForAdd(t *testing.T) {
	e := newEnv(t)
	ev := e.event(inDec)
	tx, err := e.admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.New(tx).LockUserPayments(t.Context(), e.me); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO transactions (user_id, occurred_at, merchant, amount_cents, direction, category, status)
		VALUES ($1, $2, 'Dinner', 850, 'outflow', 'Food', 'confirmed')`, e.me, inDec); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() { defer close(done); e.enrich(bank(nil), ev) }()
	select {
	case <-done:
		t.Error("enrich didn't wait")
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	<-done
	if e.saved() != 1 {
		t.Errorf("%d payments, want the added one, matched", e.saved())
	}
}

func TestMatchRedelivered(t *testing.T) {
	e := newEnv(t)
	e.typed(dinner(nil))
	ev := e.event(inDec)
	sent := e.enrich(bank(nil), ev, ev, ev)
	if n := e.count(`SELECT count(*) FROM payment_matches WHERE user_id = $1`, e.me); n != 1 || len(sent) != 1 || e.saved() != 1 {
		t.Errorf("%d matches, %d alerts, %d payments; want 1 of each", n, len(sent), e.saved())
	}
}

func TestMatchKeepsAliases(t *testing.T) {
	e := newEnv(t)
	e.typed(dinner(func(p *review.Payment) { p.Category = ptr("Shopping") }))
	e.enrich(bank(nil), e.event(inDec))
	if n := e.count(`SELECT count(*) FROM merchant_aliases WHERE user_id = $1`, e.me); n != 1 {
		t.Errorf("%d remembered names, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM merchant_aliases WHERE user_id = $1 AND raw_name = 'NOODLE HOUSE PTE LTD'
		AND merchant = 'Noodle House' AND category = 'Food' AND origin = 'llm'`, e.me); n != 1 {
		t.Error("the bank's name was remembered with the typed name or category")
	}
}

func TestEnrichCannotEditMatches(t *testing.T) {
	e := newEnv(t)
	for _, sql := range []string{`UPDATE payment_matches SET state = 'separated'`, `DELETE FROM payment_matches`, `SELECT 1 FROM payment_matches`} {
		if _, err := e.enrichPool().Exec(t.Context(), sql); !denied(err) {
			t.Errorf("%s: err = %v, want permission denied", sql, err)
		}
	}
}
