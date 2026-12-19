package bot

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

var testExpenseCats = []db.ListExpenseCategoriesRow{
	{Name: "Food", Description: "meals, groceries"},
	{Name: "Shopping", Description: "clothes, gadgets"},
}

func ptr[T any](v T) *T { return &v }

// novemberSpec is a spec for 1–30 Nov 2026 with the given intent; change adjusts it.
func novemberSpec(intent string, change func(*llm.QuerySpec)) llm.QuerySpec {
	s := llm.QuerySpec{Intent: intent, StartDate: ptr("2026-11-01"), EndDate: ptr("2026-11-30")}
	if change != nil {
		change(&s)
	}
	return s
}

// questionEnv is a test env whose parser returns spec.
func questionEnv(t *testing.T, spec llm.QuerySpec) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.svc.expenseCats = testExpenseCats
	e.parser.Result = spec
	return e
}

func november(t *testing.T) review.Period {
	t.Helper()
	p, err := review.PeriodFromDates("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func checkFilter(t *testing.T, got []review.Filter, want review.Filter) {
	t.Helper()
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("filters = %+v, want [%+v]", got, want)
	}
}

func checkNoQuery(t *testing.T, e *testEnv) {
	t.Helper()
	for _, c := range e.svc.calls {
		if c == "Total" || c == "Top" {
			t.Errorf("Service calls = %v, want no Total or Top", e.svc.calls)
		}
	}
}

func topRow(day int, merchant string, cents int64) db.TopTransactionsRow {
	return db.TopTransactionsRow{
		OccurredAt:  time.Date(2026, 11, day, 4, 0, 0, 0, time.UTC),
		Merchant:    pgtype.Text{String: merchant, Valid: merchant != ""},
		AmountCents: cents,
		Currency:    "SGD",
	}
}

func TestQuestionTotal(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTotal, func(s *llm.QuerySpec) { s.Category = ptr("Food") }))
	e.svc.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 41230, TxnCount: 18}}

	e.handleOK(t, textUpdate("how much did i spend on food last month"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "<b>Food · 1–30 Nov 2026</b>\n$412.30 across 18 transactions", nil}})
	checkFilter(t, e.svc.filters, review.Filter{Period: november(t), Category: ptr("Food")})
	e.noLogs(t)
}

func TestQuestionTotalOneTransactionAndCurrencies(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTotal, nil))
	e.svc.totals = []db.SpendingTotalRow{
		{Currency: "SGD", TotalCents: 1000, TxnCount: 1},
		{Currency: "USD", TotalCents: 250, TxnCount: 2},
	}

	e.handleOK(t, textUpdate("how much did i spend last month"))

	want := "<b>All spending · 1–30 Nov 2026</b>\n$10.00 across 1 transaction\nUSD 2.50 across 2 transactions"
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, want, nil}})
}

func TestQuestionTotalMerchant(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTotal, func(s *llm.QuerySpec) { s.Merchant = ptr("  Grab ") }))
	e.svc.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 500, TxnCount: 2}}

	e.handleOK(t, textUpdate("how much did i spend at grab last month"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "<b>Grab · 1–30 Nov 2026</b>\n$5.00 across 2 transactions", nil}})
	checkFilter(t, e.svc.filters, review.Filter{Period: november(t), Merchant: ptr("Grab")})
}

func TestQuestionBlankMerchantIsNoFilter(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTotal, func(s *llm.QuerySpec) { s.Merchant = ptr("   ") }))

	e.handleOK(t, textUpdate("how much did i spend last month"))

	checkFilter(t, e.svc.filters, review.Filter{Period: november(t)})
}

func TestQuestionTop(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTop, func(s *llm.QuerySpec) {
		s.Category = ptr("Shopping")
		s.Order = ptr(llm.OrderLowest)
		s.Limit = ptr(3)
	}))
	e.svc.topRows = []db.TopTransactionsRow{
		topRow(14, "Uniqlo", 8990),
		topRow(30, "", 1200), // 30 Nov 12:00 SGT
	}

	e.handleOK(t, textUpdate("lowest 3 shopping transactions last month"))

	if len(e.svc.highests) != 1 || e.svc.highests[0] {
		t.Errorf("highests = %v, want [false]", e.svc.highests)
	}
	if len(e.svc.limits) != 1 || e.svc.limits[0] != 3 {
		t.Errorf("limits = %v, want [3]", e.svc.limits)
	}
	checkFilter(t, e.svc.filters, review.Filter{Period: november(t), Category: ptr("Shopping")})
	want := "<b>Lowest · Shopping · 1–30 Nov 2026</b>\n" +
		"14 Nov  Uniqlo  $89.90\n" +
		"30 Nov  Unknown merchant  $12.00"
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, want, nil}})
	e.noLogs(t)
}

func TestQuestionTopDateInSGT(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTop, nil))
	row := topRow(1, "Grab", 100)
	row.OccurredAt = time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC) // 1 Dec 01:00 SGT
	e.svc.topRows = []db.TopTransactionsRow{row}

	e.handleOK(t, textUpdate("highest expense"))

	if len(e.sender.sent) != 1 || !strings.Contains(e.sender.sent[0].Text, "\n1 Dec  Grab") {
		t.Errorf("sent = %v, want the SGT date 1 Dec", e.sender.sent)
	}
}

func TestQuestionDefaults(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTop, nil))
	e.svc.topRows = []db.TopTransactionsRow{topRow(14, "Uniqlo", 8990)}

	e.handleOK(t, textUpdate("highest expense last month"))

	if len(e.svc.highests) != 1 || !e.svc.highests[0] {
		t.Errorf("highests = %v, want [true]", e.svc.highests)
	}
	if len(e.svc.limits) != 1 || e.svc.limits[0] != 1 {
		t.Errorf("limits = %v, want [1]", e.svc.limits)
	}
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "<b>Highest · 1–30 Nov 2026</b>\n14 Nov  Uniqlo  $89.90", nil}})
}

func TestQuestionNoRows(t *testing.T) {
	for _, tc := range []struct {
		intent, want string
	}{
		{llm.IntentTotal, "<b>Food · 1–30 Nov 2026</b>\nNo spending found."},
		{llm.IntentTop, "<b>Highest · Food · 1–30 Nov 2026</b>\nNo spending found."},
	} {
		t.Run(tc.intent, func(t *testing.T) {
			e := questionEnv(t, novemberSpec(tc.intent, func(s *llm.QuerySpec) { s.Category = ptr("Food") }))
			e.handleOK(t, textUpdate("food last month"))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, tc.want, nil}})
		})
	}
}

func TestQuestionUnsupported(t *testing.T) {
	for _, tc := range []struct {
		intent, reason string
	}{
		{llm.IntentUnsupported, "intent unsupported"},
		{"average", "unknown intent"},
		{"", "unknown intent"},
	} {
		t.Run(tc.intent, func(t *testing.T) {
			e := questionEnv(t, novemberSpec(tc.intent, nil))
			e.handleOK(t, textUpdate("what's the weather"))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, questionHelpText, nil}})
			checkNoQuery(t, e)
			logs := e.logs.String()
			if !strings.Contains(logs, "question unsupported") || !strings.Contains(logs, tc.reason) {
				t.Errorf("logs = %q, want %q with reason %q", logs, "question unsupported", tc.reason)
			}
			if tc.intent != "" && strings.Contains(logs, "average") {
				t.Errorf("logs = %q, want no LLM value", logs)
			}
		})
	}
}

func TestQuestionInvalidSpec(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*llm.QuerySpec)
		reason string
	}{
		{"reversed dates", func(s *llm.QuerySpec) { s.StartDate, s.EndDate = s.EndDate, s.StartDate }, "bad dates"},
		{"bad month", func(s *llm.QuerySpec) { s.StartDate = ptr("2026-13-01") }, "bad dates"},
		{"not a date", func(s *llm.QuerySpec) { s.EndDate = ptr("last month") }, "bad dates"},
		{"no start date", func(s *llm.QuerySpec) { s.StartDate = nil }, "missing dates"},
		{"no end date", func(s *llm.QuerySpec) { s.EndDate = nil }, "missing dates"},
		{"unknown category", func(s *llm.QuerySpec) { s.Category = ptr("Nonsense") }, "unknown category"},
		{"category wrong case", func(s *llm.QuerySpec) { s.Category = ptr("food") }, "unknown category"},
		{"income category", func(s *llm.QuerySpec) { s.Category = ptr("Salary") }, "unknown category"},
	} {
		for _, intent := range []string{llm.IntentTotal, llm.IntentTop} {
			t.Run(intent+" "+tc.name, func(t *testing.T) {
				e := questionEnv(t, novemberSpec(intent, tc.change))
				e.handleOK(t, textUpdate("how much did i spend"))
				checkSent(t, e.sender.sent, []sentMessage{{testChatID, questionHelpText, nil}})
				checkNoQuery(t, e)
				logs := e.logs.String()
				if !strings.Contains(logs, "question unsupported") || !strings.Contains(logs, "reason=\""+tc.reason+"\"") {
					t.Errorf("logs = %q, want %q with reason %q", logs, "question unsupported", tc.reason)
				}
				for _, leaked := range []string{"Nonsense", "Salary", "2026-13-01", "last month"} {
					if strings.Contains(logs, leaked) {
						t.Errorf("logs = %q, contain the LLM value %q", logs, leaked)
					}
				}
			})
		}
	}
}

func TestQuestionParserError(t *testing.T) {
	e := questionEnv(t, llm.QuerySpec{})
	e.parser.Err = errors.New("llm: status 500")

	e.handleOK(t, textUpdate("how much did i spend"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
	checkNoQuery(t, e)
	if !strings.Contains(e.logs.String(), "status 500") {
		t.Errorf("logs = %q, want the parser error", e.logs)
	}
}

func TestQuestionServiceErrors(t *testing.T) {
	for _, tc := range []struct {
		method, intent string
		parsed         bool
	}{
		{"ExpenseCategories", llm.IntentTotal, false},
		{"Total", llm.IntentTotal, true},
		{"Top", llm.IntentTop, true},
	} {
		t.Run(tc.method, func(t *testing.T) {
			e := questionEnv(t, novemberSpec(tc.intent, nil))
			e.svc.errs[tc.method] = errors.New("db down")
			e.handleOK(t, textUpdate("how much did i spend"))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
			if got := len(e.parser.Inputs) == 1; got != tc.parsed {
				t.Errorf("parser called = %v, want %v", got, tc.parsed)
			}
			if !strings.Contains(e.logs.String(), "db down") {
				t.Errorf("logs = %q, want the Service error", e.logs)
			}
		})
	}
}

func TestQuestionParserInput(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTotal, nil))

	e.handleOK(t, textUpdate("  how much did i spend on food last month  "))

	if len(e.parser.Inputs) != 1 {
		t.Fatalf("parser inputs = %d, want 1", len(e.parser.Inputs))
	}
	in := e.parser.Inputs[0]
	if in.Text != "how much did i spend on food last month" {
		t.Errorf("Text = %q, want the trimmed question", in.Text)
	}
	if !in.Today.Equal(testNow) {
		t.Errorf("Today = %v, want %v", in.Today, testNow)
	}
	want := []llm.Category{
		{Name: "Food", Description: "meals, groceries", Type: "expense"},
		{Name: "Shopping", Description: "clothes, gadgets", Type: "expense"},
	}
	if !reflect.DeepEqual(in.Categories, want) {
		t.Errorf("Categories = %+v, want %+v", in.Categories, want)
	}
}

func TestQuestionSkipsEmptyAndCommands(t *testing.T) {
	for _, text := range []string{"", "   ", "/unknown", "/start", " /help"} {
		t.Run(text, func(t *testing.T) {
			e := questionEnv(t, novemberSpec(llm.IntentTotal, nil))
			e.handleOK(t, textUpdate(text))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, helpText, nil}})
			if len(e.parser.Inputs) != 0 {
				t.Errorf("parser called %d times, want 0", len(e.parser.Inputs))
			}
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
		})
	}
}

func TestQuestionNeverLogsText(t *testing.T) {
	const question = "secret question grab"
	for _, tc := range []struct {
		name  string
		setup func(*testEnv)
	}{
		{"success", func(e *testEnv) {
			e.parser.Result = novemberSpec(llm.IntentTotal, func(s *llm.QuerySpec) { s.Merchant = ptr("grab") })
		}},
		{"unsupported", func(e *testEnv) { e.parser.Result = novemberSpec(llm.IntentUnsupported, nil) }},
		{"invalid spec", func(e *testEnv) {
			e.parser.Result = novemberSpec(llm.IntentTop, func(s *llm.QuerySpec) {
				s.Merchant = ptr("grab")
				s.Category = ptr("grab")
			})
		}},
		{"parser error", func(e *testEnv) { e.parser.Err = errors.New("llm: status 500") }},
		{"service error", func(e *testEnv) {
			e.parser.Result = novemberSpec(llm.IntentTotal, func(s *llm.QuerySpec) { s.Merchant = ptr("grab") })
			e.svc.errs["Total"] = errors.New("db down")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := questionEnv(t, llm.QuerySpec{})
			tc.setup(e)
			e.handleOK(t, textUpdate(question))
			logs := e.logs.String()
			for _, s := range []string{question, "secret", "grab"} {
				if strings.Contains(logs, s) {
					t.Errorf("logs contain %q:\n%s", s, logs)
				}
			}
		})
	}
}

func TestQuestionEscapesHTML(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentTop, func(s *llm.QuerySpec) { s.Merchant = ptr("<b>&") }))
	e.svc.topRows = []db.TopTransactionsRow{topRow(14, "A&W <Jewel>", 1500)}

	e.handleOK(t, textUpdate("highest at <b>& last month"))

	want := "<b>Highest · &lt;b&gt;&amp; · 1–30 Nov 2026</b>\n14 Nov  A&amp;W &lt;Jewel&gt;  $15.00"
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, want, nil}})
}

// --- list (row 23b) ---

func listRow(day, hour int, merchant string, cents int64, direction string) db.ListTransactionsRow {
	return db.ListTransactionsRow{
		OccurredAt:  time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC),
		Merchant:    pgtype.Text{String: merchant, Valid: merchant != ""},
		AmountCents: cents,
		Currency:    "SGD",
		Direction:   direction,
	}
}

func TestQuestionList(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) { s.Category = ptr("Food") }))
	e.svc.listRows = []db.ListTransactionsRow{
		listRow(30, 4, "Toast Box", 680, "outflow"),
		listRow(28, 4, "NTUC", 1200, "inflow"),
	}
	e.svc.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: -520, TxnCount: 2}}

	e.handleOK(t, textUpdate("show me all transactions for food last month"))

	want := "<b>Transactions · Food · 1–30 Nov 2026</b>\n" +
		"30 Nov  Toast Box  $6.80\n" +
		"28 Nov  NTUC  +$12.00\n" +
		"2 transactions · -$5.20"
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, want, nil}})
	if !slices.Equal(e.svc.calls, []string{"ExpenseCategories", "List", "Total"}) {
		t.Errorf("Service calls = %v, want ExpenseCategories, List, Total", e.svc.calls)
	}
	if !slices.Equal(e.svc.limits, []int{review.MaxListRows}) {
		t.Errorf("limits = %v, want [%d]", e.svc.limits, review.MaxListRows)
	}
	wantFilter := review.Filter{Period: november(t), Category: ptr("Food")}
	if len(e.svc.filters) != 2 || !reflect.DeepEqual(e.svc.filters[0], wantFilter) || !reflect.DeepEqual(e.svc.filters[1], wantFilter) {
		t.Errorf("filters = %+v, want List and Total both given %+v", e.svc.filters, wantFilter)
	}
	e.noLogs(t)
}

func TestQuestionListLimit(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) {
		s.Merchant = ptr("grab")
		s.Limit = ptr(5)
	}))
	for i := range 5 {
		e.svc.listRows = append(e.svc.listRows, listRow(20-i, 4, "Grab", 1000, "outflow"))
	}
	e.svc.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 12000, TxnCount: 12}}

	e.handleOK(t, textUpdate("my last 5 grab rides"))

	if !slices.Equal(e.svc.limits, []int{5}) {
		t.Errorf("limits = %v, want [5]", e.svc.limits)
	}
	if len(e.sender.sent) != 1 || !strings.HasSuffix(e.sender.sent[0].Text, "\nShowing 5 of 12 · $120.00") {
		t.Errorf("sent = %v, want the footer Showing 5 of 12 · $120.00", e.sender.sent)
	}
}

func TestQuestionListIgnoresOrder(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) { s.Order = ptr(llm.OrderLowest) }))
	e.svc.listRows = []db.ListTransactionsRow{listRow(30, 4, "Toast Box", 680, "outflow")}

	e.handleOK(t, textUpdate("list my transactions last month"))

	if slices.Contains(e.svc.calls, "Top") || !slices.Contains(e.svc.calls, "List") {
		t.Errorf("Service calls = %v, want List and no Top", e.svc.calls)
	}
}

func TestQuestionListNoRows(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, nil))

	e.handleOK(t, textUpdate("list my transactions last month"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "<b>Transactions · 1–30 Nov 2026</b>\nNo spending found.", nil}})
}

func TestQuestionListInvalidSpec(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) { s.EndDate = nil }))

	e.handleOK(t, textUpdate("list my transactions"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, questionHelpText, nil}})
	checkNoQuery(t, e)
	if slices.Contains(e.svc.calls, "List") {
		t.Errorf("Service calls = %v, want no List", e.svc.calls)
	}
}

func TestQuestionListServiceErrors(t *testing.T) {
	for _, method := range []string{"List", "Total"} {
		t.Run(method, func(t *testing.T) {
			e := questionEnv(t, novemberSpec(llm.IntentList, nil))
			e.svc.listRows = []db.ListTransactionsRow{listRow(30, 4, "Toast Box", 680, "outflow")}
			e.svc.errs[method] = errors.New("db down")
			e.handleOK(t, textUpdate("list my transactions last month"))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
		})
	}
}

func TestQuestionListNeverLogsText(t *testing.T) {
	const question = "secret question grab"
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) { s.Merchant = ptr("grab") }))
	e.svc.listRows = []db.ListTransactionsRow{listRow(30, 4, "Grab", 680, "outflow")}
	e.svc.errs["Total"] = errors.New("db down")

	e.handleOK(t, textUpdate(question))

	for _, s := range []string{"secret", "grab"} {
		if strings.Contains(e.logs.String(), s) {
			t.Errorf("logs contain %q:\n%s", s, e.logs)
		}
	}
}

func TestQuestionListEscapesHTML(t *testing.T) {
	e := questionEnv(t, novemberSpec(llm.IntentList, func(s *llm.QuerySpec) { s.Merchant = ptr("<b>&") }))
	e.svc.listRows = []db.ListTransactionsRow{listRow(14, 4, "A&W <Jewel>", 1500, "outflow")}
	e.svc.totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 1500, TxnCount: 1}}

	e.handleOK(t, textUpdate("list at <b>& last month"))

	want := "<b>Transactions · &lt;b&gt;&amp; · 1–30 Nov 2026</b>\n14 Nov  A&amp;W &lt;Jewel&gt;  $15.00\n1 transaction · $15.00"
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, want, nil}})
}

func TestQuestionHelpTextMentionsList(t *testing.T) {
	if !strings.Contains(questionHelpText, "Show my food transactions last month") {
		t.Errorf("questionHelpText = %q, want a list example", questionHelpText)
	}
}
