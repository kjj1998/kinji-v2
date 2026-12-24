package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

func at(t *testing.T, date string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02 15:04 -0700", date+" 12:30 +0800")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func named(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func TestFormatAnswer(t *testing.T) {
	dec := period(t, "2026-12-01", "2026-12-24")
	nov := period(t, "2026-11-01", "2026-11-24")
	food := review.Filter{Period: dec, Category: ptr("Food")}
	ent := review.Filter{Period: dec, Category: ptr("Entertainment")}
	all := review.Filter{Period: dec}
	show := func(r ...assistant.Result) assistant.Answer { return assistant.Answer{Show: r} }
	sgd := func(cents, n int64) []db.SpendingTotalRow {
		return []db.SpendingTotalRow{{Currency: "SGD", TotalCents: cents, TxnCount: n}}
	}

	for _, tc := range []struct {
		name   string
		answer assistant.Answer
		want   string
	}{
		{"spec: total", show(assistant.TotalResult{Filter: ent, Rows: sgd(2200, 4)}),
			"<b>Entertainment · 1–24 Dec 2026</b>\n$22.00 across 4 transactions"},
		{"spec: list", show(assistant.ListResult{Filter: ent, Totals: sgd(2200, 4), Rows: []db.ListTransactionsRow{
			{OccurredAt: at(t, "2026-12-22"), Merchant: named("Cinema"), AmountCents: 4200, Currency: "SGD", Direction: "outflow"},
			{OccurredAt: at(t, "2026-12-22"), Merchant: named("Friend A"), AmountCents: 1300, Currency: "SGD", Direction: "inflow"},
			{OccurredAt: at(t, "2026-12-22"), Merchant: named("Friend B"), AmountCents: 1300, Currency: "SGD", Direction: "inflow"},
			{OccurredAt: at(t, "2026-12-03"), Merchant: named("Arcade"), AmountCents: 600, Currency: "SGD", Direction: "outflow"},
		}}),
			"<b>Transactions · Entertainment · 1–24 Dec 2026</b>\n22 Dec  Cinema  $42.00\n22 Dec  Friend A  +$13.00\n" +
				"22 Dec  Friend B  +$13.00\n3 Dec  Arcade  $6.00\n4 transactions · $22.00"},
		{"spec: comparison", assistant.Answer{
			Text: "Yes, $84.20 more than the same days last month. Most of it is Restaurant X.",
			Show: []assistant.Result{assistant.CompareResult{Filter: food, Earlier: nov, By: review.ByMerchant,
				Totals: []db.CompareSpendingRow{{Currency: "SGD", LaterCents: 41230, EarlierCents: 32810, DiffCents: 8420, HasPercent: true, Percent: 26}},
				Groups: []db.CompareSpendingGroupsRow{
					{GroupName: "Restaurant X", Currency: "SGD", DiffCents: 9600},
					{GroupName: "Hawker Y", Currency: "SGD", DiffCents: -2050},
				}}}},
			"Yes, $84.20 more than the same days last month. Most of it is Restaurant X.\n\n" +
				"<b>Food · 1–24 Dec 2026 vs 1–24 Nov 2026</b>\n$412.30 vs $328.10 · $84.20 more (26%)\n" +
				"Restaurant X  $96.00 more\nHawker Y  $20.50 less"},

		{"no total", show(assistant.TotalResult{Filter: food}), "<b>Food · 1–24 Dec 2026</b>\nNo spending found."},
		{"no list", show(assistant.ListResult{Filter: food}), "<b>Transactions · Food · 1–24 Dec 2026</b>\nNo spending found."},
		{"no top", show(assistant.TopResult{Filter: food, Highest: true}), "<b>Highest · Food · 1–24 Dec 2026</b>\nNo spending found."},
		{"no breakdown", show(assistant.BreakdownResult{Filter: all, By: review.ByCategory}), "<b>By category · 1–24 Dec 2026</b>\nNo spending found."},
		{"no comparison", show(assistant.CompareResult{Filter: all, Earlier: nov}), "<b>All spending · 1–24 Dec 2026 vs 1–24 Nov 2026</b>\nNo spending found."},
		{"no income", show(assistant.IncomeResult{Period: dec}), "<b>Income · 1–24 Dec 2026</b>\nNo income found."},

		{"top", show(assistant.TopResult{Filter: review.Filter{Period: dec, Merchant: ptr("A&W")}, Rows: []db.TopTransactionsRow{
			{OccurredAt: at(t, "2026-12-14"), Merchant: named("A&W\n<Jewel>"), AmountCents: 1500, Currency: "SGD"},
			{OccurredAt: at(t, "2026-12-13"), AmountCents: 1600, Currency: "SGD"},
		}}),
			"<b>Lowest · A&amp;W · 1–24 Dec 2026</b>\n14 Dec  A&amp;W &lt;Jewel&gt;  $15.00\n13 Dec  Unknown merchant  $16.00"},
		{"years are shown when dates cross them", show(assistant.TopResult{Highest: true, Filter: review.Filter{Period: period(t, "2025-12-25", "2026-12-24")},
			Rows: []db.TopTransactionsRow{{OccurredAt: at(t, "2025-12-30"), Merchant: named("Grab"), AmountCents: 1500, Currency: "SGD"}}}),
			"<b>Highest · 25 Dec 2025 – 24 Dec 2026</b>\n30 Dec 2025  Grab  $15.00"},
		{"a period ending on 31 Dec stays in its year", show(assistant.TopResult{Highest: true, Filter: review.Filter{Period: period(t, "2026-01-01", "2026-12-31")},
			Rows: []db.TopTransactionsRow{{OccurredAt: at(t, "2026-12-30"), Merchant: named("Grab"), AmountCents: 1500, Currency: "SGD"}}}),
			"<b>Highest · 1 Jan – 31 Dec 2026</b>\n30 Dec  Grab  $15.00"},

		{"breakdown", show(assistant.BreakdownResult{Filter: food, By: review.ByMerchant,
			Totals: append(sgd(9000, 7), db.SpendingTotalRow{Currency: "USD", TotalCents: 400, TxnCount: 1}),
			Rows: []db.SpendingBreakdownRow{
				{GroupName: "Hawker <Y>", Currency: "SGD", TotalCents: 5000, TxnCount: 4, GroupCount: 6},
				{GroupName: "", Currency: "USD", TotalCents: 400, TxnCount: 1, GroupCount: 6},
			}}),
			"<b>By merchant · Food · 1–24 Dec 2026</b>\n$90.00 across 7 transactions\nUSD 4.00 across 1 transaction\n" +
				"Hawker &lt;Y&gt;  $50.00 (4)\nUnknown merchant  USD 4.00 (1)\nand 4 more"},

		{"comparison: currencies, no percentage, the same, less", show(assistant.CompareResult{Filter: all, Earlier: nov, By: review.ByMerchant,
			Totals: []db.CompareSpendingRow{
				{Currency: "SGD", LaterCents: 9000, EarlierCents: 10000, DiffCents: -1000, HasPercent: true, Percent: -10},
				{Currency: "USD", LaterCents: 400, DiffCents: 400},
				{Currency: "EUR", LaterCents: 500, EarlierCents: 500, HasPercent: true},
			},
			Groups: []db.CompareSpendingGroupsRow{{Currency: "SGD", DiffCents: -1000}}}),
			"<b>All spending · 1–24 Dec 2026 vs 1–24 Nov 2026</b>\n$90.00 vs $100.00 · $10.00 less (10%)\n" +
				"USD 4.00 vs USD 0.00 · USD 4.00 more\nEUR 5.00 vs EUR 5.00 · the same\nUnknown merchant  $10.00 less"},

		{"income", show(assistant.IncomeResult{Period: dec, Rows: []db.IncomeTotalRow{
			{Category: "Credit", Type: "credit", Currency: "SGD", TotalCents: 1240, TxnCount: 1},
			{Category: "Income", Type: "income", Currency: "SGD", TotalCents: 420000, TxnCount: 2},
		}}),
			"<b>Income · 1–24 Dec 2026</b>\nIncome  $4200.00 (2)\nCashback and interest  $12.40 (1)"},

		{"sentence alone, escaped", assistant.Answer{Text: "I can't <do> that & more."}, "I can&#39;t &lt;do&gt; that &amp; more."},
		{"two blocks", show(assistant.TotalResult{Filter: food, Rows: sgd(100, 1)}, assistant.TotalResult{Filter: ent}),
			"<b>Food · 1–24 Dec 2026</b>\n$1.00 across 1 transaction\n\n<b>Entertainment · 1–24 Dec 2026</b>\nNo spending found."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatAnswer(tc.answer); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestFormatAnswerFitsOneMessage(t *testing.T) {
	long := func(name string) assistant.ListResult {
		r := assistant.ListResult{Filter: review.Filter{Period: period(t, "2026-12-01", "2026-12-24"), Merchant: ptr(name)}}
		for range 100 {
			r.Rows = append(r.Rows, db.ListTransactionsRow{OccurredAt: at(t, "2026-12-03"), Merchant: named(name), AmountCents: 100, Currency: "SGD"})
		}
		r.Totals = []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 10000, TxnCount: 100}}
		return r
	}

	t.Run("later blocks are shortened first", func(t *testing.T) {
		out := formatAnswer(assistant.Answer{Text: "Here.", Show: []assistant.Result{long("First & Co 🍵 Raffles Place Branch, Singapore"), long("Second"), long("Third")}})
		if n := utf16Len(out); n > 4000 {
			t.Errorf("%d units, want at most 4000", n)
		}
		blocks := strings.Split(out, "\n\n")
		if len(blocks) != 4 {
			t.Fatalf("%d parts, want the sentence and three blocks", len(blocks))
		}
		first, second := strings.Count(blocks[1], "\n"), strings.Count(blocks[2], "\n")
		if first < 30 || second > 3 {
			t.Errorf("first block has %d lines and the second %d; want the first to fill up", first, second)
		}
		for _, b := range blocks[1:] {
			if !strings.Contains(b, "Showing ") {
				t.Errorf("a shortened block doesn't say so:\n%s", b)
			}
		}
	})

	t.Run("a huge name can't break the message", func(t *testing.T) {
		huge := long(strings.Repeat("&", 5000))
		out := formatAnswer(assistant.Answer{Text: strings.Repeat("&", 600),
			Show: []assistant.Result{huge, huge, huge, huge, huge, huge}})
		if n := utf16Len(out); n > 4000 {
			t.Errorf("%d units, want at most 4000", n)
		}
		if !strings.Contains(out, "<b>Transactions") || strings.Count(out, "<b>") != strings.Count(out, "</b>") {
			t.Error("want at least one whole block")
		}
	})
}

// Whatever room it is given, a block never takes more. Its footer can be longest when few lines fit.
func TestBlockFitsItsRoom(t *testing.T) {
	b := block{header: "Header"}
	for range 10 {
		b.lines = append(b.lines, "x")
	}
	for units := b.minUnits(); units < 60; units++ {
		if out := b.fit(units); utf16Len(out) > units {
			t.Errorf("room for %d units, took %d: %q", units, utf16Len(out), out)
		}
	}
}
