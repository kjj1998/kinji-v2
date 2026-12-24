package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

var testCategories = []string{"Food", "Transport"}

const dec = `"start_date":"2026-12-01","end_date":"2026-12-24"`

func TestToolsRunTheRightQueries(t *testing.T) {
	december := period(t, "2026-12-01", "2026-12-24")
	sameDays := period(t, "2026-11-01", "2026-11-24")
	all := review.Filter{Period: december}
	both := review.Filter{Period: december, Category: ptr("Food"), Merchant: ptr("grab")}
	const earlier = `"earlier_start_date":"2026-11-01","earlier_end_date":"2026-11-24"`

	tests := []struct {
		tool, args string
		want       []query
		saved      string // when it differs from args
	}{
		{"spending_total", `{` + dec + `}`, []query{{name: "Total", filter: all}}, ""},
		{"spending_total", `{` + dec + `,"category":"Food","merchant":"grab"}`, []query{{name: "Total", filter: both}}, ""},
		{"spending_total", `{` + dec + `,"category":null,"merchant":"  "}`, []query{{name: "Total", filter: all}}, `{` + dec + `}`},
		{"spending_total", `{` + dec + `,"category":"","merchant":" grab "}`,
			[]query{{name: "Total", filter: review.Filter{Period: december, Merchant: ptr("grab")}}}, `{` + dec + `,"merchant":"grab"}`},
		{"list_transactions", `{` + dec + `,"order":"newest"}`,
			[]query{{name: "List", filter: all, limit: review.MaxListRows}, {name: "Total", filter: all}}, ""},
		{"list_transactions", `{` + dec + `,"category":"Food","merchant":"grab","order":"newest","limit":5}`,
			[]query{{name: "List", filter: both, limit: 5}, {name: "Total", filter: both}}, ""},
		{"list_transactions", `{` + dec + `,"order":"highest","limit":3}`, []query{{name: "Top", filter: all, highest: true, limit: 3}}, ""},
		{"list_transactions", `{` + dec + `,"order":"lowest"}`, []query{{name: "Top", filter: all, limit: 1}}, ""},
		{"spending_breakdown", `{` + dec + `,"by":"merchant"}`,
			[]query{{name: "Breakdown", filter: all, by: review.ByMerchant}, {name: "Total", filter: all}}, ""},
		{"compare_spending", `{` + dec + `,` + earlier + `}`, []query{{name: "Compare", filter: all, earlier: sameDays}}, ""},
		{"compare_spending", `{` + dec + `,"category":"Food","merchant":"grab",` + earlier + `,"by":"category"}`,
			[]query{{name: "Compare", filter: both, earlier: sameDays}, {name: "CompareGroups", filter: both, earlier: sameDays, by: review.ByCategory}}, ""},
		{"income_total", `{` + dec + `}`, []query{{name: "Income", filter: all}}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.tool+tc.args, func(t *testing.T) {
			a, s, _ := newTest()
			result, search, err := a.run(t.Context(), testUser, call("1", tc.tool, tc.args), testCategories)
			if err != nil || result == nil {
				t.Fatalf("run = %v, %v", result, err)
			}
			for i := range tc.want {
				tc.want[i].user = testUser
			}
			if !reflect.DeepEqual(s.queries, tc.want) {
				t.Errorf("queries = %+v\nwant      %+v", s.queries, tc.want)
			}
			saved := tc.saved
			if saved == "" {
				saved = tc.args
			}
			if search.Tool != tc.tool || string(search.Args) != saved {
				t.Errorf("saved %s %s, want %s", search.Tool, search.Args, saved)
			}
		})
	}
}

func TestToolsRejectBadArguments(t *testing.T) {
	tests := []struct{ name, tool, args, want string }{
		{"not JSON", "spending_total", `SECRET`, "not valid"},
		{"empty", "spending_total", ``, "not valid"},
		{"trailing data", "spending_total", `{` + dec + `} SECRET`, "not valid"},
		{"wrong type", "spending_total", `{"start_date":5}`, "not valid"},
		{"unknown field", "spending_total", `{` + dec + `,"user_id":"SECRET"}`, "not valid"},
		{"another tool's field", "income_total", `{` + dec + `,"category":"Food"}`, "not valid"},
		{"no dates", "spending_total", `{}`, "start_date"},
		{"bad date", "income_total", `{"start_date":"SECRET","end_date":"2026-12-24"}`, "start_date"},
		{"start after end", "spending_total", `{"start_date":"2026-12-25","end_date":"2026-12-24"}`, "start_date"},
		{"unknown category", "spending_total", `{` + dec + `,"category":"SECRET"}`, "Food, Transport"},
		{"no order", "list_transactions", `{` + dec + `}`, "order"},
		{"unknown order", "list_transactions", `{` + dec + `,"order":"SECRET"}`, "order"},
		{"zero limit", "list_transactions", `{` + dec + `,"order":"newest","limit":0}`, "limit"},
		{"no by", "spending_breakdown", `{` + dec + `}`, "by must"},
		{"unknown by", "compare_spending", `{` + dec + `,"earlier_start_date":"2026-11-01","earlier_end_date":"2026-11-24","by":"SECRET"}`, "by must"},
		{"no earlier dates", "compare_spending", `{` + dec + `}`, "earlier_start_date"},
		{"earlier overlaps", "compare_spending", `{` + dec + `,"earlier_start_date":"2026-11-02","earlier_end_date":"2026-12-01"}`, "before"},
		{"unknown tool", "SECRET", `{}`, "no such tool"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, s, _ := newTest()
			_, _, err := a.run(t.Context(), testUser, call("1", tc.tool, tc.args), testCategories)
			var bad badCall
			if !errors.As(err, &bad) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a badCall containing %q", err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "SECRET") {
				t.Errorf("err repeats the model's value: %v", err)
			}
			if len(s.queries) != 0 {
				t.Errorf("queries ran: %+v", s.queries)
			}
		})
	}
}

func TestToolServiceErrorIsNotTheModelsFault(t *testing.T) {
	a, s, _ := newTest()
	s.err = errBoom
	for _, c := range []llm.ToolCall{
		call("1", "spending_total", `{`+dec+`}`),
		call("1", "list_transactions", `{`+dec+`,"order":"newest"}`),
		call("1", "list_transactions", `{`+dec+`,"order":"highest"}`),
		call("1", "spending_breakdown", `{`+dec+`,"by":"category"}`),
		call("1", "compare_spending", `{`+dec+`,"earlier_start_date":"2026-11-01","earlier_end_date":"2026-11-24","by":"category"}`),
		call("1", "income_total", `{`+dec+`}`),
	} {
		_, _, err := a.run(t.Context(), testUser, c, testCategories)
		var bad badCall
		if !errors.Is(err, errBoom) || errors.As(err, &bad) {
			t.Errorf("%s: err = %v, want errBoom", c.Name, err)
		}
	}
}

func TestResultText(t *testing.T) {
	december := period(t, "2026-12-01", "2026-12-24")
	food := review.Filter{Period: december, Category: ptr("Food"), Merchant: ptr("grab")}
	at := december.Start.AddDate(0, 0, 2)
	totals := []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 41230, TxnCount: 18}, {Currency: "USD", TotalCents: 436, TxnCount: 1}}

	tests := []struct {
		name   string
		result Result
		want   string
	}{
		{"total", TotalResult{Filter: food, Rows: totals},
			"Spending, merchant contains \"grab\", category Food, 1–24 Dec 2026:\n$412.30 across 18 transactions\nUSD 4.36 across 1 transaction"},
		{"nothing", TotalResult{Filter: review.Filter{Period: december}}, "Spending, 1–24 Dec 2026:\nNothing found."},
		{"list", ListResult{Filter: food, Totals: totals, Rows: []db.ListTransactionsRow{
			{ID: uuid.New(), OccurredAt: at, Merchant: pgText("Grab\n |Food"), Category: pgText("Food"), AmountCents: 1200, Currency: "SGD", Direction: "outflow"},
			{ID: uuid.New(), OccurredAt: at, Category: pgText("Food"), AmountCents: 500, Currency: "SGD", Direction: "inflow"},
		}}, "Transactions, newest first, merchant contains \"grab\", category Food, 1–24 Dec 2026 (2 of 19 shown):\n" +
			"3 Dec 2026 | Grab Food | Food | $12.00\n3 Dec 2026 | unknown merchant | Food | $5.00 received\n" +
			"Total of all 19: $412.30, USD 4.36"},
		{"empty list", ListResult{Filter: review.Filter{Period: december}}, "Transactions, newest first, 1–24 Dec 2026:\nNothing found."},
		{"empty top", TopResult{Filter: review.Filter{Period: december}}, "Lowest payments, 1–24 Dec 2026:\nNothing found."},
		{"empty breakdown", BreakdownResult{Filter: review.Filter{Period: december}, By: review.ByCategory}, "Spending by category, 1–24 Dec 2026:\nNothing found."},
		{"empty comparison", CompareResult{Filter: review.Filter{Period: december}, Earlier: period(t, "2026-11-01", "2026-11-24"), By: review.ByCategory},
			"Spending, 1–24 Dec 2026 compared with 1–24 Nov 2026:\nNothing found."},
		{"empty income", IncomeResult{Period: december}, "Money in, 1–24 Dec 2026:\nNothing found."},
		{"top", TopResult{Filter: review.Filter{Period: december}, Highest: true, Rows: []db.TopTransactionsRow{
			{ID: uuid.New(), OccurredAt: at, Merchant: pgText("Shop"), Category: pgText("Shopping"), AmountCents: 8990, Currency: "SGD"},
		}}, "Highest payments, 1–24 Dec 2026:\n3 Dec 2026 | Shop | Shopping | $89.90"},
		{"breakdown", BreakdownResult{Filter: review.Filter{Period: december}, By: review.ByMerchant, Totals: totals, Rows: []db.SpendingBreakdownRow{
			{GroupName: "Shop", Currency: "SGD", TotalCents: 8990, TxnCount: 2, GroupCount: 30},
			{Currency: "SGD", TotalCents: 100, TxnCount: 1, GroupCount: 30},
		}}, "Spending by merchant, 1–24 Dec 2026 (2 of 30 shown):\nShop | $89.90 | 2 transactions\nunknown merchant | $1.00 | 1 transaction\n" +
			"Total: $412.30, USD 4.36"},
		{"compare", CompareResult{Filter: review.Filter{Period: december}, Earlier: period(t, "2026-11-01", "2026-11-24"), By: review.ByCategory,
			Totals: []db.CompareSpendingRow{
				{Currency: "SGD", LaterCents: 41230, EarlierCents: 32810, DiffCents: 8420, HasPercent: true, Percent: 26},
				{Currency: "USD", LaterCents: 0, EarlierCents: 500, DiffCents: -500, HasPercent: true, Percent: -100},
				{Currency: "MYR", LaterCents: 700, DiffCents: 700},
				{Currency: "THB", LaterCents: 700, EarlierCents: 700, HasPercent: true},
			},
			Groups: []db.CompareSpendingGroupsRow{{GroupName: "Food", Currency: "SGD", LaterCents: 100, EarlierCents: 300, DiffCents: -200}},
		}, "Spending, 1–24 Dec 2026 compared with 1–24 Nov 2026:\n" +
			"$412.30, was $328.10: $84.20 more (26%)\nUSD 0.00, was USD 5.00: USD 5.00 less (100%)\nMYR 7.00, was MYR 0.00: MYR 7.00 more\nTHB 7.00, was THB 7.00: the same\n" +
			"Biggest changes by category:\nFood | $1.00, was $3.00: $2.00 less"},
		{"income", IncomeResult{Period: december, Rows: []db.IncomeTotalRow{
			{Category: "Income", Type: "income", Currency: "SGD", TotalCents: 500000, TxnCount: 1},
			{Category: "Credit", Type: "credit", Currency: "SGD", TotalCents: 250, TxnCount: 2},
		}}, "Money in, 1–24 Dec 2026:\nIncome | earned | $5000.00 | 1 transaction\nCredit | cashback and interest | $2.50 | 2 transactions"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resultText(tc.result); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestResultTextShowsAtMost20Rows(t *testing.T) {
	var rows []db.ListTransactionsRow
	for i := range 36 {
		rows = append(rows, db.ListTransactionsRow{
			OccurredAt: testNow, Merchant: pgText(fmt.Sprintf("Shop %d %s", i, strings.Repeat("x", 500))), Currency: "SGD", Direction: "outflow",
		})
	}
	text := resultText(ListResult{Filter: review.Filter{Period: period(t, "2026-12-01", "2026-12-24")}, Rows: rows,
		Totals: []db.SpendingTotalRow{{Currency: "SGD", TxnCount: 36}}})
	if !strings.Contains(text, "(20 of 36 shown)") || !strings.Contains(text, "Shop 19 ") || strings.Contains(text, "Shop 20 ") {
		t.Errorf("text = %.300s", text)
	}
	if len(text) > 4000 {
		t.Errorf("%d bytes: long merchant names must be cut", len(text))
	}
}

// The model can only pick real categories and is told every tool the code can run.
func TestToolDefinitions(t *testing.T) {
	names := []string{}
	for _, tool := range searchTools(testCategories) {
		names = append(names, tool.Name)
		properties := tool.Parameters["properties"].(map[string]any)
		if c, ok := properties["category"].(map[string]any); ok && !reflect.DeepEqual(c["enum"], testCategories) {
			t.Errorf("%s: category enum = %v", tool.Name, c["enum"])
		}
		if _, ok := properties["user_id"]; ok {
			t.Errorf("%s takes a user", tool.Name)
		}
	}
	want := []string{"spending_total", "list_transactions", "spending_breakdown", "compare_spending", "income_total"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

// What each tool is described as taking is what the code accepts: every field, every listed
// choice, and nothing required left out.
func TestToolSchemasMatchTheCode(t *testing.T) {
	value := func(name string, property map[string]any) any {
		dates := map[string]string{
			"start_date": "2026-12-01", "end_date": "2026-12-24", "earlier_start_date": "2026-11-01", "earlier_end_date": "2026-11-24",
		}
		if d, ok := dates[name]; ok {
			return d
		}
		if choices, ok := property["enum"].([]string); ok {
			return choices[0]
		}
		return map[string]any{"string": "x", "integer": 3}[property["type"].(string)]
	}
	try := func(tool string, args map[string]any) error {
		raw, _ := json.Marshal(args)
		a, _, _ := newTest()
		_, _, err := a.run(t.Context(), testUser, call("1", tool, string(raw)), testCategories)
		return err
	}

	for _, tool := range searchTools(testCategories) {
		properties := tool.Parameters["properties"].(map[string]any)
		full := map[string]any{}
		for name, p := range properties {
			full[name] = value(name, p.(map[string]any))
		}
		if err := try(tool.Name, full); err != nil {
			t.Errorf("%s with every field: %v", tool.Name, err)
		}
		required := map[string]any{}
		for _, name := range tool.Parameters["required"].([]string) {
			required[name] = full[name]
		}
		if err := try(tool.Name, required); err != nil {
			t.Errorf("%s with only the required fields: %v", tool.Name, err)
		}
		for name := range required {
			short := maps.Clone(required)
			delete(short, name)
			if try(tool.Name, short) == nil {
				t.Errorf("%s: %s is said to be required but isn't", tool.Name, name)
			}
		}
		for name, p := range properties {
			choices, _ := p.(map[string]any)["enum"].([]string)
			for _, choice := range choices {
				args := maps.Clone(full)
				args[name] = choice
				if err := try(tool.Name, args); err != nil {
					t.Errorf("%s with %s %s: %v", tool.Name, name, choice, err)
				}
			}
		}
	}

	reply := replyTool().Parameters
	if !reflect.DeepEqual(reply["required"], []string{"text", "show"}) || len(reply["properties"].(map[string]any)) != 2 {
		t.Errorf("reply = %v", reply)
	}
}
