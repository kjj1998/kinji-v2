package bot

import (
	"errors"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

var testTxnID = uuid.MustParse("0b8f4c2e-6a1d-4e3b-9c7f-2d5a8e1b3f60")

func TestCallbackRoundTrip(t *testing.T) {
	const id = "0b8f4c2e-6a1d-4e3b-9c7f-2d5a8e1b3f60"

	cases := []struct {
		name string
		cb   callback
		want string
	}{
		{"approve", callback{Action: actApprove, TxnID: testTxnID}, "a:" + id},
		{"pick", callback{Action: actPick, TxnID: testTxnID}, "c:" + id},
		{"set", callback{Action: actSet, TxnID: testTxnID, Category: "Food"}, "s:" + id + ":Food"},
		{"remember yes", callback{Action: actRemember, TxnID: testTxnID, Category: "Food", Remember: true}, "r:" + id + ":Food:y"},
		{"remember no", callback{Action: actRemember, TxnID: testTxnID, Category: "Food"}, "r:" + id + ":Food:n"},
		{"category with a space", callback{Action: actRemember, TxnID: testTxnID, Category: "Food Court", Remember: true}, "r:" + id + ":Food Court:y"},
		{"more", callback{Action: actMore}, "m"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := c.cb.encode()
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if data != c.want {
				t.Errorf("encode = %q, want %q", data, c.want)
			}

			got, err := parseCallback(data)
			if err != nil {
				t.Fatalf("parseCallback(%q): %v", data, err)
			}
			if got != c.cb {
				t.Errorf("parseCallback(%q) = %+v, want %+v", data, got, c.cb)
			}
		})
	}
}

func TestCallbackLength(t *testing.T) {
	remember := func(category string) callback {
		return callback{Action: actRemember, TxnID: testTxnID, Category: category, Remember: true}
	}

	t.Run("23-byte category fits exactly", func(t *testing.T) {
		data, err := remember(strings.Repeat("x", 23)).encode()
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		if len(data) != maxCallbackData {
			t.Errorf("len = %d, want %d", len(data), maxCallbackData)
		}
	})

	t.Run("24-byte category is too long", func(t *testing.T) {
		_, err := remember(strings.Repeat("x", 24)).encode()
		if !errors.Is(err, errCallbackTooLong) {
			t.Errorf("err = %v, want errCallbackTooLong", err)
		}
	})

	t.Run("length is counted in bytes, not characters", func(t *testing.T) {
		_, err := remember(strings.Repeat("é", 12)).encode()
		if !errors.Is(err, errCallbackTooLong) {
			t.Errorf("12 × é (24 bytes): err = %v, want errCallbackTooLong", err)
		}
		data, err := remember(strings.Repeat("é", 11)).encode()
		if err != nil || len(data) > maxCallbackData {
			t.Errorf("11 × é (22 bytes): len %d, err %v; want it to fit", len(data), err)
		}
	})

	t.Run("every seeded category fits", func(t *testing.T) {
		seeded := []string{
			"Accommodation", "Credit", "Entertainment", "Food", "Groceries", "Health",
			"Income", "Insurance", "Shopping", "Subscriptions", "Taxes", "Transfer",
			"Transport", "Travel", "Utilities",
		}
		if _, err := categoryKeyboard(testTxnID, seeded); err != nil {
			t.Errorf("categoryKeyboard: %v", err)
		}
	})
}

func TestParseCallbackRejects(t *testing.T) {
	id := testTxnID.String()
	inputs := []string{
		"",
		"x",
		"a",
		"a:",
		"a:not-a-uuid",
		"a:" + id[:35],
		"a:" + id + ":extra",
		"c:" + id + "x",
		"s:" + id,
		"s:" + id + ":",
		"s:" + id + "Food",
		"r:" + id + ":Food",
		"r:" + id + ":Food:maybe",
		"r:" + id + ":y",
		"r:" + id + ":Foody",
		"r:" + id + "Food:y",
		"z:" + id,
		"m:extra",
		"M",
	}
	for _, in := range inputs {
		if c, err := parseCallback(in); !errors.Is(err, errBadCallback) {
			t.Errorf("parseCallback(%q) = %+v, %v; want errBadCallback", in, c, err)
		}
	}
}

func TestKeyboards(t *testing.T) {
	parse := func(t *testing.T, b telegram.InlineKeyboardButton) callback {
		t.Helper()
		c, err := parseCallback(b.CallbackData)
		if err != nil {
			t.Fatalf("button %q: parseCallback(%q): %v", b.Text, b.CallbackData, err)
		}
		return c
	}

	t.Run("card", func(t *testing.T) {
		row := db.GetTransactionForReviewRow{ID: testTxnID, Category: pgtype.Text{String: "Food", Valid: true}}
		m, err := cardKeyboard(row)
		if err != nil {
			t.Fatalf("cardKeyboard: %v", err)
		}
		if len(m.InlineKeyboard) != 1 || len(m.InlineKeyboard[0]) != 2 {
			t.Fatalf("layout = %v, want one row of two", m.InlineKeyboard)
		}
		want := []callback{
			{Action: actApprove, TxnID: testTxnID},
			{Action: actPick, TxnID: testTxnID},
		}
		for i, b := range m.InlineKeyboard[0] {
			if got := parse(t, b); got != want[i] {
				t.Errorf("button %d = %+v, want %+v", i, got, want[i])
			}
		}
	})

	t.Run("card without a category has nothing to approve", func(t *testing.T) {
		m, err := cardKeyboard(db.GetTransactionForReviewRow{ID: testTxnID})
		if err != nil {
			t.Fatalf("cardKeyboard: %v", err)
		}
		if len(m.InlineKeyboard) != 1 || len(m.InlineKeyboard[0]) != 1 {
			t.Fatalf("layout = %v, want one button", m.InlineKeyboard)
		}
		b := m.InlineKeyboard[0][0]
		if want := (callback{Action: actPick, TxnID: testTxnID}); parse(t, b) != want || b.Text != "✏️ Pick a category" {
			t.Errorf("button = %+v, want Pick a category", b)
		}
	})

	t.Run("category", func(t *testing.T) {
		names := []string{"Food", "Health", "Shopping", "Transport", "Travel"}
		m, err := categoryKeyboard(testTxnID, names)
		if err != nil {
			t.Fatalf("categoryKeyboard: %v", err)
		}
		var sizes []int
		var got []string
		for _, row := range m.InlineKeyboard {
			sizes = append(sizes, len(row))
			for _, b := range row {
				c := parse(t, b)
				if c.Action != actSet || c.TxnID != testTxnID || c.Category != b.Text {
					t.Errorf("button %q = %+v, want Set for %q", b.Text, c, b.Text)
				}
				got = append(got, c.Category)
			}
		}
		if !slices.Equal(sizes, []int{2, 2, 1}) {
			t.Errorf("row sizes = %v, want [2 2 1]", sizes)
		}
		if !slices.Equal(got, names) {
			t.Errorf("categories = %v, want %v in order", got, names)
		}
	})

	t.Run("category with no names", func(t *testing.T) {
		if _, err := categoryKeyboard(testTxnID, nil); err == nil {
			t.Error("err = nil, want an error")
		}
	})

	t.Run("category name too long for remember", func(t *testing.T) {
		_, err := categoryKeyboard(testTxnID, []string{"Food", strings.Repeat("x", 24)})
		if !errors.Is(err, errCallbackTooLong) {
			t.Errorf("err = %v, want errCallbackTooLong", err)
		}
	})

	t.Run("remember", func(t *testing.T) {
		m, err := rememberKeyboard(testTxnID, "Food")
		if err != nil {
			t.Fatalf("rememberKeyboard: %v", err)
		}
		if len(m.InlineKeyboard) != 1 || len(m.InlineKeyboard[0]) != 2 {
			t.Fatalf("layout = %v, want one row of two", m.InlineKeyboard)
		}
		want := []callback{
			{Action: actRemember, TxnID: testTxnID, Category: "Food", Remember: true},
			{Action: actRemember, TxnID: testTxnID, Category: "Food", Remember: false},
		}
		for i, b := range m.InlineKeyboard[0] {
			if got := parse(t, b); got != want[i] {
				t.Errorf("button %d = %+v, want %+v", i, got, want[i])
			}
		}
	})

	t.Run("more", func(t *testing.T) {
		m := moreKeyboard()
		if len(m.InlineKeyboard) != 1 || len(m.InlineKeyboard[0]) != 1 {
			t.Fatalf("layout = %v, want one button", m.InlineKeyboard)
		}
		if got := parse(t, m.InlineKeyboard[0][0]); got != (callback{Action: actMore}) {
			t.Errorf("button = %+v, want More", got)
		}
	})
}
