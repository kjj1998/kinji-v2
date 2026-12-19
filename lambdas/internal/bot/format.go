// Package bot is the review bot's Telegram webhook handler (design.md section 3 "Review
// bot", row 21c). It turns Telegram updates into review.Service calls and review results
// into Telegram messages. Business rules stay in internal/review; this package only
// routes, formats and builds buttons.
//
// Messages are sent with parse_mode HTML, so every string that came from a bank
// notification or the LLM (merchant, notes, category) goes through html.EscapeString.
package bot

import (
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// sgt is Singapore time, fixed +08:00 for the same reason as review's (no tzdata needed).
var sgt = time.FixedZone("SGT", 8*60*60)

// formatAmount renders integer cents, e.g. 1230 SGD as "$12.30" and 1230 USD as "USD 12.30".
func formatAmount(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}

	wholePart := cents / 100
	fractionalPart := cents % 100
	formattedAmount := fmt.Sprintf("%d.%02d", wholePart, fractionalPart)

	if currency == "SGD" {
		formattedAmount = sign + "$" + formattedAmount
	} else {
		formattedAmount = sign + currency + " " + formattedAmount
	}

	return formattedAmount
}

// formatWhen renders a UTC timestamp in SGT, e.g. "Fri 20 Nov, 12:00".
func formatWhen(t time.Time) string {
	return t.In(sgt).Format("Mon 2 Jan, 15:04")
}

// pendingRow copies a ListPendingReviews row into the GetTransactionForReview shape, so
// /review cards and post-tap redraws share one formatter. The extra fields stay zero.
func pendingRow(r db.ListPendingReviewsRow) db.GetTransactionForReviewRow {
	return db.GetTransactionForReviewRow{
		ID:          r.ID,
		OccurredAt:  r.OccurredAt,
		MerchantRaw: r.MerchantRaw,
		Merchant:    r.Merchant,
		AmountCents: r.AmountCents,
		Currency:    r.Currency,
		Direction:   r.Direction,
		Category:    r.Category,
		Card:        r.Card,
		Confidence:  r.Confidence,
		Notes:       r.Notes,
		Status:      "needs_review",
	}
}

// formatCard is the text of one review card, e.g.
//
//	<b>MyActiveSG</b>  $3.00
//	Fri 20 Nov, 12:00 · Visa 1234
//	Category: Health (60%)
//	Note: ...
func formatCard(txn db.GetTransactionForReviewRow) string {
	merchant := "Unknown merchant"
	if txn.Merchant.Valid {
		merchant = txn.Merchant.String
	} else if txn.MerchantRaw.Valid {
		merchant = txn.MerchantRaw.String
	}
	amount := formatAmount(txn.AmountCents, txn.Currency)
	if txn.Direction == "inflow" {
		amount = "+" + amount
	}
	firstLine := "<b>" + html.EscapeString(merchant) + "</b>" + " " + amount

	date := formatWhen(txn.OccurredAt)
	secondLine := date
	if txn.Card.Valid {
		secondLine += " · " + html.EscapeString(txn.Card.String)
	}

	thirdLine := "Category: none"
	if txn.Category.Valid {
		thirdLine = fmt.Sprintf("Category: %s", html.EscapeString(txn.Category.String))

		if txn.Confidence.Valid {
			thirdLine += fmt.Sprintf(" (%.0f%%)", txn.Confidence.Float32*100)
		}
	}

	card := strings.Join([]string{firstLine, secondLine, thirdLine}, "\n")
	if txn.Notes.Valid && strings.TrimSpace(txn.Notes.String) != "" {
		card += "\n" + fmt.Sprintf("Note: %s", html.EscapeString(txn.Notes.String))
	}

	return card
}

// formatResolved is the card after a tap, with a result line and no buttons, e.g.
// formatCard(txn) + "\n\n✅ Approved" or "\n\n✅ Food (remembered)".
func formatResolved(txn db.GetTransactionForReviewRow, result string) string {
	return formatCard(txn) + "\n\n✅ " + html.EscapeString(result)
}

// formatReviewHeader is the first message of /review, e.g. "7 transactions to review" or
// "Nothing to review 🎉" when total is 0. Singular for 1.
func formatReviewHeader(total int64) string {
	switch total {
	case 0:
		return "Nothing to review 🎉"
	case 1:
		return "1 transaction to review"
	default:
		return fmt.Sprintf("%d transactions to review", total)
	}
}

// formatSpending is the /spend reply, e.g.
//
//	<b>Spending, November 2026</b>
//	$1,234.50
//
//	Food  $420.00 (31)
//	Transport  $180.20 (45)
//	...
//
//	3 transactions still need review.
func formatSpending(r review.SpendingReport) string {
	lines := []string{"<b>Spending, " + html.EscapeString(r.Period.Label) + "</b>"}

	if len(r.Totals) == 0 {
		lines = append(lines, formatAmount(0, "SGD"))
	}
	for _, t := range r.Totals {
		lines = append(lines, formatAmount(t.TotalCents, t.Currency))
	}

	if len(r.ByCategory) > 0 {
		lines = append(lines, "")
		for _, c := range r.ByCategory {
			name := "Uncategorized"
			if c.Category.Valid {
				name = c.Category.String
			}
			lines = append(lines, fmt.Sprintf("%s %s (%d)", html.EscapeString(name), formatAmount(c.TotalCents, c.Currency), c.TxnCount))
		}
	}

	switch {
	case r.Unreviewed == 1:
		lines = append(lines, "", "1 transaction still needs review.")
	case r.Unreviewed > 1:
		lines = append(lines, "", fmt.Sprintf("%d transactions still need review.", r.Unreviewed))
	}

	return strings.Join(lines, "\n")
}

// formatTotal is the reply to a "how much" question, e.g.
//
//	<b>Food · 1–30 Nov 2026</b>
//	$412.30 across 18 transactions
func formatTotal(f review.Filter, rows []db.SpendingTotalRow) string {
	header := questionHeader("", f)
	if len(rows) == 0 {
		return header + "\nNo spending found."
	}

	lines := []string{header}
	for _, r := range rows {
		noun := "transactions"
		if r.TxnCount == 1 {
			noun = "transaction"
		}
		lines = append(lines, fmt.Sprintf("%s across %d %s", formatAmount(r.TotalCents, r.Currency), r.TxnCount, noun))
	}

	return strings.Join(lines, "\n")
}

// formatTop is the reply to a highest/lowest question, e.g.
//
//	<b>Lowest · Shopping · 1–30 Nov 2026</b>
//	14 Nov  Uniqlo  $89.90
func formatTop(f review.Filter, highest bool, rows []db.TopTransactionsRow) string {
	prefix := "Lowest"
	if highest {
		prefix = "Highest"
	}
	header := questionHeader(prefix, f)
	if len(rows) == 0 {
		return header + "\nNo spending found."
	}

	lines := []string{header}
	for _, r := range rows {
		merchant := "Unknown merchant"
		if r.Merchant.Valid {
			merchant = r.Merchant.String
		}
		lines = append(lines, r.OccurredAt.In(sgt).Format("2 Jan")+"  "+html.EscapeString(merchant)+"  "+formatAmount(r.AmountCents, r.Currency))
	}

	return strings.Join(lines, "\n")
}

// questionHeader is the bold first line of a question's reply: how the question was read.
// Parts are joined by " · ", empty ones left out: prefix, merchant, category, period label.
// A header with no prefix, merchant or category starts with "All spending".
func questionHeader(prefix string, f review.Filter) string {
	var parts []string
	if prefix != "" {
		parts = append(parts, prefix)
	}
	if f.Merchant != nil {
		parts = append(parts, html.EscapeString(*f.Merchant))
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
