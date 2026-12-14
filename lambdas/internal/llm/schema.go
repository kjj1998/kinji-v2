package llm

import (
	"maps"
	"slices"
)

// Field descriptions. The model reads these as instructions, so each says what to output and
// when to use null. Tune the wording here during evals.
const (
	descKind        = "What the message reports. purchase: the user paid a merchant. refund: a merchant paid the user back. bill_payment: the user paid a bill (card, utility, tax). transfer: money sent to or received from a person or the user's own account. declined: a payment that failed or was declined. other: anything that moved no money."
	descDirection   = "outflow if money left the user (purchase, bill payment, transfer sent); inflow if money came in (refund, transfer received)."
	descAmount      = "The number only, exactly as written in the message, without currency code or symbol, e.g. 93.46 from 'SGD 93.46'. Empty string if the message has no amount."
	descCurrency    = "3-letter ISO 4217 code of the amount, e.g. SGD, USD."
	descCard        = "Last four digits of the card used, e.g. 1234; null if no card is named. A bank account number (e.g. 'Account (-123456)') is not a card: use null."
	descDate        = "The date written in the message, converted to YYYY-MM-DD; null if the message has no date."
	descMerchantRaw = "The merchant or counterparty name exactly as written in the message, e.g. SHOPEE SG MP; null if none is named."
	descMerchant    = "A clean, readable name for the merchant or counterparty, e.g. Shopee for SHOPEE SG MP; null if none is named."
	descCategory    = "The category of what the money was for, not how it was paid; null if it cannot be told from the message."
	descConfidence  = "Your confidence, from 0 to 1, that every field above is correct."
)

// Schema returns the strict JSON schema for Extraction, with the category enum built from
// categories. The adapter wraps it in response_format (name, strict: true); this function
// only describes the shape of the reply. It must give the same output for the same input,
// so the prompt stays identical between eval runs.
func Schema(categories []Category) map[string]any {
	names := make([]string, len(categories))
	for i, c := range categories {
		names[i] = c.Name
	}

	// No minimum, maximum or pattern: provider support varies; Go validates instead.
	properties := map[string]any{
		"kind":         enum(Kinds, descKind),
		"direction":    enum([]string{DirectionInflow, DirectionOutflow}, descDirection),
		"amount":       str(descAmount),
		"currency":     str(descCurrency),
		"card":         nullableStr(descCard),
		"date":         nullableStr(descDate),
		"merchant_raw": nullableStr(descMerchantRaw),
		"merchant":     nullableStr(descMerchant),
		"category":     nullableEnum(names, descCategory),
		"confidence":   map[string]any{"type": "number", "description": descConfidence},
	}

	required := sortedKeys(properties)

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             required,
		"properties":           properties,
	}
}

// str is a required string field.
func str(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

// nullableStr is a string field that is required but may be null (missing from the message).
func nullableStr(desc string) map[string]any {
	return map[string]any{"type": []string{"string", "null"}, "description": desc}
}

// enum is a required string field limited to values.
func enum(values []string, desc string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": desc}
}

// nullableEnum is a field that is one of values or null. Uses anyOf rather than putting
// null in the type list, which some providers reject alongside a string enum.
func nullableEnum(values []string, desc string) map[string]any {
	return map[string]any{"anyOf": []any{enum(values, desc), map[string]any{"type": "null"}}}
}

// sortedKeys returns m's keys in sorted order. Go map iteration order is random, and the
// schema must be identical on every call.
func sortedKeys(m map[string]any) []string {
	keys := slices.Collect(maps.Keys(m))

	slices.Sort(keys)
	return keys
}
