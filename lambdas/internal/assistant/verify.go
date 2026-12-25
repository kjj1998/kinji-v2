package assistant

import (
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// The model writes the sentence, Go checks its figures: the same split as enrich. Every number in
// it must come from a result or from the user's own questions, and amounts and percentages must
// match exactly. What a figure is said to be isn't checked ("Food" for a Transport total); the
// results shown under the sentence are there for that.
//
// When in doubt a sentence fails: the user still gets the figures without it.

var (
	number = regexp.MustCompile(`(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?|\.\d+`)

	// What stands right before or after a number and says what it is.
	unitBefore = regexp.MustCompile(`(?i)([a-z]{0,3}[$€£¥₹₩฿]|\brm|\b[a-z]{3})[ :-]*$`)
	unitAfter  = regexp.MustCompile(`(?i)^ ?([a-z]{0,2}[$€£¥₹₩฿]|%|per cent\b|[a-z]+)`)
	code       = regexp.MustCompile(`^[A-Z]{3}$`)
	digitNext  = regexp.MustCompile(`^[ :-]*\.?\d`)

	// Numbers in words can't be checked. "One" is too common to refuse, and "eleven" is a shop.
	inWords = regexp.MustCompile(`(?i)\b(?:hundreds?|thousands?|millions?|billions?|grand|dozens?|` +
		`two|three|four|five|six|seven|eight|nine|ten|twelve|\w+teen|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|` +
		`one (?:dollar|buck|cent|percent|per cent))\b`)

	// A merchant's name is written by a stranger, and Telegram makes links and commands tappable.
	link    = regexp.MustCompile(`(?i)\w+://\S*|(?:[\pL\pN-]+\.)+\pL{2,}(?:/\S*)?|@\w+`)
	command = regexp.MustCompile(`(?:^| )/(\w+)`)

	currencyWord = regexp.MustCompile(`(?i)(\d) ?(us dollars?|singapore dollars?|euros?|pounds?|ringgit|baht|yen|yuan|renminbi|rupiah|rupees?)\b`)
)

var digitWords = map[string]int64{"two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}

// currencies are the codes read as money beside any number, in any case. Others count only in
// capitals beside an amount with cents, or "Dec 24" and "MRT 3" would look like money.
var currencies = map[string]bool{
	"SGD": true, "USD": true, "EUR": true, "GBP": true, "MYR": true, "JPY": true, "THB": true, "IDR": true, "AUD": true,
	"NZD": true, "CNY": true, "HKD": true, "TWD": true, "KRW": true, "INR": true, "PHP": true, "VND": true, "CHF": true, "CAD": true,
}

// signs are the symbols that name a currency. One that isn't here can't be checked, so it fails.
var signs = map[string]string{
	"$": "SGD", "S$": "SGD", "US$": "USD", "A$": "AUD", "AU$": "AUD", "NZ$": "NZD", "HK$": "HKD", "NT$": "TWD", "C$": "CAD", "CA$": "CAD",
	"RM": "MYR", "€": "EUR", "£": "GBP", "₹": "INR", "₩": "KRW", "฿": "THB",
}

var scales = map[string]int64{
	"K": 1e3, "THOUSAND": 1e3, "M": 1e6, "MIL": 1e6, "MILLION": 1e6, "B": 1e9, "BN": 1e9, "BILLION": 1e9,
}

var currencyWords = map[string]string{
	"us dollar": "USD", "singapore dollar": "SGD", "euro": "EUR", "pound": "GBP", "ringgit": "MYR", "baht": "THB",
	"yen": "JPY", "yuan": "CNY", "renminbi": "CNY", "rupiah": "IDR", "rupee": "INR",
}

type kind int

const (
	plain   kind = iota // a count, a date, part of a name
	amount              // money
	percent             // a percentage
)

type figure struct {
	kind       kind
	hundredths int64  // cents, or hundredths of a percent or of a plain number
	currency   string // "" when not named
	ok         bool   // false when it can't be read exactly, or its currency is unclear
}

// figures is every number in text and what it looks like. text must be normalised.
func figures(text string) []figure {
	var all []figure
	for _, at := range number.FindAllStringIndex(text, -1) {
		digits, rest := text[at[0]:at[1]], text[at[1]:]
		f := figure{ok: true}
		if strings.Contains(digits, ".") {
			f.kind = amount
		}

		before := ""
		if m := unitBefore.FindStringSubmatch(text[max(0, at[0]-12):at[0]]); m != nil {
			before = strings.ToUpper(m[1])
			if currency, known := moneyUnit(before); known {
				f.kind, f.currency, f.ok = amount, currency, currency != ""
			} else if f.kind == amount && code.MatchString(m[1]) { // "PLN 15.00"
				f.currency = m[1]
			}
		}

		scale := int64(1)
		if m := unitAfter.FindStringSubmatch(rest); m != nil {
			after := strings.ToUpper(m[1])
			next := rest[len(m[0]):]
			currency, isMoney := moneyUnit(after)
			if f.kind == amount && code.MatchString(m[1]) && scales[after] == 0 { // "15.00 PLN"
				currency, isMoney = m[1], true
			}
			switch {
			case after == "%" || after == "PERCENT" || after == "PER CENT" || after == "PCT":
				f.kind, f.ok = percent, f.currency == ""
			case scales[after] != 0:
				f.kind, scale = amount, scales[after]
			case after == "CENT" || after == "CENTS": // the results never use cents
				f.kind, f.ok = amount, false
			case after == "DOLLAR" || after == "DOLLARS" || after == "BUCKS":
				f.kind = amount
				if f.currency == "" {
					f.currency = "SGD"
				}
			case isMoney && digitNext.MatchString(next): // "in 2026 USD 4.36": it belongs to the next number
			case isMoney:
				if before == "$" && strings.HasSuffix(currency, "D") { // "$4.36 USD"
					f.currency = currency
				}
				f.ok = f.ok && currency != "" && (f.currency == "" || f.currency == currency)
				f.kind, f.currency = amount, currency
			}
		}

		var exact bool
		f.hundredths, exact = hundredths(digits, scale)
		f.ok = f.ok && exact
		all = append(all, f)
	}
	return all
}

// moneyUnit reads "$", "US$", "RM" or "USD". known is false for anything that isn't money; the
// currency is "" for a symbol that isn't one of signs.
func moneyUnit(unit string) (currency string, known bool) {
	if currencies[unit] {
		return unit, true
	}
	if unit == "RM" || strings.ContainsAny(unit, "$€£¥₹₩฿") {
		return signs[unit], true
	}
	return "", false
}

// hundredths reads "1,412.3" times scale exactly, never through a float.
func hundredths(digits string, scale int64) (int64, bool) {
	value, ok := new(big.Rat).SetString("0" + strings.ReplaceAll(digits, ",", ""))
	if !ok {
		return 0, false
	}
	if _, decimals, _ := strings.Cut(digits, "."); scale == 1 && len(decimals) > 2 {
		return 0, false
	}
	value.Mul(value, new(big.Rat).SetInt64(scale*100))
	if !value.IsInt() || !value.Num().IsInt64() {
		return 0, false
	}
	return value.Num().Int64(), true
}

// facts are the figures a sentence may use, in hundredths. Signs are dropped: "$20.50 less"
// quotes a difference of -20.50.
type facts struct {
	amounts  map[string]map[int64]bool // by currency
	percents map[int64]bool
	plain    map[int64]bool
}

func (f facts) amount(cents int64, currency string) {
	if f.amounts[currency] == nil {
		f.amounts[currency] = map[int64]bool{}
	}
	f.amounts[currency][max(cents, -cents)] = true
}

func (f facts) has(n figure) bool {
	switch {
	case !n.ok:
		return false
	case n.kind == plain:
		return f.plain[n.hundredths]
	case n.kind == percent:
		return f.percents[n.hundredths]
	case n.currency != "":
		return f.amounts[n.currency][n.hundredths]
	}
	for _, known := range f.amounts { // "84.20": no currency named, so any will do
		if known[n.hundredths] {
			return true
		}
	}
	return false
}

// collect gathers the facts, and the merchant names, which a sentence may repeat whole.
func collect(questions []string, results []Result) (facts, []string) {
	f := facts{amounts: map[string]map[int64]bool{}, percents: map[int64]bool{}, plain: map[int64]bool{}}
	var names []string
	for _, r := range results {
		found := len(names)
		switch r := r.(type) {
		case TotalResult:
			for _, t := range r.Rows {
				f.amount(t.TotalCents, t.Currency)
			}
		case ListResult:
			for _, t := range r.Rows {
				f.amount(t.AmountCents, t.Currency)
				names = append(names, t.Merchant.String)
			}
			for _, t := range r.Totals {
				f.amount(t.TotalCents, t.Currency)
			}
		case TopResult:
			for _, t := range r.Rows {
				f.amount(t.AmountCents, t.Currency)
				names = append(names, t.Merchant.String)
			}
		case BreakdownResult:
			for _, g := range r.Rows {
				f.amount(g.TotalCents, g.Currency)
				names = append(names, g.GroupName)
			}
			for _, t := range r.Totals {
				f.amount(t.TotalCents, t.Currency)
			}
		case CompareResult:
			for _, t := range r.Totals {
				f.amount(t.LaterCents, t.Currency)
				f.amount(t.EarlierCents, t.Currency)
				f.amount(t.DiffCents, t.Currency)
				if t.HasPercent {
					f.percents[max(t.Percent, -t.Percent)*100] = true
				}
			}
			for _, g := range r.Groups {
				f.amount(g.LaterCents, g.Currency)
				f.amount(g.EarlierCents, g.Currency)
				f.amount(g.DiffCents, g.Currency)
				names = append(names, g.GroupName)
			}
		case IncomeResult:
			for _, i := range r.Rows {
				f.amount(i.TotalCents, i.Currency)
			}
		}

		// Counts and dates, as the model read them. A name's own digits count only when short, for
		// "7-Eleven" but not a phone number.
		for _, n := range figures(withoutNames(normalise(resultText(r)), names[found:])) {
			if n.kind == plain && n.ok {
				f.plain[n.hundredths] = true
			}
		}
		for _, name := range names[found:] {
			for _, n := range figures(normalise(name)) {
				if n.kind == plain && n.ok && n.hundredths < 1000*100 {
					f.plain[n.hundredths] = true
				}
			}
		}
		for _, p := range periods(r) {
			days := int64(p.End.Sub(p.Start).Hours() / 24)
			f.plain[days*100] = true
			if days == 365 || days == 366 {
				f.plain[12*100] = true // "the past 12 months"
			}
		}
	}

	// The user's own figures may be repeated: "over 500?" gets "Yes, more than $500".
	for _, q := range questions {
		for _, n := range figures(normalise(q)) {
			switch {
			case !n.ok:
			case n.kind == percent:
				f.percents[n.hundredths] = true
			case n.currency != "":
				f.amount(n.hundredths, n.currency)
			default:
				f.amount(n.hundredths, "SGD")
				f.plain[n.hundredths] = true
			}
		}
	}
	return f, names
}

// verified reports whether every number in text is known, and it holds no link. questions are the
// user's own messages: this one and the remembered ones.
func verified(text string, questions []string, results []Result) bool {
	known, names := collect(questions, results)

	text = withoutNames(normalise(text), names)

	familiar := strings.ToLower(normalise(strings.Join(slices.Concat(questions, names), " , ")))
	for _, l := range link.FindAllString(text, -1) {
		if !strings.Contains(familiar, strings.ToLower(l)) {
			return false
		}
	}
	for _, c := range command.FindAllStringSubmatch(text, -1) {
		if c[1] != "review" {
			return false
		}
	}
	if strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII && unicode.IsNumber(r) }) {
		return false
	}
	for _, w := range inWords.FindAllString(text, -1) {
		// Asking back in the user's words, "your share of the three way split?", claims nothing.
		// So does "the two coffees" for "2 coffees".
		w = strings.ToLower(w)
		typed := strings.Contains(familiar, w) || digitWords[w] != 0 && known.plain[digitWords[w]*100]
		if len(results) > 0 || !typed {
			return false
		}
	}
	for _, n := range figures(text) {
		if !known.has(n) {
			return false
		}
	}
	return true
}

// periods is the date ranges a result covers.
func periods(r Result) []review.Period {
	switch r := r.(type) {
	case TotalResult:
		return []review.Period{r.Filter.Period}
	case ListResult:
		return []review.Period{r.Filter.Period}
	case TopResult:
		return []review.Period{r.Filter.Period}
	case BreakdownResult:
		return []review.Period{r.Filter.Period}
	case CompareResult:
		return []review.Period{r.Filter.Period, r.Earlier}
	case IncomeResult:
		return []review.Period{r.Period}
	}
	return nil
}

// withoutNames takes whole merchant names out of text, so "4M Foods" isn't read as four million
// or "Grand Hyatt" as an amount. A name that is itself only a number or an amount stays, or it
// could excuse a made-up figure.
func withoutNames(text string, names []string) string {
	names = slices.Clone(names)
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) }) // "Amazon.com.sg" before "Amazon.com"
	for _, name := range slices.Compact(names) {
		name = normalise(oneLine(name))
		if !strings.ContainsFunc(name, unicode.IsLetter) || strings.ContainsAny(name, "$€£¥₹₩฿") ||
			slices.ContainsFunc(figures(name), func(f figure) bool { return f.currency != "" }) {
			continue
		}
		// Not inside a longer word, number or link.
		whole, err := regexp.Compile(`(?i)(^|[^\pL\pN$€£¥₹₩฿.,-])` + regexp.QuoteMeta(name) + `($|[^\pL\pN/.-]|\.(?: |$))`)
		if err != nil {
			continue
		}
		text = whole.ReplaceAllString(text, "${1}it${2}")
	}
	return text
}

// normalise undoes ways of writing that would hide a number: formatting marks, brackets, full-width
// characters and unusual spaces.
func normalise(text string) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～': // full-width forms of '!' to '~'
			r -= '！' - '!'
		case r == '＄' || r == '﹩':
			r = '$'
		case r == '。' || r == '．':
			r = '.'
		case r == '﹪':
			r = '%'
		case r == '–' || r == '—' || r == '−' || r == '‑':
			r = '-'
		}
		switch {
		case strings.ContainsRune("*_~`", r) || unicode.Is(unicode.Cf, r):
			return -1
		case strings.ContainsRune("()[]{}", r) || unicode.IsSpace(r):
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")

	// "4.36 US dollars" is "4.36 USD".
	return currencyWord.ReplaceAllStringFunc(text, func(m string) string {
		word := strings.TrimSpace(strings.ToLower(m[1:]))
		if currencyWords[word] == "" {
			word = strings.TrimSuffix(word, "s")
		}
		return m[:1] + " " + currencyWords[word]
	})
}
