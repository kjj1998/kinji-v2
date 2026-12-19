package llm

// Field descriptions for the query spec. The model reads these as instructions, so each says
// what to output and when to use null.
const (
	descQueryIntent    = "What the user wants. total: how much they spent (\"how much did I spend on food last month\"). top: their highest or lowest transactions (highest, lowest, biggest, smallest, most or least expensive). list: the transactions themselves (\"show my food transactions last month\", \"my last 5 grab rides\", \"what did I buy at uniqlo this year\"). unsupported: anything else, including income, reviews, comparisons between periods, or anything that is not a question about their spending."
	descQueryStartDate = "First day of the time range, YYYY-MM-DD, included. Null only when intent is unsupported."
	descQueryEndDate   = "Last day of the time range, YYYY-MM-DD, included. Null only when intent is unsupported."
	descQueryCategory  = "The listed category the question names or clearly means, e.g. the food category for \"food\" or \"eating out\"; null if the question names no category."
	descQueryMerchant  = "The shop, company or person the user named, copied exactly as they typed it, e.g. grab from \"how much at grab\"; null if none is named. Never a category name."
	descQueryOrder     = "highest or lowest; only when intent is top, otherwise null."
	descQueryLimit     = "How many transactions the user asked for, e.g. 3 for \"top 3\" or 5 for \"my last 5\"; null if they gave no number or intent is not top or list."
)

// QuerySchema returns the strict JSON schema for QuerySpec, with the category enum built from
// categories. Same input, same output (the keys are sorted).
func QuerySchema(categories []Category) map[string]any {
	names := make([]string, len(categories))
	for i, c := range categories {
		names[i] = c.Name
	}

	properties := map[string]any{
		"intent":     enum(Intents, descQueryIntent),
		"start_date": nullableStr(descQueryStartDate),
		"end_date":   nullableStr(descQueryEndDate),
		"merchant":   nullableStr(descQueryMerchant),
		"category":   nullableEnum(names, descQueryCategory),
		"order":      nullableEnum(Orders, descQueryOrder),
		"limit":      nullableInt(descQueryLimit),
	}

	required := sortedKeys(properties)

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             required,
		"properties":           properties,
	}
}

// nullableInt is an integer field that is required but may be null.
func nullableInt(desc string) map[string]any {
	return map[string]any{"type": []string{"integer", "null"}, "description": desc}
}
