package chat

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

var (
	testNow = time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC) // Sunday noon in Singapore
	id1     = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	id2     = uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
)

func ptr[T any](v T) *T { return &v }

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func period(t *testing.T, start, end string) review.Period {
	t.Helper()
	p, err := review.PeriodFromDates(start, end)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func sgtTime(month time.Month, day, hour int) time.Time {
	return time.Date(2026, month, day, hour, 0, 0, 0, sgt)
}

func TestCards(t *testing.T) {
	dec := period(t, "2026-12-01", "2026-12-20")
	nov := period(t, "2026-11-01", "2026-11-20")
	food := review.Filter{Period: dec, Category: ptr("Food")}

	for _, tc := range []struct {
		name string
		in   assistant.Result
		want string
	}{
		{"total in two currencies", assistant.TotalResult{Filter: food, Rows: []db.SpendingTotalRow{
			{Currency: "MYR", TotalCents: 2000, TxnCount: 1}, {Currency: "SGD", TotalCents: 123456789, TxnCount: 4},
		}}, `{"title":"Food, 1–20 Dec 2026","totals":[
			{"amount":"MYR 20.00","note":"1 transaction"},{"amount":"$1,234,567.89","note":"4 transactions"}],
			"sections":[],"footer":null}`},

		{"nothing spent", assistant.TotalResult{Filter: review.Filter{Period: dec}},
			`{"title":"All spending, 1–20 Dec 2026","totals":[],"sections":[],"footer":"No spending found."}`},

		{"some of a list", assistant.ListResult{Filter: food,
			Rows: []db.ListTransactionsRow{
				{ID: id1, OccurredAt: sgtTime(12, 18, 1), Merchant: pgText("Toast\nBox"), AmountCents: 4200, Currency: "SGD", Direction: "outflow"},
				{ID: id2, OccurredAt: sgtTime(12, 3, 9), AmountCents: 1300, Currency: "SGD", Direction: "inflow"},
			},
			Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 2200, TxnCount: 4}},
		}, `{"title":"Transactions, Food, 1–20 Dec 2026","totals":[],"sections":[{"title":null,"rows":[
			{"id":"00000000-0000-0000-0000-0000000000a1","name":"Toast Box","note":"Fri 18 Dec","amount":"$42.00","tone":null,"share":null},
			{"id":"00000000-0000-0000-0000-0000000000a2","name":"Unknown merchant","note":"Thu 3 Dec, money back","amount":"+$13.00","tone":"in","share":null}]}],
			"footer":"Showing 2 of 4, $22.00"}`},

		{"highest", assistant.TopResult{Filter: review.Filter{Period: period(t, "2025-12-01", "2025-12-31"), Merchant: ptr("uniqlo")}, Highest: true,
			Rows: []db.TopTransactionsRow{{ID: id1, OccurredAt: time.Date(2025, 12, 14, 9, 0, 0, 0, sgt), Merchant: pgText("Uniqlo"), AmountCents: 8990, Currency: "SGD"}},
		}, `{"title":"Highest, uniqlo, 1–31 Dec 2025","totals":[],"sections":[{"title":null,"rows":[
			{"id":"00000000-0000-0000-0000-0000000000a1","name":"Uniqlo","note":"Sun 14 Dec 2025","amount":"$89.90","tone":null,"share":null}]}],"footer":null}`},

		// Bars compare within a currency, and never go below zero.
		{"breakdown", assistant.BreakdownResult{Filter: review.Filter{Period: dec}, By: "category",
			Rows: []db.SpendingBreakdownRow{
				{GroupName: "Food", Currency: "SGD", TotalCents: 20000, TxnCount: 9, GroupCount: 6},
				{GroupName: "Food", Currency: "MYR", TotalCents: 500, TxnCount: 1, GroupCount: 6},
				{GroupName: "Transport", Currency: "SGD", TotalCents: 5000, TxnCount: 1, GroupCount: 6},
				{GroupName: "Shopping", Currency: "SGD", TotalCents: -100, TxnCount: 1, GroupCount: 6},
			},
			Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 24900, TxnCount: 11}},
		}, `{"title":"By category, 1–20 Dec 2026","totals":[{"amount":"$249.00","note":"11 transactions"}],"sections":[{"title":null,"rows":[
			{"id":null,"name":"Food","note":"9 transactions","amount":"$200.00","tone":null,"share":1},
			{"id":null,"name":"Food","note":"1 transaction","amount":"MYR 5.00","tone":null,"share":1},
			{"id":null,"name":"Transport","note":"1 transaction","amount":"$50.00","tone":null,"share":0.25},
			{"id":null,"name":"Shopping","note":"1 transaction","amount":"-$1.00","tone":null,"share":0}]}],"footer":"and 2 more"}`},

		{"compare", assistant.CompareResult{Filter: food, Earlier: nov, By: "merchant",
			Totals: []db.CompareSpendingRow{{Currency: "SGD", LaterCents: 40000, EarlierCents: 30000, DiffCents: 10000, HasPercent: true, Percent: 33}},
			Groups: []db.CompareSpendingGroupsRow{
				{GroupName: "Toast Box", Currency: "SGD", DiffCents: 12000}, {GroupName: "Ya Kun", Currency: "SGD", DiffCents: -2000}},
		}, `{"title":"Food","totals":[],"sections":[
			{"title":null,"rows":[
				{"id":null,"name":"1–20 Dec 2026","note":null,"amount":"$400.00","tone":null,"share":1},
				{"id":null,"name":"1–20 Nov 2026","note":null,"amount":"$300.00","tone":null,"share":0.75}]},
			{"title":"Biggest changes","rows":[
				{"id":null,"name":"Toast Box","note":null,"amount":"+$120.00","tone":"up","share":null},
				{"id":null,"name":"Ya Kun","note":null,"amount":"-$20.00","tone":"down","share":null}]}],
			"footer":"$100.00 more (33%)"}`},

		{"compare refunds only", assistant.CompareResult{Filter: food, Earlier: nov,
			Totals: []db.CompareSpendingRow{{Currency: "SGD", LaterCents: -500, EarlierCents: 0, DiffCents: -500}},
		}, `{"title":"Food","totals":[],"sections":[{"title":null,"rows":[
				{"id":null,"name":"1–20 Dec 2026","note":null,"amount":"-$5.00","tone":null,"share":0},
				{"id":null,"name":"1–20 Nov 2026","note":null,"amount":"$0.00","tone":null,"share":0}]}],
			"footer":"$5.00 less"}`},

		{"compare nothing", assistant.CompareResult{Filter: food, Earlier: nov},
			`{"title":"Food, 1–20 Dec 2026 and 1–20 Nov 2026","totals":[],"sections":[],"footer":"No spending found."}`},

		{"income", assistant.IncomeResult{Period: dec, Rows: []db.IncomeTotalRow{
			{Category: "Income", Type: "income", Currency: "SGD", TotalCents: 520000, TxnCount: 1},
			{Category: "Credit", Type: "credit", Currency: "SGD", TotalCents: 350, TxnCount: 2},
		}}, `{"title":"Income, 1–20 Dec 2026","totals":[],"sections":[{"title":null,"rows":[
			{"id":null,"name":"Income","note":"1 transaction","amount":"$5,200.00","tone":null,"share":null},
			{"id":null,"name":"Cashback and interest","note":"2 transactions","amount":"$3.50","tone":null,"share":null}]}],"footer":null}`},

		{"no income", assistant.IncomeResult{Period: dec},
			`{"title":"Income, 1–20 Dec 2026","totals":[],"sections":[],"footer":"No income found."}`},
	} {
		t.Run(tc.name, func(t *testing.T) { sameJSON(t, toCard(tc.in, testNow), tc.want) })
	}
}

// A chat isn't a place to scroll through a hundred payments.
func TestLongListIsCut(t *testing.T) {
	rows := make([]db.ListTransactionsRow, 100)
	c := toCard(assistant.ListResult{Rows: rows, Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 100, TxnCount: 120}}}, testNow)
	if n := len(c.Sections[0].Rows); n != maxListRows || *c.Footer != "Showing 50 of 120, $1.00" {
		t.Errorf("%d rows, footer %q", n, *c.Footer)
	}
}

func sameJSON(t *testing.T, got any, want string) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("bad want: %v", err)
	}
	x, _ := json.MarshalIndent(a, "", " ")
	y, _ := json.MarshalIndent(b, "", " ")
	if string(x) != string(y) {
		t.Errorf("got\n%s\nwant\n%s", x, y)
	}
}
