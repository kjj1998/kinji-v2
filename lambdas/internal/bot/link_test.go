package bot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

// Capitals matter, so the hash shows whether the code arrived as typed.
const testCode = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE"

type linkCall struct {
	hash       []byte
	telegramID int64
}

type fakeLinker struct {
	calls []linkCall
	err   error
}

func (f *fakeLinker) Link(_ context.Context, codeHash []byte, telegramID int64) error {
	f.calls = append(f.calls, linkCall{codeHash, telegramID})
	return f.err
}

// linkEnv is a testEnv whose sender isn't linked yet.
func linkEnv(t *testing.T) (*testEnv, *fakeLinker) {
	t.Helper()
	e := newTestEnv(t)
	delete(e.links.ids, testTelegramID)
	linker := &fakeLinker{}
	e.h.Linker = linker
	return e, linker
}

func TestLinkCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"linked", nil, "Linked. Send /review to see what needs a category."},
		{"unknown, used or expired", ErrBadCode, "This link doesn't work any more. Create a new one in Kinji's settings."},
		{"someone is linked already", ErrAlreadyLinked, "Already linked. To change it, unlink in Kinji's settings first."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, linker := linkEnv(t)
			linker.err = tc.err
			e.handleOK(t, textUpdate("/start "+testCode))

			want := sha256.Sum256([]byte(testCode))
			if len(linker.calls) != 1 || !bytes.Equal(linker.calls[0].hash, want[:]) || linker.calls[0].telegramID != testTelegramID {
				t.Errorf("Link calls = %v, want one with the code's hash and the sender", linker.calls)
			}
			checkSent(t, e.sender.sent, []sentMessage{{ChatID: testChatID, Text: tc.want}})
			e.noLogs(t)
		})
	}
}

func TestLinkCodeFailure(t *testing.T) {
	e, linker := linkEnv(t)
	linker.err = errors.New("db down")
	e.handleOK(t, textUpdate("/start "+testCode))

	checkSent(t, e.sender.sent, []sentMessage{{ChatID: testChatID, Text: failedText}})
	if logs := e.logs.String(); !strings.Contains(logs, "db down") || strings.Contains(logs, testCode) {
		t.Errorf("logs = %q, want the error without the code", logs)
	}
}

func TestLinkCodeIgnored(t *testing.T) {
	for name, text := range map[string]string{
		"no code":          "/start",
		"too short":        "/start " + testCode[1:],
		"too long":         "/start " + testCode + "A",
		"bad character":    "/start " + testCode[1:] + "+",
		"extra words":      "/start " + testCode + " hello",
		"another command":  "/review " + testCode,
		"only the code":    testCode,
		"no message text":  "",
		"text around code": "please /start " + testCode,
	} {
		t.Run(name, func(t *testing.T) {
			e, linker := linkEnv(t)
			e.handleOK(t, textUpdate(text))
			e.nothingSent(t)
			if len(linker.calls) != 0 {
				t.Errorf("Link calls = %v, want none", linker.calls)
			}
		})
	}

	t.Run("group chat", func(t *testing.T) {
		e, linker := linkEnv(t)
		u := textUpdate("/start " + testCode)
		u.Message.Chat.Type = "group"
		e.handleOK(t, u)
		e.nothingSent(t)
		if len(linker.calls) != 0 {
			t.Errorf("Link calls = %v, want none", linker.calls)
		}
	})
}

// A linked sender never uses up a code, so it can still link the account it was made for.
func TestStartWhenLinked(t *testing.T) {
	for text, want := range map[string]string{
		"/start":             helpText,
		"/start " + testCode: "Already linked. To change it, unlink in Kinji's settings first.",
	} {
		e := newTestEnv(t)
		linker := &fakeLinker{}
		e.h.Linker = linker
		e.handleOK(t, textUpdate(text))
		checkSent(t, e.sender.sent, []sentMessage{{ChatID: testChatID, Text: want}})
		if len(linker.calls) != 0 {
			t.Errorf("Link calls = %v, want none", linker.calls)
		}
	}
}
