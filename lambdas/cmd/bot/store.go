package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/bot"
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

// Fails to compile if an interface changes.
var (
	_ review.Store = (*pgStore)(nil)
	_ bot.Linker   = (*pgStore)(nil)
)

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

// uniqueViolation is Postgres's code for a duplicate key.
const uniqueViolation = "23505"

// Link uses up the code and adds the telegram_links row, both or neither: when the account or
// the user is linked already, the rollback leaves the code unused.
func (s *pgStore) Link(ctx context.Context, codeHash []byte, telegramID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)

		userID, err := q.UseLinkCode(ctx, codeHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return bot.ErrBadCode
		}
		if err != nil {
			return fmt.Errorf("use link code: %w", err)
		}

		err = q.LinkTelegram(ctx, db.LinkTelegramParams{TelegramUserID: telegramID, UserID: userID})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
			return bot.ErrAlreadyLinked
		}
		if err != nil {
			return fmt.Errorf("insert link: %w", err)
		}

		return nil
	})
}
