package llm

import (
	"context"
	"time"
)

// Intents for QuerySpec.Intent (bot stage 2, rows 23 and 23b). total: how much was spent.
// top: the highest or lowest transactions. list: the transactions themselves, newest first.
// unsupported: anything else; the bot replies with what it can answer.
const (
	IntentTotal       = "total"
	IntentTop         = "top"
	IntentList        = "list"
	IntentUnsupported = "unsupported"
)

// Orders for QuerySpec.Order, used with IntentTop.
const (
	OrderHighest = "highest"
	OrderLowest  = "lowest"
)

// Intents and Orders list the constants above; query_schema.go builds the enums from them.
var (
	Intents = []string{IntentTotal, IntentTop, IntentList, IntentUnsupported}
	Orders  = []string{OrderHighest, OrderLowest}
)

// QueryParser turns a typed question into a QuerySpec. The result is untrusted: the bot
// validates every field before running a query.
type QueryParser interface {
	ParseQuery(ctx context.Context, in QueryInput) (QuerySpec, error)
}

// QueryInput is everything the model sees for one question.
type QueryInput struct {
	// Text is the user's message, unchanged. Never logged.
	Text string

	// Today anchors relative dates ("last month", "this year"); the prompt shows it in SGT.
	Today time.Time

	// Categories is the expense categories, with descriptions; the category enum is built
	// from their names.
	Categories []Category
}

// QuerySpec is the model's structured output. Strict output requires every field, so an
// unused one comes back as JSON null (a nil pointer).
type QuerySpec struct {
	Intent    string  `json:"intent"`
	StartDate *string `json:"start_date"` // YYYY-MM-DD, inclusive
	EndDate   *string `json:"end_date"`   // YYYY-MM-DD, inclusive
	Category  *string `json:"category"`
	Merchant  *string `json:"merchant"` // as the user typed it
	Order     *string `json:"order"`    // highest or lowest; top only
	Limit     *int    `json:"limit"`    // how many rows; top only
}
