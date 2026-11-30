package enrich

import (
	"slices"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

// validInput returns one bank SMS event that validExtraction matches exactly.
func validInput() llm.Input {
	return llm.Input{
		Source:     "bank_sms",
		Payload:    "{\"text\":\"A transaction of SGD 10.00 was made with your UOB Card ending 3907 on 22/11/26 at SIMPLYGO APP. If unauthorised, call 24/7 Fraud Hotline now\",\"sender\":\"UOB\",\"source\":\"bank_sms\",\"received_at\":\"2026-11-22T14:04:42+08:00\"}",
		ReceivedAt: time.Date(2026, time.November, 22, 6, 4, 42, 0, time.UTC),
		Categories: []llm.Category{
			{
				Name: "Transport",
			},
			{
				Name: "Food",
			},
			{
				Name: "Shopping",
			},
		},
	}
}

// validExtraction returns an extraction of validInput that passes every check: Validate
// should give no problems. Each problem case below changes one field of it.
func validExtraction() llm.Extraction {
	return llm.Extraction{
		Kind:        llm.KindPurchase,
		Direction:   llm.DirectionOutflow,
		Amount:      "10.00",
		Currency:    "SGD",
		Card:        new("3907"),
		MerchantRaw: new("SIMPLYGO APP"),
		Merchant:    new("SIMPLYGO"),
		Category:    new("Transport"),
		Confidence:  0.9,
	}
}

// parseCents: amounts as written, to cents, never through a float.
func TestParseCents(t *testing.T) {
	valid := []struct {
		in   string
		want int64
	}{
		{
			in:   "93.46",
			want: 9346,
		},
		{
			in:   "12",
			want: 1200,
		},
		{
			in:   "12.5",
			want: 1250,
		},
		{
			in:   "0.05",
			want: 5,
		},
		{
			in:   "0",
			want: 0,
		},
		{
			in:   "1,234.50",
			want: 123450,
		},
		{
			in:   "12,345,678",
			want: 1234567800,
		},
	}
	for _, tc := range valid {
		got, err := parseCents(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("got = %v, want %v", got, tc.want)
		}
	}

	invalid := []string{
		"", "abc", "-5", "+5", " 5", ".50", "12.", "12.345", "1.2.3",
		"12,34", ",123", "1234,567", "1,2a4", "3948723865290923",
	}
	for _, in := range invalid {
		_, err := parseCents(in)
		if err == nil {
			t.Errorf("expected error for input: %v", in)
		}
	}
}

// payloadText: the message's text values, decoded, without the envelope fields.
func TestPayloadText(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		want    string
	}{
		{
			// Envelope keys (source, received_at) left out; sender before text (sorted).
			name:    "flat bank_sms",
			payload: `{"text":"SGD 10.00 at SIMPLYGO APP","sender":"UOB","source":"bank_sms","received_at":"2026-11-22T14:04:42+08:00"}`,
			want:    "UOB\nSGD 10.00 at SIMPLYGO APP",
		},
		{
			// The data values, in sorted key order: amount, card, merchant, name.
			name:    "nested wallet_tap",
			payload: `{"source":"wallet_tap","sent_at":"2026-10-31T12:34:56+08:00","data":{"merchant":"KOPITIAM","amount":"4.50","card":"3907","name":"Apple Card"}}`,
			want:    "4.50\n3907\nKOPITIAM\nApple Card",
		},
		{
			// A float would print 12.5; UseNumber keeps the text as sent.
			name:    "number kept as written",
			payload: `{"data":{"amount":12.50}}`,
			want:    "12.50",
		},
		{
			name:    "escaped quote decoded",
			payload: `{"text":"AB \"C\""}`,
			want:    `AB "C"`,
		},
		{
			// Only top-level keys are envelope fields.
			name:    "nested source key kept",
			payload: `{"source":"wallet_tap","data":{"source":"Apple Pay"}}`,
			want:    "Apple Pay",
		},
		{
			name:    "bools and nulls left out",
			payload: `{"text":"hi","ok":true,"note":null}`,
			want:    "hi",
		},
		{
			name:    "array falls back to raw",
			payload: `[1,2]`,
			want:    `[1,2]`,
		},
		{
			name:    "not JSON falls back to raw",
			payload: `not json`,
			want:    `not json`,
		},
		{
			name:    "empty object",
			payload: `{}`,
			want:    "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := payloadText(tc.payload)

			if got != tc.want {
				t.Errorf("got: %q, want: %q", got, tc.want)
			}
		})
	}
}

// The baseline: a clean extraction gives a provisional transaction with every value copied.
func TestValidateClean(t *testing.T) {
	in := validInput()
	out := Validate(validExtraction(), in)

	// Fatal: a discarded outcome has an empty Txn, so every check below would fail too.
	if out.Discard {
		t.Fatalf("Discard = true (reason %q), want false", out.DiscardReason)
	}
	if len(out.Problems) != 0 {
		t.Errorf("Problems = %q, want none", out.Problems)
	}

	txn := out.Txn
	if txn.AmountCents != 1000 {
		t.Errorf("AmountCents = %d, want 1000", txn.AmountCents)
	}
	if txn.Currency != "SGD" {
		t.Errorf("Currency = %q, want SGD", txn.Currency)
	}
	if txn.Direction != llm.DirectionOutflow {
		t.Errorf("Direction = %q, want %q", txn.Direction, llm.DirectionOutflow)
	}
	// Equal, not ==: the same instant can carry a different location.
	if !txn.OccurredAt.Equal(in.ReceivedAt) {
		t.Errorf("OccurredAt = %v, want %v", txn.OccurredAt, in.ReceivedAt)
	}
	if txn.Confidence == nil || *txn.Confidence != 0.9 {
		t.Errorf("Confidence = %v, want 0.9", txn.Confidence)
	}

	ptrs := []struct {
		field string
		got   *string
		want  string
	}{
		{"Card", txn.Card, "3907"},
		{"MerchantRaw", txn.MerchantRaw, "SIMPLYGO APP"},
		{"Merchant", txn.Merchant, "SIMPLYGO"},
		{"Category", txn.Category, "Transport"},
		{"LLMCategory", txn.LLMCategory, "Transport"},
	}
	for _, p := range ptrs {
		if p.got == nil {
			t.Errorf("%s = nil, want %q", p.field, p.want)
		} else if *p.got != p.want {
			t.Errorf("%s = %q, want %q", p.field, *p.got, p.want)
		}
	}
}

// Kinds that don't move money, and kinds the model made up, write nothing.
func TestValidateDiscards(t *testing.T) {
	tests := []struct {
		name       string
		kind       string
		wantReason string
	}{
		{
			name:       "declined",
			kind:       llm.KindDeclined,
			wantReason: "kind declined",
		},
		{
			name:       "other",
			kind:       llm.KindOther,
			wantReason: "kind other",
		},
		{
			name:       "unknown kind",
			kind:       "lottery",
			wantReason: "unknown kind",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ex := validExtraction()
			ex.Kind = tc.kind
			out := Validate(ex, validInput())

			if !out.Discard {
				t.Fatalf("Expected %v to be discarded", tc.name)
			}

			if out.DiscardReason != tc.wantReason {
				t.Errorf("got %v, want %v", out.DiscardReason, tc.wantReason)
			}

			if len(out.Problems) != 0 {
				t.Errorf("Problems = %q, want none", out.Problems)
			}
		})
	}
}

// Each failed check adds exactly its problem, and still leaves a Txn the table accepts.
func TestValidateProblems(t *testing.T) {
	tests := []struct {
		name        string
		change      func(ex *llm.Extraction) // breaks one thing in validExtraction
		wantProblem string
		check       func(t *testing.T, txn Txn) // optional: the safe value used instead
	}{
		// change breaks exactly one thing in the fixture (SGD 10.00, card 3907, SIMPLYGO APP,
		// Transport). check, when set, asserts the safe value Validate used instead.

		// Direction
		{
			name:        "invalid direction",
			change:      func(ex *llm.Extraction) { ex.Direction = "sideways" },
			wantProblem: "invalid direction",
			check: func(t *testing.T, txn Txn) {
				// A purchase implies outflow, so Validate uses that.
				if txn.Direction != llm.DirectionOutflow {
					t.Errorf("Direction = %q, want %q", txn.Direction, llm.DirectionOutflow)
				}
			},
		},
		{
			name:        "direction does not match kind",
			change:      func(ex *llm.Extraction) { ex.Direction = llm.DirectionInflow },
			wantProblem: "direction does not match kind",
			check: func(t *testing.T, txn Txn) {
				// The model's value is kept; review decides which of kind and direction is wrong.
				if txn.Direction != llm.DirectionInflow {
					t.Errorf("Direction = %q, want %q", txn.Direction, llm.DirectionInflow)
				}
			},
		},

		// Amount
		{
			name:        "no amount",
			change:      func(ex *llm.Extraction) { ex.Amount = "" },
			wantProblem: "no amount",
			check:       wantCents(0),
		},
		{
			name:        "amount does not parse",
			change:      func(ex *llm.Extraction) { ex.Amount = "abc" },
			wantProblem: "amount does not parse",
			check:       wantCents(0),
		},
		{
			// Parses, but the message says 10.00. Kept: it might be right; review decides.
			name:        "amount not in message",
			change:      func(ex *llm.Extraction) { ex.Amount = "10.01" },
			wantProblem: "amount not in message",
			check:       wantCents(1001),
		},

		// Currency
		{
			name:        "lowercase currency",
			change:      func(ex *llm.Extraction) { ex.Currency = "sgd" },
			wantProblem: "unknown currency, using default currency",
			check: func(t *testing.T, txn Txn) {
				if txn.Currency != defaultCurrency {
					t.Errorf("Currency = %q, want %q", txn.Currency, defaultCurrency)
				}
			},
		},

		// Card
		{
			name:        "card is not 4 digits",
			change:      func(ex *llm.Extraction) { ex.Card = new("390") },
			wantProblem: "card is not 4 digits",
			check:       wantNilCard,
		},
		{
			name:        "card not in message",
			change:      func(ex *llm.Extraction) { ex.Card = new("9999") },
			wantProblem: "card not in message",
			check:       wantNilCard,
		},

		// Merchant
		{
			name:        "no merchant",
			change:      func(ex *llm.Extraction) { ex.MerchantRaw = nil },
			wantProblem: "no merchant",
			check: func(t *testing.T, txn Txn) {
				// The model's cleaned-up name is kept even without a raw one.
				if txn.Merchant == nil || *txn.Merchant != "SIMPLYGO" {
					t.Errorf("Merchant = %v, want SIMPLYGO", txn.Merchant)
				}
			},
		},
		{
			// Without the == "" check, strings.Contains(text, "") would pass it.
			name:        "empty merchant",
			change:      func(ex *llm.Extraction) { ex.MerchantRaw = new("") },
			wantProblem: "no merchant",
		},
		{
			name:        "merchant not in message",
			change:      func(ex *llm.Extraction) { ex.MerchantRaw = new("LAZADA") },
			wantProblem: "merchant not in message",
			check: func(t *testing.T, txn Txn) {
				// Stored for review, not dropped.
				if txn.MerchantRaw == nil || *txn.MerchantRaw != "LAZADA" {
					t.Errorf("MerchantRaw = %v, want LAZADA", txn.MerchantRaw)
				}
			},
		},

		// Category
		{
			name:        "no category",
			change:      func(ex *llm.Extraction) { ex.Category = nil },
			wantProblem: "no category",
		},
		{
			// The column is a foreign key: an unknown name would fail the insert.
			name:        "unknown category",
			change:      func(ex *llm.Extraction) { ex.Category = new("Gambling") },
			wantProblem: "unknown category",
			check: func(t *testing.T, txn Txn) {
				if txn.Category != nil {
					t.Errorf("Category = %q, want nil", *txn.Category)
				}
				if txn.LLMCategory != nil {
					t.Errorf("LLMCategory = %q, want nil", *txn.LLMCategory)
				}
			},
		},

		// Confidence
		{
			name:        "confidence out of range",
			change:      func(ex *llm.Extraction) { ex.Confidence = 1.5 },
			wantProblem: "confidence out of range",
			check: func(t *testing.T, txn Txn) {
				if txn.Confidence != nil {
					t.Errorf("Confidence = %v, want nil", *txn.Confidence)
				}
			},
		},
		{
			name:        "low confidence",
			change:      func(ex *llm.Extraction) { ex.Confidence = 0.5 },
			wantProblem: "low confidence",
			check: func(t *testing.T, txn Txn) {
				// Kept: it's a valid value, just a low one.
				if txn.Confidence == nil || *txn.Confidence != 0.5 {
					t.Errorf("Confidence = %v, want 0.5", txn.Confidence)
				}
			},
		},

		// Transfer
		{
			// Direction stays outflow: transfers accept either, so this is the only problem.
			name:        "transfer",
			change:      func(ex *llm.Extraction) { ex.Kind = llm.KindTransfer },
			wantProblem: "transfer to or from a person",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ex := validExtraction()
			tc.change(&ex)
			out := Validate(ex, validInput())

			if out.Discard {
				t.Fatalf("did not expect discard for %v", tc.name)
			}

			want := []string{tc.wantProblem}
			if !slices.Equal(out.Problems, want) {
				t.Errorf("got %q, want %q", out.Problems, want)
			}

			if tc.check != nil {
				tc.check(t, out.Txn)
			}
		})
	}
}

// No matter what the model returns, Txn must pass the transactions table's CHECKs.
func TestValidateTxnAlwaysInsertable(t *testing.T) {
	ex := validExtraction()
	ex.Direction = "sideways"
	ex.Amount = ""
	ex.Currency = "sgd"
	ex.Card = new("x")
	ex.MerchantRaw = nil
	ex.Category = new("Gambling")
	ex.Confidence = -1

	out := Validate(ex, validInput())

	// Postgres must accept this Txn. Which problems were found is TestValidateProblems'
	// job; this test only asks whether InsertTransaction would still succeed. Each check
	// tests the BAD case and uses Errorf, so one run reports every broken rule.

	if out.Discard {
		t.Fatalf("Discard = true (reason %q), want a Txn: kind is still purchase", out.DiscardReason)
	}
	txn := out.Txn

	// CHECK (amount_cents >= 0). Amount was "", so 0.
	if txn.AmountCents < 0 {
		t.Errorf("AmountCents = %d, want >= 0", txn.AmountCents)
	}

	// CHECK (currency ~ '^[A-Z]{3}$'). "sgd" is replaced with defaultCurrency.
	if !currencyRe.MatchString(txn.Currency) {
		t.Errorf("Currency = %q, want 3 uppercase letters", txn.Currency)
	}

	// CHECK (direction IN ('inflow', 'outflow')). "sideways" is replaced with outflow.
	if txn.Direction != llm.DirectionInflow && txn.Direction != llm.DirectionOutflow {
		t.Errorf("Direction = %q, want inflow or outflow", txn.Direction)
	}

	// CHECK (confidence BETWEEN 0 AND 1), NULL allowed. -1 is out of range, so nil.
	// The nil check comes first: && stops before the dereference.
	if txn.Confidence != nil && (*txn.Confidence < 0 || *txn.Confidence > 1) {
		t.Errorf("Confidence = %v, want nil or 0..1", *txn.Confidence)
	}

	// Foreign key to categories(name), NULL allowed. "Gambling" isn't one, so nil.
	if txn.Category != nil && !slices.ContainsFunc(validInput().Categories,
		func(c llm.Category) bool { return c.Name == *txn.Category }) {
		t.Errorf("Category = %q, want nil or a listed category", *txn.Category)
	}

	// With this much wrong, it must go to needs_review.
	if len(out.Problems) == 0 {
		t.Errorf("Problems is empty, want needs_review")
	}
}

// wantCents returns a check that AmountCents is want.
func wantCents(want int64) func(*testing.T, Txn) {
	return func(t *testing.T, txn Txn) {
		t.Helper()
		if txn.AmountCents != want {
			t.Errorf("AmountCents = %d, want %d", txn.AmountCents, want)
		}
	}
}

// wantNilCard checks that a rejected card was not stored.
func wantNilCard(t *testing.T, txn Txn) {
	t.Helper()
	if txn.Card != nil {
		t.Errorf("Card = %q, want nil", *txn.Card)
	}
}
