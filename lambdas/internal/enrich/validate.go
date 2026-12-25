// Package enrich holds the enrich Lambda's logic: checking the model's extraction and turning
// it into a transaction. It has no Lambda or SQS types, so it can be tested on its own.
package enrich

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

// Tuning values for the checks.
const (
	// minConfidence is the review threshold. A placeholder until evals set it.
	minConfidence = 0.7

	// defaultCurrency replaces a currency the transactions CHECK would reject.
	defaultCurrency = "SGD"

	lowConfidence = "low confidence"
)

// Outcome is what enrich does with one extraction.
type Outcome struct {
	// Discard is true for kinds that don't move money (declined, other): mark the event
	// discarded and write no transaction.
	Discard bool

	// DiscardReason goes to capture_events.last_error when Discard is true.
	DiscardReason string

	// Txn holds the values for InsertTransaction. Unused when Discard is true.
	Txn Txn

	// Matchable is true when the amount, currency and direction all passed their checks, so they can
	// be compared with a payment the user typed.
	Matchable bool

	// Problems lists every failed check. Empty means provisional; otherwise the transaction
	// is needs_review and the problems are joined into notes. They name the check, never the
	// payload.
	Problems []string
}

// Txn is a transaction ready to insert. Every value passes the transactions table's CHECKs.
type Txn struct {
	OccurredAt  time.Time // UTC
	AmountCents int64     // >= 0; direction gives the sign
	Currency    string    // 3 uppercase letters
	Direction   string    // llm.DirectionInflow or llm.DirectionOutflow
	MerchantRaw *string
	Merchant    *string
	Category    *string
	LLMCategory *string
	Card        *string
	Confidence  *float64 // nil when the model's value was out of range
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// Validate checks ex against the message it came from and returns what to write. A failed
// check never stops validation: it adds a problem and a safe value, so the transaction is
// still written, as needs_review.
func Validate(ex llm.Extraction, in llm.Input) Outcome {
	var out Outcome

	if ex.Kind == llm.KindDeclined || ex.Kind == llm.KindOther {
		out.Discard = true
		out.DiscardReason = "kind " + ex.Kind
		return out
	}

	if !slices.Contains(llm.Kinds, ex.Kind) {
		out.Discard = true
		out.DiscardReason = "unknown kind"
		return out
	}

	text := payloadText(in.Payload)
	directionOK, amountOK, currencyOK := false, false, false

	want, ok := expectedDirection(ex.Kind)
	validDirection := ex.Direction == llm.DirectionInflow || ex.Direction == llm.DirectionOutflow

	switch {
	case !validDirection:
		// Strict mode should prevent this, but the CHECK would reject the insert.
		out.Problems = append(out.Problems, "invalid direction")
		if ok {
			out.Txn.Direction = want
		} else {
			out.Txn.Direction = llm.DirectionOutflow // transfer: no way to tell; review decides
		}
	case ok && ex.Direction != want:
		out.Problems = append(out.Problems, "direction does not match kind")
		out.Txn.Direction = ex.Direction
	default:
		out.Txn.Direction = ex.Direction
		directionOK = true
	}

	cents, err := parseCents(ex.Amount)
	switch {
	case ex.Amount == "":
		out.Problems = append(out.Problems, "no amount")
	case err != nil:
		out.Problems = append(out.Problems, "amount does not parse")
	default:
		out.Txn.AmountCents = cents
		if !strings.Contains(text, ex.Amount) {
			out.Problems = append(out.Problems, "amount not in message")
		} else {
			amountOK = cents > 0
		}
	}

	if currencyRe.MatchString(ex.Currency) {
		out.Txn.Currency = ex.Currency
		currencyOK = true
	} else {
		out.Problems = append(out.Problems, "unknown currency, using default currency")
		out.Txn.Currency = defaultCurrency
	}

	out.Matchable = directionOK && amountOK && currencyOK

	switch {
	case ex.Card == nil:
		// The message names no card: not a problem.
	case len(*ex.Card) != 4 || !isDigit(*ex.Card):
		out.Problems = append(out.Problems, "card is not 4 digits")
	case !strings.Contains(text, *ex.Card):
		out.Problems = append(out.Problems, "card not in message")
	default:
		out.Txn.Card = ex.Card
	}

	out.Txn.MerchantRaw = ex.MerchantRaw
	out.Txn.Merchant = ex.Merchant

	switch {
	case ex.MerchantRaw == nil || *ex.MerchantRaw == "":
		out.Problems = append(out.Problems, "no merchant")
	case !strings.Contains(text, *ex.MerchantRaw):
		out.Problems = append(out.Problems, "merchant not in message")
	}

	// Time: when ingest received the event. The message's date isn't used for now; most
	// alerts arrive within seconds of the payment.
	out.Txn.OccurredAt = in.ReceivedAt.UTC()

	switch {
	case ex.Category == nil:
		out.Problems = append(out.Problems, "no category")
	case !slices.ContainsFunc(in.Categories, func(c llm.Category) bool { return c.Name == *ex.Category }):
		out.Problems = append(out.Problems, "unknown category")
	default:
		out.Txn.Category = ex.Category
		out.Txn.LLMCategory = new(*ex.Category)
	}

	if ex.Confidence < 0 || ex.Confidence > 1 {
		out.Problems = append(out.Problems, "confidence out of range")
	} else {
		c := ex.Confidence
		out.Txn.Confidence = &c

		if ex.Confidence < minConfidence {
			out.Problems = append(out.Problems, lowConfidence)
		}
	}

	if ex.Kind == llm.KindTransfer {
		out.Problems = append(out.Problems, "transfer to or from a person")
	}

	return out
}

// expectedDirection returns the direction a kind implies, and false when the kind allows
// either (transfer).
func expectedDirection(kind string) (string, bool) {
	switch kind {
	case llm.KindPurchase, llm.KindBillPayment:
		return llm.DirectionOutflow, true
	case llm.KindRefund:
		return llm.DirectionInflow, true
	default: // transfer can go either way; declined and other are discarded before this
		return "", false
	}
}

// parseCents converts an amount as written ("93.46", "1,234.50", "12") to cents, without
// going through a float. Rejects negatives, more than two decimals, and misplaced commas.
func parseCents(s string) (int64, error) {
	whole, frac, hasDot := strings.Cut(s, ".")

	// Thousands commas: the first group has 1 to 3 digits, every later group exactly 3.
	groups := strings.Split(whole, ",")
	if len(groups) > 1 {
		if n := len(groups[0]); n < 1 || n > 3 {
			return 0, errInvalidAmount
		}
		for _, g := range groups[1:] {
			if len(g) != 3 {
				return 0, errInvalidAmount
			}
		}
	}
	digits := strings.Join(groups, "")

	// Checked here, not left to strconv: ParseInt accepts a leading + or -.
	if !isDigit(digits) {
		return 0, errInvalidAmount
	}
	// 15 digits * 100 stays far below the int64 limit, so the sum below can't overflow.
	if len(digits) > 15 {
		return 0, errInvalidAmount
	}

	var fracCents int64
	if hasDot {
		if len(frac) > 2 || !isDigit(frac) {
			return 0, errInvalidAmount
		}
		if len(frac) == 1 {
			frac += "0" // "12.5" is 12 dollars 50 cents
		}
		f, err := strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, errInvalidAmount
		}
		fracCents = f
	}

	w, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, errInvalidAmount
	}

	return w*100 + fracCents, nil
}

// errInvalidAmount is parseCents' only error. Validate only checks for it, and never shows
// the text, so one value is enough.
var errInvalidAmount = errors.New("invalid amount")

// isDigit reports whether s is non-empty and every byte is an ASCII digit.
func isDigit(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}

// payloadText returns the payload's string values joined by newlines, so the checks match
// text as the message showed it rather than as JSON escaped it. Falls back to the raw
// payload if it isn't a JSON object.
func payloadText(payload string) string {
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(payload))
	dec.UseNumber() // numbers arrive as json.Number, keeping their text ("12.50", not 12.5)

	if err := dec.Decode(&m); err != nil {
		return payload
	}

	keys := slices.Sorted(maps.Keys(m))

	var values []string
	for _, k := range keys {
		if envelopeKeys[k] {
			continue
		}
		collect(m[k], &values)
	}

	return strings.Join(values, "\n")
}

// envelopeKeys are the Shortcut's own top-level fields, not part of the message. Their values
// are left out of payloadText, so an amount like "10" can't match inside a sent_at date.
var envelopeKeys = map[string]bool{"source": true, "sent_at": true, "received_at": true}

// collect appends every string and number in v to out, walking into nested objects and
// arrays. Object keys are visited in sorted order, so the result is the same every time.
// Numbers must be decoded with UseNumber, so they keep the text they had in the payload.
func collect(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case json.Number:
		*out = append(*out, x.String())
	case map[string]any:
		keys := slices.Collect(maps.Keys(x))
		slices.Sort(keys)

		for _, k := range keys {
			collect(x[k], out)
		}
	case []any:
		for _, item := range x {
			collect(item, out)
		}
	}
}
