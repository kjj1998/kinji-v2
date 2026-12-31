// Package assistant answers typed questions about spending (design.md section 3, stage 3). The
// model picks searches, Go checks and runs them, and the model reads the results and searches
// again or answers. A payment the user typed is only checked and handed back, for them to confirm:
// this package writes nothing (payment.go). It knows nothing about Telegram, so the eval runs it
// directly and an MCP server could offer the same tools later.
//
// Nothing here is logged. Errors never contain the question, the arguments or the results.
package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

const (
	maxLLMCalls  = 4
	maxSearches  = 6
	maxTextRunes = 600
)

// ErrLimit means the model never answered and nothing was found that could be shown instead.
var ErrLimit = errors.New("assistant: no answer within the limit")

// noAnswerText is sent when there is neither a usable sentence nor a result.
const noAnswerText = "I couldn't work that out. Try asking in a different way."

// Service is the part of review.Service the tools use. Every method only reads.
type Service interface {
	Total(ctx context.Context, userID uuid.UUID, f review.Filter) ([]db.SpendingTotalRow, error)
	Top(ctx context.Context, userID uuid.UUID, f review.Filter, highest bool, limit int) ([]db.TopTransactionsRow, error)
	List(ctx context.Context, userID uuid.UUID, f review.Filter, limit int) ([]db.ListTransactionsRow, error)
	Breakdown(ctx context.Context, userID uuid.UUID, f review.Filter, by review.GroupBy) ([]db.SpendingBreakdownRow, error)
	Compare(ctx context.Context, userID uuid.UUID, f review.Filter, earlier review.Period) ([]db.CompareSpendingRow, error)
	CompareGroups(ctx context.Context, userID uuid.UUID, f review.Filter, earlier review.Period, by review.GroupBy) ([]db.CompareSpendingGroupsRow, error)
	Income(ctx context.Context, userID uuid.UUID, p review.Period) ([]db.IncomeTotalRow, error)
	PaymentCategories(ctx context.Context) ([]db.ListCategoriesRow, error)
}

var _ Service = (*review.Service)(nil)

type Assistant struct {
	Service Service
	Chat    llm.Chatter
	Now     func() time.Time
}

// Search is one tool call that worked, a search or a proposed payment, with its checked arguments.
type Search struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

// Turn is an earlier question and what it led to. Its figures aren't kept: a follow-up searches
// again.
type Turn struct {
	Question string
	Searches []Search
	Reply    string // the sentence, "" when only figures were shown
}

type Question struct {
	Text    string
	At      time.Time                 // when it was sent; now if zero
	History []Turn                    // oldest first
	Working func(ctx context.Context) // called before each LLM call; may be nil
}

// Stats is safe to log: it holds nothing the user or the model wrote.
type Stats struct {
	LLMCalls                  int
	Tools                     []string // in order; "unknown" for a name the model made up
	InputTokens, OutputTokens int64
	Payments                  int  // proposed
	OverLimit                 bool // the user typed more payments than the limit
	Dropped                   bool // the sentence failed its check (verify.go, claimsSaved)
	HitLimit                  bool
}

// Answer is a sentence, results to show under it, payments to confirm, or several of these; never
// none.
type Answer struct {
	Text     string // plain text, not escaped
	Show     []Result
	Payments []Proposal
	Searches []Search
	Stats    Stats
}

// Answer answers one question for userID. On an error only Stats is set.
func (a *Assistant) Answer(ctx context.Context, userID uuid.UUID, q Question) (Answer, error) {
	rows, err := a.Service.PaymentCategories(ctx)
	if err != nil {
		return Answer{}, err
	}
	var spending, all []string
	for _, r := range rows {
		all = append(all, r.Name)
		if r.Type == "expense" {
			spending = append(spending, r.Name)
		}
	}
	questions := []string{q.Text}
	for _, turn := range q.History {
		questions = append(questions, turn.Question)
	}

	now := q.At
	if now.IsZero() {
		now = a.Now()
	}
	var (
		system   = instructions(rows, now)
		messages = conversation(q)
		tools    = append(searchTools(spending), paymentTool(all), replyTool())
		results  []Result
		payments []Proposal
		searches []Search
		stats    Stats
		ids      = map[string]bool{} // tool call IDs seen
	)
	for stats.LLMCalls < maxLLMCalls {
		last := stats.LLMCalls == maxLLMCalls-1
		if last {
			tools = []llm.Tool{replyTool()}
		}
		if q.Working != nil {
			q.Working(ctx)
		}

		stats.LLMCalls++
		reply, err := a.Chat.Chat(ctx, llm.ChatRequest{System: system, Messages: messages, Tools: tools})
		if err != nil {
			return Answer{Stats: stats}, fmt.Errorf("assistant: %w", err)
		}
		stats.InputTokens += reply.InputTokens
		stats.OutputTokens += reply.OutputTokens

		if len(reply.ToolCalls) == 0 {
			return finish(questions, replyArgs{Text: &reply.Text}, results, payments, searches, stats), nil
		}

		// Replies on the last call count even beside a search, which can't run any more.
		calls := uniqueIDs(reply.ToolCalls, ids, stats.LLMCalls)
		searching := false
		for _, call := range calls {
			searching = searching || (call.Name != toolReply && !last)
		}

		messages = append(messages, llm.Message{Role: llm.RoleAssistant, Text: reply.Text, ToolCalls: calls})
		earlier := len(payments)
		for _, call := range calls {
			var text string
			switch {
			case call.Name == toolReply && searching:
				text = "Not sent: you hadn't seen the results yet. Read them, then call reply by itself."

			case call.Name == toolReply:
				args, err := decodeReply(call.Arguments)
				if err == nil {
					return finish(questions, args, results, payments, searches, stats), nil
				}
				text = err.Error()

			case last:
				text = "Not run: the limit is reached. Only reply works now."

			case call.Name == AddPayment:
				stats.Tools = append(stats.Tools, AddPayment)
				if len(payments) == maxPayments {
					stats.OverLimit = true
					text = "Not shown: the limit of 5 payments is reached. The user can send the rest in another message."
					break
				}
				p, search, err := proposal(call.Arguments, rows, questions, now)
				var bad badCall
				if errors.As(err, &bad) {
					text = bad.Error()
					break
				}
				if err != nil {
					return Answer{Stats: stats}, fmt.Errorf("assistant: %w", err)
				}
				// Two alike in one go are two payments. Later on, the model is repeating itself.
				if slices.ContainsFunc(payments[:earlier], func(old Proposal) bool { return sameProposal(old, p) }) {
					text = "Already shown to the user."
					break
				}
				payments = append(payments, p)
				searches = append(searches, search)
				stats.Payments++
				text = proposedText

			default:
				stats.Tools = append(stats.Tools, loggable(call.Name))
				if len(results) == maxSearches {
					text = "Not run: the search limit is reached. Reply with what you have."
					break
				}
				result, search, err := a.run(ctx, userID, call, spending)
				var bad badCall
				if errors.As(err, &bad) {
					text = bad.Error()
					break
				}
				if err != nil {
					return Answer{Stats: stats}, fmt.Errorf("assistant: %w", err)
				}
				results = append(results, result)
				searches = append(searches, search)
				text = fmt.Sprintf("Result %d. %s", len(results), resultText(result))
			}
			messages = append(messages, llm.Message{Role: llm.RoleTool, ToolCallID: call.ID, Text: text})
		}
	}

	stats.HitLimit = true
	if len(results) > 0 || len(payments) > 0 {
		noText := ""
		return finish(questions, replyArgs{Text: &noText}, results, payments, searches, stats), nil
	}
	return Answer{Stats: stats}, ErrLimit
}

// finish checks the model's sentence and picks the results to show. If anything was found, at
// least one result is shown, so a sentence is never the only evidence for itself.
func finish(questions []string, args replyArgs, results []Result, payments []Proposal, searches []Search, stats Stats) Answer {
	// Beside a card alone, only what the user still has to answer is worth saying.
	text, dropped := withoutClaims(strings.TrimSpace(*args.Text), len(payments) > 0 && len(results) == 0)
	stats.Dropped = dropped
	answer := Answer{Text: capText(text), Payments: payments, Searches: searches, Stats: stats}

	picked := map[int]bool{}
	for _, n := range args.Show {
		if n >= 1 && n <= len(results) && !picked[n] {
			picked[n] = true
			answer.Show = append(answer.Show, results[n-1])
		}
	}
	if len(answer.Show) == 0 && len(results) > 0 {
		answer.Show = results[len(results)-1:]
	}

	if !verified(answer.Text, questions, results) {
		answer.Text = ""
		answer.Stats.Dropped = true
	}
	if answer.Text == "" && len(answer.Show) == 0 && len(payments) == 0 {
		answer.Text = noAnswerText
	}
	return answer
}

// uniqueIDs gives a call our own ID when the model's is empty or already used: each result is
// matched to its call by ID.
func uniqueIDs(calls []llm.ToolCall, seen map[string]bool, round int) []llm.ToolCall {
	calls = slices.Clone(calls)
	for i, c := range calls {
		if c.ID == "" || seen[c.ID] {
			calls[i].ID = fmt.Sprintf("call_%d_%d", round, i+1)
		}
		seen[calls[i].ID] = true
	}
	return calls
}

// capText cuts text to maxTextRunes at the end of a word.
func capText(text string) string {
	r := []rune(text)
	if len(r) <= maxTextRunes {
		return text
	}
	cut := maxTextRunes - 1 // room for the "…"
	for i := cut; i > cut-50; i-- {
		if unicode.IsSpace(r[i]) {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(r[:cut])) + "…"
}

// conversation is the earlier turns and the question. A turn is replayed as the tool calls it
// made, so the model sees which filters a follow-up builds on.
func conversation(q Question) []llm.Message {
	var messages []llm.Message
	for i, turn := range q.History {
		messages = append(messages, asked(turn.Question))

		show, sent := []int{}, "Sent."
		if len(turn.Searches) > 0 {
			var calls []llm.ToolCall
			for j, s := range turn.Searches {
				calls = append(calls, llm.ToolCall{ID: fmt.Sprintf("past_%d_%d", i+1, j+1), Name: s.Tool, Arguments: string(s.Args)})
				if s.Tool != AddPayment {
					show = append(show, len(show)+1)
					sent = "Sent, with the figures under it."
				}
			}
			messages = append(messages, llm.Message{Role: llm.RoleAssistant, ToolCalls: calls})
			for _, c := range calls {
				text := "Found, and shown to the user."
				if c.Name == AddPayment {
					text = "Shown to the user to confirm. Saved only if they tapped Add."
				}
				messages = append(messages, llm.Message{Role: llm.RoleTool, ToolCallID: c.ID, Text: text})
			}
		}

		args, _ := json.Marshal(replyArgs{Text: &turn.Reply, Show: show}) // a string and ints can't fail
		id := fmt.Sprintf("past_%d_reply", i+1)
		messages = append(messages,
			llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: id, Name: toolReply, Arguments: string(args)}}},
			llm.Message{Role: llm.RoleTool, ToolCallID: id, Text: sent})
	}
	return append(messages, asked(q.Text))
}

func asked(text string) llm.Message {
	return llm.Message{Role: llm.RoleUser, Text: "<question>\n" + text + "\n</question>"}
}

// CanReplay reports whether s names a tool that a Turn can hold. For callers whose turns come from
// outside, such as an app.
func CanReplay(s Search) bool { return loggable(s.Tool) != "unknown" }

// loggable is a tool's name if it is one of ours.
func loggable(name string) string {
	switch name {
	case toolTotal, toolList, toolBreakdown, toolCompare, toolIncome, AddPayment:
		return name
	}
	return "unknown"
}
