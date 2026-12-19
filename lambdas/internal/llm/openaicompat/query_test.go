package openaicompat

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

// testQuery is one question, as the bot would pass it. The text is a marker: no error may
// contain it.
var testQuery = llm.QueryInput{
	Text:  "SECRET-QUESTION how much on food last month",
	Today: time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC),
	Categories: []llm.Category{
		{Name: "Food", Description: "Meals, groceries, drinks", Type: "expense"},
		{Name: "Shopping", Description: "Online and retail purchases", Type: "expense"},
	},
}

const validQueryContent = `{
	"intent": "top",
	"start_date": "2026-11-01",
	"end_date": "2026-11-30",
	"category": "Food",
	"merchant": null,
	"order": "lowest",
	"limit": 3
}`

func TestParseQueryRequestShape(t *testing.T) {
	var gotBody map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, chatReply(t, validQueryContent, "stop"))
	})

	if _, err := client.ParseQuery(context.Background(), testQuery); err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}

	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v, want 2 entries", gotBody["messages"])
	}
	wantMessages := []struct{ role, content string }{
		{"system", llm.QuerySystemPrompt(testQuery.Categories, testQuery.Today)},
		{"user", llm.QueryUserMessage(testQuery.Text)},
	}
	for i, want := range wantMessages {
		m, _ := messages[i].(map[string]any)
		if m["role"] != want.role {
			t.Errorf("messages[%d].role = %v, want %q", i, m["role"], want.role)
		}
		if m["content"] != want.content {
			t.Errorf("messages[%d].content does not match the query %s prompt", i, want.role)
		}
	}

	format, _ := gotBody["response_format"].(map[string]any)
	schema, ok := format["json_schema"].(map[string]any)
	if !ok {
		t.Fatalf("response_format.json_schema = %v, want an object", format["json_schema"])
	}
	if schema["name"] != "query_spec" {
		t.Errorf("json_schema.name = %v, want query_spec", schema["name"])
	}
	if schema["strict"] != true {
		t.Errorf("json_schema.strict = %v, want true", schema["strict"])
	}
	body, _ := schema["schema"].(map[string]any)
	props, _ := body["properties"].(map[string]any)
	if _, ok := props["intent"]; !ok {
		t.Errorf("json_schema.schema is not the query schema (no intent property)")
	}
}

func TestParseQueryDecodesReply(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, chatReply(t, validQueryContent, "stop"))
	})

	got, err := client.ParseQuery(context.Background(), testQuery)
	if err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}

	if got.Intent != llm.IntentTop {
		t.Errorf("Intent = %q, want top", got.Intent)
	}
	strs := []struct {
		field string
		got   *string
		want  string
	}{
		{"StartDate", got.StartDate, "2026-11-01"},
		{"EndDate", got.EndDate, "2026-11-30"},
		{"Category", got.Category, "Food"},
		{"Order", got.Order, llm.OrderLowest},
	}
	for _, s := range strs {
		if s.got == nil || *s.got != s.want {
			t.Errorf("%s = %v, want %q", s.field, s.got, s.want)
		}
	}
	if got.Merchant != nil {
		t.Errorf("Merchant = %q, want nil (null in the reply)", *got.Merchant)
	}
	if got.Limit == nil || *got.Limit != 3 {
		t.Errorf("Limit = %v, want 3", got.Limit)
	}
}

func TestParseQueryErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{
			name:    "provider error",
			status:  http.StatusInternalServerError,
			body:    `{"error":{"message":"` + secretMarker + `","type":"server_error"}}`,
			wantErr: "status 500",
		},
		{
			name:    "unknown field",
			status:  http.StatusOK,
			body:    chatReply(t, strings.TrimSuffix(validQueryContent, "}")+`, "sql": "`+secretMarker+`"}`, "stop"),
			wantErr: "decode reply",
		},
		{
			name:    "limit not a number",
			status:  http.StatusOK,
			body:    chatReply(t, strings.Replace(validQueryContent, `"limit": 3`, `"limit": "`+secretMarker+`"`, 1), "stop"),
			wantErr: "decode reply",
		},
		{
			name:    "cut off",
			status:  http.StatusOK,
			body:    chatReply(t, `{"intent": "top", "merchant": "`+secretMarker, "length"),
			wantErr: "cut off",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, tc.status, tc.body)
			})

			_, err := client.ParseQuery(context.Background(), testQuery)
			if err == nil {
				t.Fatalf("ParseQuery returned no error, want one containing %q", tc.wantErr)
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", msg, tc.wantErr)
			}
			for _, l := range []struct{ what, s string }{
				{"the API key", testAPIKey},
				{"the question", testQuery.Text},
				{"the provider's reply", secretMarker},
			} {
				if strings.Contains(msg, l.s) {
					t.Errorf("error contains %s", l.what)
				}
			}
		})
	}
}
