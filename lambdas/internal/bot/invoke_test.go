package bot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
)

// invoke marshals ev the way Lambda delivers it and runs Invoke.
func (e *testEnv) invoke(t *testing.T, ev any) (any, error) {
	t.Helper()
	payload, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	return e.h.Invoke(context.Background(), payload)
}

// sqsAlerts is alertBatch with every record marked as coming from SQS, as Lambda sends it.
func sqsAlerts(t *testing.T, txnIDs ...uuid.UUID) events.SQSEvent {
	t.Helper()
	ev := alertBatch(t, txnIDs...)
	for i := range ev.Records {
		ev.Records[i].EventSource = "aws:sqs"
	}
	return ev
}

func TestInvokeRoutesSQS(t *testing.T) {
	t.Run("sends the card", func(t *testing.T) {
		e := alertEnv(t)
		row := e.addRow(testTxnID, nil)

		got, err := e.invoke(t, sqsAlerts(t, testTxnID))
		if err != nil {
			t.Fatalf("Invoke error: %v", err)
		}
		resp, ok := got.(events.SQSEventResponse)
		if !ok {
			t.Fatalf("result is %T, want events.SQSEventResponse", got)
		}
		wantAlertFailures(t, resp)
		if len(e.sender.sent) != 1 || e.sender.sent[0].Text != formatCard(row) {
			t.Errorf("sent = %+v, want the card", e.sender.sent)
		}
	})

	// The response must be HandleAlerts' own, so failed records reach SQS for a retry.
	t.Run("returns batch item failures", func(t *testing.T) {
		e := alertEnv(t)
		e.addRow(testTxnID, nil)
		e.sender.sendErrs = map[int]error{1: errors.New("telegram down")}

		got, err := e.invoke(t, sqsAlerts(t, testTxnID))
		if err != nil {
			t.Fatalf("Invoke error: %v", err)
		}
		resp, ok := got.(events.SQSEventResponse)
		if !ok {
			t.Fatalf("result is %T, want events.SQSEventResponse", got)
		}
		wantAlertFailures(t, resp, "msg-0")

		// Lambda marshals the result: the failure must be in the JSON it reads.
		out, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), `"batchItemFailures":[{"itemIdentifier":"msg-0"}]`) {
			t.Errorf("marshalled result = %s, want the msg-0 failure", out)
		}
	})
}

func TestInvokeRoutesFunctionURL(t *testing.T) {
	cases := []struct {
		name     string
		req      func(t *testing.T) events.LambdaFunctionURLRequest
		want     int
		wantSent int
	}{
		{"webhook update", func(t *testing.T) events.LambdaFunctionURLRequest {
			return request(t, testSecret, textUpdate("/help"))
		}, http.StatusOK, 1},
		{"wrong secret", func(t *testing.T) events.LambdaFunctionURLRequest {
			return request(t, "wrong", textUpdate("/help"))
		}, http.StatusUnauthorized, 0},
		{"not a POST", func(t *testing.T) events.LambdaFunctionURLRequest {
			req := request(t, testSecret, textUpdate("/help"))
			req.RequestContext.HTTP.Method = http.MethodGet
			return req
		}, http.StatusMethodNotAllowed, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := alertEnv(t)

			got, err := e.invoke(t, tc.req(t))
			if err != nil {
				t.Fatalf("Invoke error: %v", err)
			}
			resp, ok := got.(events.LambdaFunctionURLResponse)
			if !ok {
				t.Fatalf("result is %T, want events.LambdaFunctionURLResponse", got)
			}
			if resp.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if len(e.sender.sent) != tc.wantSent {
				t.Errorf("sent %d messages, want %d", len(e.sender.sent), tc.wantSent)
			}
		})
	}
}

// Records from anything but SQS are not alerts. Such an event can't reach the bot today;
// this pins that the check is on eventSource, not on the Records key alone.
func TestInvokeIgnoresNonSQSRecords(t *testing.T) {
	e := alertEnv(t)
	e.addRow(testTxnID, nil)
	ev := sqsAlerts(t, testTxnID)
	ev.Records[0].EventSource = "aws:sns"

	got, err := e.invoke(t, ev)
	if err != nil {
		t.Fatalf("Invoke error: %v", err)
	}
	if _, ok := got.(events.SQSEventResponse); ok {
		t.Error("handled non-SQS records as review alerts")
	}
	e.nothingSent(t)
}

func TestInvokeRejectsGarbage(t *testing.T) {
	cases := []struct{ name, payload string }{
		{"array", `[1,2]`},
		{"string", `"hello"`},
		{"not json", `not json`},
		{"records of the wrong type", `{"Records":"SECRET-TEXT"}`},
		{"sqs record with a bad body type", `{"Records":[{"eventSource":"aws:sqs","body":42}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := alertEnv(t)

			got, err := e.h.Invoke(context.Background(), json.RawMessage(tc.payload))
			if err == nil {
				t.Fatalf("Invoke = %v, nil; want an error", got)
			}
			if strings.Contains(err.Error(), "SECRET-TEXT") {
				t.Error("error contains the payload")
			}
			e.nothingSent(t)
		})
	}
}
