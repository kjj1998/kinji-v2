package money

import "testing"

func TestFormat(t *testing.T) {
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
		if got := Format(c.cents, c.currency); got != c.want {
			t.Errorf("Format(%d, %q) = %q, want %q", c.cents, c.currency, got, c.want)
		}
	}
}
