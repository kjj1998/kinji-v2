package llm

import (
	"strings"
	"testing"
	"time"
)

// Every category must reach the model with its name, type and description, in the given order.
func TestSystemPromptListsCategories(t *testing.T) {
	p := SystemPrompt(testCategories)

	if !strings.HasPrefix(p, systemTemplate) {
		t.Errorf("system prompt does not start with systemTemplate")
	}

	for _, c := range testCategories {
		if line := categoryLine(c); !strings.Contains(p, line) {
			t.Errorf("system prompt is missing category line %q", line)
		}
	}

	foodLine := categoryLine(testCategories[0])
	shoppingLine := categoryLine(testCategories[1])

	if !(strings.Index(p, foodLine) < strings.Index(p, shoppingLine)) {
		t.Errorf("expected %q to come before %q", foodLine, shoppingLine)
	}
}

// The payload must reach the model unchanged, and the time must be shown in +08:00.
func TestUserMessage(t *testing.T) {
	in := Input{
		Source:     "bank_sms",
		Payload:    `{"text":"A transaction of SGD 93.46 ..."}`,
		ReceivedAt: time.Date(2026, 11, 12, 4, 34, 56, 0, time.UTC), // UTC on purpose
	}

	m := UserMessage(in)

	if !strings.Contains(m, in.Payload) {
		t.Errorf("user message is missing the payload %q unchanged", in.Payload)
	}

	if want := "2026-11-12T12:34:56+08:00"; !strings.Contains(m, want) {
		t.Errorf("user message is missing received time %q", want)
	}

	for _, tag := range []string{"<message>", "</message>"} {
		if !strings.Contains(m, tag) {
			t.Errorf("user message is missing %q", tag)
		}
	}
}

// Same input, same output: the prompt must not vary between calls.
func TestPromptsAreDeterministic(t *testing.T) {
	if a, b := SystemPrompt(testCategories), SystemPrompt(testCategories); a != b {
		t.Errorf("SystemPrompt gave different output for the same categories")
	}

	in := Input{
		Source:     "bank_sms",
		Payload:    `{"text":"A transaction of SGD 93.46 ..."}`,
		ReceivedAt: time.Date(2026, 11, 12, 4, 34, 56, 0, time.UTC),
	}

	if a, b := UserMessage(in), UserMessage(in); a != b {
		t.Errorf("UserMessage gave different output for the same input")
	}
}
