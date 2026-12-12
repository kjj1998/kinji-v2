package bot

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// maxCallbackData is Telegram's limit on InlineKeyboardButton.CallbackData, in bytes.
const maxCallbackData = 64

// Callback actions, the part of callback_data before the first ":".
//
//	a:<txn>                  Approve
//	c:<txn>                  open the category picker
//	s:<txn>:<category>       picked a category
//	r:<txn>:<category>:y|n   answered "Remember this merchant?"
//	m                        More (reloads page 0: reviewed cards have left the queue)
//
// The longest is r: 2 + 36 + 1 + category + 2 bytes, so a category name can be 23 bytes.
const (
	actApprove  = "a"
	actPick     = "c"
	actSet      = "s"
	actRemember = "r"
	actMore     = "m"
)

var (
	errCallbackTooLong = errors.New("callback data over 64 bytes")
	errBadCallback     = errors.New("malformed callback data")
)

// callback is a parsed callback_data. Which fields are set depends on Action.
type callback struct {
	Action   string
	TxnID    uuid.UUID
	Category string
	Remember bool
}

// encode builds the callback_data string for c.
func (c callback) encode() (string, error) {
	var data string

	switch c.Action {
	case actApprove, actPick:
		data = c.Action + ":" + c.TxnID.String()
	case actSet, actRemember:
		if c.Category == "" {
			return "", fmt.Errorf("%s with empty category: %w", c.Action, errBadCallback)
		}
		data = c.Action + ":" + c.TxnID.String() + ":" + c.Category

		if c.Action == actRemember {
			flag := "n"
			if c.Remember {
				flag = "y"
			}
			data += ":" + flag
		}
	case actMore:
		data = actMore
	default:
		return "", fmt.Errorf("unknown action %q: %w", c.Action, errBadCallback)
	}

	if len(data) > maxCallbackData {
		return "", fmt.Errorf("%d bytes: %w", len(data), errCallbackTooLong)
	}

	return data, nil
}

// parseCallback is the inverse of encode. Data comes from Telegram, so treat it as
// untrusted: anything that isn't exactly one of the formats is errBadCallback.
func parseCallback(data string) (callback, error) {
	// TODO R21c-C4: "m" alone is {Action: actMore}.
	// TODO R21c-C5: otherwise cut the action off with strings.Cut(data, ":"). No ":" is
	//   errBadCallback.
	// TODO R21c-C6: the next 36 bytes are the UUID; uuid.Parse them (its error means
	//   errBadCallback). For a and c, nothing may follow.
	// TODO R21c-C7: s needs ":" + a non-empty category after the UUID.
	// TODO R21c-C8: r needs ":" + category + ":y" or ":n". Take the flag from the end
	//   (strings.CutSuffix) so the category is whatever sits between.
	// TODO R21c-C9: an unknown action is errBadCallback. Wrap errBadCallback with %w
	//   everywhere so the handler can errors.Is it, but don't echo data into logs at
	//   length: it's attacker-controlled (truncate or just log len(data)).

	if data == actMore {
		return callback{Action: actMore}, nil
	}

	action, rest, ok := strings.Cut(data, ":")
	if !ok || len(rest) < 36 {
		return callback{}, errBadCallback
	}
	id, err := uuid.Parse(rest[:36])
	if err != nil {
		return callback{}, fmt.Errorf("txn id: %w", errBadCallback)
	}
	tail := rest[36:]

	c := callback{Action: action, TxnID: id}
	switch action {
	case actApprove, actPick:
		if tail != "" {
			return callback{}, fmt.Errorf("%s: trailing data: %w", action, errBadCallback)
		}
	case actSet:
		category, ok := strings.CutPrefix(tail, ":")
		if !ok || category == "" {
			return callback{}, fmt.Errorf("%s: category: %w", action, errBadCallback)
		}
		c.Category = category
	case actRemember:
		rest, ok := strings.CutSuffix(tail, ":y")

		if ok {
			c.Remember = true
		} else if rest, ok = strings.CutSuffix(tail, ":n"); !ok {
			return callback{}, fmt.Errorf("remember flag: %w", errBadCallback)
		}

		category, ok := strings.CutPrefix(rest, ":")
		if !ok || category == "" {
			return callback{}, fmt.Errorf("category: %w", errBadCallback)
		}
		c.Category = category
	default:
		return callback{}, fmt.Errorf("unknown action: %w", errBadCallback)
	}

	return c, nil
}

// button is an InlineKeyboardButton whose CallbackData is c.encode().
func button(text string, c callback) (telegram.InlineKeyboardButton, error) {
	data, err := c.encode()
	if err != nil {
		return telegram.InlineKeyboardButton{}, err
	}

	return telegram.InlineKeyboardButton{Text: text, CallbackData: data}, nil
}

// cardKeyboard is the two buttons under a review card: [Approve] [Change category].
func cardKeyboard(txnID uuid.UUID) (*telegram.InlineKeyboardMarkup, error) {
	approve, err := button("✅ Approve", callback{Action: actApprove, TxnID: txnID})
	if err != nil {
		return nil, err
	}
	change, err := button("✏️ Change category", callback{Action: actPick, TxnID: txnID})
	if err != nil {
		return nil, err
	}

	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{approve, change}},
	}, nil
}

// categoryKeyboard lists categories two per row, each tap sending s:<txn>:<category>.
func categoryKeyboard(txnID uuid.UUID, categories []string) (*telegram.InlineKeyboardMarkup, error) {
	if len(categories) == 0 {
		return nil, errors.New("no categories to pick from")
	}

	rows := make([][]telegram.InlineKeyboardButton, 0, (len(categories)+1)/2)
	for chunk := range slices.Chunk(categories, 2) {
		row := make([]telegram.InlineKeyboardButton, 0, len(chunk))
		for _, name := range chunk {
			b, err := button(name, callback{Action: actSet, TxnID: txnID, Category: name})
			if err != nil {
				return nil, fmt.Errorf("category %q: %w", name, err)
			}
			if _, err := (callback{Action: actRemember, TxnID: txnID, Category: name, Remember: true}).encode(); err != nil {
				return nil, fmt.Errorf("category %q: %w", name, err)
			}
			row = append(row, b)
		}
		rows = append(rows, row)
	}

	return &telegram.InlineKeyboardMarkup{InlineKeyboard: rows}, nil
}

// rememberKeyboard asks whether to remember the merchant for category:
// [Remember] [Just this once].
func rememberKeyboard(txnID uuid.UUID, category string) (*telegram.InlineKeyboardMarkup, error) {
	remember, err := button("Remember", callback{Action: actRemember, TxnID: txnID, Category: category, Remember: true})
	if err != nil {
		return nil, err
	}
	once, err := button("Just this once", callback{Action: actRemember, TxnID: txnID, Category: category})
	if err != nil {
		return nil, err
	}

	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{remember, once}},
	}, nil
}

// moreKeyboard is the single [More] button under the /review header when HasMore is true.
func moreKeyboard() *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: "More", CallbackData: actMore}}},
	}
}
