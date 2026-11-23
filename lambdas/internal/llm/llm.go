// Package llm defines how enrich asks a language model to read a raw capture event.
// It holds kinji's own types, prompt and output schema; provider SDKs stay inside the
// adapter packages (e.g. openaicompat), so models and providers can be swapped by config.
package llm

import (
	"context"
	"time"
)

// Kinds of event the model can report in Extraction.Kind. Purchase, refund, bill payment and
// transfer move money and become transactions; declined and other do not, so enrich marks
// the event discarded and writes no transaction.
const (
	KindPurchase    = "purchase"
	KindRefund      = "refund"
	KindBillPayment = "bill_payment"
	KindTransfer    = "transfer"
	KindDeclined    = "declined"
	KindOther       = "other"
)

// Directions for Extraction.Direction. The values must match the transactions.direction
// CHECK constraint, since they are written to that column unchanged.
const (
	DirectionInflow  = "inflow"
	DirectionOutflow = "outflow"
)

// Kinds lists every Kind constant; schema.go builds the kind enum from it. Add a new
// constant here too, or the model can never return it.
var Kinds = []string{KindPurchase, KindRefund, KindBillPayment, KindTransfer, KindDeclined, KindOther}

// Extractor reads one raw capture event and returns the fields the model found in it.
// The result is untrusted: the caller verifies it against the payload before writing.
type Extractor interface {
	Extract(ctx context.Context, in Input) (Extraction, error)
}

// Input is everything the model sees for one event.
type Input struct {
	// Source is the capture_events.source value, e.g. "bank_sms" or "wallet_tap".
	Source string

	// Payload is the raw jsonb payload as text, unmodified. The model reads all of it, and
	// the caller checks extracted values against this same string.
	Payload string

	// ReceivedAt is when ingest stored the event. It anchors the date and is the only
	// source of time of day (an SMS has a date but no time).
	ReceivedAt time.Time

	// Categories is the list the model must choose from, loaded by the caller once per
	// invocation; adapters hold no state of their own.
	Categories []Category
}

// Category is one row of the categories table, as shown to the model in the prompt.
type Category struct{ Name, Description, Type string }

// Extraction is the model's structured output. Strict structured output requires every
// field, so a value missing from the message comes back as JSON null (a nil pointer),
// never as an omitted field.
type Extraction struct {
	// Kind is purchase, refund, bill_payment, transfer, declined or other.
	Kind string `json:"kind"`

	// Direction is inflow or outflow, matching the transactions.direction CHECK.
	Direction string `json:"direction"`

	// Amount is copied exactly as written in the message (e.g. "93.46"), not normalized,
	// so the caller can check it appears in the payload. Converted to cents in Go, never
	// through a float.
	// Empty if the message has no amount
	Amount string `json:"amount"`

	// Currency is a 3-letter ISO code, e.g. "SGD".
	Currency string `json:"currency"`

	// Card is the card's last four digits; nil if the message does not name a card.
	Card *string `json:"card"`

	// Date is the purchase date as YYYY-MM-DD; nil if the message has no date.
	Date *string `json:"date"`

	// MerchantRaw is the merchant exactly as written in the message; nil if absent.
	MerchantRaw *string `json:"merchant_raw"`

	// Merchant is a cleaned-up name (e.g. "Shopee" for "SHOPEE SG MP"); nil if absent.
	Merchant *string `json:"merchant"`

	// Category is one of Input.Categories' names; nil if the model cannot tell.
	Category *string `json:"category"`

	// Confidence is the model's own estimate, from 0 to 1. Self-reported and poorly
	// calibrated: one signal for needs_review, with the threshold set by evals.
	Confidence float64 `json:"confidence"`
}
