package openaicompat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
)

const (
	questionMarker = "SECRET-QUESTION"
	resultMarker   = "SECRET-RESULT"
)

var chatRequest = llm.ChatRequest{
	System: "the instructions",
	Messages: []llm.Message{
		{Role: llm.RoleUser, Text: questionMarker},
		{Role: llm.RoleAssistant, Text: "Let me look.", ToolCalls: []llm.ToolCall{
			{ID: "call_1", Name: "spending_total", Arguments: `{"category":"Food"}`},
			{ID: "call_2", Name: "income_total", Arguments: ""},
			{ID: "call_3", Name: "income_total", Arguments: "{bad"},
		}},
		{Role: llm.RoleTool, ToolCallID: "call_1", Text: resultMarker},
		{Role: llm.RoleTool, ToolCallID: "call_2", Text: "nothing"},
	},
	Tools: []llm.Tool{{
		Name: "spending_total", Description: "Total spending.",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"category": map[string]any{"type": "string"}}},
	}},
}

// jsonValue decodes s so it can be compared with a decoded request body.
func jsonValue(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestChatRequestShape(t *testing.T) {
	var body map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		writeJSON(w, http.StatusOK, chatReply(t, "hi", "stop"))
	})
	if _, err := client.Chat(t.Context(), chatRequest); err != nil {
		t.Fatalf("Chat: %v", err)
	}

	want := jsonValue(t, `{
		"model": "test-model",
		"max_completion_tokens": 2048,
		"messages": [
			{"role": "system", "content": "the instructions"},
			{"role": "user", "content": "SECRET-QUESTION"},
			{"role": "assistant", "content": "Let me look.", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "spending_total", "arguments": "{\"category\":\"Food\"}"}},
				{"id": "call_2", "type": "function", "function": {"name": "income_total", "arguments": "{}"}},
				{"id": "call_3", "type": "function", "function": {"name": "income_total", "arguments": "{}"}}
			]},
			{"role": "tool", "tool_call_id": "call_1", "content": "SECRET-RESULT"},
			{"role": "tool", "tool_call_id": "call_2", "content": "nothing"}
		],
		"tools": [{"type": "function", "function": {
			"name": "spending_total", "description": "Total spending.",
			"parameters": {"type": "object", "properties": {"category": {"type": "string"}}}
		}}]
	}`)
	if !reflect.DeepEqual(any(body), want) {
		got, _ := json.MarshalIndent(body, "", "  ")
		t.Errorf("request body = %s", got)
	}
}

// An assistant message that only called tools has no content; an empty string would be rejected.
func TestChatOmitsEmptyContent(t *testing.T) {
	var body struct{ Messages []map[string]any }
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		writeJSON(w, http.StatusOK, chatReply(t, "hi", "stop"))
	})
	_, err := client.Chat(t.Context(), llm.ChatRequest{System: "s", Messages: []llm.Message{
		{Role: llm.RoleUser, Text: "q"},
		{Role: llm.RoleAssistant, Text: "\n\n", ToolCalls: []llm.ToolCall{{ID: "1", Name: "a", Arguments: "null"}}},
		{Role: llm.RoleTool, ToolCallID: "1", Text: "r"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(body.Messages[2]["tool_calls"]); !strings.Contains(got, "arguments:{}") {
		t.Errorf("tool calls = %s, want arguments that aren't an object sent as {}", got)
	}
	if _, ok := body.Messages[2]["content"]; ok {
		t.Errorf("assistant message = %v, want no content", body.Messages[2])
	}
}

func TestChatUnknownRole(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("request sent") })
	if _, err := client.Chat(t.Context(), llm.ChatRequest{Messages: []llm.Message{{Role: "system", Text: "x"}}}); err == nil {
		t.Error("no error for an unknown role")
	}
}

// toolReply is a response body with the given message and token counts of 120 in, 30 out.
func toolReply(message, finishReason string) string {
	return `{"id":"1","object":"chat.completion","created":0,"model":"m","choices":[{"index":0,"finish_reason":"` +
		finishReason + `","message":` + message + `}],"usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150}}`
}

func TestChatDecodesReply(t *testing.T) {
	const call1 = `{"id":"call_1","type":"function","function":{"name":"spending_total","arguments":"{\"a\":1}"}}`
	const call2 = `{"id":"call_2","type":"function","function":{"name":"income_total","arguments":"{}"}}`
	total := llm.ToolCall{ID: "call_1", Name: "spending_total", Arguments: `{"a":1}`}
	income := llm.ToolCall{ID: "call_2", Name: "income_total", Arguments: "{}"}

	tests := []struct {
		name, message, finish string
		want                  llm.ChatReply
	}{
		{"text", `{"role":"assistant","content":"Hello."}`, "stop", llm.ChatReply{Text: "Hello."}},
		{"one call", `{"role":"assistant","content":null,"tool_calls":[` + call1 + `]}`, "tool_calls",
			llm.ChatReply{ToolCalls: []llm.ToolCall{total}}},
		{"two calls", `{"role":"assistant","tool_calls":[` + call1 + `,` + call2 + `]}`, "tool_calls",
			llm.ChatReply{ToolCalls: []llm.ToolCall{total, income}}},
		{"text and a call", `{"role":"assistant","content":"Looking.","tool_calls":[` + call1 + `]}`, "tool_calls",
			llm.ChatReply{Text: "Looking.", ToolCalls: []llm.ToolCall{total}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, http.StatusOK, toolReply(tc.message, tc.finish))
			})
			tc.want.InputTokens, tc.want.OutputTokens = 120, 30
			got, err := client.Chat(t.Context(), chatRequest)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Chat = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestChatErrors(t *testing.T) {
	providerError := `{"error":{"message":"` + secretMarker + `","type":"x"}}`
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{"bad key", http.StatusUnauthorized, providerError, "status 401"},
		{"rate limited", http.StatusTooManyRequests, providerError, "status 429"},
		{"provider down", http.StatusInternalServerError, providerError, "status 500"},
		{"no choices", http.StatusOK, `{"id":"1","object":"chat.completion","created":0,"model":"m","choices":[]}`, "no choices"},
		{"cut off", http.StatusOK, toolReply(`{"role":"assistant","content":"`+secretMarker+`"}`, "length"), "cut off"},
		{"refused", http.StatusOK, toolReply(`{"role":"assistant","content":"","refusal":"`+secretMarker+`"}`, "stop"), "refused"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, tc.status, tc.body) })
			_, err := client.Chat(t.Context(), chatRequest)
			checkChatError(t, err, tc.wantErr)
		})
	}

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
		}))
		t.Cleanup(srv.Close)
		slow, err := New(Config{BaseURL: srv.URL + "/", Model: "m", APIKey: testAPIKey, Timeout: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		_, err = slow.Chat(t.Context(), chatRequest)
		checkChatError(t, err, "deadline")
	})
}

func checkChatError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to contain %q", err, want)
	}
	for _, secret := range []string{testAPIKey, secretMarker, questionMarker, resultMarker} {
		if strings.Contains(err.Error(), secret) {
			t.Error("the error contains a key, a question, a result or the provider's reply")
		}
	}
}
