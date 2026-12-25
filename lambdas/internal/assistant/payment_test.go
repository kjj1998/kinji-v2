package assistant

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const lunchArgs = `{"amount":"8.50","merchant":"Lunch","category":"Food"}`

var silent = calls(call("r", "reply", `{"text":"","show":[]}`))

// say is a reply with text and no results picked.
func say(text string) llm.ChatReply {
	args, _ := json.Marshal(map[string]any{"text": text, "show": []int{}})
	return calls(call("r", "reply", string(args)))
}

func answer(t *testing.T, a *Assistant, text string, history ...Turn) Answer {
	t.Helper()
	got, err := a.Answer(t.Context(), testUser, Question{Text: text, History: history})
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	return got
}

func TestAddPayment(t *testing.T) {
	a, s, chat := newTest(calls(call("1", "add_payment",
		`{"amount":"42.50","currency":"SGD","direction":"out","merchant":" Dinner  with mum ","category":"Food","date":"2026-12-23","note":"cash"}`)), silent)
	got := answer(t, a, "dinner with mum 42.50 cash yesterday")

	want := []Proposal{{Payment: review.Payment{
		OccurredAt: time.Date(2026, 12, 23, 4, 0, 0, 0, time.UTC), Merchant: "Dinner with mum", AmountCents: 4250,
		Currency: "SGD", Direction: "outflow", Category: ptr("Food"), Notes: ptr("cash"),
	}}}
	if len(got.Payments) == 1 {
		got.Payments[0].Payment.OccurredAt = got.Payments[0].Payment.OccurredAt.UTC()
	}
	if !reflect.DeepEqual(got.Payments, want) {
		t.Errorf("payments = %+v", got.Payments)
	}
	if got.Text != "" || len(got.Show) != 0 || len(s.queries) != 0 || got.Stats.Payments != 1 || got.Stats.Dropped {
		t.Errorf("answer = %+v, %d queries", got, len(s.queries))
	}
	if !reflect.DeepEqual(got.Stats.Tools, []string{"add_payment"}) {
		t.Errorf("tools = %v", got.Stats.Tools)
	}
	if text := toolText(t, chat.Requests[1], "1"); !strings.Contains(text, "Not saved") {
		t.Errorf("tool message = %q", text)
	}
	wantArgs := `{"amount":"42.50","currency":"SGD","direction":"out","merchant":"Dinner with mum","category":"Food","date":"2026-12-23","note":"cash"}`
	if len(got.Searches) != 1 || got.Searches[0].Tool != "add_payment" || string(got.Searches[0].Args) != wantArgs {
		t.Errorf("searches = %s", got.Searches)
	}
}

func TestAddPaymentDefaults(t *testing.T) {
	a, _, _ := newTest(calls(call("1", "add_payment", `{"amount":"8.5","merchant":"Lunch","category":" ","note":"","replaces":""}`)), silent)
	got := answer(t, a, "lunch 8.5")
	want := review.Payment{OccurredAt: testNow, Merchant: "Lunch", AmountCents: 850, Currency: "SGD", Direction: "outflow"}
	if len(got.Payments) != 1 || !reflect.DeepEqual(got.Payments[0], Proposal{Payment: want}) {
		t.Fatalf("payments = %+v", got.Payments)
	}
	if args := string(got.Searches[0].Args); args != `{"amount":"8.50","currency":"SGD","direction":"out","merchant":"Lunch","date":"2026-12-24"}` {
		t.Errorf("args = %s", args)
	}
}

func TestAddPaymentAmount(t *testing.T) {
	for _, tc := range []struct {
		message, amount string
		cents           int64 // 0: refused
	}{
		{"lunch 8.50", "8.50", 850},
		{"lunch 8.5", "8.50", 850},
		{"lunch $1,200", "1200", 120000},
		{"lunch $1,200", "1,200.00", 120000},
		{"rent 1.2k", "1200", 120000},
		{"sweets 50 cents", "0.50", 50},
		{"sweets 50 cents", "50", 0},
		{"tv 9999999.99", "9999999.99", 999999999},
		{"lunch 8.50", "8.05", 0},
		{"split 60 three ways", "20", 0},
		{"twenty dollars", "20", 0},
		{"tip 10%", "10", 0},
		{"lunch 0", "0", 0},
		{"x 1.234", "1.234", 0},
		{"x -5", "-5", 0},
		{"x 10000000", "10000000", 0},
		{"x 5", "$5", 0},
		{"x 10", "1e1", 0},
		// A letter that starts a word isn't a multiplier, nor a "c" cents.
		{"$30 M&S", "30", 3000},
		{"$25 K-pop album", "25", 2500},
		{"$20 b'day gift", "20", 2000},
		{"coffee 5 b4 work", "5", 500},
		{"$20 C&C", "20", 2000},
		{"$20 C&C", "0.20", 0},
		{"kopi 8.50c", "8.50", 850},
		{"2*4.50 kopi", "4.50", 450},
		{"2*4.50 kopi", "24.50", 0},
		{"stamps 150 cents", "1.50", 150},
		{"stamps 150 cents", "150", 0},
		{"sweet 50¢", "0.50", 50},
		{"sweet 50¢", "50", 0},
		{"50-cent sweet", "0.50", 50},
		{"50-cent sweet", "50", 0},
		{"sweet 50c", "0.50", 50},
		{"x 5", "", 0},
	} {
		args, _ := json.Marshal(map[string]string{"amount": tc.amount, "merchant": "X"})
		a, _, chat := newTest(calls(call("1", "add_payment", string(args))), say("How much was it?"))
		got := answer(t, a, tc.message)
		if tc.cents == 0 {
			if len(got.Payments) != 0 || !strings.Contains(toolText(t, chat.Requests[1], "1"), "amount") {
				t.Errorf("%q as %q: accepted, or the message doesn't name the field", tc.message, tc.amount)
			}
		} else if len(got.Payments) != 1 || got.Payments[0].Payment.AmountCents != tc.cents {
			t.Errorf("%q as %q: %+v, want %d cents", tc.message, tc.amount, got.Payments, tc.cents)
		}
	}

	a, _, _ := newTest(calls(call("1", "add_payment", lunchArgs)), silent)
	if got := answer(t, a, "actually that was yesterday", Turn{Question: "lunch 8.50"}); len(got.Payments) != 1 {
		t.Error("an amount from a remembered question was refused")
	}
}

func TestAddPaymentChecks(t *testing.T) {
	long := strings.Repeat("é", 201)
	for _, tc := range []struct{ field, args string }{
		{"category", `"merchant":"X","category":"SECRET"`},
		{"category", `"merchant":"X","category":"Income"`},
		{"category", `"merchant":"X","direction":"out","category":"Credit"`},
		{"currency", `"merchant":"X","currency":"RM"`},
		{"currency", `"merchant":"X","currency":"sgd1"`},
		{"direction", `"merchant":"X","direction":"SECRET"`},
		{"date", `"merchant":"X","date":"2026-12-25"`},
		{"date", `"merchant":"X","date":"2025-12-23"`},
		{"date", `"merchant":"X","date":"2026-02-30"`},
		{"merchant", `"merchant":" "`},
		{"merchant", `"note":"X"`},
		{"merchant", `"merchant":"` + long + `"`},
		{"merchant", `"merchant":"SECRET\u0000"`},
		{"note", `"merchant":"X","note":"SECRET\u0000"`},
		{"note", `"merchant":"X","note":"` + strings.Repeat("é", 1001) + `"`},
		{"arguments", `"merchant":"X","status":"confirmed"`},
	} {
		a, _, chat := newTest(calls(call("1", "add_payment", `{"amount":"5",`+tc.args+`}`)), say("Hello."))
		got := answer(t, a, "x 5")
		text := toolText(t, chat.Requests[1], "1")
		if len(got.Payments) != 0 || len(got.Searches) != 0 || !strings.Contains(text, tc.field) {
			t.Errorf("%.60s: %d payments, message %q", tc.args, len(got.Payments), text)
		}
		if strings.Contains(text, "SECRET") || strings.Contains(text, "éé") {
			t.Errorf("%.60s: the message repeats the value", tc.args)
		}
	}
	for _, args := range []string{
		`"merchant":"X","direction":"in","category":"Income"`, `"merchant":"X","direction":"in","category":"Food"`,
		`"merchant":"X","category":"Transfer"`, `"merchant":"X","currency":"myr"`, `"merchant":"X","date":"2025-12-24"`,
		`"merchant":"` + long[:400] + `"`,
	} {
		a, _, _ := newTest(calls(call("1", "add_payment", `{"amount":"5",`+args+`}`)), silent)
		if got := answer(t, a, "x 5"); len(got.Payments) != 1 {
			t.Errorf("%.60s: refused", args)
		}
	}
}

func TestAddPaymentDates(t *testing.T) {
	now := time.Date(2026, 12, 31, 16, 30, 0, 0, time.UTC) // 1 Jan 2027, 00:30 SGT
	for date, want := range map[string]time.Time{
		"":                     now,
		`,"date":"2027-01-01"`: now,
		`,"date":"2026-12-31"`: time.Date(2026, 12, 31, 4, 0, 0, 0, time.UTC),
	} {
		a, _, _ := newTest(calls(call("1", "add_payment", `{"amount":"5","merchant":"X"`+date+`}`)), silent)
		a.Now = func() time.Time { return now }
		if got := answer(t, a, "x 5"); len(got.Payments) != 1 || !got.Payments[0].Payment.OccurredAt.Equal(want) {
			t.Errorf("%q: %+v, want %s", date, got.Payments, want)
		}
	}
}

func TestAddPaymentUsesTheMessageTime(t *testing.T) {
	sent := time.Date(2026, 12, 23, 15, 59, 58, 0, time.UTC) // just before midnight in Singapore
	a, _, chat := newTest(calls(call("1", "add_payment", lunchArgs)), silent)
	got, err := a.Answer(t.Context(), testUser, Question{Text: "lunch 8.50", At: sent})
	if err != nil || len(got.Payments) != 1 || !got.Payments[0].Payment.OccurredAt.Equal(sent) {
		t.Errorf("payments = %+v, %v", got.Payments, err)
	}
	if !strings.Contains(chat.Requests[0].System, "Today: 2026-12-23") {
		t.Error("the instructions give another day")
	}
}

func TestAddPaymentReplaces(t *testing.T) {
	a, _, _ := newTest(calls(call("1", "add_payment", `{"amount":"9","merchant":"Lunch","replaces":" lunch "}`)), silent)
	got := answer(t, a, "make it 9", Turn{Question: "lunch 8.50"})
	if len(got.Payments) != 1 || got.Payments[0].Replaces == nil || *got.Payments[0].Replaces != "lunch" {
		t.Fatalf("payments = %+v", got.Payments)
	}
	if !strings.Contains(string(got.Searches[0].Args), `"replaces":"lunch"`) {
		t.Errorf("args = %s", got.Searches[0].Args)
	}
}

func TestAddPaymentLimit(t *testing.T) {
	var many []llm.ToolCall
	for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
		many = append(many, call(id, "add_payment", lunchArgs))
	}
	for _, id := range []string{"g", "h", "i", "j", "k", "l"} {
		many = append(many, call(id, "spending_total", totalArgs))
	}
	a, s, chat := newTest(calls(many...), silent)
	got := answer(t, a, "six lunches 8.50 each")
	checkAnswered(t, chat.Requests[1])
	if len(got.Payments) != 5 || len(s.queries) != 6 {
		t.Errorf("%d payments, %d searches; want 5 and 6", len(got.Payments), len(s.queries))
	}
	if !got.Stats.OverLimit {
		t.Error("the caller can't tell that a payment was left out")
	}
	if text := toolText(t, chat.Requests[1], "f"); !strings.Contains(text, "limit") {
		t.Errorf("6th payment got %q", text)
	}
}

// Two of the same in one go are two payments; the same again a round later is the model repeating itself.
func TestSamePaymentAgainIsRefused(t *testing.T) {
	a, _, _ := newTest(calls(call("1", "add_payment", lunchArgs), call("2", "add_payment", lunchArgs)),
		calls(call("3", "add_payment", lunchArgs)), silent)
	if got := answer(t, a, "lunch 8.50 twice"); len(got.Payments) != 2 || len(got.Searches) != 2 {
		t.Errorf("%d payments, want 2", len(got.Payments))
	}
}

func TestPaymentWithQuestion(t *testing.T) {
	a, _, chat := newTest(calls(call("1", "add_payment", lunchArgs), call("2", "spending_total", totalArgs)),
		calls(call("3", "reply", `{"text":"That is $15.00 so far.","show":[1]}`)))
	got := answer(t, a, "lunch 8.50, how much on food this month?")
	if len(got.Payments) != 1 || len(got.Show) != 1 || got.Text != "That is $15.00 so far." {
		t.Errorf("answer = %+v", got)
	}
	if text := toolText(t, chat.Requests[1], "2"); !strings.HasPrefix(text, "Result 1.") {
		t.Errorf("a payment took a result number: %q", text)
	}
}

func TestPaymentAtTheLimit(t *testing.T) {
	bad := calls(call("9", "reply", `{"text":5}`))
	a, _, _ := newTest(calls(call("1", "add_payment", lunchArgs)), bad, bad, bad)
	if got := answer(t, a, "lunch 8.50"); len(got.Payments) != 1 || got.Text != "" || !got.Stats.HitLimit {
		t.Errorf("answer = %+v, want the card alone", got)
	}
}

func TestPaymentSentence(t *testing.T) {
	for text, want := range map[string]string{
		"Here you go.":                                         "",
		"How much were the groceries?":                         "How much were the groceries?",
		"I've added lunch. How much were the groceries?":       "How much were the groceries?",
		"Lunch was $8.50. Anything else?":                      "Anything else?",
		"I've added it, ok? How much were the groceries?":      "How much were the groceries?",
		"Lunch is noted. Tell me how much the groceries were.": "Tell me how much the groceries were.",
		"I've added it, anything else?":                        "",
	} {
		a, _, _ := newTest(calls(call("1", "add_payment", lunchArgs)), say(text))
		if got := answer(t, a, "lunch 8.50 and groceries"); got.Text != want || len(got.Payments) != 1 {
			t.Errorf("%q became %q, want %q", text, got.Text, want)
		}
	}
}

func TestClaimsAreDropped(t *testing.T) {
	claims := []string{
		"I've added it.", "I’ve added it.", "I added lunch.", "Added!", "Done!", "Done, your lunch is saved.", "It has been recorded.",
		"It's now saved.", "Lunch has just been added.", "Got it, recorded.", "I have now logged that.", "I'll add that.", "I'm adding it now.",
		"All set.", "I've deleted it.", "Your payment was successfully added.", "Lunch: added", "It's saved once and for all.", "No problem, it's saved.", "No problem it's saved.",
		"Lunch saved.", "Payment added.", "Lunch added!", "Got it, lunch added.", "I've gone ahead and added it.", "Lunch is in your records now.",
	}
	fine := []string{
		"I can only see recorded spending.", "Nothing is saved until you tap Add.", "This doesn't include the lunch yet, since it's only saved once you tap Add.",
		"It will count when it is added, after you tap Add.", "It isn't saved yet.",
		"I can't delete payments.", "No spending was recorded in November.",
		"It hasn't been saved.", "No spending on food in December was recorded.", "Payments are deleted in the web app.", "Lunch isn't saved.",
		"Tell me how much it was and I'll add it.", "I can add payments and answer questions about your spending.", "How much was it? I'll add it then.",
	}
	for _, text := range claims {
		a, _, _ := newTest(say(text))
		if got := answer(t, a, "lunch"); got.Text != noAnswerText || !got.Stats.Dropped {
			t.Errorf("%q was sent", text)
		}
		a, _, _ = newTest(calls(call("1", "add_payment", lunchArgs), call("2", "spending_total", totalArgs)), say(text))
		if got := answer(t, a, "lunch 8.50, how much on food?"); got.Text != "" || !got.Stats.Dropped || len(got.Payments) != 1 {
			t.Errorf("%q was sent beside a card", text)
		}
	}
	for _, text := range fine {
		a, _, _ := newTest(say(text))
		if got := answer(t, a, "lunch"); got.Text != text {
			t.Errorf("%q became %q", text, got.Text)
		}
	}
}

// Asking back may use the user's own number words; anywhere else they can't be checked.
func TestAskingBackInTheUsersWords(t *testing.T) {
	a, _, _ := newTest(say("What was your share of the three way split?"))
	if got := answer(t, a, "split 60 three ways for dinner"); got.Text != "What was your share of the three way split?" {
		t.Errorf("text = %q", got.Text)
	}
	a, _, _ = newTest(say("Was it twenty dollars each?"))
	if got := answer(t, a, "split 60 three ways for dinner"); got.Text != noAnswerText {
		t.Errorf("text = %q", got.Text)
	}
	a, _, _ = newTest(calls(call("1", "spending_total", totalArgs)), say("There were three."))
	if got := answer(t, a, "how much did we three spend?"); got.Text != "" || !got.Stats.Dropped {
		t.Errorf("text = %q: a count in words beside results", got.Text)
	}
}

// One false sentence must not cost the user the question after it.
func TestOnlyTheClaimIsDropped(t *testing.T) {
	a, _, _ := newTest(say("I've noted the groceries. How much was it?"))
	if got := answer(t, a, "bought groceries"); got.Text != "How much was it?" || !got.Stats.Dropped {
		t.Errorf("answer = %+v", got)
	}
	a, _, _ = newTest(calls(call("1", "add_payment", lunchArgs), call("2", "spending_total", totalArgs)),
		calls(call("3", "reply", `{"text":"Added! That is $15.00 so far.","show":[1]}`)))
	if got := answer(t, a, "lunch 8.50, how much on food?"); got.Text != "That is $15.00 so far." {
		t.Errorf("text = %q", got.Text)
	}
	a, _, _ = newTest(say("How much were the two coffees?"))
	if got := answer(t, a, "bought 2 coffees"); got.Text != "How much were the two coffees?" {
		t.Errorf("text = %q", got.Text)
	}
}

// The model may leave out a currency the user typed.
func TestAddPaymentTypedCurrency(t *testing.T) {
	for _, tc := range []struct{ message, args, want string }{
		{"lunch RM20", `{"amount":"20","merchant":"Lunch"}`, "MYR"},
		{"lunch 20 usd", `{"amount":"20","merchant":"Lunch"}`, "USD"},
		{"lunch $20", `{"amount":"20","merchant":"Lunch"}`, "SGD"},
		{"lunch $20 in new york", `{"amount":"20","merchant":"Lunch","currency":"USD"}`, "USD"},
		{"lunch RM20", `{"amount":"20","merchant":"Lunch","currency":"SGD"}`, "SGD"},
	} {
		a, _, _ := newTest(calls(call("1", "add_payment", tc.args)), silent)
		if got := answer(t, a, tc.message); len(got.Payments) != 1 || got.Payments[0].Payment.Currency != tc.want {
			t.Errorf("%s: %+v, want %s", tc.message, got.Payments, tc.want)
		}
	}
}

func TestHistoryWithPayment(t *testing.T) {
	a, _, chat := newTest(say("Hi."))
	answer(t, a, "make it 9", Turn{Question: "lunch 8.50, how much on food?", Searches: []Search{
		{"add_payment", json.RawMessage(lunchArgs)}, {"spending_total", json.RawMessage(totalArgs)}}})
	req := chat.Requests[0]
	checkAnswered(t, req)
	if text := toolText(t, req, "past_1_1"); !strings.Contains(text, "Shown to the user to confirm") {
		t.Errorf("payment note = %q", text)
	}
	for _, m := range req.Messages {
		for _, c := range m.ToolCalls {
			if c.Name == "reply" && !strings.Contains(c.Arguments, `"show":[1]`) {
				t.Errorf("past reply = %s, want only the search shown", c.Arguments)
			}
		}
	}
}

func TestInstructionsForPayments(t *testing.T) {
	a, _, chat := newTest(say("Hi."))
	answer(t, a, "hello")
	system := chat.Requests[0].System
	spending, other, ok := strings.Cut(system, "Other categories")
	if !ok || !strings.Contains(spending, "- Food: ") || strings.Contains(spending, "- Income: ") ||
		!strings.Contains(other, "- Income: ") || !strings.Contains(other, "- Transfer: ") {
		t.Errorf("categories aren't listed apart:\n%s", system)
	}
	if strings.Contains(system, "can't change anything, add payments") || !strings.Contains(system, "add_payment") {
		t.Error("the instructions still say it can't add payments")
	}
	for _, tool := range chat.Requests[0].Tools {
		text, _ := json.Marshal(tool.Parameters)
		if tool.Name == "spending_total" && strings.Contains(string(text), "Income") {
			t.Error("searches must offer only spending categories")
		}
		if tool.Name == "add_payment" && !strings.Contains(string(text), "Income") {
			t.Error("add_payment must offer every category")
		}
	}
}
