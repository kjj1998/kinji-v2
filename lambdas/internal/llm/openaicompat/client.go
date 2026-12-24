// Package openaicompat implements llm.Extractor and llm.Chatter against any OpenAI-compatible
// Chat Completions endpoint (Anthropic's compatibility layer, OpenAI, Gemini, a self-hosted
// model), using the official openai-go SDK. Switching provider or model is a Config change. No
// SDK type leaves this package.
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

var (
	_ llm.Extractor   = (*Client)(nil)
	_ llm.QueryParser = (*Client)(nil)
)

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
	var extraction llm.Extraction
	if err := c.complete(ctx, llm.SystemPrompt(in.Categories), llm.UserMessage(in),
		"extraction", llm.Schema(in.Categories), &extraction); err != nil {
		return llm.Extraction{}, err
	}
	return extraction, nil
}

// ParseQuery sends one typed question to the model with the query spec schema and decodes
// the reply. Errors follow the same rules as Extract: never the question, the reply or the
// provider's response body.
func (c *Client) ParseQuery(ctx context.Context, in llm.QueryInput) (llm.QuerySpec, error) {
	var spec llm.QuerySpec
	if err := c.complete(ctx, llm.QuerySystemPrompt(in.Categories, in.Today), llm.QueryUserMessage(in.Text),
		"query_spec", llm.QuerySchema(in.Categories), &spec); err != nil {
		return llm.QuerySpec{}, err
	}
	return spec, nil
}

// send runs one request with the client's model and token limit, and checks the reply is whole:
// at least one choice, not cut off, not refused. Shared by every call so the error rules live in
// one place.
func (c *Client) send(ctx context.Context, request openai.ChatCompletionNewParams) (*openai.ChatCompletion, error) {
	request.Model = openai.ChatModel(c.model)
	request.MaxCompletionTokens = openai.Int(c.maxTokens)

	resp, err := c.api.Chat.Completions.New(ctx, request)
	if err != nil {
		if apiErr, ok := errors.AsType[*openai.Error](err); ok {
			// Status only: apiErr.Error() includes the provider's response body.
			return nil, fmt.Errorf("openaicompat: status %d", apiErr.StatusCode)
		}
		// Transport errors (timeout, DNS, cancelled ctx) hold no response text.
		return nil, fmt.Errorf("openaicompat: %w", err)
	}

	if len(resp.Choices) == 0 {
		return nil, errors.New("openaicompat: no choices in reply")
	}
	if resp.Choices[0].FinishReason == "length" {
		return nil, errors.New("openaicompat: reply cut off at max tokens")
	}
	// OpenAI-native endpoints report refusals in their own field.
	if resp.Choices[0].Message.Refusal != "" {
		return nil, errors.New("openaicompat: model refused")
	}

	return resp, nil
}

// complete runs one strict structured-output call and decodes the reply into out, for Extract
// and ParseQuery.
func (c *Client) complete(ctx context.Context, system, user, schemaName string, schema map[string]any, out any) error {
	request := openai.ChatCompletionNewParams{
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(system),
			openai.UserMessage(user),
		},
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   schemaName,
					Strict: openai.Bool(true),
					Schema: schema,
				},
			},
		},
	}

	resp, err := c.send(ctx, request)
	if err != nil {
		return err
	}

	content := resp.Choices[0].Message.Content
	if content == "" {
		return errors.New("openaicompat: empty reply")
	}

	dec := json.NewDecoder(strings.NewReader(content))
	// Strict mode should prevent extra fields; this catches a provider that doesn't enforce it.
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		// Decoder errors name a field or character, never the reply text.
		return fmt.Errorf("openaicompat: decode reply: %w", err)
	}

	return nil
}
