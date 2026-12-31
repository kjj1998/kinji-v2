package dbtest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/fake"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// chatStore is review.Store on the chat role, as in cmd/chat.
type chatStore struct{ *db.Queries }

func (chatStore) InTx(context.Context, func(review.TxQueries) error) error {
	return errors.New("chat only reads")
}

// Every search the assistant can make, and a typed payment, with only the chat role's permissions.
func TestChatReads(t *testing.T) {
	e := newEnv(t)
	e.seed(
		txn{merchant: "Toast Box", cents: 1250}, txn{merchant: "Koufu", cents: 680, at: inNov},
		txn{merchant: "Acme", category: "Income", cents: -520000},
		txn{user: e.other, merchant: "Secret Shop", cents: 1250},
	)
	e.exec(`INSERT INTO merchant_aliases (user_id, raw_name, merchant, category, origin) VALUES ($1, 'KOPI RUN', 'Kopi run', 'Groceries', 'user')`, e.me)

	dates := `"start_date":"2026-12-01","end_date":"2026-12-31"`
	tool := func(id, name, args string) llm.ToolCall { return llm.ToolCall{ID: id, Name: name, Arguments: args} }
	chat := &fake.Chatter{Replies: []llm.ChatReply{
		{ToolCalls: []llm.ToolCall{
			tool("1", "spending_total", `{`+dates+`,"merchant":"toast"}`),
			tool("2", "list_transactions", `{`+dates+`,"order":"newest"}`),
			tool("3", "list_transactions", `{`+dates+`,"order":"highest"}`),
			tool("4", "spending_breakdown", `{`+dates+`,"by":"merchant"}`),
			tool("5", "compare_spending", `{`+dates+`,"earlier_start_date":"2026-11-01","earlier_end_date":"2026-11-30","by":"category"}`),
			tool("6", "income_total", `{`+dates+`}`),
			tool("7", "add_payment", `{"amount":"12.50","merchant":"Kopi run","date":"2026-12-10","category":"Food"}`),
		}},
		{ToolCalls: []llm.ToolCall{tool("8", "reply", `{"text":"","show":[1,2,3,4,5,6]}`)}},
	}}
	service := &review.Service{Store: chatStore{db.New(pool(t, os.Getenv("TEST_CHAT_URL")))}}
	a := &assistant.Assistant{Service: service, Chat: chat, Now: func() time.Time { return inDec.Add(24 * time.Hour) }}
	got, err := a.Answer(t.Context(), e.me, assistant.Question{Text: "everything, and kopi run 12.50"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Show) != 6 || len(got.Payments) != 1 {
		t.Fatalf("%d results, %d payments, tools %v", len(got.Show), len(got.Payments), got.Stats.Tools)
	}
	if shown, _ := json.Marshal(got.Show); strings.Contains(string(shown), "Secret Shop") {
		t.Error("another user's payment is in the answer")
	}

	p, matches, count, err := service.CheckPayment(t.Context(), e.me, got.Payments[0].Payment)
	if err != nil {
		t.Fatal(err)
	}
	if p.Category == nil || *p.Category != "Groceries" {
		t.Errorf("category = %v, want the remembered one", p.Category)
	}
	if count != 1 || len(matches) != 1 || matches[0].Merchant.String != "Toast Box" {
		t.Errorf("similar = %+v (%d)", matches, count)
	}
}

func TestChatCannotWriteOrReadMore(t *testing.T) {
	e := newEnv(t)
	e.seed(txn{merchant: "Toast Box", cents: 1250})
	chat := pool(t, os.Getenv("TEST_CHAT_URL"))

	for _, sql := range []string{
		`INSERT INTO transactions (user_id, occurred_at, amount_cents, currency, direction) VALUES (gen_random_uuid(), now(), 1, 'SGD', 'outflow')`,
		`UPDATE transactions SET merchant = 'x'`,
		`DELETE FROM transactions`,
		`UPDATE categories SET description = 'x'`,
		`INSERT INTO merchant_aliases (user_id, raw_name) VALUES (gen_random_uuid(), 'x')`,
		`DELETE FROM merchant_aliases`,
		`SELECT notes FROM transactions`,
		`SELECT card FROM transactions`,
		`CREATE TABLE chat_was_here (id int)`,
	} {
		if _, err := chat.Exec(t.Context(), sql); !denied(err) {
			t.Errorf("%s: %v", sql, err)
		}
	}

	// It can read three tables, whatever is added later.
	rows, err := chat.Query(t.Context(), `SELECT c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'v', 'm', 'p') AND has_any_column_privilege(c.oid, 'SELECT') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if want := []string{"categories", "merchant_aliases", "transactions"}; !slices.Equal(tables, want) {
		t.Errorf("readable tables = %v, want %v", tables, want)
	}
}
