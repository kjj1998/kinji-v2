package chat

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/money"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const (
	maxListRows  = 50 // of a list of transactions on a card
	maxNameRunes = 60
)

// sgt is Singapore time, fixed +08:00: no daylight saving, and no tzdata needed on Lambda.
var sgt = time.FixedZone("SGT", 8*60*60)

// A card is one result as the app shows it. Everything is text: the app adds nothing up. Installed
// apps can be older than this code, so only add fields.
type card struct {
	Title    string    `json:"title"`
	Totals   []total   `json:"totals"` // one for each currency
	Sections []section `json:"sections"`
	Footer   *string   `json:"footer"`
}

type total struct {
	Amount string `json:"amount"`
	Note   string `json:"note"`
}

type section struct {
	Title *string `json:"title"`
	Rows  []row   `json:"rows"`
}

type row struct {
	ID     *uuid.UUID `json:"id"` // when the row is a transaction
	Name   string     `json:"name"`
	Note   *string    `json:"note"`
	Amount string     `json:"amount"`
	Tone   *string    `json:"tone"`  // in: money in. up, down: more or less spending
	Share  *float64   `json:"share"` // 0 to 1, the length of its bar
}

func toCard(r assistant.Result, now time.Time) card {
	var c card
	nothing := "No spending found."
	switch r := r.(type) {
	case assistant.TotalResult:
		c = card{Title: title("", r.Filter), Totals: totals(r.Rows)}
	case assistant.ListResult:
		c = listCard(r, now)
	case assistant.TopResult:
		c = topCard(r, now)
	case assistant.BreakdownResult:
		c = breakdownCard(r)
	case assistant.CompareResult:
		c = compareCard(r)
	case assistant.IncomeResult:
		c = incomeCard(r)
		nothing = "No income found."
	}

	// Lists, never null.
	if c.Totals == nil {
		c.Totals = []total{}
	}
	sections := []section{}
	for _, s := range c.Sections {
		if len(s.Rows) > 0 {
			sections = append(sections, s)
		}
	}
	c.Sections = sections
	if len(c.Totals) == 0 && len(c.Sections) == 0 {
		c.Footer = &nothing
	}
	return c
}

func totals(rows []db.SpendingTotalRow) []total {
	var all []total
	for _, r := range rows {
		all = append(all, total{amount(r.TotalCents, r.Currency), transactions(r.TxnCount)})
	}
	return all
}

// listCard is transactions, newest first. Its footer counts every match, not only the rows shown.
func listCard(r assistant.ListResult, now time.Time) card {
	var rows []row
	for _, t := range r.Rows[:min(len(r.Rows), maxListRows)] {
		one := row{ID: &t.ID, Name: name(t.Merchant.String), Amount: amount(t.AmountCents, t.Currency)}
		note := day(t.OccurredAt, now)
		if t.Direction == "inflow" {
			note += ", money back"
			one.Amount = "+" + one.Amount
			one.Tone = ptrTo("in")
		}
		one.Note = &note
		rows = append(rows, one)
	}

	count := int64(0)
	var parts []string
	for _, t := range r.Totals {
		count += t.TxnCount
		parts = append(parts, amount(t.TotalCents, t.Currency))
	}
	count = max(count, int64(len(r.Rows))) // a row written between the two queries
	footer := transactions(count)
	if int64(len(rows)) < count {
		footer = fmt.Sprintf("Showing %d of %d", len(rows), count)
	}
	footer = strings.Join(append([]string{footer}, parts...), ", ")
	return card{Title: title("Transactions", r.Filter), Sections: []section{{Rows: rows}}, Footer: &footer}
}

func topCard(r assistant.TopResult, now time.Time) card {
	which := "Lowest"
	if r.Highest {
		which = "Highest"
	}
	var rows []row
	for _, t := range r.Rows {
		rows = append(rows, row{ID: &t.ID, Name: name(t.Merchant.String), Note: ptrTo(day(t.OccurredAt, now)),
			Amount: amount(t.AmountCents, t.Currency)})
	}
	return card{Title: title(which, r.Filter), Sections: []section{{Rows: rows}}}
}

func breakdownCard(r assistant.BreakdownResult) card {
	c := card{Title: title("By "+string(r.By), r.Filter)}
	if len(r.Rows) == 0 {
		return c
	}
	biggest := map[string]int64{}
	for _, g := range r.Rows {
		biggest[g.Currency] = max(biggest[g.Currency], g.TotalCents)
	}
	var rows []row
	for _, g := range r.Rows {
		rows = append(rows, row{Name: name(g.GroupName), Note: ptrTo(transactions(g.TxnCount)),
			Amount: amount(g.TotalCents, g.Currency), Share: share(g.TotalCents, biggest[g.Currency])})
	}
	c.Totals = totals(r.Totals)
	c.Sections = []section{{Rows: rows}}
	if more := r.Rows[0].GroupCount - int64(len(rows)); more > 0 {
		c.Footer = ptrTo(fmt.Sprintf("and %d more", more))
	}
	return c
}

// compareCard is the two periods, then what changed most. The difference is under them.
func compareCard(r assistant.CompareResult) card {
	if len(r.Totals) == 0 {
		f := r.Filter
		f.Period.Label += " and " + r.Earlier.Label
		return card{Title: title("", f)}
	}

	var periods, changes []row
	var differences []string
	for _, t := range r.Totals {
		biggest := max(t.LaterCents, t.EarlierCents)
		periods = append(periods,
			row{Name: r.Filter.Period.Label, Amount: amount(t.LaterCents, t.Currency), Share: share(t.LaterCents, biggest)},
			row{Name: r.Earlier.Label, Amount: amount(t.EarlierCents, t.Currency), Share: share(t.EarlierCents, biggest)})
		differences = append(differences, commas(assistant.Change(t.DiffCents, t.Currency, t.HasPercent, t.Percent)))
	}
	for _, g := range r.Groups {
		one := row{Name: name(g.GroupName), Amount: amount(g.DiffCents, g.Currency), Tone: ptrTo("down")}
		if g.DiffCents > 0 {
			one.Amount, one.Tone = "+"+one.Amount, ptrTo("up")
		}
		changes = append(changes, one)
	}
	return card{
		Title:    title("", review.Filter{Merchant: r.Filter.Merchant, Category: r.Filter.Category}),
		Sections: []section{{Rows: periods}, {Title: ptrTo("Biggest changes"), Rows: changes}},
		Footer:   ptrTo(strings.Join(differences, ", ")),
	}
}

// incomeCard is what was earned, then cashback and interest, which aren't income.
func incomeCard(r assistant.IncomeResult) card {
	var earned, credits []row
	for _, i := range r.Rows {
		one := row{Name: name(i.Category), Note: ptrTo(transactions(i.TxnCount)), Amount: amount(i.TotalCents, i.Currency)}
		if i.Type != "credit" {
			earned = append(earned, one)
			continue
		}
		if i.Category == "Credit" {
			one.Name = "Cashback and interest"
		}
		credits = append(credits, one)
	}
	return card{Title: title("Income", review.Filter{Period: r.Period}), Sections: []section{{Rows: append(earned, credits...)}}}
}

// title says how the question was read: prefix, merchant, category and dates.
func title(prefix string, f review.Filter) string {
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	if f.Merchant != nil {
		parts = append(parts, name(*f.Merchant))
	}
	if f.Category != nil {
		parts = append(parts, *f.Category)
	}
	if len(parts) == 0 {
		parts = append(parts, "All spending")
	}
	if f.Period.Label != "" {
		parts = append(parts, f.Period.Label)
	}
	return strings.Join(parts, ", ")
}

// share is the length of a bar. Refunds can make a total negative.
func share(cents, biggest int64) *float64 {
	if cents <= 0 || biggest <= 0 {
		return ptrTo(0.0)
	}
	return ptrTo(float64(cents) / float64(biggest))
}

// day is a date in Singapore, with the year when it isn't this one.
func day(at, now time.Time) string {
	at = at.In(sgt)
	if at.Year() != now.In(sgt).Year() {
		return at.Format("Mon 2 Jan 2006")
	}
	return at.Format("Mon 2 Jan")
}

func name(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "Unknown merchant"
	}
	if r := []rune(s); len(r) > maxNameRunes {
		return string(r[:maxNameRunes]) + "…"
	}
	return s
}

func transactions(n int64) string {
	if n == 1 {
		return "1 transaction"
	}
	return fmt.Sprintf("%d transactions", n)
}

func amount(cents int64, currency string) string { return commas(money.Format(cents, currency)) }

var wholePart = regexp.MustCompile(`\d{4,}\.`)

// commas writes 1284.30 as 1,284.30, as the rest of the app does.
func commas(s string) string {
	return wholePart.ReplaceAllStringFunc(s, func(digits string) string {
		for i := len(digits) - 4; i > 0; i -= 3 {
			digits = digits[:i] + "," + digits[i:]
		}
		return digits
	})
}

func ptrTo[T any](v T) *T { return &v }
