package sweeper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// fixedNow is the time every test runs at, so the cutoff is predictable.
var fixedNow = time.Date(2026, time.November, 28, 6, 0, 0, 0, time.UTC)

// ---------------------------------------------------------------------------------------
// Fakes
// ---------------------------------------------------------------------------------------

// fakeStore returns ids (or err) and records the params it was called with.
type fakeStore struct {
	ids []uuid.UUID
	err error

	// got is every params value passed in, in call order.
	got []db.ListStalePendingEventsParams
}

var _ Store = (*fakeStore)(nil)

func (s *fakeStore) ListStalePendingEvents(ctx context.Context, arg db.ListStalePendingEventsParams) ([]uuid.UUID, error) {
	s.got = append(s.got, arg)
	return s.ids, s.err
}

// fakeQueue records every ID sent, and fails the IDs in failFor.
type fakeQueue struct {
	failFor map[uuid.UUID]bool

	// sent is every ID that was sent successfully, in order.
	sent []uuid.UUID

	// attempts is every ID SendEvent was called with, including failures.
	attempts []uuid.UUID

	// onSend, if set, runs before each send. The mid-loop deadline case uses it to make
	// each send take some time.
	onSend func()
}

var _ Queue = (*fakeQueue)(nil)

func (q *fakeQueue) SendEvent(ctx context.Context, eventID uuid.UUID) error {
	q.attempts = append(q.attempts, eventID)
	if q.onSend != nil {
		q.onSend()
	}
	if q.failFor[eventID] {
		return errors.New("send failed")
	}
	q.sent = append(q.sent, eventID)
	return nil
}

// newTestHandler wires a Handler to the fakes, with fixedNow and a discarding logger.
func newTestHandler(s *fakeStore, q *fakeQueue) *Handler {
	return &Handler{
		Store: s,
		Queue: q,
		Log:   slog.New(slog.DiscardHandler),
		Now:   func() time.Time { return fixedNow },
	}
}

// ids returns n new random event IDs.
func ids(n int) []uuid.UUID {
	out := make([]uuid.UUID, 0, n)
	for range n {
		out = append(out, uuid.New())
	}
	return out
}

// wantErrText checks err is non-nil and its text contains want.
func wantErrText(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want one containing %q", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", err, want)
	}
}

// ---------------------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------------------

func TestHandleQueryParams(t *testing.T) {
	s, q := &fakeStore{}, &fakeQueue{}

	if err := newTestHandler(s, q).Handle(context.Background()); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	if len(s.got) != 1 {
		t.Fatalf("query calls = %d, want 1", len(s.got))
	}
	// These pin the 5-minute threshold and the cap: changing either by accident fails here.
	if want := fixedNow.Add(-staleAfter); !s.got[0].Cutoff.Equal(want) {
		t.Errorf("Cutoff = %v, want %v", s.got[0].Cutoff, want)
	}
	if s.got[0].MaxEvents != maxPerRun {
		t.Errorf("MaxEvents = %d, want %d", s.got[0].MaxEvents, maxPerRun)
	}
}

func TestHandleNothingStale(t *testing.T) {
	s, q := &fakeStore{}, &fakeQueue{}

	if err := newTestHandler(s, q).Handle(context.Background()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if len(q.attempts) != 0 {
		t.Errorf("sends = %d, want 0", len(q.attempts))
	}
}

func TestHandleSendsAll(t *testing.T) {
	s, q := &fakeStore{ids: ids(3)}, &fakeQueue{}

	if err := newTestHandler(s, q).Handle(context.Background()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	// Every one, once each, in the order the query returned them (oldest first).
	if !slices.Equal(q.sent, s.ids) {
		t.Errorf("sent %v, want %v", q.sent, s.ids)
	}
}

func TestHandleSendFailureContinues(t *testing.T) {
	stale := ids(3)
	s := &fakeStore{ids: stale}
	q := &fakeQueue{failFor: map[uuid.UUID]bool{stale[1]: true}}

	err := newTestHandler(s, q).Handle(context.Background())

	// An error, so the run counts in the Errors metric, with counts that add up.
	wantErrText(t, err, "2 sent, 1 failed, 0 skipped of 3")
	if !slices.Equal(q.attempts, stale) {
		t.Errorf("attempted %v, want all of %v (one failure must not stop the loop)", q.attempts, stale)
	}
	if want := []uuid.UUID{stale[0], stale[2]}; !slices.Equal(q.sent, want) {
		t.Errorf("sent %v, want %v", q.sent, want)
	}
}

func TestHandleQueryFails(t *testing.T) {
	s, q := &fakeStore{err: errors.New("boom")}, &fakeQueue{}

	err := newTestHandler(s, q).Handle(context.Background())

	if !errors.Is(err, s.err) {
		t.Errorf("err = %v, want it to wrap %v", err, s.err)
	}
	if len(q.attempts) != 0 {
		t.Errorf("sends = %d, want 0 (nothing to send without a list)", len(q.attempts))
	}
}

func TestHandleDeadlineGuard(t *testing.T) {
	cases := []struct {
		name    string
		timeout time.Duration // 0 means no deadline at all
		// slowSend makes every send take this long, for the mid-loop case.
		slowSend     time.Duration
		wantAttempts int
		wantErr      string // "" means no error
	}{
		// The guard fires before the first send.
		{name: "under the margin", timeout: stopMargin - time.Second, wantAttempts: 0, wantErr: "0 sent, 0 failed, 5 skipped of 5"},
		// Without these two, a guard that always fires would pass the case above.
		{name: "plenty of time", timeout: time.Minute, wantAttempts: 5},
		{name: "no deadline", timeout: 0, wantAttempts: 5},
		// Sends 1 and 2 start with more than stopMargin left (200 ms, then 50 ms spare);
		// the 3rd check finds less. The margins are wide so it doesn't depend on a fast machine.
		{
			name: "runs out mid-loop", timeout: stopMargin + 200*time.Millisecond,
			slowSend: 150 * time.Millisecond, wantAttempts: 2, wantErr: "2 sent, 0 failed, 3 skipped of 5",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}
			s, q := &fakeStore{ids: ids(5)}, &fakeQueue{}
			if tc.slowSend > 0 {
				q.onSend = func() { time.Sleep(tc.slowSend) }
			}

			err := newTestHandler(s, q).Handle(ctx)

			if len(q.attempts) != tc.wantAttempts {
				t.Errorf("sends = %d, want %d", len(q.attempts), tc.wantAttempts)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("err = %v, want nil", err)
				}
				return
			}
			// The skipped events stay 'pending' in the database, so the next run picks
			// them up; the error is what makes a cut-short run visible.
			wantErrText(t, err, tc.wantErr)
		})
	}
}

func TestHandleDefaultsToTimeNow(t *testing.T) {
	s, q := &fakeStore{}, &fakeQueue{}
	h := &Handler{Store: s, Queue: q, Log: slog.New(slog.DiscardHandler)} // Now nil, as in production

	before := time.Now()
	if err := h.Handle(context.Background()); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	after := time.Now()

	got := s.got[0].Cutoff
	if got.Before(before.Add(-staleAfter)) || got.After(after.Add(-staleAfter)) {
		t.Errorf("Cutoff = %v, want between %v and %v", got, before.Add(-staleAfter), after.Add(-staleAfter))
	}
}

func TestHandleLogsOneSummary(t *testing.T) {
	// Every run leaves exactly one "sweep done" line with the counts, so CloudWatch can
	// count runs and spot a backlog. Checked for an empty run, a failing run and a full one.
	full := ids(maxPerRun)
	cases := []struct {
		name  string
		ids   []uuid.UUID
		fail  int // index to fail, or -1
		want  map[string]float64
		wantM bool // the "more" field
	}{
		{name: "nothing stale", fail: -1, want: map[string]float64{"found": 0}},
		{name: "one fails", ids: ids(3), fail: 1, want: map[string]float64{"found": 3, "sent": 2, "failed": 1, "skipped": 0}},
		{name: "full batch", ids: full, fail: -1, want: map[string]float64{"found": maxPerRun, "sent": maxPerRun}, wantM: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			s, q := &fakeStore{ids: tc.ids}, &fakeQueue{failFor: map[uuid.UUID]bool{}}
			if tc.fail >= 0 {
				q.failFor[tc.ids[tc.fail]] = true
			}
			h := newTestHandler(s, q)
			h.Log = slog.New(slog.NewJSONHandler(&buf, nil))

			_ = h.Handle(context.Background())

			var summaries []map[string]any
			for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
				var rec map[string]any
				if err := json.Unmarshal([]byte(line), &rec); err != nil {
					t.Fatalf("log line is not JSON: %v", err)
				}
				if rec["msg"] == "sweep done" {
					summaries = append(summaries, rec)
				}
			}
			if len(summaries) != 1 {
				t.Fatalf("sweep done lines = %d, want exactly 1", len(summaries))
			}
			sum := summaries[0]
			for k, want := range tc.want {
				if got, ok := sum[k].(float64); !ok || got != want { // JSON numbers decode as float64
					t.Errorf("%s = %v, want %v", k, sum[k], want)
				}
			}
			if tc.wantM && sum["more"] != true {
				t.Errorf("more = %v, want true on a full batch", sum["more"])
			}
		})
	}
}
