package enrich

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
)

// testUserID owns every event and alias in these tests.
var testUserID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// errBoom is the error injected into the fakes.
var errBoom = errors.New("boom")

// ---------------------------------------------------------------------------------------
// In-memory store
// ---------------------------------------------------------------------------------------

// memEvent is one capture_events row: the columns GetCaptureEvent returns, plus last_error,
// which only the Mark* queries write.
type memEvent struct {
	row       db.GetCaptureEventRow // ID, UserID, Source, Payload, Status, Attempts, ReceivedAt
	lastError pgtype.Text
}

// aliasKey is merchant_aliases' unique key: (user_id, raw_name).
type aliasKey struct {
	userID  uuid.UUID
	rawName string
}

// memStore is a fake Postgres for the handler. It implements Store (the pool queries plus
// InTx) and TxQueries (the writes inside a transaction), and copies the SQL's behaviour
// closely enough that the handler can't tell the difference: the same WHERE conditions,
// ON CONFLICT DO NOTHING, and pgx.ErrNoRows when a :one query matches nothing.
//
// Tests set the fields up before calling Handle, then check them afterwards. Like
// fake.Extractor, it is not safe for concurrent use; Handle processes records one at a time.
type memStore struct {
	// Tables. Keep them as maps and slices of VALUES (not pointers), so InTx can snapshot
	// them with a shallow copy.
	events     map[uuid.UUID]memEvent                   // capture_events, by event ID
	categories []db.ListCategoriesRow                   // categories
	aliases    map[aliasKey]db.GetMerchantAliasRow      // merchant_aliases
	txns       map[uuid.UUID]db.InsertTransactionParams // transactions, by transaction ID
	links      map[uuid.UUID]uuid.UUID                  // transaction_sources: event ID -> transaction ID

	// fail makes one query return an error, keyed by method name: e.g.
	// fail["InsertTransaction"] = errBoom. Unset names succeed.
	fail map[string]error

	// lockStatus, when non-empty, is what LockCaptureEvent returns instead of the event's
	// real status. It simulates a second delivery finishing the event between the
	// handler's first status check and the lock (the race FOR UPDATE protects against).
	lockStatus string

	// failFor makes LockCaptureEvent fail for these event IDs only. fail is per method, so
	// it can't fail one record of a batch and not the others; this can.
	failFor map[uuid.UUID]bool

	// calls records every method called, in order, e.g. "GetCaptureEvent", "InTx",
	// "InsertTransaction". Tests use it to assert something did or didn't run.
	calls []string

	// match is the payment FindMatch finds; uuid.Nil finds none. matched holds what was stored.
	match   uuid.UUID
	matched []db.InsertPaymentMatchParams

	// committed and rolledBack count InTx outcomes.
	committed, rolledBack int
}

// The fakes must keep matching the interfaces; this fails to compile if handler.go changes one.
var (
	_ Store     = (*memStore)(nil)
	_ TxQueries = (*memStore)(nil)
	_ Alerter   = (*fakeAlerts)(nil)
)

// newMemStore returns an empty store with validInput's categories loaded.
func newMemStore() *memStore {
	categories := []db.ListCategoriesRow{}
	for _, category := range validInput().Categories {
		categories = append(categories, db.ListCategoriesRow{
			Name:        category.Name,
			Description: category.Description,
			Type:        category.Type,
		})
	}

	return &memStore{
		events:     map[uuid.UUID]memEvent{},
		categories: categories,
		aliases:    map[aliasKey]db.GetMerchantAliasRow{},
		txns:       map[uuid.UUID]db.InsertTransactionParams{},
		links:      map[uuid.UUID]uuid.UUID{},
		fail:       map[string]error{},
		failFor:    map[uuid.UUID]bool{},
	}
}

// addEvent inserts a capture event with validInput's source, payload and received time,
// owned by testUserID, in the given status ("pending", "done", ...). Returns its ID.
func (s *memStore) addEvent(status string) uuid.UUID {
	in := validInput()
	id := uuid.New()
	s.events[id] = memEvent{row: db.GetCaptureEventRow{
		ID:         id,
		UserID:     testUserID,
		Source:     in.Source,
		Payload:    []byte(in.Payload),
		Status:     status,
		ReceivedAt: in.ReceivedAt,
	}}
	return id
}

// hit records a call to name and returns the error the test set for it in s.fail (nil if
// none). Every method below starts with it.
func (s *memStore) hit(name string) error {
	s.calls = append(s.calls, name)
	return s.fail[name]
}

// called reports whether name appears in s.calls.
func (s *memStore) called(name string) bool {
	return slices.Contains(s.calls, name)
}

// status returns an event's current status, or "" if it doesn't exist.
func (s *memStore) status(id uuid.UUID) string {
	return s.events[id].row.Status
}

// --- Queries (the pool) ---

func (s *memStore) GetCaptureEvent(ctx context.Context, id uuid.UUID) (db.GetCaptureEventRow, error) {
	if err := s.hit("GetCaptureEvent"); err != nil {
		return db.GetCaptureEventRow{}, err
	}
	ev, ok := s.events[id]
	if !ok {
		return db.GetCaptureEventRow{}, pgx.ErrNoRows
	}
	return ev.row, nil
}

func (s *memStore) MarkEventProcessing(ctx context.Context, id uuid.UUID) (int32, error) {
	if err := s.hit("MarkEventProcessing"); err != nil {
		return 0, err
	}
	ev, ok := s.events[id]
	if !ok || !slices.Contains([]string{"pending", "processing", "failed"}, ev.row.Status) {
		return 0, pgx.ErrNoRows // the UPDATE ... RETURNING matched no row
	}
	ev.row.Status = "processing"
	ev.row.Attempts++
	s.events[id] = ev // ev is a copy: write it back
	return ev.row.Attempts, nil
}

func (s *memStore) ListCategories(ctx context.Context) ([]db.ListCategoriesRow, error) {
	if err := s.hit("ListCategories"); err != nil {
		return nil, err
	}
	return s.categories, nil
}

func (s *memStore) GetMerchantAlias(ctx context.Context, arg db.GetMerchantAliasParams) (db.GetMerchantAliasRow, error) {
	if err := s.hit("GetMerchantAlias"); err != nil {
		return db.GetMerchantAliasRow{}, err
	}
	// RawName is used exactly as passed: normalizing it is the handler's job.
	row, ok := s.aliases[aliasKey{arg.UserID, arg.RawName}]
	if !ok {
		return db.GetMerchantAliasRow{}, pgx.ErrNoRows
	}
	return row, nil
}

func (s *memStore) MarkEventFailed(ctx context.Context, arg db.MarkEventFailedParams) error {
	if err := s.hit("MarkEventFailed"); err != nil {
		return err
	}
	ev, ok := s.events[arg.ID]
	if !ok || ev.row.Status == "done" || ev.row.Status == "discarded" {
		return nil // WHERE ... AND status NOT IN ('done', 'discarded')
	}
	ev.row.Status = "failed"
	ev.lastError = arg.Error
	s.events[arg.ID] = ev
	return nil
}

// --- InTx ---

// InTx runs fn against the store itself and undoes its writes if fn returns an error,
// which is what a Postgres rollback does.
func (s *memStore) InTx(ctx context.Context, fn func(TxQueries) error) error {
	if err := s.hit("InTx"); err != nil {
		return err // BEGIN failed: fn never runs
	}

	// The maps hold values, so a shallow copy is a full snapshot.
	events, txns, links, aliases := maps.Clone(s.events), maps.Clone(s.txns), maps.Clone(s.links), maps.Clone(s.aliases)

	if err := fn(s); err != nil {
		s.events, s.txns, s.links, s.aliases = events, txns, links, aliases
		s.rolledBack++
		return err // unchanged: the handler checks errors.Is(err, errAlreadyDone)
	}
	s.committed++
	return nil
}

// --- TxQueries (inside the transaction) ---

func (s *memStore) LockCaptureEvent(ctx context.Context, id uuid.UUID) (string, error) {
	if err := s.hit("LockCaptureEvent"); err != nil {
		return "", err
	}
	if s.failFor[id] {
		return "", errors.New("lock failed")
	}
	ev, ok := s.events[id]
	if !ok {
		return "", pgx.ErrNoRows
	}
	if s.lockStatus != "" {
		return s.lockStatus, nil
	}
	return ev.row.Status, nil
}

func (s *memStore) InsertTransaction(ctx context.Context, arg db.InsertTransactionParams) (uuid.UUID, error) {
	if err := s.hit("InsertTransaction"); err != nil {
		return uuid.Nil, err
	}
	id := uuid.New()
	s.txns[id] = arg
	return id, nil
}

func (s *memStore) InsertTransactionSource(ctx context.Context, arg db.InsertTransactionSourceParams) (int64, error) {
	if err := s.hit("InsertTransactionSource"); err != nil {
		return 0, err
	}
	if _, ok := s.links[arg.CaptureEventID]; ok {
		return 0, nil // ON CONFLICT (capture_event_id) DO NOTHING
	}
	s.links[arg.CaptureEventID] = arg.TransactionID
	return 1, nil
}

func (s *memStore) UpsertMerchantAlias(ctx context.Context, arg db.UpsertMerchantAliasParams) error {
	if err := s.hit("UpsertMerchantAlias"); err != nil {
		return err
	}
	key := aliasKey{arg.UserID, arg.RawName}
	if _, ok := s.aliases[key]; ok {
		return nil // ON CONFLICT (user_id, raw_name) DO NOTHING
	}
	s.aliases[key] = db.GetMerchantAliasRow{Merchant: arg.Merchant, Category: arg.Category, Origin: "llm"}
	return nil
}

func (s *memStore) LockUserPayments(ctx context.Context, userID uuid.UUID) error {
	return s.hit("LockUserPayments")
}

func (s *memStore) FindMatch(ctx context.Context, arg db.FindMatchParams) (uuid.UUID, error) {
	if err := s.hit("FindMatch"); err != nil {
		return uuid.Nil, err
	}
	if s.match == uuid.Nil {
		return uuid.Nil, pgx.ErrNoRows
	}
	return s.match, nil
}

func (s *memStore) AttachBankDetails(ctx context.Context, arg db.AttachBankDetailsParams) error {
	return s.hit("AttachBankDetails")
}

func (s *memStore) InsertPaymentMatch(ctx context.Context, arg db.InsertPaymentMatchParams) error {
	if err := s.hit("InsertPaymentMatch"); err != nil {
		return err
	}
	s.matched = append(s.matched, arg)
	return nil
}

func (s *memStore) MarkEventDone(ctx context.Context, id uuid.UUID) error {
	if err := s.hit("MarkEventDone"); err != nil {
		return err
	}
	ev := s.events[id]
	ev.row.Status = "done"
	ev.lastError = pgtype.Text{}
	s.events[id] = ev
	return nil
}

func (s *memStore) MarkEventDiscarded(ctx context.Context, arg db.MarkEventDiscardedParams) error {
	if err := s.hit("MarkEventDiscarded"); err != nil {
		return err
	}
	ev := s.events[arg.ID]
	ev.row.Status = "discarded"
	ev.lastError = arg.Error
	s.events[arg.ID] = ev
	return nil
}

// ---------------------------------------------------------------------------------------
// Fake review-alerts queue
// ---------------------------------------------------------------------------------------

// fakeAlerts records every review alert sent. If err is set, every send fails with it (the
// call is still recorded).
type fakeAlerts struct {
	sent []queue.ReviewAlert
	err  error
}

func (f *fakeAlerts) SendReviewAlert(ctx context.Context, userID, txnID uuid.UUID) error {
	f.sent = append(f.sent, queue.ReviewAlert{UserID: userID, TransactionID: txnID})
	return f.err
}

func (f *fakeAlerts) SendMatchAlert(ctx context.Context, userID, txnID, eventID uuid.UUID) error {
	f.sent = append(f.sent, queue.ReviewAlert{UserID: userID, TransactionID: txnID, MatchedEvent: &eventID})
	return f.err
}

// ---------------------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------------------

// newTestHandler wires a Handler to the fakes, with a logger that throws output away. Tests
// that check alerts read them from h.Alerts.(*fakeAlerts).
func newTestHandler(s *memStore, fx *fake.Extractor) *Handler {
	return &Handler{Store: s, Extractor: fx, Alerts: &fakeAlerts{}, Log: slog.New(slog.DiscardHandler)}
}

// sentAlerts returns the alerts h sent. h must come from newTestHandler.
func sentAlerts(h *Handler) []queue.ReviewAlert {
	return h.Alerts.(*fakeAlerts).sent
}

// needsReview is an extraction that validates with a problem (low confidence), so its
// transaction is written as needs_review.
func needsReview() llm.Extraction {
	return withExtraction(func(ex *llm.Extraction) { ex.Confidence = 0.3 })
}

// sqsEvent builds a batch with one record per event ID. Record i gets MessageId "msg-i", so
// tests can name which records should come back as failures.
func sqsEvent(t *testing.T, ids ...uuid.UUID) events.SQSEvent {
	t.Helper()
	var records []events.SQSMessage
	for i, id := range ids {
		body, err := json.Marshal(queue.EventMessage{EventID: id}) // the encoding ingest uses
		if err != nil {
			t.Fatalf("marshal message: %v", err)
		}
		records = append(records, events.SQSMessage{MessageId: fmt.Sprintf("msg-%d", i), Body: string(body)})
	}
	return events.SQSEvent{Records: records}
}

// rawEvent builds a one-record batch with the given body, for malformed messages.
func rawEvent(body string) events.SQSEvent {
	return events.SQSEvent{Records: []events.SQSMessage{{MessageId: "msg-0", Body: body}}}
}

// handle runs h on batch with a background context and fails the test if Handle returns an
// error: it never should, since that would retry the whole batch.
func handle(t *testing.T, h *Handler, batch events.SQSEvent) events.SQSEventResponse {
	t.Helper()
	return handleCtx(t, context.Background(), h, batch)
}

func handleCtx(t *testing.T, ctx context.Context, h *Handler, batch events.SQSEvent) events.SQSEventResponse {
	t.Helper()
	resp, err := h.Handle(ctx, batch)
	if err != nil {
		t.Fatalf("Handle returned error %v; it must report failures per record instead", err)
	}
	return resp
}

// failedIDs returns the MessageIds in resp.BatchItemFailures, in order. A nil result means
// every record was acknowledged.
func failedIDs(resp events.SQSEventResponse) []string {
	var ids []string
	for _, f := range resp.BatchItemFailures {
		ids = append(ids, f.ItemIdentifier)
	}
	return ids
}

// wantFailed checks that exactly the given MessageIds were reported as failures.
func wantFailed(t *testing.T, resp events.SQSEventResponse, want ...string) {
	t.Helper()
	if got := failedIDs(resp); !slices.Equal(got, want) {
		t.Errorf("BatchItemFailures = %v, want %v", got, want)
	}
}

// onlyTxn returns the one transaction in s, failing the test if there are zero or several.
func onlyTxn(t *testing.T, s *memStore) (uuid.UUID, db.InsertTransactionParams) {
	t.Helper()
	if len(s.txns) != 1 {
		t.Fatalf("transactions = %d, want 1", len(s.txns))
	}
	for id, txn := range s.txns {
		return id, txn
	}
	panic("unreachable")
}

// wantNoTxn checks that nothing was written to transactions or transaction_sources.
func wantNoTxn(t *testing.T, s *memStore) {
	t.Helper()
	if len(s.txns) != 0 || len(s.links) != 0 {
		t.Errorf("transactions = %d, links = %d, want none", len(s.txns), len(s.links))
	}
}

// withExtraction returns validExtraction with change applied.
func withExtraction(change func(*llm.Extraction)) llm.Extraction {
	ex := validExtraction()
	if change != nil {
		change(&ex)
	}
	return ex
}

// textValue shows a pgtype.Text in failure messages: its string, or NULL.
func textValue(v pgtype.Text) string {
	if !v.Valid {
		return "NULL"
	}
	return fmt.Sprintf("%q", v.String)
}

// ---------------------------------------------------------------------------------------
// Pure helpers in alias.go
// ---------------------------------------------------------------------------------------

func TestShouldRemember(t *testing.T) {
	clean := func(change func(*Outcome)) Outcome {
		out := Validate(validExtraction(), validInput())
		if change != nil {
			change(&out)
		}
		return out
	}

	cases := []struct {
		name       string
		out        Outcome
		aliasFound bool
		want       bool
	}{
		{"clean first sighting", clean(nil), false, true},
		{"alias already exists", clean(nil), true, false},
		{"has a problem", clean(func(o *Outcome) { o.Problems = []string{"low confidence"} }), false, false},
		{"no raw merchant", clean(func(o *Outcome) { o.Txn.MerchantRaw = nil }), false, false},
		{"empty raw merchant", clean(func(o *Outcome) { o.Txn.MerchantRaw = new("") }), false, false},
		{"no merchant", clean(func(o *Outcome) { o.Txn.Merchant = nil }), false, false},
		{"no category", clean(func(o *Outcome) { o.Txn.Category = nil }), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRemember(tc.out, tc.aliasFound); got != tc.want {
				t.Errorf("shouldRemember = %v, want %v", got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// Handle: one record, end to end
// ---------------------------------------------------------------------------------------

func TestHandleWritesTransaction(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	fx := &fake.Extractor{Result: validExtraction()}

	resp := handle(t, newTestHandler(s, fx), sqsEvent(t, id))
	wantFailed(t, resp)

	// The LLM input came from the database row, not the SQS body.
	in := validInput()
	if len(fx.Inputs) != 1 {
		t.Fatalf("extractor calls = %d, want 1", len(fx.Inputs))
	}
	if got := fx.Inputs[0]; got.Payload != in.Payload || got.Source != in.Source || !got.ReceivedAt.Equal(in.ReceivedAt) {
		t.Errorf("extractor input does not match the stored event")
	}
	if got := len(fx.Inputs[0].Categories); got != len(in.Categories) {
		t.Errorf("extractor got %d categories, want %d", got, len(in.Categories))
	}

	txnID, txn := onlyTxn(t, s)
	checks := []struct {
		field     string
		got, want any
	}{
		{"UserID", txn.UserID, testUserID},
		{"Status", txn.Status, "provisional"},
		{"Notes", textValue(txn.Notes), "NULL"},
		{"AmountCents", txn.AmountCents, int64(1000)},
		{"Currency", txn.Currency, "SGD"},
		{"Direction", txn.Direction, llm.DirectionOutflow},
		{"MerchantRaw", textValue(txn.MerchantRaw), `"SIMPLYGO APP"`},
		{"Merchant", textValue(txn.Merchant), `"SIMPLYGO"`},
		{"Category", textValue(txn.Category), `"Transport"`},
		{"LlmCategory", textValue(txn.LlmCategory), `"Transport"`},
		{"Card", textValue(txn.Card), `"3907"`},
		{"OccurredAt", txn.OccurredAt.Equal(in.ReceivedAt), true},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.field, c.got, c.want)
		}
	}
	if !txn.Confidence.Valid || math.Abs(float64(txn.Confidence.Float32)-0.9) > 1e-6 {
		t.Errorf("Confidence = %+v, want 0.9", txn.Confidence)
	}

	if s.links[id] != txnID {
		t.Errorf("event linked to %v, want %v", s.links[id], txnID)
	}
	ev := s.events[id]
	if ev.row.Status != "done" || ev.row.Attempts != 1 || ev.lastError.Valid {
		t.Errorf("event status %q, attempts %d, last_error %s; want done, 1, NULL",
			ev.row.Status, ev.row.Attempts, textValue(ev.lastError))
	}
	if s.committed != 1 || s.rolledBack != 0 {
		t.Errorf("committed %d, rolled back %d; want 1, 0", s.committed, s.rolledBack)
	}
}

func TestHandleNeedsReview(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	fx := &fake.Extractor{Result: withExtraction(func(ex *llm.Extraction) { ex.Confidence = 0.3 })}

	resp := handle(t, newTestHandler(s, fx), sqsEvent(t, id))
	wantFailed(t, resp)

	_, txn := onlyTxn(t, s)
	if txn.Status != "needs_review" {
		t.Errorf("Status = %q, want needs_review", txn.Status)
	}
	if !txn.Notes.Valid || !strings.Contains(txn.Notes.String, "low confidence") {
		t.Errorf("Notes = %s, want it to contain \"low confidence\"", textValue(txn.Notes))
	}
	if got := s.status(id); got != "done" {
		t.Errorf("event status = %q, want done", got)
	}
	if s.called("UpsertMerchantAlias") {
		t.Error("remembered an alias from a result that needs review")
	}
}

func TestHandleDiscards(t *testing.T) {
	for _, kind := range []string{llm.KindDeclined, llm.KindOther} {
		t.Run(kind, func(t *testing.T) {
			s := newMemStore()
			id := s.addEvent("pending")
			fx := &fake.Extractor{Result: withExtraction(func(ex *llm.Extraction) { ex.Kind = kind })}

			resp := handle(t, newTestHandler(s, fx), sqsEvent(t, id))
			wantFailed(t, resp)
			wantNoTxn(t, s)

			ev := s.events[id]
			if want := "kind " + kind; ev.row.Status != "discarded" || ev.lastError.String != want {
				t.Errorf("event status %q, last_error %s; want discarded, %q",
					ev.row.Status, textValue(ev.lastError), want)
			}
			if s.called("GetMerchantAlias") {
				t.Error("looked up an alias for a discarded event")
			}
			if s.committed != 1 {
				t.Errorf("committed = %d, want 1", s.committed)
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// Handle: records that are acknowledged without writing anything
// ---------------------------------------------------------------------------------------

func TestHandleAcknowledges(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID)
		// wantLLM is whether the extractor should have been called.
		wantLLM bool
		check   func(t *testing.T, s *memStore, id uuid.UUID)
	}{
		{
			name: "already done",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				id := s.addEvent("done")
				return sqsEvent(t, id), id
			},
			check: func(t *testing.T, s *memStore, id uuid.UUID) {
				if s.events[id].row.Attempts != 0 {
					t.Error("attempts changed for a finished event")
				}
			},
		},
		{
			name: "already discarded",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				id := s.addEvent("discarded")
				return sqsEvent(t, id), id
			},
			check: func(t *testing.T, s *memStore, id uuid.UUID) {
				if got := s.status(id); got != "discarded" {
					t.Errorf("status = %q, want discarded", got)
				}
			},
		},
		{
			name: "event not found",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				id := uuid.New() // never added
				return sqsEvent(t, id), id
			},
		},
		{
			name: "bad JSON body",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				return rawEvent("not json"), uuid.Nil
			},
			check: func(t *testing.T, s *memStore, _ uuid.UUID) {
				if s.called("GetCaptureEvent") {
					t.Error("queried the database for an unreadable message")
				}
			},
		},
		{
			name: "nil event ID",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				return rawEvent(`{"event_id":"00000000-0000-0000-0000-000000000000"}`), uuid.Nil
			},
			check: func(t *testing.T, s *memStore, _ uuid.UUID) {
				if s.called("GetCaptureEvent") {
					t.Error("queried the database for the nil event ID")
				}
			},
		},
		{
			name: "missing event ID",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				return rawEvent(`{}`), uuid.Nil
			},
			check: func(t *testing.T, s *memStore, _ uuid.UUID) {
				if s.called("GetCaptureEvent") {
					t.Error("queried the database for a message with no event ID")
				}
			},
		},
		{
			name: "lost the race at the lock",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				id := s.addEvent("processing")
				s.lockStatus = "done" // another delivery finished it during the LLM call
				return sqsEvent(t, id), id
			},
			wantLLM: true,
			check: func(t *testing.T, s *memStore, id uuid.UUID) {
				if s.rolledBack != 1 {
					t.Errorf("rolled back = %d, want 1", s.rolledBack)
				}
				if s.called("MarkEventFailed") {
					t.Error("marked failed, but errAlreadyDone is success")
				}
			},
		},
		{
			name: "already linked",
			setup: func(t *testing.T, s *memStore) (events.SQSEvent, uuid.UUID) {
				id := s.addEvent("pending")
				s.links[id] = uuid.New() // left over from an earlier run
				return sqsEvent(t, id), id
			},
			wantLLM: true,
			check: func(t *testing.T, s *memStore, id uuid.UUID) {
				if !s.called("InsertTransaction") {
					t.Fatal("never reached the insert, so the link check wasn't exercised")
				}
				if s.rolledBack != 1 {
					t.Errorf("rolled back = %d, want 1", s.rolledBack)
				}
				if got := s.status(id); got == "failed" {
					t.Error("marked failed, but an existing link is success")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			fx := &fake.Extractor{Result: validExtraction()}
			batch, id := tc.setup(t, s)
			preLinks := len(s.links)

			resp := handle(t, newTestHandler(s, fx), batch)
			wantFailed(t, resp) // acknowledged: SQS deletes it

			if len(s.txns) != 0 || len(s.links) != preLinks {
				t.Errorf("transactions = %d, links = %d; want 0, %d", len(s.txns), len(s.links), preLinks)
			}
			if called := len(fx.Inputs) > 0; called != tc.wantLLM {
				t.Errorf("extractor called = %v, want %v", called, tc.wantLLM)
			}
			if tc.check != nil {
				tc.check(t, s, id)
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// Handle: records that fail and are retried
// ---------------------------------------------------------------------------------------

func TestHandleRetries(t *testing.T) {
	cases := []struct {
		name           string
		failOn         string // memStore method to fail; "" means the extractor fails
		wantStatus     string
		wantRolledBack int
	}{
		{"extractor fails", "", "failed", 0},
		{"alias lookup fails", "GetMerchantAlias", "failed", 0},
		{"begin fails", "InTx", "failed", 0},
		{"lock fails", "LockCaptureEvent", "failed", 1},
		{"insert fails", "InsertTransaction", "failed", 1},
		// A real error from the link must never be mistaken for "already linked".
		{"link fails", "InsertTransactionSource", "failed", 1},
		{"alias upsert fails", "UpsertMerchantAlias", "failed", 1},
		{"mark done fails", "MarkEventDone", "failed", 1},
		// These fail before anything is marked, so the event is untouched.
		{"get event fails", "GetCaptureEvent", "pending", 0},
		{"mark processing fails", "MarkEventProcessing", "pending", 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			id := s.addEvent("pending")
			fx := &fake.Extractor{Result: validExtraction()} // clean, so every step runs
			if tc.failOn == "" {
				fx.Err = errBoom
			} else {
				s.fail[tc.failOn] = errBoom
			}

			resp := handle(t, newTestHandler(s, fx), sqsEvent(t, id))
			wantFailed(t, resp, "msg-0")
			wantNoTxn(t, s)
			if len(s.aliases) != 0 {
				t.Errorf("aliases = %d, want 0", len(s.aliases))
			}

			ev := s.events[id]
			if ev.row.Status != tc.wantStatus {
				t.Errorf("event status = %q, want %q", ev.row.Status, tc.wantStatus)
			}
			if tc.wantStatus == "failed" && !ev.lastError.Valid {
				t.Error("last_error not set on a failed event")
			}
			if s.rolledBack != tc.wantRolledBack {
				t.Errorf("rolled back = %d, want %d", s.rolledBack, tc.wantRolledBack)
			}
		})
	}
}

func TestHandleMarkFailedErrorIsSwallowed(t *testing.T) {
	s := newMemStore()
	a, b := s.addEvent("pending"), s.addEvent("pending")
	s.fail["InsertTransaction"] = errBoom
	s.fail["MarkEventFailed"] = errBoom
	fx := &fake.Extractor{Result: validExtraction()}

	resp := handle(t, newTestHandler(s, fx), sqsEvent(t, a, b))

	// markFailed is best effort: both records are still reported, and the loop carried on.
	wantFailed(t, resp, "msg-0", "msg-1")
	if len(fx.Inputs) != 2 {
		t.Errorf("extractor calls = %d, want 2", len(fx.Inputs))
	}
}

// ---------------------------------------------------------------------------------------
// Handle: the batch as a whole
// ---------------------------------------------------------------------------------------

func TestHandlePartialBatch(t *testing.T) {
	t.Run("one record fails", func(t *testing.T) {
		s := newMemStore()
		a, b, c := s.addEvent("pending"), s.addEvent("pending"), s.addEvent("pending")
		s.failFor[b] = true
		fx := &fake.Extractor{Result: validExtraction()}

		resp := handle(t, newTestHandler(s, fx), sqsEvent(t, a, b, c))

		// Only the failure: reporting a success would make SQS redeliver it.
		wantFailed(t, resp, "msg-1")
		if len(s.txns) != 2 {
			t.Errorf("transactions = %d, want 2", len(s.txns))
		}
		for id, want := range map[uuid.UUID]string{a: "done", b: "failed", c: "done"} {
			if got := s.status(id); got != want {
				t.Errorf("event %v status = %q, want %q", id, got, want)
			}
		}
		if len(fx.Inputs) != 3 {
			t.Errorf("extractor calls = %d, want 3 (one failure must not stop the batch)", len(fx.Inputs))
		}
	})

	t.Run("one bad message", func(t *testing.T) {
		s := newMemStore()
		a, c := s.addEvent("pending"), s.addEvent("pending")
		batch := sqsEvent(t, a, uuid.Nil, c)
		batch.Records[1].Body = "not json"
		fx := &fake.Extractor{Result: validExtraction()}

		resp := handle(t, newTestHandler(s, fx), batch)

		wantFailed(t, resp) // a bad message is acknowledged, not retried
		if s.status(a) != "done" || s.status(c) != "done" {
			t.Errorf("statuses %q, %q; want done, done", s.status(a), s.status(c))
		}
	})
}

func TestHandleCategoriesUnavailable(t *testing.T) {
	cases := []struct {
		name  string
		setup func(s *memStore)
	}{
		{"query fails", func(s *memStore) { s.fail["ListCategories"] = errBoom }},
		{"table empty", func(s *memStore) { s.categories = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			a, b := s.addEvent("pending"), s.addEvent("pending")
			tc.setup(s)
			fx := &fake.Extractor{Result: validExtraction()}

			resp := handle(t, newTestHandler(s, fx), sqsEvent(t, a, b))

			wantFailed(t, resp, "msg-0", "msg-1")
			if len(fx.Inputs) != 0 {
				t.Errorf("extractor calls = %d, want 0", len(fx.Inputs))
			}
			if s.called("GetCaptureEvent") {
				t.Error("processed records without categories")
			}
			if s.status(a) != "pending" || s.status(b) != "pending" {
				t.Errorf("statuses %q, %q; want pending, pending", s.status(a), s.status(b))
			}
		})
	}
}

func TestHandleDeadlineGuard(t *testing.T) {
	cases := []struct {
		name       string
		timeout    time.Duration // 0 means no deadline at all
		wantFailed []string
	}{
		{"under the guard", deadlineGuard - time.Second, []string{"msg-0", "msg-1", "msg-2"}},
		{"plenty of time", time.Minute, nil},
		{"no deadline", 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}
			s := newMemStore()
			ids := []uuid.UUID{s.addEvent("pending"), s.addEvent("pending"), s.addEvent("pending")}
			fx := &fake.Extractor{Result: validExtraction()}

			resp := handleCtx(t, ctx, newTestHandler(s, fx), sqsEvent(t, ids...))
			wantFailed(t, resp, tc.wantFailed...)

			if tc.wantFailed == nil {
				if len(s.txns) != 3 {
					t.Errorf("transactions = %d, want 3", len(s.txns))
				}
				return
			}
			// Deferred records are untouched, so they don't use up a retry.
			if len(fx.Inputs) != 0 {
				t.Errorf("extractor calls = %d, want 0", len(fx.Inputs))
			}
			for _, id := range ids {
				if ev := s.events[id]; ev.row.Status != "pending" || ev.row.Attempts != 0 {
					t.Errorf("event status %q, attempts %d; want pending, 0", ev.row.Status, ev.row.Attempts)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// Handle: merchant aliases
// ---------------------------------------------------------------------------------------

func TestHandleAppliesAlias(t *testing.T) {
	userAlias := &db.GetMerchantAliasRow{Merchant: "SimplyGo", Category: "Food", Origin: "user"}
	llmAlias := &db.GetMerchantAliasRow{Merchant: "SimplyGo", Category: "Food", Origin: "llm"}

	cases := []struct {
		name         string
		alias        *db.GetMerchantAliasRow // stored under the normalized "SIMPLYGO APP"
		change       func(*llm.Extraction)
		wantStatus   string
		wantNotes    []string // each must appear in notes
		wantNotNotes []string // none may appear in notes
	}{
		{
			name:       "user alias replaces the model's answer",
			alias:      userAlias,
			wantStatus: "provisional",
		},
		{
			name:         "user alias clears no category",
			alias:        userAlias,
			change:       func(ex *llm.Extraction) { ex.Category = nil },
			wantStatus:   "provisional",
			wantNotNotes: []string{"no category"},
		},
		{
			name:       "user alias clears unknown category",
			alias:      userAlias,
			change:     func(ex *llm.Extraction) { ex.Category = new("Nonsense") },
			wantStatus: "provisional",
		},
		{
			name:       "user alias clears the transfer problem",
			alias:      userAlias,
			change:     func(ex *llm.Extraction) { ex.Kind = llm.KindTransfer },
			wantStatus: "provisional",
		},
		{
			// The alias answers what the payee is, not whether the message was read right:
			// a card that isn't in the message still needs review.
			name:  "user alias keeps other problems",
			alias: userAlias,
			change: func(ex *llm.Extraction) {
				ex.Category = nil
				ex.Confidence = 0.3
				ex.Card = new("9999")
			},
			wantStatus:   "needs_review",
			wantNotes:    []string{"card not in message"},
			wantNotNotes: []string{"no category", lowConfidence},
		},
		{
			// Row 18: the model was right about MyActiveSG and COS, but said 0.60.
			name:         "user alias clears low confidence",
			alias:        userAlias,
			change:       func(ex *llm.Extraction) { ex.Confidence = 0.6 },
			wantStatus:   "provisional",
			wantNotNotes: []string{lowConfidence},
		},
		{
			// Only your answer removes the doubt, not an earlier guess by the model.
			name:       "llm alias keeps low confidence",
			alias:      llmAlias,
			change:     func(ex *llm.Extraction) { ex.Confidence = 0.6 },
			wantStatus: "needs_review",
			wantNotes:  []string{lowConfidence},
		},
		{
			name:       "llm alias clears nothing",
			alias:      llmAlias,
			change:     func(ex *llm.Extraction) { ex.Category = nil },
			wantStatus: "needs_review",
			wantNotes:  []string{"no category"},
		},
		{
			// The alias is still found, so the lookup normalized the name first. (The messy
			// name isn't in the message, which is a separate problem.)
			name:       "lookup uses the normalized name",
			alias:      userAlias,
			change:     func(ex *llm.Extraction) { ex.MerchantRaw = new("simplygo  app") },
			wantStatus: "needs_review",
			wantNotes:  []string{"merchant not in message"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			s.aliases[aliasKey{testUserID, "SIMPLYGO APP"}] = *tc.alias
			id := s.addEvent("pending")
			fx := &fake.Extractor{Result: withExtraction(tc.change)}

			resp := handle(t, newTestHandler(s, fx), sqsEvent(t, id))
			wantFailed(t, resp)

			_, txn := onlyTxn(t, s)
			if got := textValue(txn.Merchant); got != `"SimplyGo"` {
				t.Errorf("Merchant = %s, want the alias's \"SimplyGo\"", got)
			}
			if got := textValue(txn.Category); got != `"Food"` {
				t.Errorf("Category = %s, want the alias's \"Food\"", got)
			}
			// The alias never reaches llm_category: it keeps the model's answer, so an alias
			// override shows up as llm_category != category. NULL when the model gave no
			// category or one that isn't listed (the column is a foreign key).
			wantLLM := "NULL"
			if c := withExtraction(tc.change).Category; c != nil &&
				slices.ContainsFunc(validInput().Categories, func(k llm.Category) bool { return k.Name == *c }) {
				wantLLM = fmt.Sprintf("%q", *c)
			}
			if got := textValue(txn.LlmCategory); got != wantLLM {
				t.Errorf("LlmCategory = %s, want the model's %s", got, wantLLM)
			}
			if txn.Status != tc.wantStatus {
				t.Errorf("Status = %q, want %q (notes %s)", txn.Status, tc.wantStatus, textValue(txn.Notes))
			}
			if tc.wantStatus == "provisional" && txn.Notes.Valid {
				t.Errorf("Notes = %s, want NULL", textValue(txn.Notes))
			}
			for _, n := range tc.wantNotes {
				if !strings.Contains(txn.Notes.String, n) {
					t.Errorf("Notes = %s, want it to contain %q", textValue(txn.Notes), n)
				}
			}
			for _, n := range tc.wantNotNotes {
				if strings.Contains(txn.Notes.String, n) {
					t.Errorf("Notes = %s, want no %q", textValue(txn.Notes), n)
				}
			}
			// Clearing a problem never drops the model's number: evals and the calibration
			// check (design.md row 25) read it.
			if want := float32(withExtraction(tc.change).Confidence); !txn.Confidence.Valid || txn.Confidence.Float32 != want {
				t.Errorf("Confidence = %v, want the model's %v", txn.Confidence, want)
			}
			if s.called("UpsertMerchantAlias") {
				t.Error("tried to remember an alias when one already exists")
			}
		})
	}
}

func TestHandleRemembersAlias(t *testing.T) {
	key := aliasKey{testUserID, "SIMPLYGO APP"}

	t.Run("clean first sighting", func(t *testing.T) {
		s := newMemStore()
		id := s.addEvent("pending")
		fx := &fake.Extractor{Result: validExtraction()}

		handle(t, newTestHandler(s, fx), sqsEvent(t, id))

		want := db.GetMerchantAliasRow{Merchant: "SIMPLYGO", Category: "Transport", Origin: "llm"}
		if got, ok := s.aliases[key]; !ok || got != want {
			t.Errorf("alias = %+v (found %v), want %+v", got, ok, want)
		}
	})

	notRemembered := []struct {
		name   string
		change func(*llm.Extraction)
		fail   string
	}{
		{name: "has a problem", change: func(ex *llm.Extraction) { ex.Confidence = 0.3 }},
		{name: "transfer", change: func(ex *llm.Extraction) { ex.Kind = llm.KindTransfer }},
		{name: "no merchant", change: func(ex *llm.Extraction) { ex.MerchantRaw = nil }},
		// The upsert ran inside the transaction, so the rollback removes it too.
		{name: "rolled back", fail: "MarkEventDone"},
	}
	for _, tc := range notRemembered {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			id := s.addEvent("pending")
			if tc.fail != "" {
				s.fail[tc.fail] = errBoom
			}
			fx := &fake.Extractor{Result: withExtraction(tc.change)}

			handle(t, newTestHandler(s, fx), sqsEvent(t, id))

			if len(s.aliases) != 0 {
				t.Errorf("aliases = %v, want none", s.aliases)
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// Logging rule
// ---------------------------------------------------------------------------------------

func TestHandleNeverLogsMessageContent(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))

	// A happy path, a needs_review result, and an insert failure, so info and error logs
	// both go into the buffer.
	var ids []uuid.UUID
	runs := []struct {
		change func(*llm.Extraction)
		fail   string
	}{
		{},
		{change: func(ex *llm.Extraction) { ex.Confidence = 0.3 }},
		{fail: "InsertTransaction"},
	}
	for _, r := range runs {
		s := newMemStore()
		id := s.addEvent("pending")
		ids = append(ids, id)
		if r.fail != "" {
			s.fail[r.fail] = errBoom
		}
		h := &Handler{Store: s, Extractor: &fake.Extractor{Result: withExtraction(r.change)}, Alerts: &fakeAlerts{}, Log: log}
		handle(t, h, sqsEvent(t, id))
	}

	logs := buf.String()
	// Never print logs in the failure: they may be the thing that leaked.
	for _, secret := range []string{"SIMPLYGO", "3907", "10.00", "Transport", "UOB", "Fraud Hotline"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q from the message or extraction", secret)
		}
	}
	// And logging still happens, so this test can't pass by logging nothing.
	if !strings.Contains(logs, `"msg":"enriched"`) {
		t.Error("no \"enriched\" log line")
	}
	for _, id := range ids {
		if !strings.Contains(logs, id.String()) {
			t.Errorf("event %v not in the logs", id)
		}
	}
}

// ---------------------------------------------------------------------------------------
// Handle: review alerts (design.md row 22)
// ---------------------------------------------------------------------------------------

func TestAlertSentForNeedsReview(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	h := newTestHandler(s, &fake.Extractor{Result: needsReview()})

	resp := handle(t, h, sqsEvent(t, id))
	wantFailed(t, resp)

	txnID, txn := onlyTxn(t, s)
	if txn.Status != "needs_review" {
		t.Fatalf("Status = %q, want needs_review (the test setup is wrong)", txn.Status)
	}
	want := []queue.ReviewAlert{{UserID: testUserID, TransactionID: txnID}}
	if got := sentAlerts(h); !slices.Equal(got, want) {
		t.Errorf("alerts = %v, want %v", got, want)
	}
}

func TestNoAlertForProvisional(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	h := newTestHandler(s, &fake.Extractor{Result: validExtraction()})

	handle(t, h, sqsEvent(t, id))

	if _, txn := onlyTxn(t, s); txn.Status != "provisional" {
		t.Fatalf("Status = %q, want provisional (the test setup is wrong)", txn.Status)
	}
	if got := sentAlerts(h); len(got) != 0 {
		t.Errorf("alerts = %v, want none for a provisional transaction", got)
	}
}

func TestNoAlertWhenDiscarded(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	fx := &fake.Extractor{Result: withExtraction(func(ex *llm.Extraction) {
		ex.Kind = llm.KindDeclined
		ex.Confidence = 0.3 // would be needs_review if it were written
	})}
	h := newTestHandler(s, fx)

	handle(t, h, sqsEvent(t, id))

	if got := s.status(id); got != "discarded" {
		t.Fatalf("event status = %q, want discarded (the test setup is wrong)", got)
	}
	if got := sentAlerts(h); len(got) != 0 {
		t.Errorf("alerts = %v, want none for a discarded event", got)
	}
}

// A redelivered event must not alert twice. Each case has a needs_review extraction, so only
// the "already done" handling stops the alert.
func TestNoAlertWhenAlreadyDone(t *testing.T) {
	cases := []struct {
		name  string
		setup func(s *memStore) uuid.UUID
	}{
		{"done before the first check", func(s *memStore) uuid.UUID {
			return s.addEvent("done")
		}},
		{"done at the lock", func(s *memStore) uuid.UUID {
			s.lockStatus = "done"
			return s.addEvent("processing")
		}},
		{"already linked", func(s *memStore) uuid.UUID {
			id := s.addEvent("pending")
			s.links[id] = uuid.New()
			return id
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newMemStore()
			id := tc.setup(s)
			h := newTestHandler(s, &fake.Extractor{Result: needsReview()})

			resp := handle(t, h, sqsEvent(t, id))
			wantFailed(t, resp)

			if got := sentAlerts(h); len(got) != 0 {
				t.Errorf("alerts = %v, want none for an event that was already done", got)
			}
		})
	}
}

// A rolled-back transaction must not alert: the row it would point to doesn't exist.
func TestNoAlertWhenTxFails(t *testing.T) {
	s := newMemStore()
	id := s.addEvent("pending")
	s.fail["MarkEventDone"] = errBoom // the last write: everything before it succeeded
	h := newTestHandler(s, &fake.Extractor{Result: needsReview()})

	resp := handle(t, h, sqsEvent(t, id))
	wantFailed(t, resp, "msg-0")
	wantNoTxn(t, s)

	if got := sentAlerts(h); len(got) != 0 {
		t.Errorf("alerts = %v, want none after a rollback", got)
	}
}

// A failed send is logged and ignored: the record is still acknowledged and the event done.
func TestAlertFailureIgnored(t *testing.T) {
	var buf bytes.Buffer
	s := newMemStore()
	id := s.addEvent("pending")
	alerts := &fakeAlerts{err: errBoom}
	h := &Handler{
		Store:     s,
		Extractor: &fake.Extractor{Result: needsReview()},
		Alerts:    alerts,
		Log:       slog.New(slog.NewJSONHandler(&buf, nil)),
	}

	resp := handle(t, h, sqsEvent(t, id))
	wantFailed(t, resp) // never retried because of the alert

	txnID, _ := onlyTxn(t, s)
	if len(alerts.sent) != 1 {
		t.Errorf("alert sends = %d, want 1", len(alerts.sent))
	}
	if got := s.status(id); got != "done" {
		t.Errorf("event status = %q, want done", got)
	}

	logs := buf.String()
	if !strings.Contains(logs, "review alert failed") {
		t.Error(`no "review alert failed" log line`)
	}
	for _, want := range []string{id.String(), txnID.String()} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs do not name %v", want)
		}
	}
	// Never print logs in the failure: they may be the thing that leaked.
	for _, secret := range []string{"SIMPLYGO", "3907", "10.00", "Transport", "UOB", "Fraud Hotline"} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs contain %q from the message or extraction", secret)
		}
	}
}
