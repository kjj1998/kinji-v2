// Package review is the review bot's logic (design.md section 3 "Review bot", row 20d):
// list what needs review, approve or correct it, remember merchants, and total spending.
// It returns plain data. Telegram formatting (money, SGT times, buttons) lives in the bot
// Lambda (row 21), so the same functions can back typed questions (internal/assistant) and an MCP server later.
//
// Every function takes the user ID from the caller, who got it from the verified Telegram
// sender. Never from message text.
package review

import (
	"context"

	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// Queries run on the pool, outside any transaction. *db.Queries satisfies it.
type Queries interface {
	ListPendingReviews(ctx context.Context, arg db.ListPendingReviewsParams) ([]db.ListPendingReviewsRow, error)
	CountPendingReviews(ctx context.Context, arg db.CountPendingReviewsParams) (int64, error)
	GetTransactionForReview(ctx context.Context, arg db.GetTransactionForReviewParams) (db.GetTransactionForReviewRow, error)
	ApproveTransaction(ctx context.Context, arg db.ApproveTransactionParams) (int64, error)
	ListCategoryNames(ctx context.Context) ([]db.ListCategoryNamesRow, error)
	SpendingByCategory(ctx context.Context, arg db.SpendingByCategoryParams) ([]db.SpendingByCategoryRow, error)
	SpendingTotal(ctx context.Context, arg db.SpendingTotalParams) ([]db.SpendingTotalRow, error)
	ListExpenseCategories(ctx context.Context) ([]db.ListExpenseCategoriesRow, error)
	TopTransactions(ctx context.Context, arg db.TopTransactionsParams) ([]db.TopTransactionsRow, error)
	ListTransactions(ctx context.Context, arg db.ListTransactionsParams) ([]db.ListTransactionsRow, error)
	SpendingBreakdown(ctx context.Context, arg db.SpendingBreakdownParams) ([]db.SpendingBreakdownRow, error)
	CompareSpending(ctx context.Context, arg db.CompareSpendingParams) ([]db.CompareSpendingRow, error)
	CompareSpendingGroups(ctx context.Context, arg db.CompareSpendingGroupsParams) ([]db.CompareSpendingGroupsRow, error)
	IncomeTotal(ctx context.Context, arg db.IncomeTotalParams) ([]db.IncomeTotalRow, error)
	DraftQueries
}

// DraftQueries are the payment drafts' queries outside a transaction.
type DraftQueries interface {
	ListCategories(ctx context.Context) ([]db.ListCategoriesRow, error)
	RememberedCategory(ctx context.Context, arg db.RememberedCategoryParams) (string, error)
	GetDraft(ctx context.Context, arg db.GetDraftParams) (db.PaymentDraft, error)
	SetDraftMessage(ctx context.Context, arg db.SetDraftMessageParams) error
	SimilarTransactions(ctx context.Context, arg db.SimilarTransactionsParams) ([]db.SimilarTransactionsRow, error)
}

// TxQueries run inside one transaction: a correction plus "remember this merchant" must
// both happen or neither. *db.Queries satisfies it.
type TxQueries interface {
	GetTransactionForReview(ctx context.Context, arg db.GetTransactionForReviewParams) (db.GetTransactionForReviewRow, error)
	CorrectCategory(ctx context.Context, arg db.CorrectCategoryParams) (int64, error)
	RememberMerchant(ctx context.Context, arg db.RememberMerchantParams) error
	DraftTxQueries
}

// DraftTxQueries are the payment drafts' queries inside one.
type DraftTxQueries interface {
	DeleteOldDrafts(ctx context.Context, arg db.DeleteOldDraftsParams) error
	DraftToReplace(ctx context.Context, arg db.DraftToReplaceParams) (db.PaymentDraft, error)
	CreateDraft(ctx context.Context, arg db.CreateDraftParams) error
	LockDraft(ctx context.Context, arg db.LockDraftParams) (db.PaymentDraft, error)
	CloseDraft(ctx context.Context, arg db.CloseDraftParams) (int64, error)
	SetDraftMatches(ctx context.Context, arg db.SetDraftMatchesParams) error
	SetDraftCategory(ctx context.Context, arg db.SetDraftCategoryParams) error
	SimilarTransactions(ctx context.Context, arg db.SimilarTransactionsParams) ([]db.SimilarTransactionsRow, error)
	InsertTypedPayment(ctx context.Context, arg db.InsertTypedPaymentParams) error
}

// Fails to compile if `sqlc generate` changes a signature.
var (
	_ Queries   = (*db.Queries)(nil)
	_ TxQueries = (*db.Queries)(nil)
)

// Store is everything review needs from Postgres. InTx commits when fn returns nil and
// rolls back otherwise, returning fn's error unchanged (so errors.Is still works). The bot
// Lambda implements it the same way as cmd/enrich/store.go (pgx.BeginFunc + db.New(tx)).
type Store interface {
	Queries
	InTx(ctx context.Context, fn func(TxQueries) error) error
}
