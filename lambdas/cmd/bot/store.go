package main

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
)

// pgStore is review.Store backed by a pgx pool, the same shape as cmd/enrich's pgStore.
//
// The pool queries (ListPendingReviews, ApproveTransaction, SpendingTotal, ...) come from
// the embedded *db.Queries, which runs them on the pool. InTx runs the category change and
// "remember this merchant" on one transaction instead.
type pgStore struct {
	*db.Queries // built with db.New(pool): every method on it uses the pool

	pool *pgxpool.Pool // kept separately so InTx can begin transactions on it
}

// Fails to compile if review.Store changes.
var _ review.Store = (*pgStore)(nil)

// newPgStore wraps pool as a review.Store.
func newPgStore(pool *pgxpool.Pool) *pgStore {
	return &pgStore{
		Queries: db.New(pool),
		pool:    pool,
	}
}

// InTx runs fn in one transaction: it commits when fn returns nil, and rolls back and
// returns fn's error unchanged otherwise (so errors.Is(err, review.ErrNotFound) still works).
func (s *pgStore) InTx(ctx context.Context, fn func(review.TxQueries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(db.New(tx))
	})
}
