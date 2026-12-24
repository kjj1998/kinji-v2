package bot

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/kjj1998/kinji-v2/lambdas/internal/token"
)

// Linker swaps a link code for a Telegram link, in one transaction.
type Linker interface {
	// Link returns ErrBadCode or ErrAlreadyLinked when it links nothing. In both cases the
	// code, if there is one, stays unused.
	Link(ctx context.Context, codeHash []byte, telegramID int64) error
}

var (
	// ErrBadCode means the code is unknown, used or expired; the sender isn't told which.
	ErrBadCode = errors.New("link code not valid")
	// ErrAlreadyLinked means this Telegram account or the code's user has a link already.
	ErrAlreadyLinked = errors.New("already linked")
)

const (
	linkedText        = "Linked. Send /review to see what needs a category."
	badCodeText       = "This link doesn't work any more. Create a new one in Kinji's settings."
	alreadyLinkedText = "Already linked. To change it, unlink in Kinji's settings first."
)

// codePattern is what the web app makes: 32 random bytes as base64url without padding.
var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// linkCode returns the code in "/start <code>", which Telegram sends for a t.me/<bot>?start=<code>
// link. It reads the text itself because parseCommand lowercases arguments and codes are
// case-sensitive. Never log the code.
func linkCode(text string) (string, bool) {
	words := strings.Fields(text)
	if len(words) != 2 || words[0] != "/start" || !codePattern.MatchString(words[1]) {
		return "", false
	}

	return words[1], true
}

// handleLinkCode links an unlinked sender and tells them how it went.
func (h *Handler) handleLinkCode(ctx context.Context, telegramID, chatID int64, code string) error {
	err := h.Linker.Link(ctx, token.Hash(code), telegramID)

	switch {
	case err == nil:
		return h.send(ctx, chatID, linkedText, nil)
	case errors.Is(err, ErrBadCode):
		return h.send(ctx, chatID, badCodeText, nil)
	case errors.Is(err, ErrAlreadyLinked):
		return h.send(ctx, chatID, alreadyLinkedText, nil)
	default:
		sendErr := h.send(ctx, chatID, failedText, nil)
		return errors.Join(fmt.Errorf("link telegram: %w", err), sendErr)
	}
}
