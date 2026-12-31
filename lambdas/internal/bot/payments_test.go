package bot

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// fakeDrafts is the payment drafts part of review.Service. States change the way the real one's do.
type fakeDrafts struct {
	drafts   map[uuid.UUID]review.Draft
	replaced *review.Draft // what the next ProposePayment replaces
	expired  bool
	fresh    []db.SimilarTransactionsRow // matches that appear when Add is tapped
	gone     string                      // a category that no longer exists
	errs     map[string]error

	proposed []assistant.Proposal
	nows     []time.Time
	messages map[uuid.UUID]int64
	added    int
}

func (f *fakeDrafts) get(userID, id uuid.UUID) (review.Draft, error) {
	d, ok := f.drafts[id]
	if !ok || userID != testUserID {
		return review.Draft{}, review.ErrNotFound
	}
	return d, nil
}

func (f *fakeDrafts) open(userID, id uuid.UUID) (review.Draft, error) {
	d, err := f.get(userID, id)
	if err == nil && d.State != review.DraftOpen {
		err = review.ErrDraftClosed
	}
	return d, err
}

func (f *fakeDrafts) ProposePayment(_ context.Context, userID uuid.UUID, chatID int64, p review.Payment, replaces *string, now time.Time) (review.Draft, *review.Draft, error) {
	if userID != testUserID || chatID != testChatID {
		return review.Draft{}, nil, errors.New("wrong user or chat")
	}
	if err := f.errs["ProposePayment"]; err != nil {
		return review.Draft{}, nil, err
	}
	if p.Category != nil && *p.Category == f.gone {
		return review.Draft{}, nil, review.ErrUnknownCategory
	}
	f.proposed = append(f.proposed, assistant.Proposal{Payment: p, Replaces: replaces})
	f.nows = append(f.nows, now)
	d := review.Draft{ID: uuid.New(), Payment: p, State: review.DraftOpen}
	f.drafts[d.ID] = d
	return d, f.replaced, nil
}

func (f *fakeDrafts) SetDraftMessage(_ context.Context, _, id uuid.UUID, messageID int64) error {
	f.messages[id] = messageID
	return f.errs["SetDraftMessage"]
}

func (f *fakeDrafts) GetDraft(_ context.Context, userID, id uuid.UUID) (review.Draft, error) {
	if err := f.errs["GetDraft"]; err != nil {
		return review.Draft{}, err
	}
	return f.get(userID, id)
}

func (f *fakeDrafts) AddPayment(_ context.Context, userID, id uuid.UUID, seen int64, now time.Time) error {
	if !now.Equal(testNow) {
		return errors.New("wrong time")
	}
	if err := f.errs["AddPayment"]; err != nil {
		return err
	}
	d, err := f.open(userID, id)
	switch {
	case err != nil:
		return err
	case f.expired:
		return review.ErrDraftExpired
	case d.Payment.Category == nil:
		return review.ErrNoCategory
	case int64(len(d.Matches)+len(f.fresh)) > seen:
		d.Matches, f.fresh = append(d.Matches, f.fresh...), nil
		d.MatchCount = int64(len(d.Matches))
		f.drafts[id] = d
		return review.ErrNewMatches
	}
	d.State = review.DraftAdded
	f.drafts[id] = d
	f.added++
	return nil
}

func (f *fakeDrafts) CancelPayment(_ context.Context, userID, id uuid.UUID) error {
	d, err := f.open(userID, id)
	if err != nil {
		return err
	}
	d.State = review.DraftCancelled
	f.drafts[id] = d
	return nil
}

func (f *fakeDrafts) SetDraftCategory(_ context.Context, userID, id uuid.UUID, category string) error {
	d, err := f.open(userID, id)
	if err != nil {
		return err
	}
	if category == f.gone {
		return review.ErrUnknownCategory
	}
	d.Payment.Category = &category
	f.drafts[id] = d
	return nil
}

func dinner(change func(*review.Draft)) review.Draft {
	d := review.Draft{ID: testTxnID, State: review.DraftOpen, Payment: review.Payment{
		OccurredAt: time.Date(2026, 11, 19, 4, 0, 0, 0, time.UTC), Merchant: "Dinner with mum", AmountCents: 4250,
		Currency: "SGD", Direction: "outflow", Category: ptr("Food"), Notes: ptr("cash"),
	}}
	if change != nil {
		change(&d)
	}
	return d
}

const dinnerText = "<b>Dinner with mum</b>  $42.50\nThu 19 Nov · Food\nNote: cash"

func match(name string, at time.Time) db.SimilarTransactionsRow {
	return db.SimilarTransactionsRow{OccurredAt: at, Merchant: named(name), AmountCents: 4250, Currency: "SGD"}
}

// buttons is a keyboard's labels and callback data, "label=data", a row per line.
func buttons(m *telegram.InlineKeyboardMarkup) string {
	if m == nil {
		return "none"
	}
	var rows []string
	for _, row := range m.InlineKeyboard {
		var labels []string
		for _, b := range row {
			labels = append(labels, b.Text+"="+strings.ReplaceAll(b.CallbackData, testTxnID.String(), "ID"))
		}
		rows = append(rows, strings.Join(labels, " | "))
	}
	return strings.Join(rows, "\n")
}

const openButtons = "✅ Add=pa:ID:0 | ✏️ Change category=pc:ID\nCancel=px:ID"
const foodPicker = "Food=ps:ID:Food | Transport=ps:ID:Transport\nHealth=ps:ID:Health"

func TestDraftCard(t *testing.T) {
	when := time.Date(2026, 11, 19, 4, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		change func(*review.Draft)
		want   string
	}{
		"open": {nil, "Add this payment?\n" + dinnerText},
		"one match": {func(d *review.Draft) { d.Matches = []db.SimilarTransactionsRow{match("Restaurant X", when)} },
			"Add this payment?\n" + dinnerText + "\n⚠️ Looks like one you have: 19 Nov  Restaurant X  $42.50"},
		"two matches": {func(d *review.Draft) {
			d.Matches = []db.SimilarTransactionsRow{match("A <b>", when), match("", when.AddDate(0, 0, 1))}
		}, "Add this payment?\n" + dinnerText + "\n⚠️ Looks like ones you have:\n19 Nov  A &lt;b&gt;  $42.50\n20 Nov  Unknown merchant  $42.50"},
		"money in": {func(d *review.Draft) { d.Payment.Direction, d.Payment.Notes = "inflow", nil },
			"Add this payment?\n<b>Dinner with mum</b>  +$42.50\nThu 19 Nov · Food"},
		"foreign":     {func(d *review.Draft) { d.Payment.Currency = "MYR" }, "Add this payment?\n" + strings.Replace(dinnerText, "$", "MYR ", 1)},
		"no category": {func(d *review.Draft) { d.Payment.Category = nil }, "Add this payment?\n" + strings.Replace(dinnerText, "Food", "no category", 1)},
		"last year": {func(d *review.Draft) { d.Payment.OccurredAt = when.AddDate(-1, 0, 1) },
			"Add this payment?\n" + strings.Replace(dinnerText, "Thu 19 Nov", "Thu 20 Nov 2025", 1)},
		"escaped": {func(d *review.Draft) {
			d.Payment.Merchant, d.Payment.Notes, d.Payment.Category = "A<b>\nx", ptr("n & \n\nm"), ptr("F&B")
		}, "Add this payment?\n<b>A&lt;b&gt; x</b>  $42.50\nThu 19 Nov · F&amp;B\nNote: n &amp; m"},
		"added":     {func(d *review.Draft) { d.State = review.DraftAdded }, dinnerText + "\n\n✅ Added"},
		"cancelled": {func(d *review.Draft) { d.State = review.DraftCancelled }, dinnerText + "\n\nCancelled"},
		"replaced":  {func(d *review.Draft) { d.State = review.DraftReplaced }, dinnerText + "\n\nReplaced"},
	} {
		if got := formatDraft(dinner(tc.change), testNow); got != tc.want {
			t.Errorf("%s:\n%s\nwant:\n%s", name, got, tc.want)
		}
	}

	long := dinner(func(d *review.Draft) {
		d.Payment.Merchant, d.Payment.Notes = strings.Repeat("&", 200), ptr(strings.Repeat("&", 1000))
		d.Matches = []db.SimilarTransactionsRow{match(strings.Repeat("&", 200), when), match(strings.Repeat("&", 200), when)}
	})
	if n := utf16Len(formatDraft(long, testNow)); n > maxMessageUnits {
		t.Errorf("the longest card has %d units", n)
	}
}

func TestDraftButtons(t *testing.T) {
	for want, d := range map[string]review.Draft{
		openButtons: dinner(nil),
		"✏️ Pick a category=pc:ID | Cancel=px:ID": dinner(func(d *review.Draft) { d.Payment.Category = nil }),
		"none": dinner(func(d *review.Draft) { d.State = review.DraftAdded }),
	} {
		m, err := draftKeyboard(d)
		if err != nil || buttons(m) != want {
			t.Errorf("buttons = %s, %v\nwant %s", buttons(m), err, want)
		}
	}
}

func paymentSearch(merchant string) assistant.Search {
	return assistant.Search{Tool: "add_payment", Args: json.RawMessage(`{"merchant":"` + merchant + `"}`)}
}

// typed is a test env whose assistant proposes the payments of drafts.
func typed(t *testing.T, drafts ...review.Draft) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	for _, d := range drafts {
		e.assistant.answer.Payments = append(e.assistant.answer.Payments, assistant.Proposal{Payment: d.Payment})
		e.assistant.answer.Searches = append(e.assistant.answer.Searches, paymentSearch(d.Payment.Merchant))
		e.assistant.answer.Stats.Payments++
	}
	return e
}

func (e *testEnv) savedSearches(t *testing.T) string {
	t.Helper()
	if len(e.turns.finished) != 1 {
		t.Fatalf("%d turns saved, want 1", len(e.turns.finished))
	}
	return string(e.turns.finished[0].Searches)
}

func TestPaymentMessage(t *testing.T) {
	kopi := dinner(func(d *review.Draft) { d.Payment.Merchant = "Kopi" })
	e := typed(t, dinner(nil), kopi)
	e.handleOK(t, textUpdate("dinner 42.50 and kopi 42.50"))

	if len(e.sender.sent) != 2 || e.sender.sent[0].Text != "Add this payment?\n"+dinnerText || !strings.Contains(e.sender.sent[1].Text, "Kopi") {
		t.Fatalf("sent %+v, want only the two cards", e.sender.sent)
	}
	if e.sender.sent[0].Markup == nil || !e.drafts.nows[0].Equal(testNow) || e.drafts.added != 0 {
		t.Error("the card has no buttons, the wrong time, or was saved")
	}
	var ids []int64
	for _, id := range e.drafts.messages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{101, 102}) {
		t.Errorf("message IDs = %v", ids)
	}
	if got := e.savedSearches(t); !strings.Contains(got, "Dinner with mum") || !strings.Contains(got, "Kopi") {
		t.Errorf("remembered %s", got)
	}
	if !strings.Contains(e.logs.String(), "payments=2") {
		t.Errorf("logs = %s", e.logs)
	}
}

func TestPaymentsOverTheLimit(t *testing.T) {
	e := typed(t, dinner(nil))
	e.assistant.answer.Stats.OverLimit = true
	e.handleOK(t, textUpdate("six payments"))
	if len(e.sender.sent) != 2 || e.sender.sent[1].Text != "I can take 5 payments at a time. Send the rest in another message." {
		t.Errorf("sent %+v, want the card, then the limit", e.sender.sent)
	}
}

// "Today" is the day the message was sent, however late it is handled.
func TestMessageTime(t *testing.T) {
	e := typed(t)
	e.assistant.answer.Text = "Hi."
	u := textUpdate("lunch 8.50")
	u.Message.Date = 1795190398
	e.handleOK(t, u)
	if got := e.assistant.questions[0].At; !got.Equal(time.Unix(1795190398, 0)) {
		t.Errorf("At = %v", got)
	}

	e.handleOK(t, textUpdate("lunch 8.50"))
	if got := e.assistant.questions[1].At; !got.Equal(testNow) {
		t.Errorf("without a date: At = %v, want now", got)
	}
}

func TestPaymentWithFigures(t *testing.T) {
	e := answered(t)
	e.assistant.answer.Payments = []assistant.Proposal{{Payment: dinner(nil).Payment}}
	e.handleOK(t, textUpdate("dinner 42.50, how much on food?"))
	if len(e.sender.sent) != 2 || e.sender.sent[0].Text != answeredText || !strings.HasPrefix(e.sender.sent[1].Text, "Add this") {
		t.Errorf("sent %+v, want the figures, then the card", e.sender.sent)
	}
}

func TestPaymentReplaces(t *testing.T) {
	setup := func() *testEnv {
		e := typed(t, dinner(nil))
		e.assistant.answer.Payments[0].Replaces = ptr("dinner")
		e.drafts.replaced = ptr(dinner(func(d *review.Draft) { d.State, d.MessageID = review.DraftReplaced, ptr(int64(77)) }))
		return e
	}
	e := setup()
	e.handleOK(t, textUpdate("make it 42.50"))
	if e.drafts.proposed[0].Replaces == nil || len(e.sender.sent) != 1 {
		t.Fatalf("proposed %+v, sent %+v", e.drafts.proposed, e.sender.sent)
	}
	checkEdits(t, e.sender.edits, []editedMessage{{testChatID, 77, dinnerText + "\n\nReplaced", nil}})

	e = setup()
	e.sender.editErr = errors.New("too old to edit")
	e.handleOK(t, textUpdate("make it 42.50"))
	if len(e.sender.sent) != 1 || !strings.Contains(e.logs.String(), "too old to edit") {
		t.Errorf("sent %+v; a failed edit must not stop the new card, only be logged", e.sender.sent)
	}

	// The old card no longer works, so it must not look open.
	e = setup()
	e.sender.sendErrs = map[int]error{1: &telegram.APIError{Code: 400}}
	e.handleOK(t, textUpdate("make it 42.50"))
	if len(e.sender.edits) != 1 || len(e.sender.sent) != 1 || e.sender.sent[0].Text != failedText {
		t.Errorf("edits %+v, sent %+v", e.sender.edits, e.sender.sent)
	}

	e = setup()
	e.drafts.replaced.MessageID = nil
	e.handleOK(t, textUpdate("make it 42.50"))
	if len(e.sender.edits) != 0 || len(e.sender.sent) != 1 {
		t.Error("a card that never got a message can't be edited")
	}

	e = setup()
	e.drafts.errs["ProposePayment"] = review.ErrAlreadyAdded
	e.handleOK(t, textUpdate("make it 42.50"))
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "That one is already saved. Change it in the web app.", nil}})
	if got := e.savedSearches(t); got != "[]" {
		t.Errorf("remembered %s: that card was never shown", got)
	}
}

// The time is how ProposePayment tells an answer's own cards from the earlier ones.
func TestPaymentsOfOneAnswerShareATime(t *testing.T) {
	e := typed(t, dinner(nil), dinner(nil))
	now := testNow
	e.h.Now = func() time.Time { now = now.Add(time.Second); return now }
	e.handleOK(t, textUpdate("make the dinners 6 and 7"))
	if n := e.drafts.nows; len(n) != 2 || !n[0].Equal(n[1]) {
		t.Errorf("times = %v, want the same one twice", n)
	}
}

func TestPaymentCategoryGone(t *testing.T) {
	e := typed(t, dinner(nil))
	e.drafts.gone = "Food"
	e.handleOK(t, textUpdate("dinner 42.50"))
	if len(e.sender.sent) != 1 || !strings.Contains(e.sender.sent[0].Text, "no category") {
		t.Errorf("sent %+v, want a card without a category", e.sender.sent)
	}
}

func TestPaymentFailures(t *testing.T) {
	refused := &telegram.APIError{Method: "sendMessage", Code: 400, Description: "bad request"}
	t.Run("database", func(t *testing.T) {
		e := typed(t, dinner(nil))
		e.drafts.errs["ProposePayment"] = errors.New("db down")
		e.handleOK(t, textUpdate("dinner 42.50"))
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
		if got := e.savedSearches(t); got != "[]" {
			t.Errorf("remembered %s", got)
		}
	})
	t.Run("the second card is refused", func(t *testing.T) {
		e := typed(t, dinner(nil), dinner(func(d *review.Draft) { d.Payment.Merchant = "Kopi" }))
		e.sender.sendErrs = map[int]error{2: refused}
		e.handleOK(t, textUpdate("dinner 42.50 and kopi 42.50"))
		if len(e.sender.sent) != 2 || e.sender.sent[1].Text != failedText {
			t.Errorf("sent %+v", e.sender.sent)
		}
		if got := e.savedSearches(t); !strings.Contains(got, "Dinner with mum") || strings.Contains(got, "Kopi") {
			t.Errorf("remembered %s, want only the card that was sent", got)
		}
	})
	t.Run("no reply from Telegram", func(t *testing.T) {
		e := typed(t, dinner(nil))
		e.sender.sendErrs = map[int]error{1: errors.New("timed out")}
		e.handleOK(t, textUpdate("dinner 42.50"))
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, "If you don't see a card above, send it again.", nil}})
		if len(e.drafts.messages) != 0 || !strings.Contains(e.savedSearches(t), "Dinner") {
			t.Error("the card may have arrived, so it must be remembered")
		}
	})
	t.Run("message ID not stored", func(t *testing.T) {
		e := typed(t, dinner(nil))
		e.drafts.errs["SetDraftMessage"] = errors.New("db down")
		e.handleOK(t, textUpdate("dinner 42.50"))
		if len(e.sender.sent) != 1 || !strings.Contains(e.logs.String(), "db down") {
			t.Errorf("sent %+v, logs %s", e.sender.sent, e.logs)
		}
	})
}

// card is a test env holding one draft at testTxnID.
func card(t *testing.T, change func(*review.Draft)) *testEnv {
	t.Helper()
	e := tapEnv(t)
	e.drafts.drafts[testTxnID] = dinner(change)
	return e
}

func (e *testEnv) tap(t *testing.T, action, tail string) {
	t.Helper()
	e.sender.edits, e.sender.answers = nil, nil
	e.handleOK(t, tapUpdate(action+":"+testTxnID.String()+tail))
}

func checkCard(t *testing.T, e *testEnv, text, wantButtons, toast string) {
	t.Helper()
	if len(e.sender.edits) != 1 || e.sender.edits[0].Text != text || buttons(e.sender.edits[0].Markup) != wantButtons || e.sender.edits[0].MessageID != testMessageID {
		t.Errorf("edits = %+v\nwant %q with %s", e.sender.edits, text, wantButtons)
	}
	checkAnswer(t, e.sender.answers, toast)
}

func TestTapAdd(t *testing.T) {
	added := dinnerText + "\n\n✅ Added"

	e := card(t, nil)
	e.tap(t, "pa", ":0")
	checkCard(t, e, added, "none", "Added")
	e.tap(t, "pa", ":0")
	checkCard(t, e, added, "none", "Already added")
	if e.drafts.added != 1 {
		t.Errorf("added %d times", e.drafts.added)
	}

	e = card(t, nil)
	e.drafts.fresh = []db.SimilarTransactionsRow{match("Restaurant X", testNow)}
	e.tap(t, "pa", ":0")
	checkCard(t, e, "Add this payment?\n"+dinnerText+"\n⚠️ Looks like one you have: 20 Nov  Restaurant X  $42.50",
		strings.Replace(openButtons, "pa:ID:0", "pa:ID:1", 1), "Looks like a duplicate. Tap Add again to save it.")
	e.tap(t, "pa", ":0") // the second half of a double tap
	if e.drafts.added != 0 {
		t.Error("a double tap skipped the warning")
	}
	e.tap(t, "pa", ":1")
	checkCard(t, e, added, "none", "Added")

	e = card(t, nil)
	e.drafts.expired = true
	e.tap(t, "pa", ":0")
	checkCard(t, e, dinnerText+"\n\nExpired", "none", "This card has expired. Send it again.")

	e = card(t, func(d *review.Draft) { d.Payment.Category = nil })
	e.tap(t, "pa", ":0")
	checkCard(t, e, "Add this payment?\n"+strings.Replace(dinnerText, "Food", "no category", 1)+"\n\nPick a category:", foodPicker, "Pick a category first")
}

// Saved, but the card couldn't be redrawn: saying it failed would make the user add it again.
func TestTapAddThenRedrawFails(t *testing.T) {
	for name, fail := range map[string]func(*testEnv){
		"edit": func(e *testEnv) { e.sender.editErr = errors.New("telegram down") },
		"read": func(e *testEnv) { e.drafts.errs["GetDraft"] = errors.New("db down") },
	} {
		e := card(t, nil)
		fail(e)
		e.tap(t, "pa", ":0")
		checkAnswer(t, e.sender.answers, "Added")
		if !strings.Contains(e.logs.String(), "down") {
			t.Errorf("%s: the failure wasn't logged", name)
		}
	}

	e := card(t, nil)
	e.drafts.errs["AddPayment"] = errors.New("db down")
	e.tap(t, "pa", ":0")
	checkAnswer(t, e.sender.answers, "Something went wrong")
}

func TestTapCategory(t *testing.T) {
	e := card(t, nil)
	e.tap(t, "pc", "")
	checkCard(t, e, "Add this payment?\n"+dinnerText+"\n\nPick a category:", foodPicker, "")
	e.tap(t, "ps", ":Transport")
	checkCard(t, e, "Add this payment?\n"+strings.Replace(dinnerText, "Food", "Transport", 1), openButtons, "")

	e.drafts.gone = "Health"
	e.tap(t, "ps", ":Health")
	checkCard(t, e, "Add this payment?\n"+strings.Replace(dinnerText, "Food", "Transport", 1)+"\n\nPick a category:", foodPicker, "That category changed. Pick again.")

	e = card(t, func(d *review.Draft) { d.Payment.Direction = "inflow" })
	e.tap(t, "pc", "")
	if !slices.Equal(e.svc.directions, []string{"inflow"}) {
		t.Errorf("listed categories for %v", e.svc.directions)
	}

	for _, tap := range [][2]string{{"pc", ""}, {"ps", ":Food"}} {
		e = card(t, func(d *review.Draft) { d.State = review.DraftReplaced })
		e.tap(t, tap[0], tap[1])
		checkCard(t, e, dinnerText+"\n\nReplaced", "none", "This card was replaced")
	}
}

func TestTapCancel(t *testing.T) {
	e := card(t, nil)
	e.tap(t, "px", "")
	checkCard(t, e, dinnerText+"\n\nCancelled", "none", "Cancelled")
	e.tap(t, "pa", ":0")
	checkCard(t, e, dinnerText+"\n\nCancelled", "none", "This card was cancelled")
	if e.drafts.added != 0 {
		t.Error("a cancelled payment was added")
	}

	e = card(t, func(d *review.Draft) { d.State = review.DraftAdded })
	e.tap(t, "px", "")
	checkCard(t, e, dinnerText+"\n\n✅ Added", "none", "Already added")
}

func TestDraftOfAnotherUser(t *testing.T) {
	for _, tap := range [][2]string{{"pa", ":0"}, {"pc", ""}, {"ps", ":Food"}, {"px", ""}} {
		e := card(t, nil)
		e.links.ids[testTelegramID] = uuid.New()
		e.tap(t, tap[0], tap[1])
		checkAnswer(t, e.sender.answers, "This card is too old. Check the web app before sending it again.")
		if len(e.sender.edits)+len(e.sender.sent) != 0 || e.drafts.drafts[testTxnID].State != review.DraftOpen {
			t.Errorf("%s: another user's card was shown or changed", tap[0])
		}
	}
}

func TestDraftCallbacks(t *testing.T) {
	add := callback{Action: actAdd, TxnID: testTxnID, Seen: 12}
	if data, err := add.encode(); err != nil || data != "pa:"+testTxnID.String()+":12" {
		t.Errorf("add = %q, %v", data, err)
	}
	for _, action := range []string{actAdd, actDraftPick, actCancel, actDraftSet} {
		c := callback{Action: action, TxnID: testTxnID}
		if action == actDraftSet {
			c.Category = strings.Repeat("x", 23)
		}
		data, err := c.encode()
		if err != nil || len(data) > 64 {
			t.Errorf("%s: %d bytes, %v", action, len(data), err)
		}
		if back, err := parseCallback(data); err != nil || back != c {
			t.Errorf("%s: parsed %+v, %v", action, back, err)
		}
	}
	for _, bad := range []string{"pa:" + testTxnID.String() + ":x", "pa:" + testTxnID.String(), "pa:" + testTxnID.String() + ":-1", "px:" + testTxnID.String() + ":1", "ps:" + testTxnID.String(), "ps:" + testTxnID.String() + ":", "pa:1"} {
		if _, err := parseCallback(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestPaymentsNeverLogText(t *testing.T) {
	secret := func(d *review.Draft) {
		d.Payment.Merchant, d.Payment.Notes, d.Payment.Category = "SECRET", ptr("SECRET"), ptr("SECRET")
		d.Payment.AmountCents = 987654
	}
	check := func(name string, e *testEnv) {
		if s := e.logs.String(); strings.Contains(s, "SECRET") || strings.Contains(s, "9876") {
			t.Errorf("%s: logs hold private text:\n%s", name, s)
		}
	}
	for name, setup := range map[string]func(*testEnv){
		"success":       func(*testEnv) {},
		"propose fails": func(e *testEnv) { e.drafts.errs["ProposePayment"] = errors.New("db down") },
		"send fails":    func(e *testEnv) { e.sender.sendErrs = map[int]error{1: errors.New("telegram down")} },
		"store fails":   func(e *testEnv) { e.drafts.errs["SetDraftMessage"] = errors.New("db down") },
	} {
		e := typed(t, dinner(secret))
		setup(e)
		e.handleOK(t, textUpdate("SECRET 9876.54"))
		check(name, e)
	}
	for _, tap := range [][2]string{{"pa", ":0"}, {"pc", ""}, {"ps", ":SECRET"}, {"px", ""}} {
		for _, editErr := range []error{nil, errors.New("telegram down")} {
			e := card(t, secret)
			e.sender.editErr = editErr
			e.tap(t, tap[0], tap[1])
			check(tap[0], e)
			if !strings.Contains(e.logs.String(), "action="+tap[0]) {
				t.Errorf("%s: the button wasn't logged", tap[0])
			}
		}
	}
}

func TestHelpMentionsPayments(t *testing.T) {
	if !strings.Contains(helpText, "lunch 8.50 cash") {
		t.Error("help doesn't say payments can be typed")
	}
}
