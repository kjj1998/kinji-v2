package chat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const (
	testSecret = "s3cret"
	testUser   = "11111111-2222-3333-4444-555555555555"
)

type fakeAssistant struct {
	answer assistant.Answer
	err    error
	asked  []assistant.Question
	users  []uuid.UUID
	limit  time.Duration
}

func (f *fakeAssistant) Answer(ctx context.Context, user uuid.UUID, q assistant.Question) (assistant.Answer, error) {
	f.asked, f.users = append(f.asked, q), append(f.users, user)
	if at, ok := ctx.Deadline(); ok {
		f.limit = time.Until(at)
	}
	return f.answer, f.err
}

type fakePayments struct {
	category string
	similar  []db.SimilarTransactionsRow
	count    int64
	err      error
	users    []uuid.UUID
}

func (f *fakePayments) CheckPayment(_ context.Context, user uuid.UUID, p review.Payment) (review.Payment, []db.SimilarTransactionsRow, int64, error) {
	f.users = append(f.users, user)
	if f.category != "" {
		p.Category = &f.category
	}
	return p, f.similar, f.count, f.err
}

type env struct {
	h        *Handler
	ai       *fakeAssistant
	payments *fakePayments
	log      *bytes.Buffer
}

func newEnv() env {
	e := env{ai: &fakeAssistant{answer: assistant.Answer{Text: "Hello."}}, payments: &fakePayments{}, log: &bytes.Buffer{}}
	e.h = &Handler{Assistant: e.ai, Payments: e.payments, Secret: testSecret,
		Now: func() time.Time { return testNow }, Log: slog.New(slog.NewJSONHandler(e.log, nil))}
	return e
}

func request(body string) events.LambdaFunctionURLRequest {
	req := events.LambdaFunctionURLRequest{Headers: map[string]string{secretHeader: testSecret}, Body: body}
	req.RequestContext.HTTP.Method = "POST"
	return req
}

func ask(text string, history ...string) string {
	quoted, _ := json.Marshal(text)
	return `{"user_id":"` + testUser + `","text":` + string(quoted) + `,"history":[` + strings.Join(history, ",") + `]}`
}

func (e env) send(t *testing.T, req events.LambdaFunctionURLRequest) (int, string) {
	t.Helper()
	resp, err := e.h.Handle(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Body
}

func (e env) ok(t *testing.T, body string) reply {
	t.Helper()
	status, got := e.send(t, request(body))
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	var r reply
	if err := json.Unmarshal([]byte(got), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSecret(t *testing.T) {
	for name, change := range map[string]func(*Handler, *events.LambdaFunctionURLRequest){
		"missing": func(_ *Handler, r *events.LambdaFunctionURLRequest) { r.Headers = nil },
		"wrong":   func(_ *Handler, r *events.LambdaFunctionURLRequest) { r.Headers[secretHeader] = "nope" },
		"not set up": func(h *Handler, r *events.LambdaFunctionURLRequest) {
			h.Secret, r.Headers[secretHeader] = "", ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, req := newEnv(), request(ask("hi"))
			change(e.h, &req)
			if status, _ := e.send(t, req); status != 401 || len(e.ai.asked) != 0 {
				t.Errorf("status = %d, asked %d", status, len(e.ai.asked))
			}
		})
	}
	e, req := newEnv(), request(ask("hi"))
	req.RequestContext.HTTP.Method = "GET"
	if status, _ := e.send(t, req); status != 405 {
		t.Errorf("GET = %d", status)
	}
}

func turnJSON(at, question, reply, searches string) string {
	return `{"at":"` + at + `","question":"` + question + `","reply":"` + reply + `","searches":` + searches + `}`
}

func TestBadRequests(t *testing.T) {
	good := turnJSON("2026-12-20T03:50:00Z", "q", "", "[]")
	for name, body := range map[string]string{
		"not json":        `{`,
		"no user":         `{"text":"hi"}`,
		"bad user":        `{"user_id":"me","text":"hi"}`,
		"zero user":       `{"user_id":"00000000-0000-0000-0000-000000000000","text":"hi"}`,
		"empty":           ask("  "),
		"too long":        ask(strings.Repeat("é", 501)),
		"too many turns":  ask("hi", good, good, good, good, good, good),
		"long question":   ask("hi", turnJSON("2026-12-20T03:50:00Z", strings.Repeat("a", 501), "", "[]")),
		"long reply":      ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", strings.Repeat("a", 701), "[]")),
		"unknown tool":    ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "", `[{"tool":"drop_table","args":{}}]`)),
		"reply as a tool": ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "", `[{"tool":"reply","args":{}}]`)),
		"args not object": ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "", `[{"tool":"spending_total","args":"x"}]`)),
		"no args":         ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "", `[{"tool":"spending_total"}]`)),
		"huge args":       ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "", `[{"tool":"spending_total","args":{"a":"`+strings.Repeat("a", 9000)+`"}}]`)),
		"too many searches": ask("hi", turnJSON("2026-12-20T03:50:00Z", "q", "",
			"["+strings.TrimSuffix(strings.Repeat(`{"tool":"spending_total","args":{}},`, 12), ",")+"]")),
		"huge body": ask("hi") + strings.Repeat(" ", maxBodyBytes),
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv()
			if status, _ := e.send(t, request(body)); status != 400 || len(e.ai.asked) != 0 {
				t.Errorf("status = %d, asked %d", status, len(e.ai.asked))
			}
		})
	}
}

func TestQuestion(t *testing.T) {
	e := newEnv()
	e.ai.answer.Searches = []assistant.Search{{Tool: "spending_total", Args: json.RawMessage(`{"a":1}`)}}
	req := request(base64.StdEncoding.EncodeToString([]byte(ask(" and food? ",
		turnJSON("2026-12-20T03:29:59Z", "old", "", "[]"),
		turnJSON("2026-12-20T03:31:00Z", "how much", "Lots.", `[{"tool":"spending_total","args":{"start_date":"2026-12-01"}}]`)))))
	req.IsBase64Encoded = true
	status, body := e.send(t, req)
	if status != 200 {
		t.Fatalf("status = %d", status)
	}

	q := e.ai.asked[0]
	if q.Text != "and food?" || !q.At.Equal(testNow) || e.ai.users[0].String() != testUser {
		t.Errorf("question = %+v for %v", q, e.ai.users[0])
	}
	// The turn from more than 30 minutes ago is left out.
	if len(q.History) != 1 || q.History[0].Question != "how much" || q.History[0].Reply != "Lots." || len(q.History[0].Searches) != 1 {
		t.Errorf("history = %+v", q.History)
	}
	if e.ai.limit <= 40*time.Second || e.ai.limit > 45*time.Second {
		t.Errorf("time limit = %v", e.ai.limit)
	}
	sameJSON(t, json.RawMessage(body), `{"text":"Hello.","cards":[],"payments":[],"turn":{"at":"2026-12-20T04:00:00Z",
		"question":"and food?","reply":"Hello.","searches":[{"tool":"spending_total","args":{"a":1}}]}}`)
}

// What it sends back must be accepted with the next question.
func TestTurnGoesRound(t *testing.T) {
	e := newEnv()
	e.ai.answer = assistant.Answer{Text: strings.Repeat("é", 600) + "…"}
	e.ai.answer.Searches = []assistant.Search{{Tool: assistant.AddPayment, Args: json.RawMessage(`{"note":"` + strings.Repeat("é", 1000) + `"}`)}}
	first := e.ok(t, ask(strings.Repeat("é", 500)))
	again, err := json.Marshal(first.Turn)
	if err != nil {
		t.Fatal(err)
	}
	e.ok(t, ask("and then?", string(again)))
	if len(e.ai.asked[1].History) != 1 {
		t.Error("the turn was dropped")
	}
}

func TestOneTimeCode(t *testing.T) {
	e := newEnv()
	r := e.ok(t, ask("Your OTP is 123456"))
	if len(e.ai.asked) != 0 || r.Turn != nil || r.Text == nil || *r.Text != codeText {
		t.Errorf("asked %d, reply %+v", len(e.ai.asked), r)
	}
	// Nor in a turn.
	r = e.ok(t, ask("hello", turnJSON("2026-12-20T03:50:00Z", "Your OTP is 123456", "", "[]")))
	if len(e.ai.asked) != 0 || r.Turn != nil {
		t.Errorf("asked %d, turn %v", len(e.ai.asked), r.Turn)
	}
}

func TestPayments(t *testing.T) {
	e := newEnv()
	e.payments.category = "Food"
	e.payments.count = 5
	e.payments.similar = []db.SimilarTransactionsRow{
		{OccurredAt: sgtTime(12, 19, 20), Merchant: pgText("Soup House"), AmountCents: 4250, Currency: "SGD", MatchCount: 5}}
	e.ai.answer = assistant.Answer{
		Payments: []assistant.Proposal{
			{Payment: review.Payment{OccurredAt: sgtTime(12, 19, 12), Merchant: "Dinner", AmountCents: 4250, Currency: "SGD",
				Direction: "outflow", Notes: ptr("cash")}, Replaces: ptr("Lunch")},
			{Payment: review.Payment{OccurredAt: sgtTime(12, 20, 12), Merchant: "Alex Tan", AmountCents: 150000, Currency: "MYR", Direction: "inflow"}},
		},
		Stats: assistant.Stats{OverLimit: true},
	}
	status, body := e.send(t, request(ask("dinner 42.50")))
	if status != 200 || e.payments.users[0].String() != testUser {
		t.Fatalf("status = %d, users %v", status, e.payments.users)
	}
	similar := `[{"text":"Sat 19 Dec, Soup House, $42.50"},{"text":"and 4 more"}]`
	sameJSON(t, json.RawMessage(body), `{"text":"`+overLimitText+`","cards":[],"payments":[
		{"merchant":"Dinner","amount":"42.50","amountText":"$42.50","currency":"SGD","direction":"outflow","occurredAt":"2026-12-19T04:00:00Z",
		 "dateText":"Sat 19 Dec","category":"Food","notes":"cash","similar":`+similar+`,"replaces":"Lunch"},
		{"merchant":"Alex Tan","amount":"1500.00","amountText":"+MYR 1,500.00","currency":"MYR","direction":"inflow","occurredAt":"2026-12-20T04:00:00Z",
		 "dateText":"Sun 20 Dec","category":"Food","notes":null,"similar":`+similar+`,"replaces":null}],
		"turn":{"at":"2026-12-20T04:00:00Z","question":"dinner 42.50","reply":"","searches":[]}}`)
}

func TestFailures(t *testing.T) {
	e := newEnv()
	e.ai.err = errors.New("provider said no")
	if status, _ := e.send(t, request(ask("hi"))); status != 503 {
		t.Errorf("assistant failed: %d", status)
	}

	e = newEnv()
	e.ai.err = assistant.ErrLimit
	if r := e.ok(t, ask("hi")); r.Text == nil || *r.Text != noAnswerText || r.Turn != nil {
		t.Errorf("limit: %+v", r)
	}

	e = newEnv()
	e.ai.answer.Payments = []assistant.Proposal{{}}
	e.payments.err = errors.New("database down")
	if status, _ := e.send(t, request(ask("hi"))); status != 503 {
		t.Errorf("payments failed: %d", status)
	}
}

func TestNothingPrivateIsLogged(t *testing.T) {
	e := newEnv()
	e.ai.answer = assistant.Answer{Text: "answer-words", Show: []assistant.Result{assistant.TotalResult{}},
		Payments: []assistant.Proposal{{Payment: review.Payment{Merchant: "merchant-words"}}},
		Searches: []assistant.Search{{Tool: "spending_total", Args: json.RawMessage(`{"merchant":"arg-words"}`)}},
		Stats:    assistant.Stats{LLMCalls: 2, Tools: []string{"spending_total"}, Payments: 1}}
	e.ok(t, ask("question-words"))
	e.send(t, request(ask("question-words", `{"question":"turn-words"}`+"x")))
	log := e.log.String()
	for _, private := range []string{"-words", testSecret, testUser} {
		if strings.Contains(log, private) {
			t.Errorf("the log has %q: %s", private, log)
		}
	}
	for _, want := range []string{`"outcome":"answered"`, `"tools":["spending_total"]`, `"llm_calls":2`} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %s: %s", want, log)
		}
	}
}
