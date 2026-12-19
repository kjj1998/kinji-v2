package bot

import (
	"fmt"
	"html"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

func TestFormatAmount(t *testing.T) {
	cases := []struct {
		cents    int64
		currency string
		want     string
	}{
		{0, "SGD", "$0.00"},
		{5, "SGD", "$0.05"},
		{50, "SGD", "$0.50"},
		{100, "SGD", "$1.00"},
		{1230, "SGD", "$12.30"},
		{100000, "SGD", "$1000.00"},
		{1230, "USD", "USD 12.30"},
		{5, "JPY", "JPY 0.05"},
		{-5, "SGD", "-$0.05"},
		{-1230, "SGD", "-$12.30"},
		{-1230, "USD", "-USD 12.30"},
	}
	for _, c := range cases {
		if got := formatAmount(c.cents, c.currency); got != c.want {
			t.Errorf("formatAmount(%d, %q) = %q, want %q", c.cents, c.currency, got, c.want)
		}
	}
}

func TestFormatWhen(t *testing.T) {
	cases := []struct {
		in   time.Time
		want string
	}{
		{time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC), "Fri 20 Nov, 12:00"},
		{time.Date(2026, 11, 30, 17, 30, 0, 0, time.UTC), "Tue 1 Dec, 01:30"},
		{time.Date(2026, 12, 31, 16, 5, 0, 0, time.UTC), "Fri 1 Jan, 00:05"},
		{time.Date(2026, 11, 20, 15, 59, 0, 0, time.UTC), "Fri 20 Nov, 23:59"},
		{time.Date(2026, 11, 20, 4, 0, 0, 0, time.FixedZone("EST", -5*60*60)), "Fri 20 Nov, 17:00"},
	}
	for _, c := range cases {
		if got := formatWhen(c.in); got != c.want {
			t.Errorf("formatWhen(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func cardRow(change func(*db.GetTransactionForReviewRow)) db.GetTransactionForReviewRow {
	row := db.GetTransactionForReviewRow{
		ID:          uuid.MustParse("00000000-0000-0000-0000-0000000000aa"),
		OccurredAt:  time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC),
		MerchantRaw: pgtype.Text{String: "MYACTIVESG PLUS", Valid: true},
		Merchant:    pgtype.Text{String: "MyActiveSG", Valid: true},
		AmountCents: 300,
		Currency:    "SGD",
		Direction:   "outflow",
		Category:    pgtype.Text{String: "Health", Valid: true},
		Card:        pgtype.Text{String: "Visa 1234", Valid: true},
		Confidence:  pgtype.Float4{Float32: 0.6, Valid: true},
		Status:      "needs_review",
	}
	if change != nil {
		change(&row)
	}
	return row
}

func TestFormatCard(t *testing.T) {
	cases := []struct {
		name   string
		change func(*db.GetTransactionForReviewRow)
		want   string
	}{
		{
			name: "full row",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Notes = pgtype.Text{String: "swim", Valid: true}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)\n" +
				"Note: swim",
		},
		{
			name: "HTML in merchant, card, category and note is escaped",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Merchant = pgtype.Text{String: "A&B <Cafe>", Valid: true}
				r.Card = pgtype.Text{String: "<i>Visa</i>", Valid: true}
				r.Category = pgtype.Text{String: "Food & Drink", Valid: true}
				r.Notes = pgtype.Text{String: "</b> oops", Valid: true}
			},
			want: "<b>A&amp;B &lt;Cafe&gt;</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · &lt;i&gt;Visa&lt;/i&gt;\n" +
				"Category: Food &amp; Drink (60%)\n" +
				"Note: &lt;/b&gt; oops",
		},
		{
			name: "NULL merchant falls back to the raw name",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Merchant = pgtype.Text{}
			},
			want: "<b>MYACTIVESG PLUS</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)",
		},
		{
			name: "both merchant names NULL",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Merchant = pgtype.Text{}
				r.MerchantRaw = pgtype.Text{}
			},
			want: "<b>Unknown merchant</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)",
		},
		{
			name: "inflow gets a plus",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Direction = "inflow"
			},
			want: "<b>MyActiveSG</b> +$3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)",
		},
		{
			name: "no card leaves no separator",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Card = pgtype.Text{}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00\n" +
				"Category: Health (60%)",
		},
		{
			name: "NULL category is none, without a percentage",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Category = pgtype.Text{}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: none",
		},
		{
			name: "NULL confidence drops the percentage",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Confidence = pgtype.Float4{}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health",
		},
		{
			name: "confidence rounds to a whole percent",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Confidence = pgtype.Float4{Float32: 0.876, Valid: true}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (88%)",
		},
		{
			name: "blank note adds no line",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Notes = pgtype.Text{String: " \t ", Valid: true}
			},
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatCard(cardRow(c.change)); got != c.want {
				t.Errorf("formatCard:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestPendingRow(t *testing.T) {
	in := db.ListPendingReviewsRow{
		ID:          uuid.MustParse("00000000-0000-0000-0000-0000000000aa"),
		OccurredAt:  time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC),
		MerchantRaw: pgtype.Text{String: "MYACTIVESG PLUS", Valid: true},
		Merchant:    pgtype.Text{String: "MyActiveSG", Valid: true},
		AmountCents: 300,
		Currency:    "SGD",
		Direction:   "outflow",
		Category:    pgtype.Text{String: "Health", Valid: true},
		Card:        pgtype.Text{String: "Visa 1234", Valid: true},
		Confidence:  pgtype.Float4{Float32: 0.6, Valid: true},
		Notes:       pgtype.Text{String: "swim", Valid: true},
	}

	got := pendingRow(in)

	src := reflect.ValueOf(in)
	dst := reflect.ValueOf(got)
	for i := range src.NumField() {
		name := src.Type().Field(i).Name
		if src.Field(i).IsZero() {
			t.Errorf("test input leaves %s zero; give it a value so the copy is checked", name)
			continue
		}
		out := dst.FieldByName(name)
		if !out.IsValid() {
			t.Errorf("GetTransactionForReviewRow has no field %s", name)
			continue
		}
		if !reflect.DeepEqual(out.Interface(), src.Field(i).Interface()) {
			t.Errorf("%s = %v, want %v", name, out.Interface(), src.Field(i).Interface())
		}
	}

	if got.Status != "needs_review" {
		t.Errorf("Status = %q, want needs_review", got.Status)
	}
	if got.ReviewedAt != nil {
		t.Errorf("ReviewedAt = %v, want nil", got.ReviewedAt)
	}
}

func TestFormatResolved(t *testing.T) {
	cases := []struct {
		name   string
		change func(*db.GetTransactionForReviewRow)
		result string
		want   string
	}{
		{
			name:   "approved",
			result: "Approved",
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)\n" +
				"\n" +
				"✅ Approved",
		},
		{
			name:   "result is escaped",
			result: "Food & Drink (remembered)",
			want: "<b>MyActiveSG</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)\n" +
				"\n" +
				"✅ Food &amp; Drink (remembered)",
		},
		{
			name: "card is escaped once, not twice",
			change: func(r *db.GetTransactionForReviewRow) {
				r.Merchant = pgtype.Text{String: "A&B", Valid: true}
			},
			result: "Approved",
			want: "<b>A&amp;B</b> $3.00\n" +
				"Fri 20 Nov, 12:00 · Visa 1234\n" +
				"Category: Health (60%)\n" +
				"\n" +
				"✅ Approved",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatResolved(cardRow(c.change), c.result); got != c.want {
				t.Errorf("formatResolved:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestFormatReviewHeader(t *testing.T) {
	cases := []struct {
		total int64
		want  string
	}{
		{0, "Nothing to review 🎉"},
		{1, "1 transaction to review"},
		{2, "2 transactions to review"},
		{7, "7 transactions to review"},
		{1234, "1234 transactions to review"},
	}
	for _, c := range cases {
		if got := formatReviewHeader(c.total); got != c.want {
			t.Errorf("formatReviewHeader(%d) = %q, want %q", c.total, got, c.want)
		}
	}
}

func TestFormatSpending(t *testing.T) {
	november := review.Period{
		Start: time.Date(2026, 10, 31, 16, 0, 0, 0, time.UTC),
		End:   time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC),
		Label: "November 2026",
	}
	food := pgtype.Text{String: "Food", Valid: true}

	cases := []struct {
		name   string
		report review.SpendingReport
		want   string
	}{
		{
			name: "totals, categories and a reminder",
			report: review.SpendingReport{
				Period: november,
				Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 60020}},
				ByCategory: []db.SpendingByCategoryRow{
					{Category: food, Currency: "SGD", TotalCents: 42000, TxnCount: 31},
					{Currency: "SGD", TotalCents: 18020, TxnCount: 4},
				},
				Unreviewed: 3,
			},
			want: "<b>Spending, November 2026</b>\n" +
				"$600.20\n" +
				"\n" +
				"Food $420.00 (31)\n" +
				"Uncategorized $180.20 (4)\n" +
				"\n" +
				"3 transactions still need review.",
		},
		{
			name: "one total line per currency",
			report: review.SpendingReport{
				Period: november,
				Totals: []db.SpendingTotalRow{
					{Currency: "SGD", TotalCents: 60020},
					{Currency: "USD", TotalCents: 1500},
				},
			},
			want: "<b>Spending, November 2026</b>\n" +
				"$600.20\n" +
				"USD 15.00",
		},
		{
			name:   "nothing spent shows zero",
			report: review.SpendingReport{Period: november},
			want: "<b>Spending, November 2026</b>\n" +
				"$0.00",
		},
		{
			name: "category filter has no breakdown",
			report: review.SpendingReport{
				Period: november,
				Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 42000}},
			},
			want: "<b>Spending, November 2026</b>\n" +
				"$420.00",
		},
		{
			name: "one unreviewed is singular",
			report: review.SpendingReport{
				Period:     november,
				Unreviewed: 1,
			},
			want: "<b>Spending, November 2026</b>\n" +
				"$0.00\n" +
				"\n" +
				"1 transaction still needs review.",
		},
		{
			name: "category order is kept",
			report: review.SpendingReport{
				Period: november,
				Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 600}},
				ByCategory: []db.SpendingByCategoryRow{
					{Category: pgtype.Text{String: "Transport", Valid: true}, Currency: "SGD", TotalCents: 500, TxnCount: 2},
					{Category: food, Currency: "SGD", TotalCents: 100, TxnCount: 1},
				},
			},
			want: "<b>Spending, November 2026</b>\n" +
				"$6.00\n" +
				"\n" +
				"Transport $5.00 (2)\n" +
				"Food $1.00 (1)",
		},
		{
			name: "label and category are escaped",
			report: review.SpendingReport{
				Period: review.Period{Label: "<Nov & Dec>"},
				Totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 100}},
				ByCategory: []db.SpendingByCategoryRow{
					{Category: pgtype.Text{String: "Food & <Drink>", Valid: true}, Currency: "SGD", TotalCents: 100, TxnCount: 1},
				},
			},
			want: "<b>Spending, &lt;Nov &amp; Dec&gt;</b>\n" +
				"$1.00\n" +
				"\n" +
				"Food &amp; &lt;Drink&gt; $1.00 (1)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := formatSpending(c.report); got != c.want {
				t.Errorf("formatSpending:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func listFilter(t *testing.T) review.Filter {
	t.Helper()
	p, err := review.PeriodFromDates("2026-11-01", "2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	return review.Filter{Period: p}
}

func TestFormatListFillsBudget(t *testing.T) {
	for _, tc := range []struct {
		name, merchant string
		minShown       int
	}{
		{"plain", "Toast Box Raffles Place Pte Ltd", 50},
		{"escaped", "A&W <Jewel> Restaurant & Bar Pte Ltd", 20},
		{"emoji", "Café ☕ Kopi 🍵🍵🍵 Tanjong Pagar Plaza", 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]db.ListTransactionsRow, review.MaxListRows)
			for i := range rows {
				rows[i] = db.ListTransactionsRow{
					OccurredAt:  time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC),
					Merchant:    pgtype.Text{String: tc.merchant, Valid: true},
					AmountCents: 123456,
					Currency:    "SGD",
					Direction:   "outflow",
				}
			}
			totals := []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 99999999, TxnCount: 150}}

			out := formatList(listFilter(t), rows, totals)

			if maxMessageUnits != 4000 {
				t.Errorf("maxMessageUnits = %d, want 4000", maxMessageUnits)
			}
			if n := len(utf16.Encode([]rune(out))); n > maxMessageUnits {
				t.Errorf("message HTML is %d UTF-16 units, want at most %d", n, maxMessageUnits)
			}
			// What Telegram counts: UTF-16 code units (an emoji is 2) of the parsed text.
			if n := len(utf16.Encode([]rune(html.UnescapeString(out)))); n > 4096 {
				t.Errorf("message is %d UTF-16 units, want at most 4096", n)
			}
			lines := strings.Split(out, "\n")
			shown := len(lines) - 2 // header and footer
			wantFooter := fmt.Sprintf("Showing %d of 150 · $999999.99", shown)
			if lines[len(lines)-1] != wantFooter {
				t.Errorf("footer = %q, want %q", lines[len(lines)-1], wantFooter)
			}
			if shown < tc.minShown {
				t.Errorf("shown %d rows, want at least %d", shown, tc.minShown)
			}
			if shown >= len(rows) {
				t.Fatalf("all %d rows fit; the test must fill the message", shown)
			}
			// It stopped because the next row wouldn't fit, not earlier.
			{
				used := len(utf16.Encode([]rune(out)))
				next := len(utf16.Encode([]rune(lines[1]))) + 1
				if used+next <= maxMessageUnits-10 {
					t.Errorf("stopped at %d rows with room for more (%d units)", shown, used)
				}
			}
		})
	}
}

func TestFormatListFooter(t *testing.T) {
	row := db.ListTransactionsRow{
		OccurredAt: time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC), AmountCents: 680, Currency: "SGD", Direction: "outflow",
	}
	for _, tc := range []struct {
		name   string
		rows   int
		totals []db.SpendingTotalRow
		want   string
	}{
		{"one", 1, []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 680, TxnCount: 1}}, "1 transaction · $6.80"},
		{"all shown", 3, []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 2040, TxnCount: 3}}, "3 transactions · $20.40"},
		{"some shown", 3, []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 2040, TxnCount: 7}}, "Showing 3 of 7 · $20.40"},
		{"currencies", 3, []db.SpendingTotalRow{
			{Currency: "SGD", TotalCents: 41230, TxnCount: 2},
			{Currency: "USD", TotalCents: 2000, TxnCount: 1},
		}, "3 transactions · $412.30 · USD 20.00"},
		{"no totals", 2, nil, "2 transactions"},
		{"total behind the list", 3, []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 1360, TxnCount: 2}}, "3 transactions · $13.60"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]db.ListTransactionsRow, tc.rows)
			for i := range rows {
				rows[i] = row
			}
			out := formatList(listFilter(t), rows, tc.totals)
			lines := strings.Split(out, "\n")
			if got := lines[len(lines)-1]; got != tc.want {
				t.Errorf("footer = %q, want %q", got, tc.want)
			}
			if len(lines) != tc.rows+2 {
				t.Errorf("lines = %d, want %d", len(lines), tc.rows+2)
			}
		})
	}
}

func TestFormatListUnknownMerchant(t *testing.T) {
	rows := []db.ListTransactionsRow{{
		OccurredAt:  time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC), // 1 Dec 01:00 SGT
		AmountCents: 680, Currency: "USD", Direction: "inflow",
	}}
	out := formatList(listFilter(t), rows, nil)
	if !strings.Contains(out, "\n1 Dec  Unknown merchant  +USD 6.80\n") {
		t.Errorf("out = %q, want the SGT date, Unknown merchant and +USD 6.80", out)
	}
}
