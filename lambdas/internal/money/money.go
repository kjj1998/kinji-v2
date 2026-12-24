// Package money writes amounts the one way kinji shows them, so what the model reads, what the
// bot sends and what the reply check compares are the same text.
package money

import "fmt"

// Format renders integer cents, e.g. 1230 SGD as "$12.30" and 1230 USD as "USD 12.30".
func Format(cents int64, currency string) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	symbol := currency + " "
	if currency == "SGD" {
		symbol = "$"
	}

	return fmt.Sprintf("%s%s%d.%02d", sign, symbol, cents/100, cents%100)
}
