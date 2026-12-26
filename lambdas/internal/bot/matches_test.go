package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/money"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

var (
	testEventID = uuid.MustParse("00000000-0000-0000-0000-0000000000ee")
	bankTxnID   = uuid.MustParse("00000000-0000-0000-0000-0000000000bb")
)

// fakeMatches is the matches part of review.Service.
type fakeMatches struct {
	matches   map[uuid.UUID]review.Match
	matchErrs map[string]error
}

func (f *fakeMatches) GetMatch(_ context.Context, userID, eventID uuid.UUID) (review.Match, error) {
	if err := f.matchErrs["GetMatch"]; err != nil {
		return review.Match{}, err
	}
	m, ok := f.matches[eventID]
	if !ok || userID != testUserID {
		return review.Match{}, review.ErrNotFound
	}
	return m, nil
}

func (f *fakeMatches) SeparateMatch(ctx context.Context, userID, eventID uuid.UUID) (uuid.UUID, error) {
	if err := f.matchErrs["SeparateMatch"]; err != nil {
		return uuid.Nil, err
	}
	m, ok := f.matches[eventID]
	if !ok || userID != testUserID {
		return uuid.Nil, review.ErrNotFound
	}
	if m.Separated {
		return uuid.Nil, review.ErrAlreadySeparated
	}
	m.Separated, m.BankID = true, bankTxnID
	f.matches[eventID] = m
	return bankTxnID, nil
}

// matchEnv has a bank message matched to dinner. The bank's payment is what separating creates.
func matchEnv(t *testing.T, change func(*review.Match), bank func(*db.GetTransactionForReviewRow)) *testEnv {
	t.Helper()
	e := alertEnv(t)
	d := dinner(func(d *review.Draft) { d.Payment.Notes = nil })
	m := review.Match{EventID: testEventID, TransactionID: testTxnID, Yours: d.Payment, BankMerchant: "RESTAURANT X PTE LTD", BankCard: "1234"}
	if change != nil {
		change(&m)
	}
	e.svc.matches[testEventID] = m
	e.addRow(bankTxnID, func(r *db.GetTransactionForReviewRow) {
		r.OccurredAt, r.AmountCents, r.Status = d.Payment.OccurredAt, 4250, "provisional"
		r.MerchantRaw = pgtype.Text{String: "RESTAURANT X PTE LTD", Valid: true}
		r.Merchant = pgtype.Text{String: "Restaurant X", Valid: true}
		r.Category, r.Card = pgtype.Text{String: "Food", Valid: true}, pgtype.Text{String: "1234", Valid: true}
		if bank != nil {
			bank(r)
		}
	})
	return e
}

func (e *testEnv) matchAlert(t *testing.T) events.SQSEventResponse {
	t.Helper()
	body, err := json.Marshal(queue.ReviewAlert{UserID: testUserID, TransactionID: testTxnID, MatchedEvent: &testEventID})
	if err != nil {
		t.Fatal(err)
	}
	return e.h.HandleAlerts(context.Background(), rawAlert(string(body)))
}

func (e *testEnv) tapNotTheSame(t *testing.T) {
	t.Helper()
	e.sender.edits, e.sender.answers, e.sender.sent = nil, nil, nil
	e.handleOK(t, tapUpdate("nm:"+testEventID.String()))
}

const (
	matchHead = "🔗 Matched with a payment you added\n<b>Dinner with mum</b>  $42.50\nThu 19 Nov · Food"
	twoText   = "Kept as two payments\n<b>Dinner with mum</b>  $42.50\nThu 19 Nov · Food\n\n<b>Restaurant X</b>  $42.50\nThu 19 Nov · Food"
)

func TestMatchMessage(t *testing.T) {
	for _, tc := range []struct{ merchant, card, line string }{
		{"RESTAURANT X PTE LTD", "1234", "\nBank: RESTAURANT X PTE LTD · 1234"},
		{"RESTAURANT X PTE LTD", "", "\nBank: RESTAURANT X PTE LTD"},
		{"", "1234", "\nBank: 1234"},
		{"  ", "", ""},
		{"<b>A&B</b>\nPTE", "1234", "\nBank: &lt;b&gt;A&amp;B&lt;/b&gt; PTE · 1234"},
		{strings.Repeat("x", 500), "", "\nBank: " + strings.Repeat("x", maxNameRunes) + "…"},
	} {
		e := matchEnv(t, func(m *review.Match) { m.BankMerchant, m.BankCard = tc.merchant, tc.card }, nil)
		wantAlertFailures(t, e.matchAlert(t))
		if len(e.sender.sent) != 1 || e.sender.sent[0].ChatID != testChatID || e.sender.sent[0].Text != matchHead+tc.line {
			t.Errorf("sent = %+v\nwant %q", e.sender.sent, matchHead+tc.line)
			continue
		}
		kb := e.sender.sent[0].Markup
		if kb == nil || len(kb.InlineKeyboard) != 1 || len(kb.InlineKeyboard[0]) != 1 ||
			kb.InlineKeyboard[0][0].Text != "Not the same" || kb.InlineKeyboard[0][0].CallbackData != "nm:"+testEventID.String() {
			t.Errorf("keyboard = %+v", kb)
		}
	}
}

func TestMatchAlertSkipped(t *testing.T) {
	for name, setup := range map[string]func(*testEnv){
		"not linked": func(e *testEnv) { e.links.chats = nil },
		"deleted":    func(e *testEnv) { delete(e.svc.matches, testEventID) },
		"separated":  func(e *testEnv) { m := e.svc.matches[testEventID]; m.Separated = true; e.svc.matches[testEventID] = m },
	} {
		e := matchEnv(t, nil, nil)
		setup(e)
		wantAlertFailures(t, e.matchAlert(t))
		if len(e.sender.sent) != 0 {
			t.Errorf("%s: a message was sent", name)
		}
	}
}

func TestMatchAlertRetried(t *testing.T) {
	for name, setup := range map[string]func(*testEnv){
		"database": func(e *testEnv) { e.svc.matchErrs["GetMatch"] = errors.New("db down") },
		"telegram": func(e *testEnv) { e.sender.sendErrs = map[int]error{1: errors.New("telegram down")} },
	} {
		e := matchEnv(t, nil, nil)
		setup(e)
		wantAlertFailures(t, e.matchAlert(t), "msg-0")
		if !strings.Contains(e.logs.String(), "down") {
			t.Errorf("%s: the failure wasn't logged", name)
		}
	}
}

func TestTapNotTheSame(t *testing.T) {
	e := matchEnv(t, nil, nil)
	e.tapNotTheSame(t)
	checkCard(t, e, twoText, "none", "Kept as two")
	if len(e.sender.sent) != 0 {
		t.Errorf("sent = %+v, want nothing: the bank's payment needs no review", e.sender.sent)
	}

	// Without a clean name or category, and needing review.
	e = matchEnv(t, nil, func(r *db.GetTransactionForReviewRow) {
		r.Status, r.Merchant, r.Category = "needs_review", pgtype.Text{}, pgtype.Text{}
		r.Notes = pgtype.Text{String: "no category", Valid: true}
	})
	e.tapNotTheSame(t)
	checkCard(t, e, strings.Replace(strings.TrimSuffix(twoText, "Food")+"no category", "Restaurant X", "RESTAURANT X PTE LTD", 1), "none", "Kept as two")
	checkSent(t, e.sender.sent, []sentMessage{wantCard(t, e.svc.rows[bankTxnID])})
}

func TestTapNotTheSameMoneyIn(t *testing.T) {
	e := matchEnv(t, func(m *review.Match) { m.Yours.Direction, m.Yours.Currency = "inflow", "USD" },
		func(r *db.GetTransactionForReviewRow) { r.Direction, r.Currency = "inflow", "USD" })
	e.tapNotTheSame(t)
	if len(e.sender.edits) != 1 || strings.Count(e.sender.edits[0].Text, "  +"+money.Format(4250, "USD")) != 2 {
		t.Errorf("edits = %+v, want both amounts as money in", e.sender.edits)
	}
}

func TestTapNotTheSameAgain(t *testing.T) {
	e := matchEnv(t, nil, func(r *db.GetTransactionForReviewRow) { r.Status = "needs_review" })
	e.tapNotTheSame(t)
	e.tapNotTheSame(t)
	// The first edit may have failed, or this may be a second copy of the message: draw it again.
	checkCard(t, e, twoText, "none", "Already kept as two")
	if len(e.sender.sent) != 0 {
		t.Error("a second tap sent another review card")
	}

	m := e.svc.matches[testEventID]
	m.BankID = uuid.Nil // the bank's payment was deleted since
	e.svc.matches[testEventID] = m
	e.tapNotTheSame(t)
	before, _, _ := strings.Cut(twoText, "\n\n")
	checkCard(t, e, before, "none", "Already kept as two")

	e = matchEnv(t, nil, nil)
	delete(e.svc.matches, testEventID)
	e.tapNotTheSame(t)
	checkAnswer(t, e.sender.answers, "That payment was deleted")
	if len(e.sender.edits)+len(e.sender.sent) != 0 {
		t.Error("a tap on a deleted payment changed the chat")
	}
	for _, problem := range []string{"ERROR", "WARN"} {
		if strings.Contains(e.logs.String(), problem) {
			t.Errorf("an expected answer was logged as a %s", problem)
		}
	}
}

// It is separated whatever happens to the message, and the popup must say so.
func TestTapNotTheSameThenRedrawFails(t *testing.T) {
	for name, setup := range map[string]func(*testEnv){
		"edit":       func(e *testEnv) { e.sender.editErr = errors.New("telegram down") },
		"read match": func(e *testEnv) { e.svc.matchErrs["GetMatch"] = errors.New("db down") },
		"read bank":  func(e *testEnv) { e.svc.errs["ReviewTransaction"] = errors.New("db down") },
	} {
		e := matchEnv(t, nil, func(r *db.GetTransactionForReviewRow) { r.Status = "needs_review" })
		setup(e)
		e.tapNotTheSame(t)
		checkAnswer(t, e.sender.answers, "Kept as two")
		if !strings.Contains(e.logs.String(), "down") {
			t.Errorf("%s: the failure wasn't logged", name)
		}
		if name != "read bank" && len(e.sender.sent) != 1 {
			t.Errorf("%s: %d review cards, want 1", name, len(e.sender.sent))
		}
	}

	e := matchEnv(t, nil, nil)
	e.svc.matchErrs["SeparateMatch"] = errors.New("db down")
	e.tapNotTheSame(t)
	checkAnswer(t, e.sender.answers, "Something went wrong")
}

func TestMatchCallback(t *testing.T) {
	c := callback{Action: actNotSame, TxnID: testEventID}
	data, err := c.encode()
	if err != nil || data != "nm:"+testEventID.String() {
		t.Fatalf("encode = %q, %v", data, err)
	}
	if back, err := parseCallback(data); err != nil || back != c {
		t.Errorf("parsed %+v, %v", back, err)
	}
	if _, err := parseCallback(data + ":x"); err == nil {
		t.Error("trailing data was accepted")
	}
}

func TestMatchesNeverLogText(t *testing.T) {
	for i, setup := range []func(*testEnv){
		func(*testEnv) {},
		func(e *testEnv) { e.sender.editErr = errors.New("telegram down") },
		func(e *testEnv) { e.sender.sendErrs = map[int]error{1: errors.New("down"), 2: errors.New("down")} },
		func(e *testEnv) { e.svc.matchErrs["GetMatch"] = errors.New("db down") },
		func(e *testEnv) { e.svc.matchErrs["SeparateMatch"] = errors.New("db down") },
	} {
		e := matchEnv(t, func(m *review.Match) {
			m.BankMerchant, m.BankCard, m.Yours.Merchant, m.Yours.Notes, m.Yours.Category = "SECRET", "9876", "SECRET", ptr("SECRET"), ptr("SECRET")
			m.Yours.AmountCents = 987654
		}, func(r *db.GetTransactionForReviewRow) {
			secret := pgtype.Text{String: "SECRET", Valid: true}
			r.Merchant, r.MerchantRaw, r.Category, r.Notes, r.AmountCents, r.Status = secret, secret, secret, secret, 987654, "needs_review"
		})
		setup(e)
		e.matchAlert(t)
		e.tapNotTheSame(t)
		if s := e.logs.String(); strings.Contains(s, "SECRET") || strings.Contains(s, "9876") {
			t.Errorf("case %d: private text in the logs", i)
		}
		if !strings.Contains(e.logs.String(), fmt.Sprintf("event_id=%s", testEventID)) {
			t.Errorf("case %d: the tap wasn't logged", i)
		}
	}
}
