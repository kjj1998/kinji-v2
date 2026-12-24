package bot

import (
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/money"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// maxNameRunes caps a merchant's name in a reply, so one name can't fill the message.
const maxNameRunes = 60

// formatAnswer is the reply to a typed question: the model's sentence, if any, then a block of
// figures for each result. It fits one message: when it gets long, the later blocks are shortened
// first.
func formatAnswer(a assistant.Answer) string {
	var parts []string
	room := maxMessageUnits
	if a.Text != "" {
		text := html.EscapeString(a.Text)
		parts = append(parts, text)
		room -= utf16Len(text) + len("\n\n")
	}

	var blocks []block
	later := 0 // the least the blocks still to come need
	for _, r := range a.Show {
		b := resultBlock(r)
		blocks = append(blocks, b)
		later += b.minUnits() + len("\n\n")
	}
	for _, b := range blocks {
		least := b.minUnits()
		if least > room {
			break
		}
		later -= least + len("\n\n")
		text := b.fit(max(least, room-later))
		parts = append(parts, text)
		room -= utf16Len(text) + len("\n\n")
	}

	return strings.Join(parts, "\n\n")
}

// block is one result: a bold header saying what was searched, its lines, and a footer that says
// how many lines are missing.
type block struct {
	header string
	lines  []string
	footer func(shown int) string // "" for none; nil means "and N more" when lines are left out
}

func (b block) end(shown int) string {
	if b.footer != nil {
		return b.footer(shown)
	}
	return more(len(b.lines) - shown)
}

func more(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprintf("and %d more", n)
}

// endUnits is room for the longest footer, with its newline: they differ only in their numbers.
func (b block) endUnits() int {
	n := len(b.lines)
	return 1 + max(utf16Len(b.end(0)), utf16Len(b.end(max(n-1, 0))), utf16Len(b.end(n)))
}

func (b block) minUnits() int { return utf16Len(b.header) + b.endUnits() }

// fit is the block with as many lines as units allows.
func (b block) fit(units int) string {
	used := b.minUnits()
	out := []string{b.header}
	for _, line := range b.lines {
		n := 1 + utf16Len(line)
		if used+n > units {
			break
		}
		used += n
		out = append(out, line)
	}
	if end := b.end(len(out) - 1); end != "" {
		out = append(out, end)
	}
	return strings.Join(out, "\n")
}

func resultBlock(r assistant.Result) block {
	var b block
	nothing := "No spending found."
	switch r := r.(type) {
	case assistant.TotalResult:
		b = block{header: questionHeader("", r.Filter), lines: totalLines(r.Rows)}
	case assistant.ListResult:
		b = listBlock(r)
	case assistant.TopResult:
		b = topBlock(r)
	case assistant.BreakdownResult:
		b = breakdownBlock(r)
	case assistant.CompareResult:
		b = compareBlock(r)
	case assistant.IncomeResult:
		b = incomeBlock(r)
		nothing = "No income found."
	}
	if len(b.lines) == 0 {
		return block{header: b.header, lines: []string{nothing}}
	}
	return b
}

// totalLines is one line per currency, e.g. "$412.30 across 18 transactions".
func totalLines(rows []db.SpendingTotalRow) []string {
	var lines []string
	for _, r := range rows {
		noun := "transactions"
		if r.TxnCount == 1 {
			noun = "transaction"
		}
		lines = append(lines, fmt.Sprintf("%s across %d %s", money.Format(r.TotalCents, r.Currency), r.TxnCount, noun))
	}
	return lines
}

// listBlock is transactions, newest first, e.g.
//
//	<b>Transactions · Food · 1–30 Nov 2026</b>
//	30 Nov  Toast Box  $6.80
//	28 Nov  NTUC  +$12.00
//	Showing 2 of 43 · $412.30
//
// The footer's count and amounts cover every match: "43 transactions · $412.30" when all are shown.
func listBlock(r assistant.ListResult) block {
	var lines []string
	for _, t := range r.Rows {
		amount := money.Format(t.AmountCents, t.Currency)
		if t.Direction == "inflow" {
			amount = "+" + amount
		}
		lines = append(lines, day(t.OccurredAt, r.Filter.Period)+"  "+displayName(t.Merchant.String)+"  "+amount)
	}

	count := int64(0)
	var amounts []string
	for _, t := range r.Totals {
		count += t.TxnCount
		amounts = append(amounts, money.Format(t.TotalCents, t.Currency))
	}
	count = max(count, int64(len(r.Rows))) // a row written between the two queries

	return block{header: questionHeader("Transactions", r.Filter), lines: lines, footer: func(shown int) string {
		var text string
		switch {
		case int64(shown) < count:
			text = fmt.Sprintf("Showing %d of %d", shown, count)
		case count == 1:
			text = "1 transaction"
		default:
			text = fmt.Sprintf("%d transactions", count)
		}
		return strings.Join(append([]string{text}, amounts...), " · ")
	}}
}

// topBlock is the highest or lowest payments, e.g.
//
//	<b>Lowest · Shopping · 1–30 Nov 2026</b>
//	14 Nov  Uniqlo  $89.90
func topBlock(r assistant.TopResult) block {
	title := "Lowest"
	if r.Highest {
		title = "Highest"
	}
	var lines []string
	for _, t := range r.Rows {
		lines = append(lines, day(t.OccurredAt, r.Filter.Period)+"  "+displayName(t.Merchant.String)+"  "+money.Format(t.AmountCents, t.Currency))
	}
	return block{header: questionHeader(title, r.Filter), lines: lines}
}

// breakdownBlock is the total, then spending per category or merchant, e.g.
//
//	<b>By category · 1–30 Nov 2026</b>
//	$614.30 across 14 transactions
//	Shopping  $308.90 (2)
//	and 4 more
func breakdownBlock(r assistant.BreakdownResult) block {
	b := block{header: questionHeader("By "+string(r.By), r.Filter)}
	if len(r.Rows) == 0 {
		return b
	}

	b.lines = totalLines(r.Totals)
	totals := len(b.lines)
	groups := int(r.Rows[0].GroupCount)
	for _, g := range r.Rows {
		b.lines = append(b.lines, fmt.Sprintf("%s  %s (%d)", displayName(g.GroupName), money.Format(g.TotalCents, g.Currency), g.TxnCount))
	}
	b.footer = func(shown int) string { return more(groups - max(shown-totals, 0)) }
	return b
}

// compareBlock is a period against an earlier one, then what changed most, e.g.
//
//	<b>Food · 1–24 Dec 2026 vs 1–24 Nov 2026</b>
//	$412.30 vs $328.10 · $84.20 more (26%)
//	Restaurant X  $96.00 more
func compareBlock(r assistant.CompareResult) block {
	f := r.Filter
	f.Period.Label += " vs " + r.Earlier.Label

	var lines []string
	for _, t := range r.Totals {
		lines = append(lines, money.Format(t.LaterCents, t.Currency)+" vs "+money.Format(t.EarlierCents, t.Currency)+
			" · "+assistant.Change(t.DiffCents, t.Currency, t.HasPercent, t.Percent))
	}
	for _, g := range r.Groups {
		lines = append(lines, displayName(g.GroupName)+"  "+assistant.Change(g.DiffCents, g.Currency, false, 0))
	}
	return block{header: questionHeader("", f), lines: lines}
}

// incomeBlock is money in: what was earned, then cashback and interest, which aren't income.
func incomeBlock(r assistant.IncomeResult) block {
	var earned, credits []string
	for _, i := range r.Rows {
		line := func(name string) string {
			return fmt.Sprintf("%s  %s (%d)", displayName(name), money.Format(i.TotalCents, i.Currency), i.TxnCount)
		}
		switch {
		case i.Type != "credit":
			earned = append(earned, line(i.Category))
		case i.Category == "Credit":
			credits = append(credits, line("Cashback and interest"))
		default:
			credits = append(credits, line(i.Category))
		}
	}
	return block{header: questionHeader("Income", review.Filter{Period: r.Period}), lines: slices.Concat(earned, credits)}
}

// day is a transaction's date in SGT, with the year only when the period covers more than one.
func day(at time.Time, p review.Period) string {
	last := p.End.Add(-time.Nanosecond) // End is excluded
	if p.Start.In(sgt).Year() != last.In(sgt).Year() {
		return at.In(sgt).Format("2 Jan 2006")
	}
	return at.In(sgt).Format("2 Jan")
}

// displayName is a merchant or category for a message: on one line, so it can't pass for another row,
// capped and escaped.
func displayName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "Unknown merchant"
	}
	if r := []rune(name); len(r) > maxNameRunes {
		name = string(r[:maxNameRunes]) + "…"
	}
	return html.EscapeString(name)
}

// questionHeader is a block's bold first line: how the question was read. Parts are joined by
// " · ", empty ones left out: prefix, merchant, category, period label. With no prefix, merchant or
// category it starts with "All spending".
func questionHeader(prefix string, f review.Filter) string {
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	if f.Merchant != nil {
		parts = append(parts, displayName(*f.Merchant))
	}
	if f.Category != nil {
		parts = append(parts, html.EscapeString(*f.Category))
	}
	if len(parts) == 0 {
		parts = append(parts, "All spending")
	}
	parts = append(parts, html.EscapeString(f.Period.Label))

	return "<b>" + strings.Join(parts, " · ") + "</b>"
}
