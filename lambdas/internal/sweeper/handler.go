// Package sweeper holds the sweeper Lambda's logic: finding capture events stuck in 'pending'
// and sending their IDs to the enrich queue again. It has no Lambda, SQS or pgx types, so it
// can be tested on its own (cmd/sweeper wires in the real ones).
package sweeper

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
)

// Settings for one run. See docs/design.md, Sweeper Lambda.
const (
	// staleAfter is how long an event may stay 'pending' before it counts as lost. A normal
	// event is picked up by enrich within seconds, so anything older than this almost
	// certainly never had its message sent.
	staleAfter = 5 * time.Minute

	// maxPerRun caps the events one run re-queues. A larger backlog is finished by the
	// following runs, oldest first.
	maxPerRun = 100

	// stopMargin is the time kept back at the end of the invocation: the send loop stops
	// when less than this is left, so the summary is logged and the error returned before
	// Lambda's timeout kills the run. One SQS send can take up to its 2 s timeout, so 3 s
	// also covers a send already in progress.
	stopMargin = 3 * time.Second
)

// Store is the one query the sweeper runs. *db.Queries satisfies it.
type Store interface {
	ListStalePendingEvents(ctx context.Context, arg db.ListStalePendingEventsParams) ([]uuid.UUID, error)
}

// Queue sends an event's ID to the enrich queue. The same shape as ingest.Queue, so one SQS
// implementation (in internal/queue) can serve both Lambdas.
type Queue interface {
	SendEvent(ctx context.Context, eventID uuid.UUID) error
}

// The generated query must keep satisfying Store; this fails to compile if it changes.
var _ Store = (*db.Queries)(nil)

// Handler re-queues stale pending events. Built once per cold start.
type Handler struct {
	Store Store
	Queue Queue
	Log   *slog.Logger

	// Now returns the current time. nil means time.Now. Tests set it to a fixed time, so
	// they can check the exact cutoff passed to the query.
	Now func() time.Time
}

// Return the current time and takes care of the nil check
func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Handle runs one sweep. EventBridge Scheduler invokes it with an empty payload, which
// lambda.Start accepts for a func(context.Context) error.
//
// It returns an error when the sweep couldn't do its job (the query failed, or a send
// failed), so the invocation shows up in the function's Errors metric. Nothing is lost
// either way: an event that wasn't sent is still 'pending' and the next run picks it up.
func (h *Handler) Handle(ctx context.Context) error {
	// Get the cutoff time
	cutoff := h.now().Add(-staleAfter)

	ids, err := h.Store.ListStalePendingEvents(ctx, db.ListStalePendingEventsParams{
		Cutoff:    cutoff,
		MaxEvents: maxPerRun,
	})
	if err != nil {
		return fmt.Errorf("list stale events: %w", err)
	}

	// Log info and return nil when there are no stale pending events
	if len(ids) == 0 {
		h.Log.InfoContext(ctx, "sweep done", "found", 0)
		return nil
	}

	var sent, failed int

	// Send each stale pending event to the enrich queue
	// Break out early if there is not enough time left
	for _, id := range ids {
		if d, ok := ctx.Deadline(); ok && time.Until(d) < stopMargin {
			break // the rest stay 'pending' for the next run
		}

		if err := h.Queue.SendEvent(ctx, id); err != nil {
			failed++
			h.Log.WarnContext(ctx, "requeue failed", "event_id", id, "err", err)
			continue
		}
		sent++
		h.Log.InfoContext(ctx, "requeued", "event_id", id)
	}

	skipped := len(ids) - sent - failed

	h.Log.InfoContext(ctx, "sweep done",
		"found", len(ids), "sent", sent, "failed", failed, "skipped", skipped,
		"more", len(ids) == maxPerRun)

	// Return error when run did not send all stale pending events
	if failed > 0 || skipped > 0 {
		return fmt.Errorf("sweep: %d sent, %d failed, %d skipped of %d", sent, failed, skipped, len(ids))
	}

	return nil
}
