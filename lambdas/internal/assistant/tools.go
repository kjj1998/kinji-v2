package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// AddPayment is the tool behind Answer.Payments, as named in Answer.Searches.
const AddPayment = "add_payment"

const (
	toolTotal     = "spending_total"
	toolList      = "list_transactions"
	toolBreakdown = "spending_breakdown"
	toolCompare   = "compare_spending"
	toolIncome    = "income_total"
	toolReply     = "reply"
)

const (
	orderNewest  = "newest"
	orderHighest = "highest"
	orderLowest  = "lowest"
)

// badCall is a tool call the model got wrong. The text goes back to it so it can try again, and
// says which check failed without repeating what it sent.
type badCall string

func (b badCall) Error() string { return string(b) }

// The arguments of each tool. Search saves them re-encoded, so an unused one is left out.
type (
	periodArgs struct {
		StartDate string `json:"start_date"`
		EndDate   string `json:"end_date"`
	}
	filterArgs struct {
		periodArgs
		Category *string `json:"category,omitempty"`
		Merchant *string `json:"merchant,omitempty"`
	}
	listArgs struct {
		filterArgs
		Order string `json:"order"`
		Limit *int   `json:"limit,omitempty"`
	}
	breakdownArgs struct {
		filterArgs
		By review.GroupBy `json:"by"`
	}
	compareArgs struct {
		filterArgs
		EarlierStartDate string         `json:"earlier_start_date"`
		EarlierEndDate   string         `json:"earlier_end_date"`
		By               review.GroupBy `json:"by,omitempty"`
	}
	replyArgs struct {
		Text *string `json:"text"`
		Show []int   `json:"show"`
	}
)

// run checks one search and does it. A badCall error is the model's mistake; any other is ours.
// The user is always the caller's: no tool takes one.
func (a *Assistant) run(ctx context.Context, userID uuid.UUID, call llm.ToolCall, categories []string) (Result, Search, error) {
	var (
		result Result
		args   any
		err    error
	)
	switch call.Name {
	case toolTotal:
		result, args, err = a.total(ctx, userID, call.Arguments, categories)
	case toolList:
		result, args, err = a.list(ctx, userID, call.Arguments, categories)
	case toolBreakdown:
		result, args, err = a.breakdown(ctx, userID, call.Arguments, categories)
	case toolCompare:
		result, args, err = a.compare(ctx, userID, call.Arguments, categories)
	case toolIncome:
		result, args, err = a.income(ctx, userID, call.Arguments)
	default:
		err = badCall("There is no such tool.")
	}
	if err != nil {
		return nil, Search{}, err
	}

	saved, err := json.Marshal(args)
	if err != nil {
		return nil, Search{}, errors.New("encode search arguments")
	}
	return result, Search{Tool: call.Name, Args: saved}, nil
}

func (a *Assistant) total(ctx context.Context, userID uuid.UUID, raw string, categories []string) (Result, any, error) {
	var args filterArgs
	if err := decode(raw, &args); err != nil {
		return nil, nil, err
	}
	filter, err := args.filter(categories)
	if err != nil {
		return nil, nil, err
	}

	rows, err := a.Service.Total(ctx, userID, filter)
	return TotalResult{Filter: filter, Rows: rows}, args, err
}

func (a *Assistant) list(ctx context.Context, userID uuid.UUID, raw string, categories []string) (Result, any, error) {
	var args listArgs
	if err := decode(raw, &args); err != nil {
		return nil, nil, err
	}
	filter, err := args.filter(categories)
	if err != nil {
		return nil, nil, err
	}
	if args.Limit != nil && *args.Limit < 1 {
		return nil, nil, badCall("limit must be at least 1, or left out.")
	}

	switch args.Order {
	case orderNewest:
		limit := review.MaxListRows
		if args.Limit != nil {
			limit = *args.Limit
		}
		rows, err := a.Service.List(ctx, userID, filter, limit)
		if err != nil {
			return nil, nil, err
		}
		totals, err := a.Service.Total(ctx, userID, filter)
		return ListResult{Filter: filter, Rows: rows, Totals: totals}, args, err

	case orderHighest, orderLowest:
		limit := 1
		if args.Limit != nil {
			limit = *args.Limit
		}
		highest := args.Order == orderHighest
		rows, err := a.Service.Top(ctx, userID, filter, highest, limit)
		return TopResult{Filter: filter, Highest: highest, Rows: rows}, args, err
	}

	return nil, nil, badCall("order must be newest, highest or lowest.")
}

func (a *Assistant) breakdown(ctx context.Context, userID uuid.UUID, raw string, categories []string) (Result, any, error) {
	var args breakdownArgs
	if err := decode(raw, &args); err != nil {
		return nil, nil, err
	}
	filter, err := args.filter(categories)
	if err != nil {
		return nil, nil, err
	}
	if err := checkBy(args.By); err != nil {
		return nil, nil, err
	}

	rows, err := a.Service.Breakdown(ctx, userID, filter, args.By)
	if err != nil {
		return nil, nil, err
	}
	totals, err := a.Service.Total(ctx, userID, filter)
	return BreakdownResult{Filter: filter, By: args.By, Rows: rows, Totals: totals}, args, err
}

func (a *Assistant) compare(ctx context.Context, userID uuid.UUID, raw string, categories []string) (Result, any, error) {
	var args compareArgs
	if err := decode(raw, &args); err != nil {
		return nil, nil, err
	}
	filter, err := args.filter(categories)
	if err != nil {
		return nil, nil, err
	}
	earlier, err := review.PeriodFromDates(args.EarlierStartDate, args.EarlierEndDate)
	if err != nil {
		return nil, nil, badCall("earlier_start_date and earlier_end_date must be real dates, YYYY-MM-DD, in order.")
	}
	if earlier.End.After(filter.Period.Start) {
		return nil, nil, badCall("The earlier dates must end before start_date.")
	}
	if args.By != "" {
		if err := checkBy(args.By); err != nil {
			return nil, nil, err
		}
	}

	result := CompareResult{Filter: filter, Earlier: earlier, By: args.By}
	if result.Totals, err = a.Service.Compare(ctx, userID, filter, earlier); err != nil {
		return nil, nil, err
	}
	if args.By != "" {
		result.Groups, err = a.Service.CompareGroups(ctx, userID, filter, earlier, args.By)
	}
	return result, args, err
}

func (a *Assistant) income(ctx context.Context, userID uuid.UUID, raw string) (Result, any, error) {
	var args periodArgs
	if err := decode(raw, &args); err != nil {
		return nil, nil, err
	}
	period, err := args.period()
	if err != nil {
		return nil, nil, err
	}

	rows, err := a.Service.Income(ctx, userID, period)
	return IncomeResult{Period: period, Rows: rows}, args, err
}

// decode reads a call's arguments strictly: the provider doesn't enforce the schema.
func decode(raw string, into any) error {
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return badCall("The arguments are not valid for this tool. Use only its own fields, with the right types.")
	}
	if _, err := d.Token(); err != io.EOF {
		return badCall("The arguments are not valid: send one JSON object.")
	}
	return nil
}

func decodeReply(raw string) (replyArgs, error) {
	var args replyArgs
	if err := decode(raw, &args); err != nil {
		return replyArgs{}, err
	}
	if args.Text == nil {
		return replyArgs{}, badCall("text is missing. It may be empty when the results answer by themselves.")
	}
	return args, nil
}

func (p periodArgs) period() (review.Period, error) {
	period, err := review.PeriodFromDates(p.StartDate, p.EndDate)
	if err != nil {
		return review.Period{}, badCall("start_date and end_date must be real dates, YYYY-MM-DD, in order.")
	}
	return period, nil
}

// filter checks the shared arguments, and tidies them in place: a blank category or merchant
// means none.
func (f *filterArgs) filter(categories []string) (review.Filter, error) {
	period, err := f.period()
	if err != nil {
		return review.Filter{}, err
	}
	f.Category, f.Merchant = tidy(f.Category), tidy(f.Merchant)
	if f.Category != nil && !slices.Contains(categories, *f.Category) {
		return review.Filter{}, badCall("Unknown category. The categories are: " + strings.Join(categories, ", ") + ".")
	}
	return review.Filter{Period: period, Category: f.Category, Merchant: f.Merchant}, nil
}

func tidy(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func checkBy(by review.GroupBy) error {
	if by != review.ByCategory && by != review.ByMerchant {
		return badCall("by must be category or merchant.")
	}
	return nil
}

// --- what the model is told about the tools ---

func searchTools(categories []string) []llm.Tool {
	dates := func(more map[string]any) map[string]any {
		more["start_date"] = field("string", "First day, YYYY-MM-DD, included.")
		more["end_date"] = field("string", "Last day, YYYY-MM-DD, included.")
		return more
	}
	filters := func(more map[string]any) map[string]any {
		more["category"] = choice(categories, "Only this category. Leave out for all spending.")
		more["merchant"] = field("string", "Only merchants whose name contains this, as the user typed it, e.g. grab. Never a category name. Leave out for all merchants.")
		return dates(more)
	}
	by := []string{string(review.ByCategory), string(review.ByMerchant)}

	return []llm.Tool{
		{Name: toolTotal, Description: "How much was spent, and in how many transactions. Refunds and money paid back by friends are taken off.",
			Parameters: object(filters(map[string]any{}), "start_date", "end_date")},
		{Name: toolList, Description: "The transactions themselves. newest lists everything that spending_total counts, latest first. highest and lowest list the biggest or smallest payments: 1 in each currency unless you set limit, and never more than 5.",
			Parameters: object(filters(map[string]any{
				"order": choice([]string{orderNewest, orderHighest, orderLowest}, "newest unless the user asks for the biggest or smallest."),
				"limit": field("integer", "How many. Set it if the user gave a number, e.g. 5 for \"my last 5\", and use 5 for several biggest or smallest with no number (\"my biggest expenses\"). Leave out otherwise."),
			}), "start_date", "end_date", "order")},
		{Name: toolBreakdown, Description: "Where the money went: spending split by category or by merchant, biggest first in each currency.",
			Parameters: object(filters(map[string]any{
				"by": choice(by, "What to split by."),
			}), "start_date", "end_date", "by")},
		{Name: toolCompare, Description: "Spending in one period against an earlier one, with the difference worked out. Use this for any comparison instead of two totals.",
			Parameters: object(filters(map[string]any{
				"earlier_start_date": field("string", "First day of the earlier period, YYYY-MM-DD, included."),
				"earlier_end_date":   field("string", "Last day of the earlier period, YYYY-MM-DD, included."),
				"by":                 choice(by, "Also show what changed most, by category or by merchant. Set it when the user asks why or what changed. Inside one category, use merchant."),
			}), "start_date", "end_date", "earlier_start_date", "earlier_end_date")},
		{Name: toolIncome, Description: "Money coming in: salary and other income, and separately cashback and interest. Not refunds.",
			Parameters: object(dates(map[string]any{}), "start_date", "end_date")},
	}
}

func replyTool() llm.Tool {
	return llm.Tool{Name: toolReply, Description: "Answer the user. Call it alone, after reading the results.",
		Parameters: object(map[string]any{
			"text": field("string", "One short plain sentence, or empty when the figures answer the question by themselves."),
			"show": map[string]any{"type": "array", "items": map[string]any{"type": "integer"},
				"description": "Numbers of the results to show under the text, e.g. [1]. Only the ones that answer the question. Empty if nothing was searched."},
		}, "text", "show")}
}

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required}
}

func field(kind, description string) map[string]any {
	return map[string]any{"type": kind, "description": description}
}

func choice(values []string, description string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": description}
}
