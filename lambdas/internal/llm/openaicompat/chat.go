package openaicompat

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

var _ llm.Chatter = (*Client)(nil)

// Chat sends a conversation with tools and returns the model's turn. Errors follow the same
// rules as Extract.
//
// No tool_choice or strict is sent: Claude's compatibility layer rejects a forced tool on some
// models and ignores strict, so the caller validates the arguments.
func (c *Client) Chat(ctx context.Context, req llm.ChatRequest) (llm.ChatReply, error) {
	messages := []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(req.System)}
	for _, m := range req.Messages {
		switch m.Role {
		case llm.RoleUser:
			messages = append(messages, openai.UserMessage(m.Text))
		case llm.RoleAssistant:
			messages = append(messages, assistantMessage(m))
		case llm.RoleTool:
			messages = append(messages, openai.ToolMessage(m.Text, m.ToolCallID))
		default:
			return llm.ChatReply{}, errors.New("openaicompat: unknown message role")
		}
	}

	var tools []openai.ChatCompletionToolUnionParam
	for _, t := range req.Tools {
		tools = append(tools, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        t.Name,
			Description: openai.String(t.Description),
			Parameters:  shared.FunctionParameters(t.Parameters),
		}))
	}

	resp, err := c.send(ctx, openai.ChatCompletionNewParams{Messages: messages, Tools: tools})
	if err != nil {
		return llm.ChatReply{}, err
	}

	message := resp.Choices[0].Message
	reply := llm.ChatReply{
		Text:         message.Content,
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
	}
	for _, call := range message.ToolCalls {
		reply.ToolCalls = append(reply.ToolCalls, llm.ToolCall{
			ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments,
		})
	}
	if reply.Text == "" && len(reply.ToolCalls) == 0 {
		return llm.ChatReply{}, errors.New("openaicompat: empty reply")
	}

	return reply, nil
}

// assistantMessage is one of the model's own earlier turns. Text is left out when there is none,
// and arguments that aren't valid JSON become "{}": a provider may reject the whole request over
// either, and the model is told about its mistake in the tool message.
func assistantMessage(m llm.Message) openai.ChatCompletionMessageParamUnion {
	var out openai.ChatCompletionAssistantMessageParam
	if m.Text != "" {
		out.Content.OfString = openai.String(m.Text)
	}
	for _, call := range m.ToolCalls {
		arguments := call.Arguments
		if !json.Valid([]byte(arguments)) {
			arguments = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{
			OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
				ID: call.ID,
				Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
					Name: call.Name, Arguments: arguments,
				},
			},
		})
	}
	return openai.ChatCompletionMessageParamUnion{OfAssistant: &out}
}
