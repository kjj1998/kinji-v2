package bot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

const (
	testSecret     = "test-secret"
	testTelegramID = int64(5000000001)
	testChatID     = int64(5000000001) // a private chat's ID is the user's ID
	testMessageID  = int64(42)         // the card or footer a tap belongs to
	testQueryID    = "cbq-1"
)

var (
	testUserID = uuid.MustParse("11111111-2222-3333-4444-555555555555")
	testNow    = time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC)
)

// --- fakes ---

type categoryChange struct {
	TxnID    uuid.UUID
	Category string
	Remember bool
}

// fakeService stands in for review.Service. Approve and ChangeCategory update the stored
// row the way the SQL does, so a redraw after a tap shows the new state.
type fakeService struct {
	rows       map[uuid.UUID]db.GetTransactionForReviewRow
	pending    review.PendingPage
	report     review.SpendingReport
	categories map[string][]string // by direction
	errs       map[string]error    // by method name

	calls      []string // method names, in order
	pages      []int
	periods    []review.Period
	categoryFs []*string
	directions []string
	changes    []categoryChange

	totals      []db.SpendingTotalRow
	topRows     []db.TopTransactionsRow
	expenseCats []db.ListExpenseCategoriesRow
	filters     []review.Filter // every Filter passed to Total or Top
	highests    []bool
	limits      []int
	listRows    []db.ListTransactionsRow
}

func (f *fakeService) called(method string) error {
	f.calls = append(f.calls, method)
	return f.errs[method]
}

func (f *fakeService) TransactionsPendingReview(_ context.Context, userID uuid.UUID, page int) (review.PendingPage, error) {
	if err := f.called("TransactionsPendingReview"); err != nil {
		return review.PendingPage{}, err
	}
	f.pages = append(f.pages, page)
	return f.pending, nil
}

func (f *fakeService) ReviewTransaction(_ context.Context, userID, txnID uuid.UUID) (db.GetTransactionForReviewRow, error) {
	if err := f.called("ReviewTransaction"); err != nil {
		return db.GetTransactionForReviewRow{}, err
	}
	row, ok := f.rows[txnID]
	if !ok {
		return db.GetTransactionForReviewRow{}, review.ErrNotFound
	}
	return row, nil
}

// Approve matches ApproveTransaction: zero rows updated (missing or not needs_review) is
// ErrAlreadyReviewed, and one without a category is ErrNoCategory.
func (f *fakeService) Approve(_ context.Context, userID, txnID uuid.UUID) error {
	if err := f.called("Approve"); err != nil {
		return err
	}
	row, ok := f.rows[txnID]
	if !ok || row.Status != "needs_review" {
		return review.ErrAlreadyReviewed
	}
	if !row.Category.Valid {
		return review.ErrNoCategory
	}
	row.Status = "provisional"
	f.rows[txnID] = row
	return nil
}

func (f *fakeService) ChangeCategory(_ context.Context, userID, txnID uuid.UUID, category string, remember bool) error {
	if err := f.called("ChangeCategory"); err != nil {
		return err
	}
	f.changes = append(f.changes, categoryChange{txnID, category, remember})
	row, ok := f.rows[txnID]
	if !ok {
		return review.ErrNotFound
	}
	if row.Status != "needs_review" {
		return review.ErrAlreadyReviewed
	}
	row.Category = pgtype.Text{String: category, Valid: true}
	row.Status = "provisional"
	f.rows[txnID] = row
	return nil
}

func (f *fakeService) RetrieveCategoryNames(_ context.Context, direction string) ([]string, error) {
	if err := f.called("RetrieveCategoryNames"); err != nil {
		return nil, err
	}
	f.directions = append(f.directions, direction)
	return f.categories[direction], nil
}

func (f *fakeService) GetSpendingForPeriod(_ context.Context, userID uuid.UUID, p review.Period, category *string) (review.SpendingReport, error) {
	if err := f.called("GetSpendingForPeriod"); err != nil {
		return review.SpendingReport{}, err
	}
	f.periods = append(f.periods, p)
	f.categoryFs = append(f.categoryFs, category)
	return f.report, nil
}

func (f *fakeService) Total(_ context.Context, userID uuid.UUID, filter review.Filter) ([]db.SpendingTotalRow, error) {
	if err := f.called("Total"); err != nil {
		return nil, err
	}
	f.filters = append(f.filters, filter)
	return f.totals, nil
}

func (f *fakeService) Top(_ context.Context, userID uuid.UUID, filter review.Filter, highest bool, limit int) ([]db.TopTransactionsRow, error) {
	if err := f.called("Top"); err != nil {
		return nil, err
	}
	f.filters = append(f.filters, filter)
	f.highests = append(f.highests, highest)
	f.limits = append(f.limits, limit)
	return f.topRows, nil
}

func (f *fakeService) List(_ context.Context, userID uuid.UUID, filter review.Filter, limit int) ([]db.ListTransactionsRow, error) {
	if err := f.called("List"); err != nil {
		return nil, err
	}
	f.filters = append(f.filters, filter)
	f.limits = append(f.limits, limit)
	return f.listRows, nil
}

func (f *fakeService) ExpenseCategories(_ context.Context) ([]db.ListExpenseCategoriesRow, error) {
	if err := f.called("ExpenseCategories"); err != nil {
		return nil, err
	}
	return f.expenseCats, nil
}

type sentMessage struct {
	ChatID int64
	Text   string
	Markup *telegram.InlineKeyboardMarkup
}

type editedMessage struct {
	ChatID    int64
	MessageID int64
	Text      string
	Markup    *telegram.InlineKeyboardMarkup
}

type answer struct {
	ID   string
	Text string
}

type fakeSender struct {
	sent    []sentMessage
	edits   []editedMessage
	answers []answer
	editErr error
	nextID  int64

	// sendErrs fails SendMessage on the given calls, counted from 1. A failed send is not
	// added to sent.
	sendErrs  map[int]error
	sendCalls int
}

func (f *fakeSender) SendMessage(_ context.Context, chatID int64, text string, markup *telegram.InlineKeyboardMarkup) (int64, error) {
	f.sendCalls++
	if err := f.sendErrs[f.sendCalls]; err != nil {
		return 0, err
	}
	f.sent = append(f.sent, sentMessage{chatID, text, markup})
	f.nextID++
	return 100 + f.nextID, nil
}

func (f *fakeSender) EditMessageText(_ context.Context, chatID, messageID int64, text string, markup *telegram.InlineKeyboardMarkup) error {
	f.edits = append(f.edits, editedMessage{chatID, messageID, text, markup})
	return f.editErr
}

func (f *fakeSender) AnswerCallbackQuery(_ context.Context, callbackQueryID, text string) error {
	f.answers = append(f.answers, answer{callbackQueryID, text})
	return nil
}

// fakeLinks is telegram_links. ids maps Telegram user ID -> kinji user ID (the webhook's
// lookup); chats maps the other way (the alert handler's lookup). err fails both.
type fakeLinks struct {
	ids       map[int64]uuid.UUID
	chats     map[uuid.UUID]int64
	err       error
	calls     int // GetUserIDByTelegramID calls
	chatCalls int // GetTelegramIDByUserID calls
}

func (f *fakeLinks) GetTelegramIDByUserID(_ context.Context, userID uuid.UUID) (int64, error) {
	f.chatCalls++
	if f.err != nil {
		return 0, f.err
	}
	id, ok := f.chats[userID]
	if !ok {
		return 0, pgx.ErrNoRows
	}
	return id, nil
}

func (f *fakeLinks) GetUserIDByTelegramID(_ context.Context, telegramUserID int64) (uuid.UUID, error) {
	f.calls++
	if f.err != nil {
		return uuid.Nil, f.err
	}
	id, ok := f.ids[telegramUserID]
	if !ok {
		return uuid.Nil, pgx.ErrNoRows
	}
	return id, nil
}

var (
	_ Service = (*fakeService)(nil)
	_ Sender  = (*fakeSender)(nil)
	_ Links   = (*fakeLinks)(nil)
)

// --- helpers ---

type testEnv struct {
	h      *Handler
	svc    *fakeService
	sender *fakeSender
	links  *fakeLinks
	parser *fake.QueryParser
	logs   *bytes.Buffer
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	e := &testEnv{
		svc: &fakeService{
			rows: map[uuid.UUID]db.GetTransactionForReviewRow{},
			errs: map[string]error{},
		},
		sender: &fakeSender{},
		links:  &fakeLinks{ids: map[int64]uuid.UUID{testTelegramID: testUserID}},
		parser: &fake.QueryParser{},
		logs:   &bytes.Buffer{},
	}
	e.h = &Handler{
		Service: e.svc,
		Sender:  e.sender,
		Links:   e.links,
		Parser:  e.parser,
		Secret:  testSecret,
		Now:     func() time.Time { return testNow },
		Log:     slog.New(slog.NewTextHandler(e.logs, nil)),
	}
	return e
}

// handle runs Handle and fails the test if it returns an error (it never should).
func (e *testEnv) handle(t *testing.T, req events.LambdaFunctionURLRequest) events.LambdaFunctionURLResponse {
	t.Helper()
	resp, err := e.h.Handle(context.Background(), req)
	if err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}
	return resp
}

// handleOK runs Handle on update with the right secret and expects 200.
func (e *testEnv) handleOK(t *testing.T, update any) {
	t.Helper()
	if resp := e.handle(t, request(t, testSecret, update)); resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

// noLogs fails if anything was logged: expected outcomes (stale card, double tap) aren't
// failures.
func (e *testEnv) noLogs(t *testing.T) {
	t.Helper()
	if e.logs.Len() != 0 {
		t.Errorf("unexpected logs:\n%s", e.logs)
	}
}

// nothingSent fails if the bot sent, edited or answered anything.
func (e *testEnv) nothingSent(t *testing.T) {
	t.Helper()
	if len(e.sender.sent)+len(e.sender.edits)+len(e.sender.answers) != 0 {
		t.Errorf("sent %v, edits %v, answers %v; want none", e.sender.sent, e.sender.edits, e.sender.answers)
	}
}

// request builds a webhook POST. update is JSON-encoded, or used as-is if it's a string.
func request(t *testing.T, secret string, update any) events.LambdaFunctionURLRequest {
	t.Helper()
	body, ok := update.(string)
	if !ok {
		b, err := json.Marshal(update)
		if err != nil {
			t.Fatalf("marshal update: %v", err)
		}
		body = string(b)
	}
	req := events.LambdaFunctionURLRequest{
		Headers: map[string]string{},
		Body:    body,
	}
	req.RequestContext.HTTP.Method = http.MethodPost
	if secret != "" {
		req.Headers[secretHeader] = secret
	}
	return req
}

func textUpdate(text string) telegram.Update {
	return telegram.Update{
		UpdateID: 1,
		Message: &telegram.Message{
			MessageID: 10,
			From:      &telegram.User{ID: testTelegramID},
			Chat:      telegram.Chat{ID: testChatID, Type: "private"},
			Text:      text,
		},
	}
}

func tapUpdate(data string) telegram.Update {
	return telegram.Update{
		UpdateID: 2,
		CallbackQuery: &telegram.CallbackQuery{
			ID:   testQueryID,
			From: telegram.User{ID: testTelegramID},
			Message: &telegram.Message{
				MessageID: testMessageID,
				Chat:      telegram.Chat{ID: testChatID, Type: "private"},
				Text:      "Showing 5 of 7",
			},
			Data: data,
		},
	}
}

// pendingItem is the i-th pending row, with a distinct ID and merchant.
func pendingItem(i int) db.ListPendingReviewsRow {
	return db.ListPendingReviewsRow{
		ID:          uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", i)),
		OccurredAt:  testNow.Add(-time.Duration(i) * time.Hour),
		MerchantRaw: pgtype.Text{String: fmt.Sprintf("SHOP %d", i), Valid: true},
		AmountCents: int64(100 * i),
		Currency:    "SGD",
		Direction:   "outflow",
	}
}

func pendingPage(n int, total int64) review.PendingPage {
	items := make([]db.ListPendingReviewsRow, n)
	for i := range items {
		items[i] = pendingItem(i + 1)
	}
	return review.PendingPage{Items: items, Total: total, HasMore: int64(n) < total}
}

// wantReviewMessages is what cmdReview should send for page: header, cards, then the
// footer when HasMore.
func wantReviewMessages(t *testing.T, page review.PendingPage) []sentMessage {
	t.Helper()
	want := []sentMessage{{testChatID, formatReviewHeader(page.Total), nil}}
	for _, item := range page.Items {
		kb, err := cardKeyboard(pendingRow(item))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, sentMessage{testChatID, formatCard(pendingRow(item)), kb})
	}
	if page.HasMore {
		footer := fmt.Sprintf("Showing %d of %d", len(page.Items), page.Total)
		want = append(want, sentMessage{testChatID, footer, moreKeyboard()})
	}
	return want
}

func checkSent(t *testing.T, got, want []sentMessage) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("sent %d messages, want %d:\n got %+v\nwant %+v", len(got), len(want), got, want)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("message %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func checkEdits(t *testing.T, got, want []editedMessage) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("edits:\n got %+v\nwant %+v", got, want)
	}
}

// checkAnswer requires exactly one answer to the tap, with text want.
func checkAnswer(t *testing.T, got []answer, want string) {
	t.Helper()
	if len(got) != 1 || got[0] != (answer{testQueryID, want}) {
		t.Errorf("answers = %+v, want exactly [{%s %q}]", got, testQueryID, want)
	}
}

// --- Handle ---

func TestHandleRejects(t *testing.T) {
	t.Run("GET is 405", func(t *testing.T) {
		e := newTestEnv(t)
		req := request(t, testSecret, textUpdate("/review"))
		req.RequestContext.HTTP.Method = http.MethodGet
		resp := e.handle(t, req)
		if resp.StatusCode != http.StatusMethodNotAllowed || resp.Headers["Allow"] != "POST" {
			t.Errorf("got %d Allow=%q, want 405 Allow=POST", resp.StatusCode, resp.Headers["Allow"])
		}
		if e.links.calls != 0 {
			t.Errorf("Links called %d times, want 0", e.links.calls)
		}
		e.nothingSent(t)
	})

	for _, tc := range []struct {
		name          string
		handlerSecret string
		header        string
	}{
		{"missing secret", testSecret, ""},
		{"wrong secret", testSecret, "wrong-secret"},
		{"prefix of secret", testSecret, "test"},
		{"empty Handler.Secret and empty header", "", ""},
		{"empty Handler.Secret and any header", "", "anything"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			e.h.Secret = tc.handlerSecret
			resp := e.handle(t, request(t, tc.header, textUpdate("/review")))
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", resp.StatusCode)
			}
			if e.links.calls != 0 {
				t.Errorf("Links called %d times, want 0", e.links.calls)
			}
			e.nothingSent(t)
		})
	}

	for _, tc := range []struct {
		name string
		req  func(t *testing.T) events.LambdaFunctionURLRequest
	}{
		{"invalid JSON", func(t *testing.T) events.LambdaFunctionURLRequest {
			return request(t, testSecret, "{not json")
		}},
		{"invalid base64", func(t *testing.T) events.LambdaFunctionURLRequest {
			req := request(t, testSecret, "!!not base64!!")
			req.IsBase64Encoded = true
			return req
		}},
		{"body over the cap", func(t *testing.T) events.LambdaFunctionURLRequest {
			return request(t, testSecret, `{"update_id":1,"pad":"`+strings.Repeat("x", maxBodyBytes)+`"}`)
		}},
	} {
		t.Run(tc.name+" is 200 and ignored", func(t *testing.T) {
			e := newTestEnv(t)
			resp := e.handle(t, tc.req(t))
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d, want 200", resp.StatusCode)
			}
			if e.links.calls != 0 {
				t.Errorf("Links called %d times, want 0", e.links.calls)
			}
			e.nothingSent(t)
		})
	}

	t.Run("base64 body is decoded", func(t *testing.T) {
		e := newTestEnv(t)
		req := request(t, testSecret, textUpdate("/help"))
		req.Body = base64.StdEncoding.EncodeToString([]byte(req.Body))
		req.IsBase64Encoded = true
		if resp := e.handle(t, req); resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, helpText, nil}})
	})
}

func TestHandleIgnores(t *testing.T) {
	inChat := func(chatType string) telegram.Update {
		u := textUpdate("/review")
		u.Message.Chat.Type = chatType
		return u
	}
	unlinked := textUpdate("/review")
	unlinked.Message.From.ID = 999

	for _, tc := range []struct {
		name     string
		update   any
		linksErr error
	}{
		{"unlinked sender", unlinked, nil},
		{"group chat", inChat("group"), nil},
		{"supergroup chat", inChat("supergroup"), nil},
		{"channel", inChat("channel"), nil},
		{"edited_message only", `{"update_id":1,"edited_message":{"message_id":10,"from":{"id":5000000001},"chat":{"id":5000000001,"type":"private"},"text":"/review"}}`, nil},
		{"message without sender", `{"update_id":1,"message":{"message_id":10,"chat":{"id":5000000001,"type":"private"},"text":"/review"}}`, nil},
		{"Links error", textUpdate("/review"), errors.New("db down")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			e.links.err = tc.linksErr
			e.handleOK(t, tc.update)
			e.nothingSent(t)
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
		})
	}

	t.Run("Links error is logged", func(t *testing.T) {
		e := newTestEnv(t)
		e.links.err = errors.New("db down")
		e.handleOK(t, textUpdate("/review"))
		if !strings.Contains(e.logs.String(), "db down") {
			t.Errorf("logs = %q, want the Links error", e.logs)
		}
	})

	tapCases := map[string]func(*telegram.Update){
		"unlinked sender's tap":           func(u *telegram.Update) { u.CallbackQuery.From.ID = 999 },
		"tap on a message too old to see": func(u *telegram.Update) { u.CallbackQuery.Message = nil },
	}
	for name, change := range tapCases {
		t.Run(name+" is answered and ignored", func(t *testing.T) {
			e := newTestEnv(t)
			u := tapUpdate("a:" + testTxnID.String())
			change(&u)
			e.handleOK(t, u)
			checkAnswer(t, e.sender.answers, "")
			if len(e.sender.sent)+len(e.sender.edits) != 0 {
				t.Errorf("sent %v, edits %v; want none", e.sender.sent, e.sender.edits)
			}
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
		})
	}
}

// --- commands ---

func TestParseCommand(t *testing.T) {
	for _, tc := range []struct {
		in       string
		wantCmd  string
		wantArgs []string
	}{
		{"/review", "/review", nil},
		{"/spend last-month", "/spend", []string{"last-month"}},
		{"/Review@KinjiBot", "/review", nil},
		{"/spend@KinjiBot last-month", "/spend", []string{"last-month"}},
		{"/SPEND Last-Month", "/spend", []string{"last-month"}},
		{"  /spend   last-month  ", "/spend", []string{"last-month"}},
		{"/spend a b", "/spend", []string{"a", "b"}},
		{"hello there", "hello", []string{"there"}},
		{"  ", "", nil},
		{"", "", nil},
	} {
		cmd, args := parseCommand(tc.in)
		// slices.Equal treats nil and empty as equal: either is fine for "no args".
		if cmd != tc.wantCmd || !slices.Equal(args, tc.wantArgs) {
			t.Errorf("parseCommand(%q) = (%q, %q), want (%q, %q)", tc.in, cmd, args, tc.wantCmd, tc.wantArgs)
		}
	}
}

func TestCommands(t *testing.T) {
	for _, text := range []string{"/start", "/help", "/unknown", "", "   "} {
		t.Run(fmt.Sprintf("%q sends help", text), func(t *testing.T) {
			e := newTestEnv(t)
			e.handleOK(t, textUpdate(text))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, helpText, nil}})
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		page  review.PendingPage
		calls int
	}{
		{"/review with 7 pending sends 5 cards and a footer", pendingPage(5, 7), 7},
		{"/review with 3 pending sends no footer", pendingPage(3, 3), 4},
		{"/review with 5 pending sends no footer", pendingPage(5, 5), 6},
		{"/review with none pending sends only the header", pendingPage(0, 0), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			e.svc.pending = tc.page
			e.handleOK(t, textUpdate("/review"))
			want := wantReviewMessages(t, tc.page)
			if len(want) != tc.calls {
				t.Fatalf("test setup: want %d messages, built %d", tc.calls, len(want))
			}
			checkSent(t, e.sender.sent, want)
			if !slices.Equal(e.svc.pages, []int{0}) {
				t.Errorf("pages = %v, want [0]", e.svc.pages)
			}
			e.noLogs(t)
		})
	}

	t.Run("/review with none pending says nothing to review", func(t *testing.T) {
		e := newTestEnv(t)
		e.svc.pending = pendingPage(0, 0)
		e.handleOK(t, textUpdate("/review"))
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, "Nothing to review 🎉", nil}})
	})

	for _, tc := range []struct {
		text string
		want review.Period
	}{
		{"/spend", review.ThisMonth(testNow)},
		{"/spend last-month", review.LastMonth(testNow)},
		{"/SPEND Last-Month", review.LastMonth(testNow)},
	} {
		t.Run(tc.text, func(t *testing.T) {
			e := newTestEnv(t)
			e.svc.report = review.SpendingReport{Period: tc.want, Unreviewed: 2}
			e.handleOK(t, textUpdate(tc.text))
			if len(e.svc.periods) != 1 || e.svc.periods[0] != tc.want {
				t.Errorf("periods = %+v, want [%+v]", e.svc.periods, tc.want)
			}
			if len(e.svc.categoryFs) != 1 || e.svc.categoryFs[0] != nil {
				t.Errorf("category filters = %v, want [nil]", e.svc.categoryFs)
			}
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, formatSpending(e.svc.report), nil}})
			e.noLogs(t)
		})
	}

	for _, text := range []string{"/spend nonsense", "/spend last-month extra", "/spend this-month"} {
		t.Run(text+" sends usage", func(t *testing.T) {
			e := newTestEnv(t)
			e.handleOK(t, textUpdate(text))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, spendUsage, nil}})
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
		})
	}

	for _, tc := range []struct {
		text, method string
	}{
		{"/review", "TransactionsPendingReview"},
		{"/spend", "GetSpendingForPeriod"},
	} {
		t.Run(tc.text+" Service error sends failedText", func(t *testing.T) {
			e := newTestEnv(t)
			e.svc.errs[tc.method] = errors.New("db down")
			e.handleOK(t, textUpdate(tc.text))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
			if !strings.Contains(e.logs.String(), "db down") {
				t.Errorf("logs = %q, want the Service error", e.logs)
			}
		})
	}
}

// --- taps ---

var grabTxnID = uuid.MustParse("0b8f4c2e-6a1d-4e3b-9c7f-2d5a8e1b3f61")

// tapEnv is a test env holding a needs_review row at testTxnID (a rememberable merchant)
// and one at grabTxnID (a GRAB* merchant), plus categories for both directions.
func tapEnv(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.svc.rows[testTxnID] = cardRow(func(r *db.GetTransactionForReviewRow) { r.ID = testTxnID })
	e.svc.rows[grabTxnID] = cardRow(func(r *db.GetTransactionForReviewRow) {
		r.ID = grabTxnID
		r.MerchantRaw = pgtype.Text{String: "Grab*Ride 1234", Valid: true}
		r.Merchant = pgtype.Text{String: "Grab", Valid: true}
	})
	e.svc.categories = map[string][]string{
		"outflow": {"Food", "Transport", "Health"},
		"inflow":  {"Salary", "Food"},
	}
	return e
}

// edit is an expected edit of the tapped message.
func edit(text string, markup *telegram.InlineKeyboardMarkup) []editedMessage {
	return []editedMessage{{testChatID, testMessageID, text, markup}}
}

func TestTaps(t *testing.T) {
	id := testTxnID.String()

	t.Run("approve", func(t *testing.T) {
		e := tapEnv(t)
		e.handleOK(t, tapUpdate("a:"+id))
		row := e.svc.rows[testTxnID]
		if row.Status != "provisional" {
			t.Errorf("status = %q, want provisional", row.Status)
		}
		checkEdits(t, e.sender.edits, edit(formatResolved(row, "Approved"), nil))
		checkAnswer(t, e.sender.answers, "Approved")
		e.noLogs(t)
	})

	t.Run("approve already reviewed still redraws", func(t *testing.T) {
		e := tapEnv(t)
		row := e.svc.rows[testTxnID]
		row.Status = "provisional"
		e.svc.rows[testTxnID] = row
		e.handleOK(t, tapUpdate("a:"+id))
		checkEdits(t, e.sender.edits, edit(formatResolved(row, toastAlreadyReviewed), nil))
		checkAnswer(t, e.sender.answers, toastAlreadyReviewed)
		e.noLogs(t)
	})

	// Cards sent before Approve was left off them still have the button.
	t.Run("approve without a category opens the picker", func(t *testing.T) {
		e := tapEnv(t)
		row := e.svc.rows[testTxnID]
		row.Category = pgtype.Text{}
		e.svc.rows[testTxnID] = row
		e.handleOK(t, tapUpdate("a:"+id))
		picker, err := categoryKeyboard(testTxnID, e.svc.categories[row.Direction])
		if err != nil {
			t.Fatal(err)
		}
		checkEdits(t, e.sender.edits, edit(formatCard(row)+"\n\nPick a category:", picker))
		checkAnswer(t, e.sender.answers, toastNoCategory)
		if got := e.svc.rows[testTxnID].Status; got != "needs_review" {
			t.Errorf("status = %q, want needs_review", got)
		}
		e.noLogs(t)
	})

	t.Run("approve unknown transaction", func(t *testing.T) {
		e := tapEnv(t)
		e.handleOK(t, tapUpdate("a:"+uuid.New().String()))
		checkEdits(t, e.sender.edits, nil)
		checkAnswer(t, e.sender.answers, toastNotFound)
		e.noLogs(t)
	})

	for _, dir := range []string{"outflow", "inflow"} {
		t.Run("pick shows "+dir+" categories", func(t *testing.T) {
			e := tapEnv(t)
			row := e.svc.rows[testTxnID]
			row.Direction = dir
			e.svc.rows[testTxnID] = row
			e.handleOK(t, tapUpdate("c:"+id))
			picker, err := categoryKeyboard(testTxnID, e.svc.categories[dir])
			if err != nil {
				t.Fatal(err)
			}
			checkEdits(t, e.sender.edits, edit(formatCard(row)+"\n\nPick a category:", picker))
			if !slices.Equal(e.svc.directions, []string{dir}) {
				t.Errorf("directions = %v, want [%s]", e.svc.directions, dir)
			}
			checkAnswer(t, e.sender.answers, "")
			e.noLogs(t)
		})
	}

	t.Run("pick on a reviewed card redraws it resolved", func(t *testing.T) {
		e := tapEnv(t)
		row := e.svc.rows[testTxnID]
		row.Status = "provisional"
		e.svc.rows[testTxnID] = row
		e.handleOK(t, tapUpdate("c:"+id))
		checkEdits(t, e.sender.edits, edit(formatResolved(row, toastAlreadyReviewed), nil))
		if slices.Contains(e.svc.calls, "RetrieveCategoryNames") {
			t.Error("RetrieveCategoryNames called for a reviewed card")
		}
		checkAnswer(t, e.sender.answers, toastAlreadyReviewed)
		e.noLogs(t)
	})

	t.Run("set with a rememberable merchant asks first", func(t *testing.T) {
		e := tapEnv(t)
		before := e.svc.rows[testTxnID]
		e.handleOK(t, tapUpdate("s:"+id+":Food"))
		kb, err := rememberKeyboard(testTxnID, "Food")
		if err != nil {
			t.Fatal(err)
		}
		checkEdits(t, e.sender.edits, edit(formatCard(before)+"\n\nUse <b>Food</b> for this merchant from now on?", kb))
		if len(e.svc.changes) != 0 {
			t.Errorf("changes = %+v, want none until Remember is answered", e.svc.changes)
		}
		checkAnswer(t, e.sender.answers, "")
		e.noLogs(t)
	})

	t.Run("set with a GRAB merchant applies straight away", func(t *testing.T) {
		e := tapEnv(t)
		e.handleOK(t, tapUpdate("s:"+grabTxnID.String()+":Food"))
		want := []categoryChange{{grabTxnID, "Food", false}}
		if !reflect.DeepEqual(e.svc.changes, want) {
			t.Errorf("changes = %+v, want %+v", e.svc.changes, want)
		}
		checkEdits(t, e.sender.edits, edit(formatResolved(e.svc.rows[grabTxnID], "Food"), nil))
		checkAnswer(t, e.sender.answers, "Saved")
		e.noLogs(t)
	})

	for _, tc := range []struct {
		flag     string
		remember bool
		result   string
	}{
		{"y", true, "Food (remembered)"},
		{"n", false, "Food"},
	} {
		t.Run("remember "+tc.flag, func(t *testing.T) {
			e := tapEnv(t)
			e.handleOK(t, tapUpdate("r:"+id+":Food:"+tc.flag))
			want := []categoryChange{{testTxnID, "Food", tc.remember}}
			if !reflect.DeepEqual(e.svc.changes, want) {
				t.Errorf("changes = %+v, want %+v", e.svc.changes, want)
			}
			row := e.svc.rows[testTxnID]
			if row.Category.String != "Food" {
				t.Errorf("category = %q, want Food", row.Category.String)
			}
			checkEdits(t, e.sender.edits, edit(formatResolved(row, tc.result), nil))
			checkAnswer(t, e.sender.answers, "Saved")
			e.noLogs(t)
		})
	}

	// The picker or the remember question was still open when the web app handled the transaction.
	for _, tc := range []struct{ name, data string }{
		{"set", "s:" + id + ":Food"},
		{"set with a GRAB merchant", "s:" + grabTxnID.String() + ":Food"},
		{"remember y", "r:" + id + ":Food:y"},
		{"remember n", "r:" + id + ":Food:n"},
	} {
		t.Run(tc.name+" on a reviewed card redraws it resolved", func(t *testing.T) {
			e := tapEnv(t)
			txnID := testTxnID
			if strings.Contains(tc.data, grabTxnID.String()) {
				txnID = grabTxnID
			}
			row := e.svc.rows[txnID]
			row.Status = "provisional"
			e.svc.rows[txnID] = row
			e.handleOK(t, tapUpdate(tc.data))
			if e.svc.rows[txnID] != row {
				t.Errorf("row = %+v, want it untouched", e.svc.rows[txnID])
			}
			checkEdits(t, e.sender.edits, edit(formatResolved(row, toastAlreadyReviewed), nil))
			checkAnswer(t, e.sender.answers, toastAlreadyReviewed)
			e.noLogs(t)
		})
	}

	t.Run("remember on an unknown transaction", func(t *testing.T) {
		e := tapEnv(t)
		e.handleOK(t, tapUpdate("r:"+uuid.New().String()+":Food:y"))
		checkEdits(t, e.sender.edits, nil)
		checkAnswer(t, e.sender.answers, toastNotFound)
		e.noLogs(t)
	})

	t.Run("more removes the button and sends the next batch", func(t *testing.T) {
		e := tapEnv(t)
		e.svc.pending = pendingPage(2, 2)
		e.handleOK(t, tapUpdate("m"))
		checkEdits(t, e.sender.edits, edit("Showing 5 of 7", nil))
		checkSent(t, e.sender.sent, wantReviewMessages(t, e.svc.pending))
		checkAnswer(t, e.sender.answers, "")
		e.noLogs(t)
	})

	t.Run("more escapes the footer text", func(t *testing.T) {
		e := tapEnv(t)
		u := tapUpdate("m")
		u.CallbackQuery.Message.Text = "a < b & c"
		e.handleOK(t, u)
		if len(e.sender.edits) == 0 || e.sender.edits[0].Text != "a &lt; b &amp; c" {
			t.Errorf("edits = %+v, want footer text escaped", e.sender.edits)
		}
	})

	for _, data := range []string{"garbage", "", "a:not-a-uuid", "x:" + id, "s:" + id} {
		t.Run(fmt.Sprintf("bad data %q", data), func(t *testing.T) {
			e := tapEnv(t)
			e.handleOK(t, tapUpdate(data))
			checkAnswer(t, e.sender.answers, toastBadButton)
			if len(e.svc.calls) != 0 {
				t.Errorf("Service calls = %v, want none", e.svc.calls)
			}
			checkEdits(t, e.sender.edits, nil)
			e.noLogs(t)
		})
	}

	t.Run("Service failure answers once and logs", func(t *testing.T) {
		e := tapEnv(t)
		e.svc.errs["Approve"] = errors.New("db down")
		e.handleOK(t, tapUpdate("a:"+id))
		checkEdits(t, e.sender.edits, nil)
		checkAnswer(t, e.sender.answers, toastFailed)
		if !strings.Contains(e.logs.String(), "db down") {
			t.Errorf("logs = %q, want the Service error", e.logs)
		}
	})

	for _, data := range []string{"a:" + id, "c:" + id, "s:" + id + ":Food", "r:" + id + ":Food:y", "m"} {
		t.Run(fmt.Sprintf("edit failure on %q answers once and logs", data), func(t *testing.T) {
			e := tapEnv(t)
			e.svc.pending = pendingPage(1, 1)
			e.sender.editErr = errors.New("telegram down")
			e.handleOK(t, tapUpdate(data))
			checkAnswer(t, e.sender.answers, toastFailed)
			if !strings.Contains(e.logs.String(), "telegram down") {
				t.Errorf("logs = %q, want the edit error", e.logs)
			}
		})
	}
}

// A category can be renamed or deleted in the web app while an old picker is in the chat.
func TestTapCategoryGone(t *testing.T) {
	picker, err := categoryKeyboard(testTxnID, []string{"Food", "Transport", "Health"})
	if err != nil {
		t.Fatal(err)
	}
	e := tapEnv(t)
	e.svc.errs["ChangeCategory"] = review.ErrUnknownCategory
	e.handleOK(t, tapUpdate("r:"+testTxnID.String()+":Old name:n"))

	checkEdits(t, e.sender.edits, edit(formatCard(e.svc.rows[testTxnID])+"\n\nPick a category:", picker))
	checkAnswer(t, e.sender.answers, "That category changed. Pick again.")
	e.noLogs(t)
}
