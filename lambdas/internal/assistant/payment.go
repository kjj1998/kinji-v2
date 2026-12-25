package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const (
	maxPayments      = 5 // the bot's overLimitText says it too
	maxAmountCents   = 999_999_999
	maxMerchantRunes = 200
	maxNoteRunes     = 1000

	proposedText = "Shown to the user to confirm. Not saved. Reply with empty text, unless something is still to be asked or answered."
)

// Proposal is a payment the user typed, checked but not saved. The caller asks them to confirm it.
type Proposal struct {
	Payment  review.Payment
	Replaces *string // the merchant on the card being corrected
}

type paymentArgs struct {
	Amount    string  `json:"amount"`
	Currency  string  `json:"currency"`
	Direction string  `json:"direction"`
	Merchant  string  `json:"merchant"`
	Category  *string `json:"category,omitempty"`
	Date      string  `json:"date"`
	Note      *string `json:"note,omitempty"`
	Replaces  *string `json:"replaces,omitempty"`
}

var (
	amountArg   = regexp.MustCompile(`^(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d{1,2})?$`)
	currencyArg = regexp.MustCompile(`^[A-Z]{3}$`)
	// "50 cents", "50¢", "50-cent", "50c", but not "8.50c" or "$20 C&C".
	centsInWords = regexp.MustCompile(`(?i)(^|[^\d.,])(\d{1,6})(?:[ -]?cents?\b|[ -]?¢|c(?:$|[ ,.;!?]))`)
)

// proposal checks one add_payment call. questions are the user's own messages: the amount must be
// a number they typed. The Search has every value filled in, so a correction can repeat them.
func proposal(raw string, categories []db.ListCategoriesRow, questions []string, now time.Time) (Proposal, Search, error) {
	fail := func(text string) (Proposal, Search, error) { return Proposal{}, Search{}, badCall(text) }

	var args paymentArgs
	if err := decode(raw, &args); err != nil {
		return Proposal{}, Search{}, err
	}

	cents, ok := hundredths(args.Amount, 1)
	if !ok || !amountArg.MatchString(args.Amount) || cents < 1 || cents > maxAmountCents {
		return fail(`amount must be a plain number above 0 with at most 2 decimals, e.g. "8.50".`)
	}
	currency, typed := typedAmounts(questions)[cents]
	if !typed {
		return fail("That amount isn't in the user's message. Don't work one out: ask them how much it was.")
	}

	args.Currency = strings.ToUpper(strings.TrimSpace(args.Currency))
	if args.Currency == "" {
		args.Currency = currency // as typed: "RM20"
	}
	if !currencyArg.MatchString(args.Currency) {
		return fail("currency must be a three-letter code, e.g. SGD or MYR.")
	}

	var direction string
	switch args.Direction {
	case "", "out":
		args.Direction, direction = "out", "outflow"
	case "in":
		direction = "inflow"
	default:
		return fail("direction must be out or in.")
	}

	args.Merchant = strings.Join(strings.Fields(args.Merchant), " ")
	if args.Merchant == "" || !fits(args.Merchant, maxMerchantRunes) {
		return fail("merchant must be a short name for what was paid, or who.")
	}
	if args.Note = tidy(args.Note); args.Note != nil && !fits(*args.Note, maxNoteRunes) {
		return fail("note is too long or has unusual characters.")
	}
	if args.Replaces = tidy(args.Replaces); args.Replaces != nil && !fits(*args.Replaces, maxMerchantRunes) {
		return fail("replaces must be the merchant on the card being corrected.")
	}

	if args.Category = tidy(args.Category); args.Category != nil {
		i := slices.IndexFunc(categories, func(c db.ListCategoriesRow) bool { return c.Name == *args.Category })
		if i < 0 {
			return fail("Unknown category. Use one that is listed, or leave it out.")
		}
		if t := categories[i].Type; direction == "outflow" && t != "expense" && t != "transfer" {
			return fail("That category is only for money in. Pick another, or set direction to in.")
		}
	}

	at, ok := paidAt(&args.Date, now)
	if !ok {
		return fail("date must be a real date, YYYY-MM-DD, not in the future and at most a year ago.")
	}

	args.Amount = fmt.Sprintf("%d.%02d", cents/100, cents%100)
	saved, err := json.Marshal(args)
	if err != nil {
		return Proposal{}, Search{}, errors.New("encode payment arguments")
	}
	return Proposal{
		Payment: review.Payment{
			OccurredAt: at, Merchant: args.Merchant, AmountCents: cents, Currency: args.Currency,
			Direction: direction, Category: args.Category, Notes: args.Note,
		},
		Replaces: args.Replaces,
	}, Search{Tool: AddPayment, Args: saved}, nil
}

// paidAt is when a payment on date was made: now for today, or for no date, which it fills in.
// Nobody says at what time an earlier one was, so those get noon in Singapore.
func paidAt(date *string, now time.Time) (time.Time, bool) {
	n := now.In(sgt)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, sgt)
	if *date == "" {
		*date = today.Format(time.DateOnly)
	}
	day, err := time.ParseInLocation(time.DateOnly, *date, sgt)
	switch {
	case err != nil, day.After(today), day.Before(today.AddDate(-1, 0, 0)):
		return time.Time{}, false
	case day.Equal(today):
		return now, true
	}
	return day.Add(12 * time.Hour), true
}

// typedAmounts is every number in the user's messages that could be an amount, in cents, with the
// currency it was typed with (SGD when none). The first message counts first.
func typedAmounts(questions []string) map[int64]string {
	typed := map[int64]string{}
	add := func(cents int64, currency string) {
		if currency == "" {
			currency = "SGD"
		}
		if _, seen := typed[cents]; !seen {
			typed[cents] = currency
		}
	}
	for _, q := range questions {
		text := normalise(strings.ReplaceAll(q, "*", " ")) // "2*4.50" is two numbers
		text = centsInWords.ReplaceAllStringFunc(text, func(s string) string {
			m := centsInWords.FindStringSubmatch(s)
			n, _ := strconv.Atoi(m[2]) // at most 6 digits
			return fmt.Sprintf("%s%d.%02d ", m[1], n/100, n%100)
		})
		digits := number.FindAllString(text, -1)
		for i, f := range figures(text) { // one per number, in the same order
			if f.kind == percent {
				continue
			}
			// Both readings of a letter after it: "1.2k" is 1200, but "$30 M&S" is 30.
			if plain, exact := hundredths(digits[i], 1); exact {
				add(plain, f.currency)
			}
			if f.ok {
				add(f.hundredths, f.currency)
			}
		}
	}
	return typed
}

// fits reports whether Postgres can store s and it isn't too long.
func fits(s string, maxRunes int) bool {
	return utf8.RuneCountInString(s) <= maxRunes && !strings.ContainsRune(s, 0)
}

func sameProposal(a, b Proposal) bool { return reflect.DeepEqual(a.Payment, b.Payment) }

// --- what the model may say about it ---

const saved = `(?:added|saved|recorded|logged|stored|entered|deleted|removed)`

var (
	sentence = regexp.MustCompile(`(?s).+?(?:[.!?]+(?:\s+|$)|\n+|$)`)

	// "I've added it", "it is now saved", "Added!", "Done, recorded", "I'm adding it".
	claim = regexp.MustCompile(`(?i)\bi(?:'ve| have)?(?: gone ahead and| \w+ly| now| just| already| also)* (?:` + saved + `|noted|updated|changed|cancell?ed)\b` +
		`|(?:\b(?:is|are|was|were|has|have|been|gets?|got)|'s|'ve|'re)(?: \w+ly| now| just| already| also| all| been)* (?:` + saved + `|noted)\b` +
		`|(?:^|[,:;-]) ?(?:\w+ly |now |just |already )?` + saved + `\b` +
		`|^(?:done|all done|all set)\b` +
		`|\bin your (?:records|transactions) now\b` +
		`|\bi(?:'m| am)(?: now| just)? (?:adding|saving|recording|logging|deleting|removing)\b`)
	// "Lunch saved.", "Got it, lunch added!"
	shortClaim = regexp.MustCompile(`(?i)(?:^|, )(?:[^ ,]+ ){1,4}` + saved + `[.!]*$`)
	promise    = regexp.MustCompile(`(?i)\bi(?:'ll| will)(?: now| just| also)* (?:add|save|record|log|delete|remove)\b`)
	request    = regexp.MustCompile(`(?i)\?|\b(?:tell me|let me know)\b`)

	// Before a claim, these turn it around: "Nothing is saved until ...", "No spending was recorded",
	// "It hasn't been saved".
	negated = regexp.MustCompile(`(?i)\b(?:nothing|none|never|until|unless|once)\b|^no [^,;]*$|(?:n't|\bnot) *$`)
	noWorry = regexp.MustCompile(`(?i)^no (?:problem|worries)\b`)
	// And after it: "it's only saved once you tap Add", "deleted in the web app".
	afterClaim = regexp.MustCompile(`(?i)^(?:,? (?:once|when|after|if|until|unless) you tap| in the web app)\b`)
	negative   = regexp.MustCompile(`(?i)n't\b|\b(?:not|nothing|none|never|no)\b`)
)

// claimsSaved reports whether a sentence says something was saved or changed. Only a card may say
// that, after the user's tap.
func claimsSaved(s string) bool {
	s = strings.TrimSpace(strings.ReplaceAll(normalise(s), "’", "'"))
	if at := claim.FindStringIndex(s); at != nil {
		before := s[:at[0]]
		if (!negated.MatchString(before) || noWorry.MatchString(before)) && !afterClaim.MatchString(s[at[1]:]) {
			return true
		}
	}
	return shortClaim.MatchString(s) && !negative.MatchString(s)
}

// withoutClaims drops the sentences that say something was saved, or will be: a promise is fine
// only while asking, "How much was it? I'll add it then." With onlyRequests it keeps nothing but
// what the user still has to answer.
func withoutClaims(text string, onlyRequests bool) (kept string, dropped bool) {
	asking := request.MatchString(text)
	var sentences []string
	for _, s := range sentence.FindAllString(text, -1) {
		s = strings.TrimSpace(s)
		promised := promise.MatchString(strings.ReplaceAll(s, "’", "'")) && !asking
		if s == "" || claimsSaved(s) || promised {
			dropped = dropped || s != ""
			continue
		}
		if !onlyRequests || request.MatchString(s) {
			sentences = append(sentences, s)
		}
	}
	if !dropped && !onlyRequests {
		return text, false // with its own line breaks
	}
	return strings.Join(sentences, " "), dropped
}

// --- what the model is told about it ---

func paymentTool(categories []string) llm.Tool {
	return llm.Tool{Name: AddPayment, Description: "Show the user a card for one payment they made or received, to confirm with a tap. It saves nothing by itself. Call it once per payment, at most 5.",
		Parameters: object(map[string]any{
			"amount":    field("string", `The number the user typed, e.g. "8.50". Never one you worked out.`),
			"currency":  field("string", "Three-letter code. Leave out for Singapore dollars, which a plain $ means. RM is MYR."),
			"direction": choice([]string{"out", "in"}, "in when the user received the money: paid back, refunded, salary. Leave out for money they paid."),
			"merchant":  field("string", "What it was for or who, in the user's own words and without the amount, date or how it was paid, e.g. Lunch, Dinner with mum, Alex."),
			"category":  choice(categories, "What the money was for. For a refund or a friend paying back, what it was first spent on. Leave out if unclear."),
			"date":      field("string", "The day it was paid, YYYY-MM-DD. Leave out for today."),
			"note":      field("string", "Anything else the user said that is worth keeping, e.g. cash. Leave out if nothing."),
			"replaces":  field("string", "Only when the user corrects a payment from an earlier message: the merchant it had there. Send every other value again, with the correction."),
		}, "amount", "merchant")}
}
