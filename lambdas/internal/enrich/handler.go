package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm"
	"github.com/kjj1998/kinji-v2/lambdas/internal/merchant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
)

// deadlineGuard is the least time left in the invocation for a record to be started. Below
// it, the record and the rest of the batch are reported as failures unprocessed, and SQS
// redelivers them after the visibility timeout.
const deadlineGuard = 10 * time.Second

// errAlreadyDone rolls back a transaction that found the event already finished (by an
// earlier delivery). process treats it as success: the message is acknowledged.
var errAlreadyDone = errors.New("event already done")

// Queries are the reads and status updates that run on the pool, outside any transaction.
// *db.Queries satisfies it.
type Queries interface {
	GetCaptureEvent(ctx context.Context, id uuid.UUID) (db.GetCaptureEventRow, error)
	MarkEventProcessing(ctx context.Context, id uuid.UUID) (int32, error)
	ListCategories(ctx context.Context) ([]db.ListCategoriesRow, error)
	GetMerchantAlias(ctx context.Context, arg db.GetMerchantAliasParams) (db.GetMerchantAliasRow, error)
	MarkEventFailed(ctx context.Context, arg db.MarkEventFailedParams) error
}

// TxQueries are the writes, all made inside one transaction. *db.Queries satisfies it.
type TxQueries interface {
	LockCaptureEvent(ctx context.Context, id uuid.UUID) (string, error)
	LockUserPayments(ctx context.Context, userID uuid.UUID) error
	FindMatch(ctx context.Context, arg db.FindMatchParams) (uuid.UUID, error)
	AttachBankDetails(ctx context.Context, arg db.AttachBankDetailsParams) error
	InsertPaymentMatch(ctx context.Context, arg db.InsertPaymentMatchParams) error
	InsertTransaction(ctx context.Context, arg db.InsertTransactionParams) (uuid.UUID, error)
	InsertTransactionSource(ctx context.Context, arg db.InsertTransactionSourceParams) (int64, error)
	UpsertMerchantAlias(ctx context.Context, arg db.UpsertMerchantAliasParams) error
	MarkEventDone(ctx context.Context, id uuid.UUID) error
	MarkEventDiscarded(ctx context.Context, arg db.MarkEventDiscardedParams) error
}

// Alerter tells the bot a transaction needs review (design.md row 22), or that a bank message was
// matched to a typed payment. Best effort: process logs a failure and carries on. *queue.SqsQueue satisfies it.
type Alerter interface {
	SendReviewAlert(ctx context.Context, userID, txnID uuid.UUID) error
	SendMatchAlert(ctx context.Context, userID, txnID, eventID uuid.UUID) error
}

// The generated queries must keep satisfying both interfaces; this fails to compile if a
// `sqlc generate` changes a signature.
var (
	_ Queries   = (*db.Queries)(nil)
	_ TxQueries = (*db.Queries)(nil)
	_ Alerter   = (*queue.SqsQueue)(nil)
)

// Store is everything the handler needs from Postgres. InTx runs fn in one transaction:
// it commits when fn returns nil and rolls back otherwise, returning fn's error.
type Store interface {
	Queries
	InTx(ctx context.Context, fn func(TxQueries) error) error
}

// Handler turns capture events into transactions. Built once per cold start.
type Handler struct {
	Store     Store
	Extractor llm.Extractor
	Alerts    Alerter
	Log       *slog.Logger
}

// Handle processes one SQS batch. It never returns an error: that would make SQS retry the
// whole batch, including records that succeeded. Failed records go in BatchItemFailures,
// and only those are redelivered.
func (h *Handler) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse

	rows, err := h.Store.ListCategories(ctx)

	// Fail all records on failure to load any categories
	if err != nil || len(rows) == 0 {
		for _, record := range ev.Records {
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{
				ItemIdentifier: record.MessageId,
			})
		}
		h.Log.ErrorContext(ctx, "load categories failed", "err", err)
		return resp, nil
	}

	categories := make([]llm.Category, 0, len(rows))
	for _, row := range rows {
		categories = append(categories, llm.Category{Name: row.Name, Description: row.Description, Type: row.Type})
	}

	for i, record := range ev.Records {

		// Pre-emptively fail all records that have not been processed after the deadline
		deadline, ok := ctx.Deadline()
		if ok && time.Until(deadline) < deadlineGuard {
			for _, record := range ev.Records[i:] {
				resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{
					ItemIdentifier: record.MessageId,
				})
			}
			h.Log.WarnContext(ctx, "deadline near, deferring records", "count", len(ev.Records)-i)
			break
		}

		var msg queue.EventMessage
		err := json.Unmarshal([]byte(record.Body), &msg)

		// Skip messages without a valid UUID after unmarshalling
		if err != nil || msg.EventID == uuid.Nil {
			h.Log.WarnContext(ctx, "bad message", "message_id", record.MessageId)
			continue
		}

		err = h.process(ctx, msg.EventID, categories)

		// Mark records that failed the enrichment process for retry
		if err != nil {
			h.Log.ErrorContext(ctx, "enrich failed", "event_id", msg.EventID, "err", err)
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{
				ItemIdentifier: record.MessageId,
			})
		}
	}

	return resp, nil
}

// process enriches one event. A nil error means the message can be deleted: the event was
// written, discarded, already done, or doesn't exist. An error means retry.
func (h *Handler) process(ctx context.Context, id uuid.UUID, categories []llm.Category) error {
	// --- On the pool, before any transaction ---
	ev, err := h.Store.GetCaptureEvent(ctx, id)

	// Return nil if record is not found in the database, nothing to process
	if errors.Is(err, pgx.ErrNoRows) {
		h.Log.WarnContext(ctx, "event not found", "event_id", id, "err", err)
		return nil
	}

	// Return any other error (Neon unreachable, timeout) so record can be retried
	if err != nil {
		return fmt.Errorf("get event: %w", err)
	}

	// Return nil when record has already been processed, nothing else left to process
	if ev.Status == "done" || ev.Status == "discarded" {
		return nil
	}

	attempts, err := h.Store.MarkEventProcessing(ctx, id)

	// No row updated: the event finished (done or discarded) after the check above
	if errors.Is(err, pgx.ErrNoRows) {
		h.Log.InfoContext(ctx, "event already finished", "event_id", id)
		return nil
	}

	// Return any other error so record can be retried
	if err != nil {
		return fmt.Errorf("mark processing: %w", err)
	}

	in := llm.Input{
		Source:     ev.Source,
		Payload:    string(ev.Payload),
		ReceivedAt: ev.ReceivedAt,
		Categories: categories,
	}

	ex, err := h.Extractor.Extract(ctx, in)

	// If extraction failed, mark it and return the error
	if err != nil {
		h.markFailed(ctx, id, err)
		return fmt.Errorf("extract: %w", err)
	}

	out := Validate(ex, in)

	var aliasFound bool

	// if transaction is not discarded, apply the alias, mark fail if unable to apply alias
	if !out.Discard {
		aliasFound, err = h.applyAlias(ctx, ev.UserID, &out)
		if err != nil {
			h.markFailed(ctx, id, err)
			return fmt.Errorf("alias: %w", err)
		}
	}

	var alertTxnID, matchedTxnID uuid.UUID

	err = h.Store.InTx(ctx, func(q TxQueries) error {
		// Lock the capture event row to prevent another db transaction from accessing
		status, err := q.LockCaptureEvent(ctx, id)
		if err != nil {
			return fmt.Errorf("lock event row: %w", err)
		}

		// Return already done error if the status is done or discarded
		if status == "done" || status == "discarded" {
			return errAlreadyDone
		}

		// Mark event as discarded if transaction is discarded
		if out.Discard {
			err := q.MarkEventDiscarded(ctx, db.MarkEventDiscardedParams{
				ID: id, Error: text(out.DiscardReason)})

			if err != nil {
				return fmt.Errorf("discard event: %w", err)
			}

			return nil
		}

		params := insertParams(ev.UserID, out)

		// Also taken when nothing can match, so a payment being added right now sees this one
		if err := q.LockUserPayments(ctx, ev.UserID); err != nil {
			return fmt.Errorf("lock user payments: %w", err)
		}

		// Use the payment the user typed for this, or insert a new one
		var txnID uuid.UUID
		if out.Matchable {
			txnID, err = findMatch(ctx, q, params)
			if err != nil {
				return err
			}
		}
		matched := txnID != uuid.Nil
		if !matched {
			txnID, err = q.InsertTransaction(ctx, params)
			if err != nil {
				return fmt.Errorf("insert transaction: %w", err)
			}
		}

		// Link the event to the transaction
		n, err := q.InsertTransactionSource(ctx, db.InsertTransactionSourceParams{
			CaptureEventID: id, TransactionID: txnID,
		})
		if err != nil {
			return fmt.Errorf("insert transaction source: %w", err)
		}

		// Return already done error if event is already linked to a transaction
		if n == 0 {
			return errAlreadyDone
		}

		if matched {
			if err := attach(ctx, q, id, txnID, params); err != nil {
				return err
			}
		}

		// Remember the merchant if this is the first time encountering said merchant
		if shouldRemember(out, aliasFound) {
			err := q.UpsertMerchantAlias(ctx, db.UpsertMerchantAliasParams{
				UserID:   ev.UserID,
				RawName:  merchant.NormalizeRawName(*out.Txn.MerchantRaw),
				Merchant: *out.Txn.Merchant,
				Category: *out.Txn.Category,
			})

			if err != nil {
				return fmt.Errorf("upsert alias: %w", err)
			}
		}

		err = q.MarkEventDone(ctx, id)
		if err != nil {
			return fmt.Errorf("mark event done: %w", err)
		}

		// A matched payment needs no review: the user already said what it was
		switch {
		case matched:
			matchedTxnID = txnID
		case params.Status == "needs_review":
			alertTxnID = txnID
		}

		return nil
	})

	// Return nil when another delivery has already finished this event
	if errors.Is(err, errAlreadyDone) {
		return nil
	}

	// Mark failed for any other error and return the error for retry
	if err != nil {
		h.markFailed(ctx, id, err)
		return err
	}

	outcomeToLog := "written"
	switch {
	case out.Discard:
		outcomeToLog = "discarded"
	case matchedTxnID != uuid.Nil:
		outcomeToLog = "matched"
	}

	h.Log.InfoContext(
		ctx, "enriched", "event_id", id,
		"source", ev.Source, "outcome", outcomeToLog,
		"problems", len(out.Problems), "attempts", attempts,
	)

	if matchedTxnID != uuid.Nil {
		err := h.Alerts.SendMatchAlert(ctx, ev.UserID, matchedTxnID, id)
		if err != nil {
			h.Log.WarnContext(ctx, "match alert failed", "event_id", id, "transaction_id", matchedTxnID, "err", err)
		}
	}

	if alertTxnID != uuid.Nil {
		err := h.Alerts.SendReviewAlert(ctx, ev.UserID, alertTxnID)
		if err != nil {
			h.Log.WarnContext(ctx, "review alert failed", "event_id", id, "transaction_id", alertTxnID, "err", err)
		}
	}

	return nil
}

// markFailed records a failed attempt on the event, outside any transaction (the one that
// failed has rolled back). Best effort: if this write fails too, log it and carry on; the
// message is retried either way.
func (h *Handler) markFailed(ctx context.Context, id uuid.UUID, cause error) {
	err := h.Store.MarkEventFailed(ctx, db.MarkEventFailedParams{
		ID:    id,
		Error: text(cause.Error()),
	})

	if err != nil {
		h.Log.ErrorContext(ctx, "mark failed", "event_id", id, "err", err)
	}
}

// insertParams maps a validated Txn to the InsertTransaction arguments. Status is
// needs_review when validation found any problem, provisional otherwise; notes are the
// problems joined with "; ", or NULL when there are none.
func insertParams(userID uuid.UUID, out Outcome) db.InsertTransactionParams {
	status := "provisional"
	problems := pgtype.Text{}
	confidence := pgtype.Float4{}

	if len(out.Problems) > 0 {
		status = "needs_review"
		problems = text(strings.Join(out.Problems, "; "))
	}

	if out.Txn.Confidence != nil {
		confidence = pgtype.Float4{Float32: float32(*out.Txn.Confidence), Valid: true}
	}

	return db.InsertTransactionParams{
		UserID:      userID,
		OccurredAt:  out.Txn.OccurredAt,
		AmountCents: out.Txn.AmountCents,
		Currency:    out.Txn.Currency,
		Direction:   out.Txn.Direction,
		MerchantRaw: textPtr(out.Txn.MerchantRaw),
		Merchant:    textPtr(out.Txn.Merchant),
		Category:    textPtr(out.Txn.Category),
		LlmCategory: textPtr(out.Txn.LLMCategory),
		Card:        textPtr(out.Txn.Card),
		Status:      status,
		Notes:       problems,
		Confidence:  confidence,
	}
}

// text and textPtr build the pgtype.Text values sqlc uses for nullable text columns.
// pgtype.Text is a struct, not a pointer: Valid false means NULL, whatever String holds.
func text(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: true}
}

func textPtr(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	} // the zero value is NULL
	return text(*s)
}
