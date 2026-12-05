package merchant

import "strings"

// normalizeRawName is the merchant_aliases key for a raw merchant name: trimmed, runs of
// whitespace collapsed to one space, uppercased. "shopee  sg mp " and "SHOPEE SG MP" share
// an alias. Store numbers and the like are left alone until real data shows the variants.
func NormalizeRawName(s string) string {
	fields := strings.Fields(s)
	normalized := strings.Join(fields, " ")
	return strings.ToUpper(normalized)
}
