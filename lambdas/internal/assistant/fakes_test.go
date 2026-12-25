package assistant

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

var (
	testUser = uuid.MustParse("11111111-2222-3333-4444-555555555555")
	testNow  = time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC) // noon in Singapore
	errBoom  = errors.New("boom")
)

// query is one call to the fake service.
type query struct {
	name    string
	user    uuid.UUID
	filter  review.Filter
	earlier review.Period
	by      review.GroupBy
	highest bool
	limit   int
}

type fakeService struct {
	queries   []query
	err       error // from every search
	totals    []db.SpendingTotalRow
	list      []db.ListTransactionsRow
	top       []db.TopTransactionsRow
	breakdown []db.SpendingBreakdownRow
	compare   []db.CompareSpendingRow
	groups    []db.CompareSpendingGroupsRow
	income    []db.IncomeTotalRow
}

func (f *fakeService) add(q query) error { f.queries = append(f.queries, q); return f.err }

func (f *fakeService) Total(_ context.Context, u uuid.UUID, fl review.Filter) ([]db.SpendingTotalRow, error) {
	return f.totals, f.add(query{name: "Total", user: u, filter: fl})
}
func (f *fakeService) Top(_ context.Context, u uuid.UUID, fl review.Filter, highest bool, limit int) ([]db.TopTransactionsRow, error) {
	return f.top, f.add(query{name: "Top", user: u, filter: fl, highest: highest, limit: limit})
}
func (f *fakeService) List(_ context.Context, u uuid.UUID, fl review.Filter, limit int) ([]db.ListTransactionsRow, error) {
	return f.list, f.add(query{name: "List", user: u, filter: fl, limit: limit})
}
func (f *fakeService) Breakdown(_ context.Context, u uuid.UUID, fl review.Filter, by review.GroupBy) ([]db.SpendingBreakdownRow, error) {
	return f.breakdown, f.add(query{name: "Breakdown", user: u, filter: fl, by: by})
}
func (f *fakeService) Compare(_ context.Context, u uuid.UUID, fl review.Filter, earlier review.Period) ([]db.CompareSpendingRow, error) {
	return f.compare, f.add(query{name: "Compare", user: u, filter: fl, earlier: earlier})
}
func (f *fakeService) CompareGroups(_ context.Context, u uuid.UUID, fl review.Filter, earlier review.Period, by review.GroupBy) ([]db.CompareSpendingGroupsRow, error) {
	return f.groups, f.add(query{name: "CompareGroups", user: u, filter: fl, earlier: earlier, by: by})
}
func (f *fakeService) Income(_ context.Context, u uuid.UUID, p review.Period) ([]db.IncomeTotalRow, error) {
	return f.income, f.add(query{name: "Income", user: u, filter: review.Filter{Period: p}})
}
func (f *fakeService) PaymentCategories(context.Context) ([]db.ListCategoriesRow, error) {
	return []db.ListCategoriesRow{
		{Name: "Credit", Description: "Cashback", Type: "credit"},
		{Name: "Food", Description: "Restaurants and hawker centres", Type: "expense"},
		{Name: "Income", Description: "Salary", Type: "income"},
		{Name: "Transfer", Description: "Between own accounts", Type: "transfer"},
		{Name: "Transport", Description: "Rides and trains", Type: "expense"},
	}, nil
}

// newTest is an assistant whose model gives replies, over a service with one total of $15.00.
func newTest(replies ...llm.ChatReply) (*Assistant, *fakeService, *fake.Chatter) {
	service := &fakeService{totals: []db.SpendingTotalRow{{Currency: "SGD", TotalCents: 1500, TxnCount: 3}}}
	chat := &fake.Chatter{Replies: replies}
	return &Assistant{Service: service, Chat: chat, Now: func() time.Time { return testNow }}, service, chat
}

func calls(cs ...llm.ToolCall) llm.ChatReply {
	return llm.ChatReply{ToolCalls: cs, InputTokens: 100, OutputTokens: 10}
}

func call(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: name, Arguments: args}
}

func period(t *testing.T, start, end string) review.Period {
	t.Helper()
	p, err := review.PeriodFromDates(start, end)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ptr(s string) *string { return &s }

func pgText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
