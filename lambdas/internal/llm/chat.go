package llm

import "context"

// Role says who a Message is from.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool" // a tool's result, sent back to the model
)

// Tool is something the model may ask the caller to run. Parameters is a JSON schema, which the
// provider may not enforce: the caller validates every argument.
type Tool struct {
	Name, Description string
	Parameters        map[string]any
}

// ToolCall is the model asking for a tool to be run. Arguments is raw JSON and untrusted.
type ToolCall struct{ ID, Name, Arguments string }

// Message is one turn of a conversation. An assistant message has Text, ToolCalls or both; every
// ToolCall must be answered by a tool message with its ID in ToolCallID.
type Message struct {
	Role       Role
	Text       string
	ToolCalls  []ToolCall
	ToolCallID string
}

// ChatRequest is everything the model sees for one call. The provider keeps nothing between
// calls, so Messages is the whole conversation each time.
type ChatRequest struct {
	System   string
	Messages []Message
	Tools    []Tool
}

// ChatReply is the model's turn: text, tool calls or both, never neither.
type ChatReply struct {
	Text                      string
	ToolCalls                 []ToolCall
	InputTokens, OutputTokens int64
}

// Chatter sends a conversation to a model that can call tools. Errors never contain the
// conversation, the reply or the provider's response body.
type Chatter interface {
	Chat(ctx context.Context, req ChatRequest) (ChatReply, error)
}
