package bot

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

type fakeAssistant struct {
	answer    assistant.Answer
	err       error
	hang      bool // wait until the context ends
	onAnswer  func()
	users     []uuid.UUID
	questions []assistant.Question
}

func (f *fakeAssistant) Answer(ctx context.Context, userID uuid.UUID, q assistant.Question) (assistant.Answer, error) {
	f.users = append(f.users, userID)
	f.questions = append(f.questions, q)
	if f.onAnswer != nil {
		f.onAnswer()
	}
	q.Working(ctx)
	if f.hang {
		<-ctx.Done()
		return assistant.Answer{Stats: f.answer.Stats}, ctx.Err()
	}
	return f.answer, f.err
}

type fakeTurns struct {
	resent bool // the update is already claimed
	recent []db.RecentTurnsRow
	errs   map[string]error

	calls    []string
	claims   []db.ClaimTurnParams
	deletes  []db.DeleteOldTurnsParams
	recents  []db.RecentTurnsParams
	finished []db.FinishTurnParams
}

func (f *fakeTurns) called(name string) error {
	f.calls = append(f.calls, name)
	return f.errs[name]
}

func (f *fakeTurns) ClaimTurn(_ context.Context, p db.ClaimTurnParams) (int64, error) {
	f.claims = append(f.claims, p)
	if f.resent {
		return 0, f.called("claim")
	}
	return 1, f.called("claim")
}

func (f *fakeTurns) DeleteOldTurns(_ context.Context, p db.DeleteOldTurnsParams) error {
	f.deletes = append(f.deletes, p)
	return f.called("delete")
}

func (f *fakeTurns) RecentTurns(_ context.Context, p db.RecentTurnsParams) ([]db.RecentTurnsRow, error) {
	f.recents = append(f.recents, p)
	return f.recent, f.called("recent")
}

func (f *fakeTurns) FinishTurn(_ context.Context, p db.FinishTurnParams) error {
	f.finished = append(f.finished, p)
	return f.called("finish")
}

func period(t *testing.T, start, end string) review.Period {
	t.Helper()
	p, err := review.PeriodFromDates(start, end)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ptr[T any](v T) *T { return &v }

var foodSearch = assistant.Search{Tool: "spending_total", Args: json.RawMessage(`{"category":"Food"}`)}

// answered is a test env whose assistant found one total and wrote a sentence.
func answered(t *testing.T) *testEnv {
	t.Helper()
	e := newTestEnv(t)
	e.assistant.answer = assistant.Answer{
		Text: "More than usual.",
		Show: []assistant.Result{assistant.TotalResult{
			Filter: review.Filter{Period: period(t, "2026-11-01", "2026-11-20"), Category: ptr("Food")},
			Rows:   []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 41230, TxnCount: 18}},
		}},
		Searches: []assistant.Search{foodSearch},
		Stats:    assistant.Stats{LLMCalls: 2, Tools: []string{"spending_total"}, InputTokens: 900, OutputTokens: 80},
	}
	return e
}

const answeredText = "More than usual.\n\n<b>Food · 1–20 Nov 2026</b>\n$412.30 across 18 transactions"

func TestQuestionAnswered(t *testing.T) {
	e := answered(t)
	e.assistant.onAnswer = func() { e.turns.calls = append(e.turns.calls, "answer") }
	e.sender.onSend = func(context.Context) { e.turns.calls = append(e.turns.calls, "send") }

	e.handleOK(t, textUpdate("  how much on food  "))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, answeredText, nil}})
	if want := []string{"claim", "delete", "recent", "answer", "send", "finish"}; !slices.Equal(e.turns.calls, want) {
		t.Errorf("order = %v, want %v", e.turns.calls, want)
	}
	if want := (db.ClaimTurnParams{UpdateID: 1, UserID: testUserID, Question: "how much on food"}); e.turns.claims[0] != want {
		t.Errorf("claim = %+v, want %+v", e.turns.claims[0], want)
	}
	since := testNow.Add(-30 * time.Minute)
	if want := (db.DeleteOldTurnsParams{UserID: testUserID, Before: since}); e.turns.deletes[0] != want {
		t.Errorf("delete = %+v, want %+v", e.turns.deletes[0], want)
	}
	if want := (db.RecentTurnsParams{UserID: testUserID, Since: since, RowLimit: 5}); e.turns.recents[0] != want {
		t.Errorf("recent = %+v, want %+v", e.turns.recents[0], want)
	}
	if e.assistant.users[0] != testUserID || e.assistant.questions[0].Text != "how much on food" {
		t.Errorf("assistant asked %q for %v", e.assistant.questions[0].Text, e.assistant.users[0])
	}
	if !slices.Equal(e.sender.typing, []int64{testChatID}) {
		t.Errorf("typing = %v, want it shown in the chat", e.sender.typing)
	}

	logs := e.logs.String()
	if strings.Count(logs, "\n") != 1 {
		t.Errorf("logs = %q, want one line", logs)
	}
	for _, want := range []string{"update_id=1", "outcome=answered", "spending_total", "llm_calls=2", "input_tokens=900", "output_tokens=80", "ms="} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs = %q, want %s", logs, want)
		}
	}
}

func TestQuestionOutcomeLimit(t *testing.T) {
	e := answered(t)
	e.assistant.answer.Stats.HitLimit = true
	e.handleOK(t, textUpdate("how much on food"))
	if !strings.Contains(e.logs.String(), "outcome=limit") {
		t.Errorf("logs = %q", e.logs)
	}
}

func TestQuestionOutcomeDropped(t *testing.T) {
	e := answered(t)
	e.assistant.answer.Stats.Dropped = true
	e.handleOK(t, textUpdate("how much on food"))
	if !strings.Contains(e.logs.String(), "outcome=dropped") {
		t.Errorf("logs = %q", e.logs)
	}
}

func TestQuestionResent(t *testing.T) {
	e := answered(t)
	e.turns.resent = true

	e.handleOK(t, textUpdate("how much on food"))

	e.nothingSent(t)
	if len(e.assistant.questions) != 0 || !slices.Equal(e.turns.calls, []string{"claim"}) {
		t.Errorf("asked %d times, turns %v; want only the claim", len(e.assistant.questions), e.turns.calls)
	}
}

func TestQuestionRemembered(t *testing.T) {
	e := answered(t)
	e.turns.recent = []db.RecentTurnsRow{
		{Question: "hello", Searches: []byte(`[]`), Reply: pgtype.Text{String: "Hi!", Valid: true}},
		{Question: "food?", Searches: []byte(`[{"tool":"spending_total","args":{"category":"Food"}}]`)},
	}

	e.handleOK(t, textUpdate("and last month?"))

	want := []assistant.Turn{
		{Question: "hello", Searches: []assistant.Search{}, Reply: "Hi!"},
		{Question: "food?", Searches: []assistant.Search{foodSearch}},
	}
	if got := e.assistant.questions[0].History; !reflect.DeepEqual(got, want) {
		t.Errorf("history = %+v, want %+v", got, want)
	}

	saved := e.turns.finished[0]
	if string(saved.Searches) != `[{"tool":"spending_total","args":{"category":"Food"}}]` {
		t.Errorf("saved searches = %s", saved.Searches)
	}
	if saved.UpdateID != 1 || saved.UserID != testUserID || saved.Reply != (pgtype.Text{String: "More than usual.", Valid: true}) {
		t.Errorf("saved = %+v", saved)
	}
}

// The searches column is null until a question is answered, so no searches must be saved as [].
func TestSaveWithoutSearches(t *testing.T) {
	e := newTestEnv(t)
	e.assistant.answer = assistant.Answer{Text: "Hello!"}

	e.handleOK(t, textUpdate("hello"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, "Hello!", nil}})
	if got := string(e.turns.finished[0].Searches); got != "[]" {
		t.Errorf("saved searches = %s, want []", got)
	}
}

func TestSaveWithoutSentence(t *testing.T) {
	e := answered(t)
	e.assistant.answer.Text = ""
	e.handleOK(t, textUpdate("how much on food"))
	if e.turns.finished[0].Reply.Valid {
		t.Error("an empty sentence was saved, want null")
	}
}

func TestQuestionFails(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setup   func(*testEnv)
		outcome string
	}{
		{"assistant", func(e *testEnv) { e.assistant.err = errors.New("status 500") }, "outcome=failed"},
		{"limit", func(e *testEnv) { e.assistant.err = assistant.ErrLimit }, "outcome=limit"},
		{"claim", func(e *testEnv) { e.turns.errs = map[string]error{"claim": errors.New("db down")} }, "db down"},
		{"delete", func(e *testEnv) { e.turns.errs = map[string]error{"delete": errors.New("db down")} }, "db down"},
		{"memory", func(e *testEnv) { e.turns.errs = map[string]error{"recent": errors.New("db down")} }, "db down"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := answered(t)
			tc.setup(e)
			e.handleOK(t, textUpdate("how much on food"))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
			if len(e.turns.finished) != 0 {
				t.Error("a failed question was remembered")
			}
			if !strings.Contains(e.logs.String(), tc.outcome) {
				t.Errorf("logs = %q, want %s", e.logs, tc.outcome)
			}
		})
	}
}

func TestQuestionTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := answered(t)
		e.assistant.hang = true
		var sendErr error
		e.sender.onSend = func(ctx context.Context) { sendErr = ctx.Err() }

		started := time.Now()
		e.handleOK(t, textUpdate("how much on food"))

		if took := time.Since(started); took != 45*time.Second {
			t.Errorf("gave up after %v, want 45s", took)
		}
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
		if sendErr != nil {
			t.Errorf("failedText was sent on an ended context: %v", sendErr)
		}
	})
}

func TestSaveFails(t *testing.T) {
	e := answered(t)
	e.turns.errs = map[string]error{"finish": errors.New("db down")}

	e.handleOK(t, textUpdate("how much on food"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, answeredText, nil}})
	if !strings.Contains(e.logs.String(), "db down") {
		t.Errorf("logs = %q, want the failure", e.logs)
	}
}

func TestSendFails(t *testing.T) {
	e := answered(t)
	e.sender.sendErrs = map[int]error{1: &telegram.APIError{Method: "sendMessage", Code: 400, Description: "bad request"}}

	e.handleOK(t, textUpdate("how much on food"))

	checkSent(t, e.sender.sent, []sentMessage{{testChatID, failedText, nil}})
	if len(e.turns.finished) != 0 {
		t.Error("an answer that never arrived was remembered")
	}
}

// Without Telegram's reply the answer may have arrived, so "Something went wrong" could follow it.
func TestSendUnsure(t *testing.T) {
	e := answered(t)
	e.sender.sendErrs = map[int]error{1: errors.New("timed out")}

	e.handleOK(t, textUpdate("how much on food"))

	if len(e.sender.sent) != 0 || len(e.turns.finished) != 1 {
		t.Errorf("sent %v, saved %d turns; want no second message and the turn saved", e.sender.sent, len(e.turns.finished))
	}
	if !strings.Contains(e.logs.String(), "timed out") {
		t.Errorf("logs = %q, want the failure", e.logs)
	}
}

func TestTypingHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := answered(t)
		e.sender.typingHangs = true
		started := time.Now()
		e.handleOK(t, textUpdate("how much on food"))
		if took := time.Since(started); took != 2*time.Second {
			t.Errorf("waited %v for typing, want 2s", took)
		}
		checkSent(t, e.sender.sent, []sentMessage{{testChatID, answeredText, nil}})
	})
}

func TestTypingFails(t *testing.T) {
	e := answered(t)
	e.sender.typingErr = errors.New("telegram busy")
	e.handleOK(t, textUpdate("how much on food"))
	checkSent(t, e.sender.sent, []sentMessage{{testChatID, answeredText, nil}})
}

func TestRefusedBeforeSaving(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"code", "Your OTP is 123456", "That looks like a one-time code, so I didn't save or send it. If it was a question, try different words."},
		{"too long", strings.Repeat("é", 501), "That's too long for me. Keep it under 500 characters."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := answered(t)
			e.handleOK(t, textUpdate(tc.text))
			checkSent(t, e.sender.sent, []sentMessage{{testChatID, tc.want, nil}})
			if len(e.turns.calls) != 0 || len(e.assistant.questions) != 0 {
				t.Errorf("turns %v, asked %d times; want neither", e.turns.calls, len(e.assistant.questions))
			}
		})
	}

	t.Run("500 is allowed", func(t *testing.T) {
		e := answered(t)
		e.handleOK(t, textUpdate(strings.Repeat("é", 500)))
		if len(e.assistant.questions) != 1 {
			t.Error("a 500-character question wasn't asked")
		}
	})
}

func TestCommandsSkipTheAssistant(t *testing.T) {
	for _, text := range []string{"/review", "/spend", "/unknown", " /help", "", "   "} { // "" is a photo
		e := newTestEnv(t)
		e.handleOK(t, textUpdate(text))
		if len(e.turns.calls) != 0 || len(e.assistant.questions) != 0 {
			t.Errorf("%q: turns %v, asked %d times; want neither", text, e.turns.calls, len(e.assistant.questions))
		}
	}
}

// A stranger's message is never stored or sent to the model.
func TestStrangerSkipsTheAssistant(t *testing.T) {
	e := answered(t)
	delete(e.links.ids, testTelegramID)
	if resp := e.handle(t, request(t, testSecret, textUpdate("how much on food"))); resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d", resp.StatusCode)
	}
	e.nothingSent(t)
	if len(e.turns.calls) != 0 || len(e.assistant.questions) != 0 {
		t.Error("a stranger's question was handled")
	}
}

func TestQuestionNeverLogsText(t *testing.T) {
	for name, setup := range map[string]func(*testEnv){
		"success":          func(*testEnv) {},
		"assistant fails":  func(e *testEnv) { e.assistant.err = errors.New("status 500") },
		"save fails":       func(e *testEnv) { e.turns.errs = map[string]error{"finish": errors.New("db down")} },
		"send fails":       func(e *testEnv) { e.sender.sendErrs = map[int]error{1: errors.New("telegram down")} },
		"typing fails":     func(e *testEnv) { e.sender.typingErr = errors.New("busy") },
		"already answered": func(e *testEnv) { e.turns.resent = true },
	} {
		t.Run(name, func(t *testing.T) {
			e := answered(t)
			e.assistant.answer.Text = "SECRET sentence"
			e.assistant.answer.Searches = []assistant.Search{{Tool: "spending_total", Args: json.RawMessage(`{"merchant":"SECRET"}`)}}
			e.turns.recent = []db.RecentTurnsRow{{Question: "SECRET", Searches: []byte(`[]`)}}
			setup(e)
			e.handleOK(t, textUpdate("SECRET question"))
			if strings.Contains(e.logs.String(), "SECRET") {
				t.Errorf("logs hold private text:\n%s", e.logs)
			}
		})
	}
}

func TestHelpMentionsQuestions(t *testing.T) {
	if !strings.HasSuffix(helpText, "\nOr just ask, e.g. did I spend more on food than last month?") {
		t.Errorf("helpText = %q", helpText)
	}
}
