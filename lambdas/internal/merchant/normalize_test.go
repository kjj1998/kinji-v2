package merchant

import "testing"

func TestNormalizeRawName(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"already normal", "SHOPEE SG MP", "SHOPEE SG MP"},
		{"lowercase", "shopee sg mp", "SHOPEE SG MP"},
		{"repeated inner spaces keep one", "SHOPEE  SG   MP", "SHOPEE SG MP"},
		{"leading and trailing whitespace", "  SHOPEE SG MP \n", "SHOPEE SG MP"},
		{"tabs and newlines inside", "SHOPEE\tSG\nMP", "SHOPEE SG MP"},
		// These two must stay different keys, so words are joined by a space, not "".
		{"word breaks kept: AB C", "ab c", "AB C"},
		{"word breaks kept: A BC", "a bc", "A BC"},
		{"empty", "", ""},
		{"whitespace only", " \t\n ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeRawName(tc.in); got != tc.want {
				t.Errorf("normalizeRawName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
