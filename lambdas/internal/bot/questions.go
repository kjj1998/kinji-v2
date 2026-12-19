package bot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// questionHelpText is the reply when a typed question can't be answered: the model said
// unsupported, or its spec failed validation.
const questionHelpText = "I can answer totals, highest or lowest transactions, and lists of " +
	"transactions, by category, merchant and dates. For example:\n" +
	"How much did I spend on food last month?\n" +
	"Highest expense in shopping this year?\n" +
	"Show my food transactions last month\n\n" + helpText

// answerQuestion answers a typed question (design.md rows 23 and 23b): one LLM call turns the text
// into a spec, Go validates it, and a fixed query answers it. Never logs the text.
func (h *Handler) answerQuestion(ctx context.Context, userID uuid.UUID, chatID int64, text string) error {
	rows, err := h.Service.ExpenseCategories(ctx)
	if err != nil {
		return err
	}

	categories := make([]llm.Category, 0, len(rows))
	names := make([]string, 0, len(rows))
	for _, r := range rows {
		categories = append(categories, llm.Category{Name: r.Name, Description: r.Description, Type: "expense"})
		names = append(names, r.Name)
	}

	spec, err := h.Parser.ParseQuery(ctx, llm.QueryInput{Text: text, Today: h.Now(), Categories: categories})
	if err != nil {
		return fmt.Errorf("parse query: %w", err)
	}

	switch spec.Intent {
	case llm.IntentTotal, llm.IntentTop, llm.IntentList:
	case llm.IntentUnsupported:
		return h.unsupported(ctx, chatID, "intent unsupported")
	default: // the schema's enum shouldn't allow this; don't log the value
		return h.unsupported(ctx, chatID, "unknown intent")
	}

	filter, err := toFilter(spec, names)
	if err != nil {
		return h.unsupported(ctx, chatID, err.Error())
	}

	switch spec.Intent {
	case llm.IntentTotal:
		totals, err := h.Service.Total(ctx, userID, filter)
		if err != nil {
			return err
		}
		return h.send(ctx, chatID, formatTotal(filter, totals), nil)
	case llm.IntentList:
		return h.answerList(ctx, userID, chatID, spec, filter)
	}

	highest := spec.Order == nil || *spec.Order != llm.OrderLowest
	limit := 1
	if spec.Limit != nil {
		limit = *spec.Limit
	}
	top, err := h.Service.Top(ctx, userID, filter, highest, limit)
	if err != nil {
		return err
	}
	return h.send(ctx, chatID, formatTop(filter, highest, top), nil)
}

// answerList sends the transactions under filter, newest first, as many as fit in one
// message (row 23b). Order is ignored. The footer's count and total come from Total with the
// same filter, which counts the same rows as List.
func (h *Handler) answerList(ctx context.Context, userID uuid.UUID, chatID int64, spec llm.QuerySpec, filter review.Filter) error {
	limit := review.MaxListRows
	if spec.Limit != nil {
		limit = *spec.Limit
	}
	rows, err := h.Service.List(ctx, userID, filter, limit)
	if err != nil {
		return err
	}
	totals, err := h.Service.Total(ctx, userID, filter)
	if err != nil {
		return err
	}
	return h.send(ctx, chatID, formatList(filter, rows, totals), nil)
}

// unsupported logs why a question couldn't be answered (never the text) and sends the help.
func (h *Handler) unsupported(ctx context.Context, chatID int64, reason string) error {
	h.Log.InfoContext(ctx, "question unsupported", "reason", reason)
	return h.send(ctx, chatID, questionHelpText, nil)
}

// toFilter checks a spec and turns it into a review.Filter. Errors name the check that
// failed and never include the spec's values: they came from the LLM and are logged.
func toFilter(spec llm.QuerySpec, categories []string) (review.Filter, error) {
	if spec.StartDate == nil || spec.EndDate == nil {
		return review.Filter{}, errors.New("missing dates")
	}
	period, err := review.PeriodFromDates(*spec.StartDate, *spec.EndDate)
	if err != nil {
		return review.Filter{}, errors.New("bad dates")
	}

	if spec.Category != nil && !slices.Contains(categories, *spec.Category) {
		return review.Filter{}, errors.New("unknown category")
	}

	var merchant *string
	if spec.Merchant != nil {
		if m := strings.TrimSpace(*spec.Merchant); m != "" {
			merchant = &m
		}
	}

	return review.Filter{Period: period, Category: spec.Category, Merchant: merchant}, nil
}
