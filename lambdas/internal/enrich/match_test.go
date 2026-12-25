package enrich

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
)

// The rule itself is SQL, tested on a real Postgres in internal/dbtest.

func TestNotMatchable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*llm.Extraction)
		want   bool
	}{
		{"nothing wrong", func(ex *llm.Extraction) {}, true},
		{"no category", func(ex *llm.Extraction) { ex.Category = nil }, true},
		{"no merchant", func(ex *llm.Extraction) { ex.MerchantRaw = nil }, true},
		{"low confidence", func(ex *llm.Extraction) { ex.Confidence = 0.1 }, true},
		{"transfer", func(ex *llm.Extraction) { ex.Kind = llm.KindTransfer }, true},
		{"no amount", func(ex *llm.Extraction) { ex.Amount = "" }, false},
		{"amount doesn't parse", func(ex *llm.Extraction) { ex.Amount = "ten" }, false},
		{"amount not in message", func(ex *llm.Extraction) { ex.Amount = "11.00" }, false},
		{"amount is zero", func(ex *llm.Extraction) { ex.Amount = "0" }, false},
		{"unknown currency", func(ex *llm.Extraction) { ex.Currency = "dollars" }, false},
		{"invalid direction", func(ex *llm.Extraction) { ex.Direction = "sideways" }, false},
		{"direction doesn't fit", func(ex *llm.Extraction) { ex.Direction = llm.DirectionInflow }, false},
		{"declined", func(ex *llm.Extraction) { ex.Kind = llm.KindDeclined }, false},
	} {
		if got := Validate(withExtraction(tc.change), validInput()).Matchable; got != tc.want {
			t.Errorf("%s: Matchable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNoSearchWhenNotMatchable(t *testing.T) {
	s := newMemStore()
	s.match = uuid.New()
	id := s.addEvent("pending")
	h := newTestHandler(s, &fake.Extractor{Result: withExtraction(func(ex *llm.Extraction) { ex.Amount = "11.00" })})
	wantFailed(t, handle(t, h, sqsEvent(t, id)))
	if _, txn := onlyTxn(t, s); txn.Status != "needs_review" || len(s.matched) != 0 {
		t.Errorf("status %q, %d matches; want its own needs_review payment", txn.Status, len(s.matched))
	}
}

// A match whose alert can't be sent stands: the event is done and isn't retried.
func TestMatchAlertFails(t *testing.T) {
	var buf bytes.Buffer
	s := newMemStore()
	s.match = uuid.New()
	id := s.addEvent("pending")
	alerts := &fakeAlerts{err: errBoom}
	h := &Handler{Store: s, Extractor: &fake.Extractor{Result: validExtraction()}, Alerts: alerts, Log: slog.New(slog.NewJSONHandler(&buf, nil))}

	wantFailed(t, handle(t, h, sqsEvent(t, id)))
	if len(s.txns) != 0 || len(s.matched) != 1 || s.status(id) != "done" || s.links[id] != s.match || len(alerts.sent) != 1 {
		t.Errorf("%d matches, status %q, %d alerts", len(s.matched), s.status(id), len(alerts.sent))
	}
	for _, want := range []string{"match alert failed", id.String(), s.match.String()} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("logs don't contain %q", want)
		}
	}
}

func TestMatchRetriesOnDatabaseErrors(t *testing.T) {
	for _, name := range []string{"LockUserPayments", "FindMatch", "AttachBankDetails", "InsertPaymentMatch", "InsertTransactionSource"} {
		s := newMemStore()
		s.match = uuid.New()
		s.fail[name] = errBoom
		id := s.addEvent("pending")
		h := newTestHandler(s, &fake.Extractor{Result: validExtraction()})
		wantFailed(t, handle(t, h, sqsEvent(t, id)), "msg-0")
		wantNoTxn(t, s)
		if s.status(id) != "failed" || len(sentAlerts(h)) != 0 {
			t.Errorf("%s: status %q, %d alerts", name, s.status(id), len(sentAlerts(h)))
		}
	}
}

func TestMatchNeverLogsText(t *testing.T) {
	var buf bytes.Buffer
	for _, fail := range []string{"", "FindMatch", "AttachBankDetails", "InsertPaymentMatch"} {
		s := newMemStore()
		s.match = uuid.New()
		if fail != "" {
			s.fail[fail] = errBoom
		}
		h := &Handler{Store: s, Extractor: &fake.Extractor{Result: needsReview()}, Alerts: &fakeAlerts{err: errBoom}, Log: slog.New(slog.NewJSONHandler(&buf, nil))}
		handle(t, h, sqsEvent(t, s.addEvent("pending")))
	}
	// Never print the logs: they may be the thing that leaked.
	for _, secret := range []string{"SIMPLYGO", "3907", "10.00", "1000", "Transport", "UOB", "confidence"} {
		if strings.Contains(buf.String(), secret) {
			t.Errorf("logs contain %q", secret)
		}
	}
	if !strings.Contains(buf.String(), `"outcome":"matched"`) {
		t.Error(`no "matched" outcome in the logs`)
	}
}
