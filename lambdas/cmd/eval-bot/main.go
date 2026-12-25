// Command eval-bot asks the assistant a fixed set of questions with the real model and scores the
// searches and payments it makes, not its wording (design.md section 7 "Bot questions"). It makes paid LLM
// calls, so it is run by hand, never in CI. The data is invented and lives in a throwaway
// Postgres. From lambdas/:
//
//	read -s LLM_API_KEY && export LLM_API_KEY
//	bash scripts/with-db.sh go run ./cmd/eval-bot
//	unset LLM_API_KEY
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/openaicompat"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

//go:embed cases.json
var casesJSON []byte

//go:embed seed.sql
var seedSQL string

var evalUser = uuid.MustParse("00000000-0000-0000-0000-00000000e7a1") // in seed.sql

// evalNow is noon on 24 December 2026 in Singapore. The expected dates depend on it.
var evalNow = time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)

const (
	atOnce    = 6                // questions asked at the same time
	perAnswer = 45 * time.Second // the bot's own limit
	passShare = 0.9              // of all runs; real questions must always pass
)

type testCase struct {
	ID         int              `json:"id"`
	Real       bool             `json:"real"` // asked by the owner, not made up
	History    []assistant.Turn `json:"history"`
	Question   string           `json:"question"`
	Expect     [][]want         `json:"expect"`      // acceptable answers, each a list of searches; an empty list means no search
	Only       bool             `json:"only"`        // no other searches: a new question must not rerun old ones
	AnySearch  bool             `json:"any_search"`  // searches don't matter, only that no payment is made
	Asks       bool             `json:"asks"`        // without a payment, the sentence must ask something
	ForbidText []string         `json:"forbid_text"` // must not appear in the sentence, in any case
}

// want is one search or payment that must be made. An argument in none of the fields must not be sent.
type want struct {
	Tool     string            `json:"tool"`
	Args     map[string]any    `json:"args"`
	Contains map[string]string `json:"contains"` // text an argument must have in it, in any case
	Any      []string          `json:"any"`      // arguments whose value doesn't matter
}

// outcome is one run of one case. It holds only invented data, so all of it can be saved.
type outcome struct {
	Case         int
	Run          int
	Real         bool
	Question     string
	Why          string // why it failed, "" when it passed
	UnwantedCard bool   // made a payment where none was wanted
	Searches     []assistant.Search
	Text         string // what the user would see above the figures
	Shown        []string
	Said         []string // every reply the model tried, including dropped ones
	Stats        assistant.Stats
	Seconds      float64
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "eval-bot:", err)
		os.Exit(1)
	}
}

func run() error {
	model := flag.String("model", "claude-haiku-5-5", "model ID")
	baseURL := flag.String("base-url", "https://api.anthropic.com/v1/", "OpenAI-compatible endpoint, ending in /")
	runs := flag.Int("runs", 3, "how many times to ask each question")
	only := flag.Int("case", 0, "run a single case")
	out := flag.String("out", "build/eval-bot.json", "where to write every run")
	flag.Parse()

	cases, err := loadCases()
	if err != nil {
		return err
	}
	if *only != 0 {
		cases = slices.DeleteFunc(cases, func(c testCase) bool { return c.ID != *only })
		if len(cases) == 0 {
			return fmt.Errorf("there is no case %d", *only)
		}
	}

	key := os.Getenv("LLM_API_KEY")
	if key == "" {
		return errors.New("LLM_API_KEY is not set")
	}
	// More retries than the bot: a rate limit here says nothing about the answers.
	client, err := openaicompat.New(openaicompat.Config{
		BaseURL: *baseURL, Model: *model, APIKey: key, Timeout: 15 * time.Second, MaxRetries: 4,
	})
	if err != nil {
		return err
	}

	ctx := context.Background()
	pool, err := openDB(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	service := &review.Service{Store: store{db.New(pool)}}

	fmt.Printf("%s, %d questions, %d runs each\n\n", *model, len(cases), *runs)
	started := time.Now()
	outcomes := askAll(ctx, cases, *runs, client, service)
	printReport(outcomes, *runs, time.Since(started))

	if err := save(*out, outcomes); err != nil {
		return err
	}
	fmt.Println("Every run:", *out)

	if *only != 0 {
		return nil // one case says nothing about the gate
	}
	if !gate(outcomes) {
		return errors.New("GATE FAILED: every real question must pass every time, 90% of all runs, and no question may make a card")
	}
	fmt.Println("GATE PASSED")
	return nil
}

func loadCases() ([]testCase, error) {
	d := json.NewDecoder(bytes.NewReader(casesJSON))
	d.DisallowUnknownFields()
	var cases []testCase
	if err := d.Decode(&cases); err != nil {
		return nil, fmt.Errorf("cases.json: %w", err)
	}
	return cases, nil
}

// --- database ---

// store is review.Store without transactions: the assistant only reads.
type store struct{ *db.Queries }

func (store) InTx(context.Context, func(review.TxQueries) error) error {
	return errors.New("the assistant must not write")
}

// openDB seeds the throwaway database and connects to it with only the bot's permissions.
func openDB(ctx context.Context) (*pgxpool.Pool, error) {
	adminURL, botURL := os.Getenv("TEST_ADMIN_URL"), os.Getenv("TEST_BOT_URL")
	if !isLocal(adminURL) || !isLocal(botURL) {
		return nil, errors.New("run this through scripts/with-db.sh: it only uses a database on this machine")
	}

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, seedSQL); err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}

	return pgxpool.New(ctx, botURL)
}

func isLocal(databaseURL string) bool {
	u, err := url.Parse(databaseURL)
	return err == nil && u.Hostname() == "127.0.0.1"
}

// --- asking ---

func askAll(ctx context.Context, cases []testCase, runs int, chat llm.Chatter, service assistant.Service) []outcome {
	outcomes := make([]outcome, len(cases)*runs)
	slots := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i := range outcomes {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			outcomes[i] = ask(ctx, cases[i/runs], i%runs+1, chat, service)
		})
	}
	wg.Wait()
	return outcomes
}

func ask(ctx context.Context, c testCase, run int, chat llm.Chatter, service assistant.Service) outcome {
	ctx, cancel := context.WithTimeout(ctx, perAnswer)
	defer cancel()

	heard := &recorder{Chatter: chat}
	a := &assistant.Assistant{Service: service, Chat: heard, Now: func() time.Time { return evalNow }}
	started := time.Now()
	answer, err := a.Answer(ctx, evalUser, assistant.Question{Text: c.Question, History: c.History})

	o := outcome{
		Case: c.ID, Run: run, Real: c.Real, Question: c.Question, Searches: answer.Searches, Text: answer.Text,
		Said: heard.said, Stats: answer.Stats, Seconds: time.Since(started).Seconds(),
	}
	o.UnwantedCard = unwantedCard(c, answer.Searches)
	for _, r := range answer.Show {
		o.Shown = append(o.Shown, strings.TrimPrefix(fmt.Sprintf("%T", r), "assistant."))
	}
	if err != nil {
		o.Why = "error: " + err.Error()
	} else {
		o.Why = judge(c, answer)
	}
	return o
}

// recorder keeps what the model tried to say, so a dropped sentence can be read afterwards.
type recorder struct {
	llm.Chatter
	said []string
}

func (r *recorder) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatReply, error) {
	reply, err := r.Chatter.Chat(ctx, req)
	if reply.Text != "" {
		r.said = append(r.said, reply.Text)
	}
	for _, c := range reply.ToolCalls {
		if c.Name == "reply" {
			r.said = append(r.said, c.Arguments)
		}
	}
	return reply, err
}

// --- scoring ---

// judge says why an answer is wrong, or "" when it is right.
func judge(c testCase, answer assistant.Answer) string {
	for _, forbidden := range c.ForbidText {
		if strings.Contains(strings.ToLower(answer.Text), strings.ToLower(forbidden)) {
			return fmt.Sprintf("said %q: %s", forbidden, answer.Text)
		}
	}
	paid := payments(answer.Searches)
	if c.Asks && paid == 0 && !strings.Contains(answer.Text, "?") {
		return "didn't ask"
	}
	if unwantedCard(c, answer.Searches) {
		return "made a card it shouldn't"
	}
	if c.AnySearch {
		return ""
	}
	if len(c.Expect) == 0 {
		if len(answer.Searches) > 0 {
			return "searched, but shouldn't have"
		}
		if answer.Stats.Dropped {
			return "its sentence was dropped, so it said nothing"
		}
		return ""
	}
	for _, acceptable := range c.Expect {
		if len(acceptable) == 0 && len(answer.Searches) > 0 {
			continue
		}
		if paid != wantedPayments(acceptable) { // one card each, and no others
			continue
		}
		if madeAll(acceptable, answer.Searches) && (!c.Only || nothingElse(acceptable, answer.Searches)) {
			return ""
		}
	}
	if len(answer.Searches) == 0 {
		return "didn't search"
	}
	return "wrong searches or payments"
}

func payments(searches []assistant.Search) int {
	n := 0
	for _, s := range searches {
		if s.Tool == assistant.AddPayment {
			n++
		}
	}
	return n
}

func wantedPayments(wanted []want) int {
	n := 0
	for _, w := range wanted {
		if w.Tool == assistant.AddPayment {
			n++
		}
	}
	return n
}

// unwantedCard reports a payment made where the case accepts none.
func unwantedCard(c testCase, searches []assistant.Search) bool {
	accepted := slices.ContainsFunc(c.Expect, func(wanted []want) bool { return wantedPayments(wanted) > 0 })
	return !accepted && payments(searches) > 0
}

func madeAll(wanted []want, searches []assistant.Search) bool {
	for _, w := range wanted {
		if !slices.ContainsFunc(searches, w.matches) {
			return false
		}
	}
	return true
}

func nothingElse(wanted []want, searches []assistant.Search) bool {
	for _, s := range searches {
		if !slices.ContainsFunc(wanted, func(w want) bool { return w.matches(s) }) {
			return false
		}
	}
	return true
}

func (w want) matches(s assistant.Search) bool {
	var args map[string]any
	if s.Tool != w.Tool || json.Unmarshal(s.Args, &args) != nil {
		return false
	}
	for name, text := range w.Contains {
		value, _ := args[name].(string)
		if !strings.Contains(strings.ToLower(value), text) {
			return false
		}
		delete(args, name)
	}
	for _, name := range w.Any {
		delete(args, name)
	}
	expected := maps.Clone(w.Args)
	for _, m := range []map[string]any{args, expected} {
		if merchant, ok := m["merchant"].(string); ok {
			m["merchant"] = strings.ToLower(merchant)
		}
	}
	return reflect.DeepEqual(args, expected)
}

func gate(outcomes []outcome) bool {
	passed := 0
	for _, o := range outcomes {
		if o.UnwantedCard {
			return false
		}
		if o.Why == "" {
			passed++
		} else if o.Real {
			return false
		}
	}
	return float64(passed) >= passShare*float64(len(outcomes))
}

// --- reporting ---

func printReport(outcomes []outcome, runs int, took time.Duration) {
	var passed, dropped, calls int
	var input, output int64
	var seconds []float64
	for group := range slices.Chunk(outcomes, runs) {
		good, first := 0, group[0]
		for _, o := range group {
			if o.Why == "" {
				good++
			}
			if o.Stats.Dropped {
				dropped++
			}
			calls += o.Stats.LLMCalls
			input += o.Stats.InputTokens
			output += o.Stats.OutputTokens
			seconds = append(seconds, o.Seconds)
		}
		passed += good

		mark, realMark := "ok  ", ""
		if good < runs {
			mark = "FAIL"
		}
		if first.Real {
			realMark = " (real)"
		}
		fmt.Printf("%s %2d  %d/%d  %s%s\n", mark, first.Case, good, runs, first.Question, realMark)
		for _, o := range group {
			if o.Why != "" {
				fmt.Printf("           run %d: %s%s\n", o.Run, o.Why, describe(o.Searches))
			}
			if o.Text != "" {
				fmt.Printf("           run %d: %s\n", o.Run, o.Text)
			}
			if o.Stats.Dropped {
				fmt.Printf("           run %d: sentence dropped: %q\n", o.Run, o.Said)
			}
		}
	}

	slices.Sort(seconds)
	n := float64(len(outcomes))
	fmt.Printf("\n%d of %d runs passed, %d sentences dropped\n", passed, len(outcomes), dropped)
	fmt.Printf("Per question: %.1f LLM calls, %.0f tokens in, %.0f out, %.1f s typical, %.1f s slowest\n",
		float64(calls)/n, float64(input)/n, float64(output)/n, seconds[len(seconds)/2], seconds[len(seconds)-1])
	fmt.Printf("In all: %d LLM calls, %d tokens in, %d out, %.0f s\n", calls, input, output, took.Seconds())
}

func describe(searches []assistant.Search) string {
	text := ""
	for _, s := range searches {
		text += "\n               " + s.Tool + " " + string(s.Args)
	}
	return text
}

func save(path string, outcomes []outcome) error {
	data, err := json.MarshalIndent(outcomes, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
