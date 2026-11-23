// Package openaicompat implements llm.Extractor against any OpenAI-compatible Chat Completions
// endpoint (Anthropic's compatibility layer, OpenAI, Gemini, a self-hosted model), using the
// official openai-go SDK. Switching provider or model is a Config change. No SDK type leaves
// this package.
package openaicompat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
)

// Defaults used when the Config leaves a field at zero.
const (
	// Room for the reply plus any thinking the model does by default (counted, not returned).
	defaultMaxTokens = 2048

	// Per request, well inside the enrich Lambda's 60 s timeout.
	defaultTimeout = 20 * time.Second
)

// Config is filled by cmd/enrich from env vars and SSM.
type Config struct {
	// BaseURL is the endpoint root ending in "/", e.g. https://api.anthropic.com/v1/
	// (LLM_BASE_URL). The SDK appends "chat/completions".
	BaseURL string

	// Model is the provider's model ID, e.g. claude-haiku-5-5 (LLM_MODEL).
	Model string

	// APIKey is read from SSM by cmd/enrich (LLM_API_KEY_PARAM names the parameter), never
	// from an env var. Never logged.
	APIKey string

	// Timeout is per request; defaults to defaultTimeout when zero.
	Timeout time.Duration

	// MaxRetries is the SDK's own retry count. Keep it low (0 or 1): SQS retries the
	// message too, and stacked retries can outlast the Lambda timeout.
	MaxRetries int

	// MaxTokens caps the reply (max_completion_tokens); defaults to defaultMaxTokens when zero.
	MaxTokens int64
}

// Client is an llm.Extractor backed by an OpenAI-compatible endpoint.
type Client struct {
	api       openai.Client
	model     string
	maxTokens int64
}

var _ llm.Extractor = (*Client)(nil)

// New checks cfg and builds a Client. A missing value fails here, at cold start, rather
// than on the first message.
func New(cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		return nil, errors.New("openaicompat: base URL is not set")
	}
	if cfg.Model == "" {
		return nil, errors.New("openaicompat: model is not set")
	}
	if cfg.APIKey == "" {
		return nil, errors.New("openaicompat: API key is not set")
	}
	if cfg.MaxTokens == 0 {
		cfg.MaxTokens = defaultMaxTokens
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = defaultTimeout
	}

	api := openai.NewClient(
		option.WithBaseURL(cfg.BaseURL),
		option.WithAPIKey(cfg.APIKey),
		option.WithMaxRetries(cfg.MaxRetries),
		option.WithRequestTimeout(cfg.Timeout),
	)

	return &Client{api: api, model: cfg.Model, maxTokens: cfg.MaxTokens}, nil
}

// Extract sends one event to the model with the strict output schema and decodes the reply.
// Errors never contain the prompt, the payload, the reply or the provider's response body:
// they end up in capture_events.last_error and the logs.
//
// No temperature, top_p, tool_choice or reasoning_effort is sent: providers default them,
// and some (Claude through the compatibility layer) reject them.
func (c *Client) Extract(ctx context.Context, in llm.Input) (llm.Extraction, error) {
	request := openai.ChatCompletionNewParams{
		Model: openai.ChatModel(c.model),
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(llm.SystemPrompt(in.Categories)),
			openai.UserMessage(llm.UserMessage(in)),
		},
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "extraction",
					Strict: openai.Bool(true),
					Schema: llm.Schema(in.Categories),
				},
			},
		},
		MaxCompletionTokens: openai.Int(c.maxTokens),
	}

	resp, err := c.api.Chat.Completions.New(ctx, request)
	if err != nil {
		if apiErr, ok := errors.AsType[*openai.Error](err); ok {
			// Status only: apiErr.Error() includes the provider's response body.
			return llm.Extraction{}, fmt.Errorf("openaicompat: status %d", apiErr.StatusCode)
		}
		// Transport errors (timeout, DNS, cancelled ctx) hold no response text.
		return llm.Extraction{}, fmt.Errorf("openaicompat: %w", err)
	}

	if len(resp.Choices) == 0 {
		return llm.Extraction{}, errors.New("openaicompat: no choices in reply")
	}
	choice := resp.Choices[0]

	if choice.FinishReason == "length" {
		return llm.Extraction{}, errors.New("openaicompat: reply cut off at max tokens")
	}
	// OpenAI-native endpoints report refusals in their own field.
	if choice.Message.Refusal != "" {
		return llm.Extraction{}, errors.New("openaicompat: model refused")
	}
	if choice.Message.Content == "" {
		return llm.Extraction{}, errors.New("openaicompat: empty reply")
	}

	var extraction llm.Extraction
	dec := json.NewDecoder(strings.NewReader(choice.Message.Content))
	// Strict mode should prevent extra fields; this catches a provider that doesn't enforce it.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&extraction); err != nil {
		// Decoder errors name a field or character, never the reply text.
		return llm.Extraction{}, fmt.Errorf("openaicompat: decode reply: %w", err)
	}

	return extraction, nil
}
