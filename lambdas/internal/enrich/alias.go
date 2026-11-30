package enrich

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// Problems a user alias answers: the user already said what this payee is.
// The `llm` alias path doesn't change: an llm alias clears nothing (see applyAlias).
// Keep `confidence` on the transaction as the model reported it; only the problem goes.
var aliasClears = []string{"no category", "unknown category", "transfer to or from a person", lowConfidence}

// normalizeRawName is the merchant_aliases key for a raw merchant name: trimmed, runs of
// whitespace collapsed to one space, uppercased. "shopee  sg mp " and "SHOPEE SG MP" share
// an alias. Store numbers and the like are left alone until real data shows the variants.
func normalizeRawName(s string) string {
	fields := strings.Fields(s)
	normalized := strings.Join(fields, " ")
	return strings.ToUpper(normalized)
}

// applyAlias looks up the alias for out's raw merchant and, if there is one, replaces the
// model's merchant and category with it. found reports whether an alias existed, so the
// handler doesn't remember a new one over it.
func (h *Handler) applyAlias(ctx context.Context, userID uuid.UUID, out *Outcome) (found bool, err error) {
	// Nothing to look up if merchant raw is nil or empty
	if out.Txn.MerchantRaw == nil || *out.Txn.MerchantRaw == "" {
		return false, nil
	}

	// Get the merchant alias
	row, err := h.Store.GetMerchantAlias(ctx, db.GetMerchantAliasParams{
		UserID:  userID,
		RawName: normalizeRawName(*out.Txn.MerchantRaw),
	})

	// Return false and nil when no merchant alias is found
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}

	// Return any other error from retrieving the merchant alias
	if err != nil {
		return false, err
	}

	// Replace the merchant and category with the aliases
	out.Txn.Merchant = &row.Merchant
	out.Txn.Category = &row.Category

	// Remove every problem in aliasClears from out.Problems
	if row.Origin == "user" {
		out.Problems = slices.DeleteFunc(out.Problems, func(s string) bool {
			return slices.Contains(aliasClears, s)
		})
	}

	return true, nil
}

// shouldRemember reports whether to save this result as a new "llm" alias: only when no
// alias existed, the merchant and category are all known, and validation found nothing
// wrong. A guess that needed review shouldn't become the answer for this merchant.
func shouldRemember(out Outcome, aliasFound bool) bool {
	if !aliasFound && len(out.Problems) == 0 && out.Txn.MerchantRaw != nil && out.Txn.Merchant != nil && out.Txn.Category != nil && *out.Txn.MerchantRaw != "" {
		return true
	}

	return false
}
