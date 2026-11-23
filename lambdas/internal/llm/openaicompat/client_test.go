package openaicompat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

// testAPIKey is a fake key. Tests check it reaches the Authorization header, and that it
// never appears in an error.
const testAPIKey = "test-key"

// secretMarker goes in every fake provider reply. No error may contain it: errors end up in
// capture_events.last_error and the logs.
const secretMarker = "SECRET-BODY"

// validContent is a reply the strict schema allows: all ten fields, card null.
const validContent = `{
	"kind": "purchase",
	"direction": "outflow",
	"amount": "93.46",
	"currency": "SGD",
	"card": null,
	"date": "2026-11-12",
	"merchant_raw": "SHOPEE SG MP",
	"merchant": "Shopee",
	"category": "Shopping",
	"confidence": 0.9
}`

// testInput is one event, as the handler would pass it.
var testInput = llm.Input{
	Source:     "bank_sms",
	Payload:    `{"text":"A transaction of SGD 93.46 was made with your card ending 1234 at SHOPEE SG MP on 12/11/26."}`,
	ReceivedAt: time.Date(2026, 11, 12, 4, 34, 56, 0, time.UTC),
	Categories: []llm.Category{
		{Name: "Food", Description: "Meals, groceries, drinks", Type: "expense"},
		{Name: "Shopping", Description: "Online and retail purchases", Type: "expense"},
	},
}

// newTestClient starts a fake provider that answers every request with handler, and
// returns a Client pointed at it.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	cfg := Config{
		BaseURL:    srv.URL + "/",
		Model:      "test-model",
		APIKey:     testAPIKey,
		MaxRetries: 0,
	}

	client, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	return client
}

// chatReply builds a Chat Completions response body with one choice. content is the model's
// JSON, which the body carries as a string, so it must be escaped: building the body as a Go
// value and marshalling it does that, where concatenating strings would not.
func chatReply(t *testing.T, content, finishReason string) string {
	t.Helper()

	resp := map[string]any{
		"id":      "123",
		"object":  "chat.completion",
		"created": 0,
		"model":   "test-model",
		"choices": []map[string]any{
			{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": content},
				"finish_reason": finishReason,
			},
		},
	}

	res, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("error marshalling: %v", err)
	}

	return string(res)
}

// New must fail at cold start when a required value is missing.
func TestNewRejectsMissingConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "missing BaseURL",
			cfg: Config{
				Model:      "test-model",
				APIKey:     testAPIKey,
				MaxRetries: 0,
			},
		},
		{
			name: "missing Model",
			cfg: Config{
				BaseURL:    "test-url",
				APIKey:     testAPIKey,
				MaxRetries: 0,
			},
		},
		{
			name: "missing APIKey",
			cfg: Config{
				BaseURL:    "test-url",
				Model:      "test-model",
				MaxRetries: 0,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, err := New(tc.cfg)

			if client != nil {
				t.Errorf("client is not nil, expected a nil client")
			}

			if err == nil {
				t.Errorf("err is nil, expected non-nil")
			}
		})
	}
}

// The request must carry the strict schema and the two prompts, and nothing a provider
// might reject.
func TestExtractRequestShape(t *testing.T) {
	var (
		gotPath string
		gotAuth string
		gotBody map[string]any
	)

	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			// Errorf, not Fatalf: the handler runs on the server's goroutine.
			t.Errorf("decode request body: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, chatReply(t, validContent, "stop"))
	})

	if _, err := client.Extract(context.Background(), testInput); err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if want := "/chat/completions"; gotPath != want {
		t.Errorf("path = %q, want %q", gotPath, want)
	}
	// Compared, never printed: a failure message must not show the key.
	if gotAuth != "Bearer "+testAPIKey {
		t.Errorf("Authorization header does not carry the configured API key")
	}
	if got := gotBody["model"]; got != "test-model" {
		t.Errorf("model = %v, want test-model", got)
	}

	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 2 {
		t.Fatalf("messages = %v, want 2 entries", gotBody["messages"])
	}
	wantMessages := []struct{ role, content string }{
		{"system", llm.SystemPrompt(testInput.Categories)},
		{"user", llm.UserMessage(testInput)},
	}
	for i, want := range wantMessages {
		m, ok := messages[i].(map[string]any)
		if !ok {
			t.Fatalf("messages[%d] is %T, want an object", i, messages[i])
		}
		if m["role"] != want.role {
			t.Errorf("messages[%d].role = %v, want %q", i, m["role"], want.role)
		}
		if m["content"] != want.content {
			t.Errorf("messages[%d].content does not match the %s prompt", i, want.role)
		}
	}

	format, ok := gotBody["response_format"].(map[string]any)
	if !ok {
		t.Fatalf("response_format = %v, want an object", gotBody["response_format"])
	}
	if format["type"] != "json_schema" {
		t.Errorf("response_format.type = %v, want json_schema", format["type"])
	}
	schema, ok := format["json_schema"].(map[string]any)
	if !ok {
		t.Fatalf("response_format.json_schema = %v, want an object", format["json_schema"])
	}
	if schema["name"] != "extraction" {
		t.Errorf("json_schema.name = %v, want extraction", schema["name"])
	}
	if schema["strict"] != true {
		t.Errorf("json_schema.strict = %v, want true", schema["strict"])
	}
	if _, ok := schema["schema"].(map[string]any); !ok {
		t.Errorf("json_schema.schema = %v, want an object", schema["schema"])
	}

	// JSON numbers decode as float64 into map[string]any.
	if got := gotBody["max_completion_tokens"]; got != float64(defaultMaxTokens) {
		t.Errorf("max_completion_tokens = %v, want %d", got, defaultMaxTokens)
	}

	for _, key := range []string{"temperature", "top_p", "reasoning_effort"} {
		if _, ok := gotBody[key]; ok {
			t.Errorf("request sets %q; some providers reject it", key)
		}
	}
}

// A well-formed reply decodes into Extraction, nulls as nil pointers.
func TestExtractDecodesReply(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, chatReply(t, validContent, "stop"))
	})

	got, err := client.Extract(context.Background(), testInput)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	strs := []struct{ field, got, want string }{
		{"Kind", got.Kind, llm.KindPurchase},
		{"Direction", got.Direction, llm.DirectionOutflow},
		{"Amount", got.Amount, "93.46"},
		{"Currency", got.Currency, "SGD"},
	}
	for _, s := range strs {
		if s.got != s.want {
			t.Errorf("%s = %q, want %q", s.field, s.got, s.want)
		}
	}

	ptrs := []struct {
		field string
		got   *string
		want  string
	}{
		{"Date", got.Date, "2026-11-12"},
		{"MerchantRaw", got.MerchantRaw, "SHOPEE SG MP"},
		{"Merchant", got.Merchant, "Shopee"},
		{"Category", got.Category, "Shopping"},
	}
	for _, p := range ptrs {
		if p.got == nil {
			t.Errorf("%s = nil, want %q", p.field, p.want)
		} else if *p.got != p.want {
			t.Errorf("%s = %q, want %q", p.field, *p.got, p.want)
		}
	}

	if got.Card != nil {
		t.Errorf("Card = %q, want nil (null in the reply)", *got.Card)
	}
	if got.Confidence != 0.9 {
		t.Errorf("Confidence = %v, want 0.9", got.Confidence)
	}
}

// Every bad reply must fail with an error that names the problem and leaks nothing.
func TestExtractErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int    // HTTP status the fake provider returns
		body    string // response body
		wantErr string // substring the error must contain
	}{
		{
			name:    "no choices",
			status:  http.StatusOK,
			body:    `{"id":"123","object":"chat.completion","created":0,"model":"test-model","choices":[]}`,
			wantErr: "no choices",
		},
		{
			name:    "cut off",
			status:  http.StatusOK,
			body:    chatReply(t, `{"kind": "purchase", "merchant_raw": "`+secretMarker, "length"),
			wantErr: "cut off",
		},
		{
			// chatReply has no refusal field, and the body has nothing to escape, so it's
			// written out in full.
			name:   "refusal",
			status: http.StatusOK,
			body: `{"id":"123","object":"chat.completion","created":0,"model":"test-model","choices":[` +
				`{"index":0,"message":{"role":"assistant","content":"","refusal":"` + secretMarker + `"},` +
				`"finish_reason":"stop"}]}`,
			wantErr: "refused",
		},
		{
			name:    "empty content",
			status:  http.StatusOK,
			body:    chatReply(t, "", "stop"),
			wantErr: "empty reply",
		},
		{
			name:    "bad JSON",
			status:  http.StatusOK,
			body:    chatReply(t, "not json "+secretMarker, "stop"),
			wantErr: "decode reply",
		},
		{
			// The marker is the extra key's value, not its name: decoder errors name the
			// unknown field, but never its value.
			name:    "unknown field",
			status:  http.StatusOK,
			body:    chatReply(t, strings.TrimSuffix(validContent, "}")+`, "extra": "`+secretMarker+`"}`, "stop"),
			wantErr: "decode reply",
		},
		{
			name:    "provider error",
			status:  http.StatusBadRequest,
			body:    `{"error":{"message":"` + secretMarker + `","type":"invalid_request_error"}}`,
			wantErr: "status 400",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, tc.status, tc.body)
			})

			_, err := client.Extract(context.Background(), testInput)
			if err == nil {
				t.Fatalf("Extract returned no error, want one containing %q", tc.wantErr)
			}

			msg := err.Error()
			if !strings.Contains(msg, tc.wantErr) {
				t.Errorf("error = %q, want it to contain %q", msg, tc.wantErr)
			}

			// Not printed in full when it fails: the error might hold the very thing that leaked.
			leaks := []struct{ what, s string }{
				{"the API key", testAPIKey},
				{"the payload", testInput.Payload},
				{"the provider's reply", secretMarker},
			}
			for _, l := range leaks {
				if strings.Contains(msg, l.s) {
					t.Errorf("error contains %s", l.what)
				}
			}
		})
	}
}

// writeJSON answers a request the way a provider would. The header must be set before
// WriteHeader, or it's ignored.
func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}
