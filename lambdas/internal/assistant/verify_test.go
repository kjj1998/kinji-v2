package assistant

import (
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

func TestVerified(t *testing.T) {
	results := []Result{
		CompareResult{
			Totals: []db.CompareSpendingRow{{Currency: "SGD", LaterCents: 41230, EarlierCents: 32810, DiffCents: 8420, HasPercent: true, Percent: 26}},
			Groups: []db.CompareSpendingGroupsRow{{Currency: "SGD", LaterCents: 0, EarlierCents: 2050, DiffCents: -2050}},
		},
		TotalResult{
			Filter: review.Filter{Period: period(t, "2026-12-01", "2026-12-24")},
			Rows:   []db.SpendingTotalRow{{Currency: "USD", TotalCents: 436, TxnCount: 1}, {Currency: "SGD", TotalCents: 141230, TxnCount: 18}},
		},
		ListResult{Rows: []db.ListTransactionsRow{
			{OccurredAt: testNow.AddDate(0, 0, -21), Merchant: pgText("4M Foods"), Currency: "SGD", AmountCents: 1500, Direction: "outflow"},
			{OccurredAt: testNow, Merchant: pgText("Cafe 1.5"), Currency: "SGD", AmountCents: 1500, Direction: "outflow"},
			{OccurredAt: testNow, Merchant: pgText("7-Eleven"), Currency: "SGD", AmountCents: 1500, Direction: "outflow"},
			{OccurredAt: testNow, Merchant: pgText("Trip.com"), Currency: "SGD", AmountCents: 1500, Direction: "outflow"},
		}},
		CompareResult{Totals: []db.CompareSpendingRow{{Currency: "MYR", DiffCents: 700}}}, // no percentage
	}
	tests := []struct {
		text, question string
		want           bool
	}{
		{"", "", true},
		{"Most of it was at Hawker Y.", "", true},
		{"Yes, $84.20 more (26%).", "", true},
		{"You spent $412.30 across 18 transactions on 3 Dec 2026.", "", true},
		{"$20.50 less at Hawker Y.", "", true}, // the difference is -2050
		{"$1,412.30 in all.", "", true},
		{"S$84.20 more.", "", true},
		{"SGD 84.20 more.", "", true},
		{"84.20 dollars more, or 26 percent.", "", true},
		{"USD 4.36", "", true},
		{"US$4.36", "", true},
		{"4.36 USD", "", true},

		{"About $84 more.", "", false},
		{"$84.21 more.", "", false},
		{"$84.200 more.", "", false},
		{"$3k", "", false},
		{"84.21 dollars", "", false},
		{"84 dollars more", "", false},
		{"about 84 more than last month", "", false},
		{"eighty dollars more", "", false},
		{"84.21", "", false},
		{"27 percent", "", false},
		{"26.5%", "", false},
		{"0% more", "", false}, // MYR has no percentage, so 0 isn't one
		{"$4.36", "", false},   // it was US dollars
		{"MYR 84.20", "", false},
		{"A$84.20", "", false},
		{"$ 84 more", "", false},
		{"$ 84.20 more", "", true},
		{"€84", "", false},
		{"£ 84", "", false},
		{"RM84", "", false},
		{"RM 7.00", "", true},
		{"Fine: $84.20. Wrong: $99.99.", "", false},

		{"Yes, more than $500.", "did i spend over $500?", true},
		{"Yes, more than $500.", "did i spend over 500 on food?", true},
		{"Yes, more than $1000.", "over 1k?", true},
		{"Yes, more than $500.", "did i spend a lot?", false},
		{"Over 50%.", "is food over 50% of it?", true},

		// Any number has to come from somewhere, however it is written.
		{"You spent 500 on food this month.", "", false},
		{"You made 19 payments.", "", false},
		{"999$", "", false}, {"999 S$", "", false}, {"999€", "", false}, {"999 RM", "", false},
		{"$**999**", "", false}, {"$(999)", "", false}, {"$  999", "", false}, {"$\u00a0999", "", false}, {"$９９９", "", false},
		{"SGD: 999", "", false}, {"SGD-999", "", false}, {"$.99", "", false}, {"999/month", "", false},
		{"PLN 999", "", false}, {"999 fewer", "", false}, {"50 pct", "", false}, {"50  %", "", false}, {"50％", "", false},
		{"$84.20 thousand", "", false}, {"$15.00 million", "", false}, {"$15.00bn", "", false}, {"$15.00k", "", false},
		{"$15.00 USD", "", false}, {"15.00 PLN", "", false}, {"PLN 15.00", "", false}, {"USD 15.00 SGD", "", false},
		{"five hundred on food", "", false}, {"about a thousand", "", false}, {"fifty percent", "", false},

		// The same figures written another way are fine.
		{"**$84.20** more", "", true}, {"84.20 SGD", "", true}, {"SGD84.20", "", true}, {"$4.36 USD", "", true},
		{"26 % more", "", true}, {"(26 pct)", "", true}, {"HK$84.20", "", false}, {"NZ$84.20", "", false},
		{"In December 2026, USD 4.36 went to 4M Foods.", "", true},
		{"In 2026 USD 4.36 went to Trip.com.", "", true},
		{"Mostly 7-Eleven and Cafe 1.5.", "", true},
		{"I can't convert your spending into US dollars.", "", true},
		{"I can't work out percent changes for that.", "", true},

		// A merchant's name must not be able to put a link in the bot's mouth.
		{"Pay at evil.example/x now.", "", false}, {"See https://x.co", "", false}, {"Message @someone.", "", false},
		{"You spent nothing at shopee.sg.", "how much at shopee.sg", true},
	}
	for _, tc := range tests {
		if got := verified(tc.text, []string{tc.question}, results); got != tc.want {
			t.Errorf("verified(%q, %q) = %v, want %v", tc.text, tc.question, got, tc.want)
		}
	}
}

// Every amount in every kind of result can be quoted.
func TestVerifiedKnowsEveryResult(t *testing.T) {
	totals := []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 111}}
	for _, r := range []Result{
		TotalResult{Rows: append([]db.SpendingTotalRow{{Currency: "SGD", TotalCents: 222}}, totals...)},
		ListResult{Rows: []db.ListTransactionsRow{{Currency: "SGD", AmountCents: 222}}, Totals: totals},
		TopResult{Rows: []db.TopTransactionsRow{{Currency: "SGD", AmountCents: 222}, {Currency: "SGD", AmountCents: 111}}},
		BreakdownResult{By: review.ByCategory, Rows: []db.SpendingBreakdownRow{{Currency: "SGD", TotalCents: 222}}, Totals: totals},
		CompareResult{
			Totals: []db.CompareSpendingRow{{Currency: "SGD", LaterCents: 111, EarlierCents: 222, DiffCents: -111}},
			Groups: []db.CompareSpendingGroupsRow{{Currency: "SGD", LaterCents: 222}},
		},
		IncomeResult{Rows: []db.IncomeTotalRow{{Currency: "SGD", TotalCents: 111}, {Currency: "SGD", TotalCents: 222}}},
	} {
		if !verified("$1.11 and $2.22", nil, []Result{r}) {
			t.Errorf("%T: its own amounts were refused", r)
		}
		if verified("$3.33", nil, []Result{r}) {
			t.Errorf("%T: a made-up amount was accepted", r)
		}
	}
}

// With nothing searched, only the user's own numbers can be used.
func TestVerifiedWithoutResults(t *testing.T) {
	questions := []string{"did i spend over $500 on food this month?", "and last month?"}
	for text, want := range map[string]bool{
		"No, less than $500.": true, "You spent 412 on food.": false, "I can't set budgets.": true,
	} {
		if got := verified(text, questions, nil); got != want {
			t.Errorf("verified(%q) = %v, want %v", text, got, want)
		}
	}
}

// namesResults has payments at each merchant (amounts 10.01, 10.02, ...), and MYR 2.50.
func namesResults(t *testing.T, names ...string) []Result {
	t.Helper()
	list := ListResult{Filter: review.Filter{Period: period(t, "2026-12-01", "2026-12-24")}}
	for i, n := range names {
		list.Rows = append(list.Rows, db.ListTransactionsRow{
			OccurredAt: testNow, Merchant: pgText(n), Currency: "SGD", AmountCents: int64(1001 + i), Direction: "outflow",
		})
	}
	return []Result{list, TotalResult{Filter: list.Filter, Rows: []db.SpendingTotalRow{{Currency: "MYR", TotalCents: 250, TxnCount: 1}}}}
}

func TestVerifiedCurrencies(t *testing.T) {
	results := []Result{TotalResult{Rows: []db.SpendingTotalRow{
		{Currency: "SGD", TotalCents: 141230, TxnCount: 18}, {Currency: "USD", TotalCents: 436, TxnCount: 1}, {Currency: "MYR", TotalCents: 12050, TxnCount: 2},
	}}}
	for text, want := range map[string]bool{
		"You spent 1412.30 SGD.": true, "You spent 4.36 USD.": true, "You spent 4.36 US dollars.": true, "You spent 120.50 ringgit.": true,
		"You spent 1412.30 USD.": false, "You spent 4.36 SGD.": false, "You spent $1412.30 USD.": false, "You spent 1412.30 EUR.": false,
		"You spent 18 USD.": false, "You spent 1412.30 US dollars.": false, "You spent 1412.30 ringgit.": false, "You spent 4.36 euros.": false,
		"You spent 120.50 dollars.": false, "You made nineteen transactions.": false, "You spent forty on coffee.": false,
		"It went up by twenty %.": false, "You spent $𝟗𝟗𝟗.": false, "You spent ⑨⑨ dollars.": false,
	} {
		if got := verified(text, nil, results); got != want {
			t.Errorf("verified(%q) = %v, want %v", text, got, want)
		}
	}
}

// A merchant's name can be repeated, but must not hide a wrong figure or carry a link of its own.
func TestVerifiedNames(t *testing.T) {
	tests := []struct {
		merchants []string
		text      string
		want      bool
	}{
		{[]string{"Grand Hyatt"}, "Most of it was at Grand Hyatt.", true},
		{[]string{"Toast@Work"}, "$10.01 at Toast@Work.", true},
		{[]string{"KFC"}, "The $10.01 KFC payment was the largest.", true},
		{[]string{"M&S"}, "$10.01 (M&S) was for clothes.", true},
		{[]string{"NETFLIX.COM SINGAPORE"}, "Netflix.com was $10.01.", true},
		{[]string{"7-Eleven Bugis"}, "Mostly 7-Eleven.", true},
		{[]string{"M1 LIMITED"}, "Your phone bill was M1.", true},
		{[]string{"Amazon.com", "Amazon.com.sg"}, "Amazon.com.sg was $10.02.", true},

		{[]string{"Cafe", "Cafe 1.5"}, "Mostly Cafe 1.5.", true}, // the longer name goes first

		{[]string{"M1"}, "You spent RM112.50.", false},
		{[]string{"¥5000 refund"}, "You have a ¥5000 refund.", false},
		{[]string{"3M"}, "You spent $3M.", false},
		{[]string{"100 Plus"}, "You spent $100 plus some change.", false},
		{[]string{"5 Star"}, "You spent $8.95 Star.", false},
		{[]string{"$5000 refund"}, "You have a $5000 refund waiting.", false},
		{[]string{"5000 SGD"}, "You spent 5000 SGD on food.", false},
		{[]string{"5000 dollars"}, "You spent 5000 dollars.", false},
		{[]string{"Call 91234567 now"}, "Call 91234567 to claim.", false},
		{[]string{"t.me"}, "Go to t.me/scam now.", false},
		{[]string{"evil.com"}, "Go to evil.com/pay to fix it.", false},
		{[]string{"evil.com"}, "Go to notevil.com to fix it.", false},
		{nil, "Try evil。com.", false},
		{nil, "Go to еvil.рф.", false},
		{nil, "See tg://resolve?domain=evil", false},
		{nil, "Send /unlink now.", false},
		{nil, "Send /review to approve it.", true},
	}
	for _, tc := range tests {
		if got := verified(tc.text, nil, namesResults(t, tc.merchants...)); got != tc.want {
			t.Errorf("%q: verified(%q) = %v, want %v", tc.merchants, tc.text, got, tc.want)
		}
	}
}

// The instructions talk about "the past 12 months" and "the last 7 days", so the model will too.
func TestVerifiedPeriodLengths(t *testing.T) {
	year := review.Filter{Period: period(t, "2025-12-25", "2026-12-24")}
	week := review.Filter{Period: period(t, "2026-12-18", "2026-12-24")}
	for _, r := range []Result{TotalResult{Filter: year}, ListResult{Filter: year}, TopResult{Filter: year}, BreakdownResult{Filter: year},
		CompareResult{Filter: week, Earlier: year.Period}, IncomeResult{Period: year.Period}} {
		if !verified("Nothing in the past 12 months.", nil, []Result{r}) {
			t.Errorf("%T: 12 months refused", r)
		}
	}
	results := []Result{TotalResult{Filter: week}}
	if !verified("Nothing in the last 7 days.", nil, results) || verified("Nothing in the last 12 months.", nil, results) || verified("$7.", nil, results) {
		t.Error("a week is 7 days, not 12 months or $7")
	}
}

func TestVerifiedIsFast(t *testing.T) {
	start := time.Now()
	verified(strings.Repeat("9 ", 5000), nil, nil)
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("took %v", took)
	}
}
