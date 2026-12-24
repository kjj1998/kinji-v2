package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type captured struct {
	Path        string
	Method      string
	ContentType string
	Body        map[string]any
}

func newTestClient(t *testing.T, reply http.HandlerFunc) (*Client, *[]captured) {
	t.Helper()
	var reqs []captured
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := captured{Path: r.URL.Path, Method: r.Method, ContentType: r.Header.Get("Content-Type")}
		if err := json.NewDecoder(r.Body).Decode(&c.Body); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		reqs = append(reqs, c)
		reply(w, r)
	}))
	t.Cleanup(srv.Close)
	return &Client{Token: "test-token", BaseURL: srv.URL, HTTP: srv.Client()}, &reqs
}

func okReply(result string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"ok": true, "result": %s}`, result)
	}
}

func errReply(code int, description string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		body, _ := json.Marshal(map[string]any{"ok": false, "error_code": code, "description": description})
		w.Write(body)
	}
}

func only(t *testing.T, reqs *[]captured) captured {
	t.Helper()
	if len(*reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(*reqs))
	}
	return (*reqs)[0]
}

func TestSendMessage(t *testing.T) {
	t.Run("without markup", func(t *testing.T) {
		c, reqs := newTestClient(t, okReply(`{"message_id": 42, "chat": {"id": 1, "type": "private"}}`))

		id, err := c.SendMessage(t.Context(), userID, "<b>MyActiveSG</b>", nil)
		if err != nil {
			t.Fatalf("SendMessage: %v", err)
		}
		if id != 42 {
			t.Errorf("message ID = %d, want 42", id)
		}

		r := only(t, reqs)
		if r.Method != http.MethodPost || r.Path != "/bottest-token/sendMessage" {
			t.Errorf("request = %s %s, want POST /bottest-token/sendMessage", r.Method, r.Path)
		}
		if r.ContentType != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", r.ContentType)
		}
		if r.Body["chat_id"] != float64(userID) {
			t.Errorf("chat_id = %v, want %d", r.Body["chat_id"], userID)
		}
		if r.Body["text"] != "<b>MyActiveSG</b>" || r.Body["parse_mode"] != "HTML" {
			t.Errorf("text %v, parse_mode %v; want the text as given, HTML", r.Body["text"], r.Body["parse_mode"])
		}
		if lp, _ := r.Body["link_preview_options"].(map[string]any); lp["is_disabled"] != true {
			t.Errorf("link_preview_options = %v, want is_disabled true", r.Body["link_preview_options"])
		}
		if _, ok := r.Body["reply_markup"]; ok {
			t.Errorf("reply_markup = %v, want no key", r.Body["reply_markup"])
		}
	})

	t.Run("with markup", func(t *testing.T) {
		c, reqs := newTestClient(t, okReply(`{"message_id": 43}`))
		markup := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{
			{{Text: "Approve", CallbackData: "a:1"}, {Text: "Change category", CallbackData: "c:1"}},
			{{Text: "Food", CallbackData: "s:1:Food"}},
		}}

		if _, err := c.SendMessage(t.Context(), userID, "card", markup); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}

		got, err := json.Marshal(only(t, reqs).Body["reply_markup"])
		if err != nil {
			t.Fatal(err)
		}
		want := `{"inline_keyboard":[[{"callback_data":"a:1","text":"Approve"},{"callback_data":"c:1","text":"Change category"}],[{"callback_data":"s:1:Food","text":"Food"}]]}`
		if string(got) != want {
			t.Errorf("reply_markup =\n  %s\nwant\n  %s", got, want)
		}
	})
}

func TestAPIError(t *testing.T) {
	t.Run("ok false", func(t *testing.T) {
		c, _ := newTestClient(t, errReply(400, "Bad Request: chat not found"))

		_, err := c.SendMessage(t.Context(), userID, "hi", nil)
		var apiErr *APIError
		if !errors.As(err, &apiErr) {
			t.Fatalf("err = %v, want an *APIError", err)
		}
		want := APIError{Method: "sendMessage", Code: 400, Description: "Bad Request: chat not found"}
		if *apiErr != want {
			t.Errorf("APIError = %+v, want %+v", *apiErr, want)
		}
	})

	t.Run("body not JSON", func(t *testing.T) {
		c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			w.Write([]byte("<html><body>502 Bad Gateway</body></html>"))
		})

		_, err := c.SendMessage(t.Context(), userID, "hi", nil)
		if err == nil {
			t.Fatal("err = nil, want an error")
		}
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			t.Errorf("err = %v, want a plain error, not an *APIError", err)
		}
		if !strings.Contains(err.Error(), "502") {
			t.Errorf("err = %q, want it to mention the HTTP status", err)
		}
		if strings.Contains(err.Error(), "<html>") {
			t.Errorf("err = %q, want the body left out", err)
		}
	})
}

func TestEditMessageText(t *testing.T) {
	t.Run("request", func(t *testing.T) {
		c, reqs := newTestClient(t, okReply(`{"message_id": 8}`))

		if err := c.EditMessageText(t.Context(), userID, 8, "Approved", nil); err != nil {
			t.Fatalf("EditMessageText: %v", err)
		}

		r := only(t, reqs)
		if r.Path != "/bottest-token/editMessageText" {
			t.Errorf("path = %s, want /bottest-token/editMessageText", r.Path)
		}
		if r.Body["chat_id"] != float64(userID) || r.Body["message_id"] != float64(8) {
			t.Errorf("chat_id %v, message_id %v; want %d, 8", r.Body["chat_id"], r.Body["message_id"], userID)
		}
		if r.Body["text"] != "Approved" || r.Body["parse_mode"] != "HTML" {
			t.Errorf("text %v, parse_mode %v; want Approved, HTML", r.Body["text"], r.Body["parse_mode"])
		}
		if _, ok := r.Body["reply_markup"]; ok {
			t.Errorf("reply_markup = %v, want no key", r.Body["reply_markup"])
		}
	})

	t.Run("not modified", func(t *testing.T) {
		c, _ := newTestClient(t, errReply(400, "Bad Request: message is not modified: specified new message content and reply markup are exactly the same as a current content and reply markup of the message"))

		if err := c.EditMessageText(t.Context(), userID, 8, "Approved", nil); err != nil {
			t.Errorf("EditMessageText = %v, want nil", err)
		}
	})

	t.Run("other error", func(t *testing.T) {
		c, _ := newTestClient(t, errReply(400, "Bad Request: message to edit not found"))

		err := c.EditMessageText(t.Context(), userID, 8, "Approved", nil)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Method != "editMessageText" {
			t.Errorf("EditMessageText = %v, want an *APIError for editMessageText", err)
		}
	})
}

func TestAnswerCallbackQuery(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		wantText bool
	}{
		{"with text", "Approved", true},
		{"without text", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, reqs := newTestClient(t, okReply(`true`))

			if err := c.AnswerCallbackQuery(t.Context(), "4382bfdwdsb323b2d9", tc.text); err != nil {
				t.Fatalf("AnswerCallbackQuery: %v", err)
			}

			r := only(t, reqs)
			if r.Path != "/bottest-token/answerCallbackQuery" {
				t.Errorf("path = %s, want /bottest-token/answerCallbackQuery", r.Path)
			}
			if r.Body["callback_query_id"] != "4382bfdwdsb323b2d9" {
				t.Errorf("callback_query_id = %v", r.Body["callback_query_id"])
			}
			text, ok := r.Body["text"]
			if ok != tc.wantText || (ok && text != tc.text) {
				t.Errorf("text = %v (present %v), want %q (present %v)", text, ok, tc.text, tc.wantText)
			}
		})
	}
}

func TestSendChatAction(t *testing.T) {
	c, reqs := newTestClient(t, okReply(`true`))
	if err := c.SendChatAction(t.Context(), 42, "typing"); err != nil {
		t.Fatalf("SendChatAction: %v", err)
	}
	r := only(t, reqs)
	if r.Path != "/bottest-token/sendChatAction" || r.Body["chat_id"] != 42.0 || r.Body["action"] != "typing" {
		t.Errorf("request = %s %v", r.Path, r.Body)
	}
}

func TestTokenNotInErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := &Client{Token: "secret-token", BaseURL: srv.URL, HTTP: srv.Client()}

	_, err := c.SendMessage(t.Context(), userID, "hi", nil)
	if err == nil {
		t.Fatal("err = nil, want a connection error")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("err = %q, contains the token", err)
	}
}

func TestContextCancelled(t *testing.T) {
	c, reqs := newTestClient(t, okReply(`{"message_id": 42}`))
	c.Token = "secret-token"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := c.SendMessage(ctx, userID, "hi", nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if err != nil && strings.Contains(err.Error(), "secret-token") {
		t.Errorf("err = %q, contains the token", err)
	}
	if len(*reqs) != 0 {
		t.Errorf("got %d requests, want none", len(*reqs))
	}
}

const userID int64 = 5000000001 // above 2^32

const textUpdate = `{
  "update_id": 100,
  "message": {
    "message_id": 7,
    "from": {"id": 5000000001, "is_bot": false, "first_name": "Test"},
    "chat": {"id": 5000000001, "type": "private"},
    "date": 1764900000,
    "text": "/review"
  }
}`

const callbackUpdate = `{
  "update_id": 101,
  "callback_query": {
    "id": "4382bfdwdsb323b2d9",
    "from": {"id": 5000000001, "is_bot": false, "first_name": "Test"},
    "message": {
      "message_id": 8,
      "chat": {"id": 5000000001, "type": "private"},
      "date": 1764900005,
      "text": "MyActiveSG · $3.00"
    },
    "chat_instance": "-123456789",
    "data": "a:0b9c3a52-1c1e-4b7e-9d3a-2f0e6c1d4a77"
  }
}`

const editedUpdate = `{
  "update_id": 102,
  "edited_message": {
    "message_id": 7,
    "from": {"id": 5000000001, "is_bot": false, "first_name": "Test"},
    "chat": {"id": 5000000001, "type": "private"},
    "date": 1764900000,
    "edit_date": 1764900010,
    "text": "/spend"
  }
}`

func decode(t *testing.T, body string) Update {
	t.Helper()
	var u Update
	if err := json.Unmarshal([]byte(body), &u); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	return u
}

func TestDecodeUpdate(t *testing.T) {
	t.Run("text message", func(t *testing.T) {
		u := decode(t, textUpdate)
		if u.UpdateID != 100 {
			t.Errorf("UpdateID = %d, want 100", u.UpdateID)
		}
		if u.CallbackQuery != nil {
			t.Errorf("CallbackQuery = %+v, want nil", u.CallbackQuery)
		}
		m := u.Message
		if m == nil {
			t.Fatal("Message = nil")
		}
		if m.MessageID != 7 || m.Text != "/review" {
			t.Errorf("MessageID %d, Text %q; want 7, /review", m.MessageID, m.Text)
		}
		if m.From == nil || m.From.ID != userID {
			t.Errorf("From = %+v, want ID %d", m.From, userID)
		}
		if m.Chat.ID != userID || m.Chat.Type != "private" {
			t.Errorf("Chat = %+v, want ID %d, private", m.Chat, userID)
		}
	})

	t.Run("button tap", func(t *testing.T) {
		u := decode(t, callbackUpdate)
		if u.Message != nil {
			t.Errorf("Message = %+v, want nil", u.Message)
		}
		cq := u.CallbackQuery
		if cq == nil {
			t.Fatal("CallbackQuery = nil")
		}
		if cq.ID != "4382bfdwdsb323b2d9" {
			t.Errorf("ID = %q", cq.ID)
		}
		if cq.From.ID != userID {
			t.Errorf("From.ID = %d, want %d", cq.From.ID, userID)
		}
		if cq.Data != "a:0b9c3a52-1c1e-4b7e-9d3a-2f0e6c1d4a77" {
			t.Errorf("Data = %q", cq.Data)
		}
		if cq.Message == nil {
			t.Fatal("CallbackQuery.Message = nil")
		}
		if cq.Message.MessageID != 8 || cq.Message.Chat.ID != userID {
			t.Errorf("Message.MessageID %d, Chat.ID %d; want 8, %d",
				cq.Message.MessageID, cq.Message.Chat.ID, userID)
		}
		if cq.Message.From != nil {
			t.Errorf("Message.From = %+v, want nil (not in the payload)", cq.Message.From)
		}
	})

	t.Run("unhandled update", func(t *testing.T) {
		u := decode(t, editedUpdate)
		if u.UpdateID != 102 {
			t.Errorf("UpdateID = %d, want 102", u.UpdateID)
		}
		if u.Message != nil || u.CallbackQuery != nil {
			t.Errorf("Message %+v, CallbackQuery %+v; want both nil", u.Message, u.CallbackQuery)
		}
	})
}
