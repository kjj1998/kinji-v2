package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
)

// --- helpers ---

// alertEnv is a test env where testUserID is linked to testTelegramID in both directions.
func alertEnv(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.links.chats = map[uuid.UUID]int64{testUserID: testTelegramID}
	return e
}

// addRow stores a needs_review card row (changed by change, if given) under id.
func (e *testEnv) addRow(id uuid.UUID, change func(*db.GetTransactionForReviewRow)) db.GetTransactionForReviewRow {
	row := cardRow(func(r *db.GetTransactionForReviewRow) {
		r.ID = id
		if change != nil {
			change(r)
		}
	})
	e.svc.rows[id] = row
	return row
}

// alertBatch builds a batch with one record per transaction ID, all for testUserID, encoded
// the way enrich sends them. Record i gets MessageId "msg-i".
func alertBatch(t *testing.T, txnIDs ...uuid.UUID) events.SQSEvent {
	t.Helper()
	var records []events.SQSMessage
	for i, id := range txnIDs {
		body, err := json.Marshal(queue.ReviewAlert{UserID: testUserID, TransactionID: id})
		if err != nil {
			t.Fatalf("marshal alert: %v", err)
		}
		records = append(records, events.SQSMessage{MessageId: fmt.Sprintf("msg-%d", i), Body: string(body)})
	}
	return events.SQSEvent{Records: records}
}

// rawAlert builds a one-record batch with the given body, for malformed messages.
func rawAlert(body string) events.SQSEvent {
	return events.SQSEvent{Records: []events.SQSMessage{{MessageId: "msg-0", Body: body}}}
}

// wantAlertFailures checks that exactly the given MessageIds came back as failures.
func wantAlertFailures(t *testing.T, resp events.SQSEventResponse, want ...string) {
	t.Helper()
	var got []string
	for _, f := range resp.BatchItemFailures {
		got = append(got, f.ItemIdentifier)
	}
	if !slices.Equal(got, want) {
		t.Errorf("BatchItemFailures = %v, want %v", got, want)
	}
}

// wantCard is the message the alert for row should send.
func wantCard(t *testing.T, row db.GetTransactionForReviewRow) sentMessage {
	t.Helper()
	kb, err := cardKeyboard(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sentMessage{testChatID, formatCard(row), kb}
}

// --- tests ---

func TestAlertSendsCard(t *testing.T) {
	e := alertEnv(t)
	row := e.addRow(testTxnID, nil)

	resp := e.h.HandleAlerts(context.Background(), alertBatch(t, testTxnID))
	wantAlertFailures(t, resp)

	want := []sentMessage{wantCard(t, row)}
	if !reflect.DeepEqual(e.sender.sent, want) {
		t.Errorf("sent = %+v\nwant %+v", e.sender.sent, want)
	}
}

func TestAlertSkipsUnlinked(t *testing.T) {
	e := alertEnv(t)
	e.links.chats = map[uuid.UUID]int64{} // nobody linked
	e.addRow(testTxnID, nil)

	resp := e.h.HandleAlerts(context.Background(), alertBatch(t, testTxnID))
	wantAlertFailures(t, resp)
	e.nothingSent(t)

	if slices.Contains(e.svc.calls, "ReviewTransaction") {
		t.Error("fetched the transaction for a user who isn't linked")
	}
}

func TestAlertSkipsNotFound(t *testing.T) {
	e := alertEnv(t) // no rows: ReviewTransaction returns review.ErrNotFound

	resp := e.h.HandleAlerts(context.Background(), alertBatch(t, testTxnID))
	wantAlertFailures(t, resp)
	e.nothingSent(t)
}

// Reviewed in /review before the alert arrived: the card would be stale, so none is sent.
func TestAlertSkipsAlreadyReviewed(t *testing.T) {
	for _, status := range []string{"provisional", "confirmed", "flagged"} {
		t.Run(status, func(t *testing.T) {
			e := alertEnv(t)
			e.addRow(testTxnID, func(r *db.GetTransactionForReviewRow) { r.Status = status })

			resp := e.h.HandleAlerts(context.Background(), alertBatch(t, testTxnID))
			wantAlertFailures(t, resp)
			e.nothingSent(t)
		})
	}
}

// A body that can't be an alert is acknowledged (retrying can't fix it) without a lookup.
func TestAlertSkipsBadBody(t *testing.T) {
	cases := []struct{ name, body string }{
		{"not json", "not json"},
		{"empty object", `{}`},
		{"nil user", fmt.Sprintf(`{"user_id":%q,"transaction_id":%q}`, uuid.Nil, testTxnID)},
		{"nil transaction", fmt.Sprintf(`{"user_id":%q,"transaction_id":%q}`, testUserID, uuid.Nil)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := alertEnv(t)
			e.addRow(testTxnID, nil)

			resp := e.h.HandleAlerts(context.Background(), rawAlert(tc.body))
			wantAlertFailures(t, resp)
			e.nothingSent(t)

			if e.links.chatCalls != 0 || len(e.svc.calls) != 0 {
				t.Errorf("link lookups %d, service calls %v; want none for a bad body", e.links.chatCalls, e.svc.calls)
			}
		})
	}
}

// A database or Telegram error is a failure, so SQS retries it (then the DLQ). The log names
// the transaction but never the card's content.
func TestAlertRetriesOnError(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *testEnv)
	}{
		{"link lookup fails", func(e *testEnv) { e.links.err = errors.New("db down") }},
		{"transaction fetch fails", func(e *testEnv) { e.svc.errs["ReviewTransaction"] = errors.New("db down") }},
		{"send fails", func(e *testEnv) { e.sender.sendErrs = map[int]error{1: errors.New("telegram down")} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := alertEnv(t)
			e.addRow(testTxnID, nil)
			tc.setup(e)

			resp := e.h.HandleAlerts(context.Background(), alertBatch(t, testTxnID))
			wantAlertFailures(t, resp, "msg-0")
			if len(e.sender.sent) != 0 {
				t.Errorf("sent = %+v, want none", e.sender.sent)
			}

			logs := e.logs.String()
			if !strings.Contains(logs, testTxnID.String()) {
				t.Error("failure log does not name the transaction")
			}
			// Never print logs in the failure: they may be the thing that leaked.
			for _, secret := range []string{"MYACTIVESG", "MyActiveSG", "3.00", "Visa 1234"} {
				if strings.Contains(logs, secret) {
					t.Errorf("logs contain %q from the card", secret)
				}
			}
		})
	}
}

// One failing record doesn't stop the others, and only it is retried.
func TestAlertBatchPartialFailure(t *testing.T) {
	e := alertEnv(t)
	ids := []uuid.UUID{
		uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		uuid.MustParse("00000000-0000-0000-0000-000000000002"),
		uuid.MustParse("00000000-0000-0000-0000-000000000003"),
	}
	first, third := e.addRow(ids[0], nil), e.addRow(ids[2], nil)
	e.addRow(ids[1], nil)
	e.sender.sendErrs = map[int]error{2: errors.New("telegram down")}

	resp := e.h.HandleAlerts(context.Background(), alertBatch(t, ids...))
	wantAlertFailures(t, resp, "msg-1")

	want := []sentMessage{wantCard(t, first), wantCard(t, third)}
	if !reflect.DeepEqual(e.sender.sent, want) {
		t.Errorf("sent = %+v\nwant %+v", e.sender.sent, want)
	}
}
