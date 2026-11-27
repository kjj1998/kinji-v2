package main

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/enrich"
)

// pgStore is enrich.Store backed by a pgx pool.
//
// The pool queries (GetCaptureEvent, MarkEventProcessing, ListCategories, GetMerchantAlias,
// MarkEventFailed) come from the embedded *db.Queries, which runs them on the pool. InTx runs
// the writes on a transaction instead.
type pgStore struct {
	*db.Queries // built with db.New(pool): every method on it uses the pool

	pool *pgxpool.Pool // kept separately so InTx can begin transactions on it
}

// The handler's interfaces must keep matching; this fails to compile if one changes.
var _ enrich.Store = (*pgStore)(nil)

// newPgStore wraps pool as an enrich.Store.
func newPgStore(pool *pgxpool.Pool) *pgStore {
	return &pgStore{
		Queries: db.New(pool),
		pool:    pool,
	}
}

// InTx runs fn in one transaction: it commits when fn returns nil, and rolls back and
// returns fn's error otherwise.
func (s *pgStore) InTx(ctx context.Context, fn func(enrich.TxQueries) error) error {
	// BeginFunc takes a connection from the pool, runs BEGIN, and calls the function with the
	// transaction. If it returns nil, BeginFunc commits and returns the commit's error. If it
	// returns an error, BeginFunc rolls back and returns that error unchanged, so
	// errors.Is(err, errAlreadyDone) still works in the handler. If it panics, the deferred
	// rollback still runs and the panic carries on. The connection goes back to the pool in
	// every case.
	//
	// db.New(tx) binds the generated queries to this transaction. s.Queries would run them
	// on the pool instead, outside the transaction, where a rollback couldn't undo them.
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return fn(db.New(tx))
	})
}
