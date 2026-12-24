package assistant

import (
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/money"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const (
	maxRows     = 20 // how many rows of a result the model sees
	maxNameSize = 60 // runes of a merchant's name the model sees
)

// sgt is Singapore time, fixed +08:00 for the same reason as review's (no tzdata needed).
var sgt = time.FixedZone("SGT", 8*60*60)

// Result is what one search found: one of the types below. The caller formats it for the user
// with a type switch; resultText writes it for the model.
type Result interface{ isResult() }

type TotalResult struct {
	Filter review.Filter
	Rows   []db.SpendingTotalRow
}

// ListResult is the newest transactions. Totals covers every match, not only Rows.
type ListResult struct {
	Filter review.Filter
	Rows   []db.ListTransactionsRow
	Totals []db.SpendingTotalRow
}

// TopResult is the highest payments, or the lowest.
type TopResult struct {
	Filter  review.Filter
	Highest bool
	Rows    []db.TopTransactionsRow
}

// BreakdownResult is spending per category or merchant. Totals covers every group, not only Rows.
type BreakdownResult struct {
	Filter review.Filter
	By     review.GroupBy
	Rows   []db.SpendingBreakdownRow
	Totals []db.SpendingTotalRow
}

// CompareResult is Filter's period against Earlier. By and Groups are empty when nobody asked
// what changed.
type CompareResult struct {
	Filter  review.Filter
	Earlier review.Period
	By      review.GroupBy
	Totals  []db.CompareSpendingRow
	Groups  []db.CompareSpendingGroupsRow
}

type IncomeResult struct {
	Period review.Period
	Rows   []db.IncomeTotalRow
}

func (TotalResult) isResult()     {}
func (ListResult) isResult()      {}
func (TopResult) isResult()       {}
func (BreakdownResult) isResult() {}
func (CompareResult) isResult()   {}
func (IncomeResult) isResult()    {}

// resultText is a result as the model reads it: what was searched, then one line per row, at most
// maxRows. No IDs, notes or card numbers. Amounts are written the way the user sees them, so the
// model can copy them.
func resultText(r Result) string {
	switch r := r.(type) {
	case TotalResult:
		var lines []string
		for _, t := range r.Rows {
			lines = append(lines, money.Format(t.TotalCents, t.Currency)+" across "+plural(t.TxnCount))
		}
		return section("Spending"+describe(r.Filter), lines)

	case ListResult:
		var lines []string
		for _, t := range r.Rows[:min(len(r.Rows), maxRows)] {
			amount := money.Format(t.AmountCents, t.Currency)
			if t.Direction == "inflow" {
				amount += " received"
			}
			lines = append(lines, row(day(t.OccurredAt), name(t.Merchant), t.Category.String, amount))
		}
		count := max(countOf(r.Totals), int64(len(r.Rows))) // a payment recorded between the two queries
		if len(lines) > 0 {
			lines = append(lines, fmt.Sprintf("Total of all %d: %s", count, amounts(r.Totals)))
		}
		return section("Transactions, newest first"+describe(r.Filter)+shown(min(len(r.Rows), maxRows), count), lines)

	case TopResult:
		title := "Lowest payments"
		if r.Highest {
			title = "Highest payments"
		}
		var lines []string
		for _, t := range r.Rows {
			lines = append(lines, row(day(t.OccurredAt), name(t.Merchant), t.Category.String, money.Format(t.AmountCents, t.Currency)))
		}
		return section(title+describe(r.Filter), lines)

	case BreakdownResult:
		var lines []string
		groups := int64(0)
		for _, g := range r.Rows {
			groups = g.GroupCount
			lines = append(lines, row(groupName(g.GroupName), money.Format(g.TotalCents, g.Currency), plural(g.TxnCount)))
		}
		if len(lines) > 0 {
			lines = append(lines, "Total: "+amounts(r.Totals))
		}
		return section("Spending by "+string(r.By)+describe(r.Filter)+shown(len(r.Rows), groups), lines)

	case CompareResult:
		var lines []string
		for _, t := range r.Totals {
			lines = append(lines, money.Format(t.LaterCents, t.Currency)+", was "+money.Format(t.EarlierCents, t.Currency)+
				": "+Change(t.DiffCents, t.Currency, t.HasPercent, t.Percent))
		}
		if len(r.Groups) > 0 {
			lines = append(lines, "Biggest changes by "+string(r.By)+":")
		}
		for _, g := range r.Groups {
			lines = append(lines, row(groupName(g.GroupName), money.Format(g.LaterCents, g.Currency)+", was "+
				money.Format(g.EarlierCents, g.Currency)+": "+Change(g.DiffCents, g.Currency, false, 0)))
		}
		return section("Spending"+describe(r.Filter)+" compared with "+r.Earlier.Label, lines)

	case IncomeResult:
		var lines []string
		for _, i := range r.Rows {
			kind := "earned"
			if i.Type == "credit" {
				kind = "cashback and interest"
			}
			lines = append(lines, row(oneLine(i.Category), kind, money.Format(i.TotalCents, i.Currency), plural(i.TxnCount)))
		}
		return section("Money in, "+r.Period.Label, lines)
	}

	return "" // no other type can be a Result
}

func section(title string, lines []string) string {
	if len(lines) == 0 {
		return title + ":\nNothing found."
	}
	return title + ":\n" + strings.Join(lines, "\n")
}

// describe is the filters and dates, e.g. `, merchant contains "grab", category Food, 1–24 Dec 2026`.
func describe(f review.Filter) string {
	text := ""
	if f.Merchant != nil {
		text += fmt.Sprintf(", merchant contains %q", oneLine(*f.Merchant))
	}
	if f.Category != nil {
		text += ", category " + *f.Category
	}
	return text + ", " + f.Period.Label
}

func shown(n int, of int64) string {
	if int64(n) >= of {
		return ""
	}
	return fmt.Sprintf(" (%d of %d shown)", n, of)
}

// Change is a difference in words, e.g. "$84.20 more (26%)".
func Change(diff int64, currency string, hasPercent bool, percent int64) string {
	if diff == 0 {
		return "the same"
	}
	word := "more"
	if diff < 0 {
		word, diff, percent = "less", -diff, -percent
	}
	text := money.Format(diff, currency) + " " + word
	if hasPercent {
		text += fmt.Sprintf(" (%d%%)", percent)
	}
	return text
}

func row(cells ...string) string { return strings.Join(cells, " | ") }

func day(t time.Time) string { return t.In(sgt).Format("2 Jan 2006") }

func plural(n int64) string {
	if n == 1 {
		return "1 transaction"
	}
	return fmt.Sprintf("%d transactions", n)
}

func countOf(totals []db.SpendingTotalRow) int64 {
	n := int64(0)
	for _, t := range totals {
		n += t.TxnCount
	}
	return n
}

func amounts(totals []db.SpendingTotalRow) string {
	var all []string
	for _, t := range totals {
		all = append(all, money.Format(t.TotalCents, t.Currency))
	}
	return strings.Join(all, ", ")
}

func name(merchant pgtype.Text) string { return groupName(merchant.String) }

func groupName(s string) string {
	if s = oneLine(s); s == "" {
		return "unknown merchant"
	}
	return s
}

// oneLine keeps a name that came from a bank message to one short line, so it can't pass for
// another row.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(strings.ReplaceAll(s, "|", " ")), " ")
	if r := []rune(s); len(r) > maxNameSize {
		return string(r[:maxNameSize]) + "…"
	}
	return s
}
