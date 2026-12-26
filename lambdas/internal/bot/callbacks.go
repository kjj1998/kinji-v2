package bot

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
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
//	pa:<draft>:<n>           Add a typed payment, from a card showing n likely duplicates
//	pc:<draft>               open its category picker
//	ps:<draft>:<category>    picked its category
//	px:<draft>               Cancel it
//	nm:<event>               Not the same: undo a bank message's match
//	m                        More (reloads page 0: reviewed cards have left the queue)
//
// The longest is r: 2 + 36 + 1 + category + 2 bytes, so a category name can be 23 bytes.
const (
	actApprove  = "a"
	actPick     = "c"
	actSet      = "s"
	actRemember = "r"
	actMore     = "m"

	actAdd       = "pa"
	actDraftPick = "pc"
	actDraftSet  = "ps"
	actCancel    = "px"

	actNotSame = "nm"
)

var (
	errCallbackTooLong = errors.New("callback data over 64 bytes")
	errBadCallback     = errors.New("malformed callback data")
)

// callback is a parsed callback_data. Which fields are set depends on Action.
type callback struct {
	Action   string
	TxnID    uuid.UUID // the draft's ID for the p actions (it becomes the transaction's), the event's for nm
	Category string
	Remember bool
	Seen     int64
}

// encode builds the callback_data string for c.
func (c callback) encode() (string, error) {
	var data string

	switch c.Action {
	case actAdd:
		data = fmt.Sprintf("%s:%s:%d", c.Action, c.TxnID, c.Seen)
	case actApprove, actPick, actDraftPick, actCancel, actNotSame:
		data = c.Action + ":" + c.TxnID.String()
	case actSet, actRemember, actDraftSet:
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
	case actAdd:
		count, ok := strings.CutPrefix(tail, ":")
		seen, err := strconv.ParseUint(count, 10, 32)
		if !ok || err != nil {
			return callback{}, fmt.Errorf("%s: count: %w", action, errBadCallback)
		}
		c.Seen = int64(seen)
	case actApprove, actPick, actDraftPick, actCancel, actNotSame:
		if tail != "" {
			return callback{}, fmt.Errorf("%s: trailing data: %w", action, errBadCallback)
		}
	case actSet, actDraftSet:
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

// cardKeyboard is the buttons under a review card: [Approve] [Change category], or only
// [Pick a category] when there is none to approve.
func cardKeyboard(txn db.GetTransactionForReviewRow) (*telegram.InlineKeyboardMarkup, error) {
	if !txn.Category.Valid {
		pick, err := button("✏️ Pick a category", callback{Action: actPick, TxnID: txn.ID})
		if err != nil {
			return nil, err
		}
		return &telegram.InlineKeyboardMarkup{
			InlineKeyboard: [][]telegram.InlineKeyboardButton{{pick}},
		}, nil
	}

	approve, err := button("✅ Approve", callback{Action: actApprove, TxnID: txn.ID})
	if err != nil {
		return nil, err
	}
	change, err := button("✏️ Change category", callback{Action: actPick, TxnID: txn.ID})
	if err != nil {
		return nil, err
	}

	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{approve, change}},
	}, nil
}

// categoryKeyboard lists categories two per row, each tap sending s:<txn>:<category>.
func categoryKeyboard(txnID uuid.UUID, categories []string) (*telegram.InlineKeyboardMarkup, error) {
	return pickerKeyboard(actSet, txnID, categories)
}

// pickerKeyboard is categoryKeyboard for either kind of card: action is actSet or actDraftSet.
func pickerKeyboard(action string, id uuid.UUID, categories []string) (*telegram.InlineKeyboardMarkup, error) {
	if len(categories) == 0 {
		return nil, errors.New("no categories to pick from")
	}

	rows := make([][]telegram.InlineKeyboardButton, 0, (len(categories)+1)/2)
	for chunk := range slices.Chunk(categories, 2) {
		row := make([]telegram.InlineKeyboardButton, 0, len(chunk))
		for _, name := range chunk {
			b, err := button(name, callback{Action: action, TxnID: id, Category: name})
			if err != nil {
				return nil, fmt.Errorf("category %q: %w", name, err)
			}
			if _, err := (callback{Action: actRemember, TxnID: id, Category: name, Remember: true}).encode(); err != nil {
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

// moreKeyboard is the single [More] button under the /review footer when HasMore is true.
func moreKeyboard() *telegram.InlineKeyboardMarkup {
	return &telegram.InlineKeyboardMarkup{
		InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: "More", CallbackData: actMore}}},
	}
}
