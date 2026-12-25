// Package telegram is a minimal Telegram Bot API client: the webhook update types the bot
// reads, and the methods it calls.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Update is the JSON body Telegram POSTs to the bot's webhook each time something happens in
// the chat.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

// Message is a chat message: a typed command, or the card a button belongs to.
type Message struct {
	MessageID int64  `json:"message_id"`
	From      *User  `json:"from"`
	Date      int64  `json:"date"` // when it was sent, in Unix seconds
	Chat      Chat   `json:"chat"`
	Text      string `json:"text"`
}

// User is a Telegram account; ID is how the bot recognizes you.
type User struct {
	ID int64 `json:"id"`
}

// Chat is the conversation a message belongs to.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// CallbackQuery is what Telegram sends when an inline button on one of the bot's messages is
// tapped.
type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

// InlineKeyboardMarkup is the grid of buttons under a message: rows of buttons.
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

// InlineKeyboardButton is one button; CallbackData comes back as CallbackQuery.Data when tapped.
type InlineKeyboardButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

// Client is the information that the bot sends to Telegram
type Client struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
}

// New returns a Client for the real Bot API with a 10s per-request timeout.
func New(token string) *Client {
	return &Client{
		Token:   token,
		BaseURL: "https://api.telegram.org",
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

type envelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
}

type APIError struct {
	Method      string
	Code        int
	Description string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

// call is the function that calls the Telegram API endpoint for every Bot API method
func (c *Client) call(ctx context.Context, method string, req, result any) error {
	reqBody, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("telegram %s: marshal: %w", method, err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/bot"+c.Token+"/"+method, bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("telegram %s: build request: %w", method, err)
	}
	request.Header.Set("Content-Type", "application/json")

	res, err := c.HTTP.Do(request)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			err = urlErr.Err
		}
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20)) // 1 MiB
	if err != nil {
		return fmt.Errorf("telegram %s: read response: %w", method, err)
	}

	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("telegram %s: HTTP %d, response not JSON", method, res.StatusCode)
	}

	if !env.OK {
		return &APIError{Method: method, Code: env.ErrorCode, Description: env.Description}
	}

	if result != nil {
		if err := json.Unmarshal(env.Result, result); err != nil {
			return fmt.Errorf("telegram %s: decode result: %w", method, err)
		}
	}

	return nil
}

type sendMessageRequest struct {
	ChatID             int64                 `json:"chat_id"`
	Text               string                `json:"text"`
	ParseMode          string                `json:"parse_mode"`
	ReplyMarkup        *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
	LinkPreviewOptions linkPreviewOptions    `json:"link_preview_options"`
}

type linkPreviewOptions struct {
	IsDisabled bool `json:"is_disabled"`
}

func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, markup *InlineKeyboardMarkup) (int64, error) {
	request := sendMessageRequest{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   "HTML",
		ReplyMarkup: markup,
		LinkPreviewOptions: linkPreviewOptions{
			IsDisabled: true,
		},
	}

	var msg Message
	err := c.call(ctx, "sendMessage", request, &msg)
	if err != nil {
		return 0, err
	}

	return msg.MessageID, nil
}

type editMessageRequest struct {
	ChatID             int64                 `json:"chat_id"`
	MessageID          int64                 `json:"message_id"`
	Text               string                `json:"text"`
	ParseMode          string                `json:"parse_mode"`
	ReplyMarkup        *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
	LinkPreviewOptions linkPreviewOptions    `json:"link_preview_options"`
}

func (c *Client) EditMessageText(ctx context.Context, chatID int64, messageID int64, text string, markup *InlineKeyboardMarkup) error {
	request := editMessageRequest{
		ChatID:      chatID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   "HTML",
		ReplyMarkup: markup,
		LinkPreviewOptions: linkPreviewOptions{
			IsDisabled: true,
		},
	}

	err := c.call(ctx, "editMessageText", request, nil)

	var apiErr *APIError
	if errors.As(err, &apiErr) && strings.Contains(apiErr.Description, "message is not modified") {
		return nil
	}
	return err
}

type answerCallbackQueryRequest struct {
	CallbackQueryID string `json:"callback_query_id"`
	Text            string `json:"text,omitempty"`
}

func (c *Client) AnswerCallbackQuery(ctx context.Context, callbackQueryID, text string) error {
	request := answerCallbackQueryRequest{
		CallbackQueryID: callbackQueryID,
		Text:            text,
	}

	return c.call(ctx, "answerCallbackQuery", request, nil)
}

type sendChatActionRequest struct {
	ChatID int64  `json:"chat_id"`
	Action string `json:"action"`
}

// SendChatAction shows a status such as "typing" in the chat, for 5 seconds or until the bot's next
// message.
func (c *Client) SendChatAction(ctx context.Context, chatID int64, action string) error {
	return c.call(ctx, "sendChatAction", sendChatActionRequest{ChatID: chatID, Action: action}, nil)
}
