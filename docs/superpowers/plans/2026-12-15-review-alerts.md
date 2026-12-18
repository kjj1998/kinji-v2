# Review Alerts Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** When enrich writes a `needs_review` transaction, a Telegram card for that transaction (with the usual buttons) arrives within seconds.

**Architecture:** After a commit, enrich puts `{user_id, transaction_id}` on a new SQS queue. The existing `kinji-v2-bot` Lambda also consumes that queue: a new entry point sends SQS batches to an alert handler and Function URL requests to the existing webhook handler. The alert handler looks up the chat and the row, then sends the same card as `/review`.

**Tech Stack:** Go (aws-lambda-go, aws-sdk-go-v2 sqs, pgx, sqlc), Terraform, SQS.

**Spec:** `docs/design.md`, section 3 "Review alerts from enrich" (Decided 2026-12-15), and row 22.

## Global Constraints

- Queue `kinji-v2-review-alerts` (standard) and DLQ `kinji-v2-review-alerts-dlq`, 3 receives. Retention is 1 day on the queue and 4 days on the DLQ.
- The body holds IDs only: `{"user_id": "...", "transaction_id": "..."}`. No amounts, merchants or message text, either in the body or in logs.
- Enrich: alert only after the commit succeeds, and only for an inserted `needs_review` row. The send has a 2 s timeout. A failure is logged (event and transaction IDs only) and ignored.
- Bot: a skip (not linked / not found / not `needs_review` / bad body) counts as success. A Telegram or DB error counts as a batch item failure.
- Mapping: batch 5, `ReportBatchItemFailures`, `maximum_concurrency = 2`. Bot reserved concurrency goes to 3.
- IAM: the bot gets `sqs:ReceiveMessage`, `sqs:DeleteMessage` and `sqs:GetQueueAttributes` on the alert queue only. Enrich gets `sqs:SendMessage` on it only. Both roles keep the permissions boundary.
- **Don't push until Task 4.** A push to main deploys, and the new enrich binary fails init without `REVIEW_ALERTS_QUEUE_URL`, so code and infra must land in the same push. Commit locally per task.

## Review Focus

1. **A transaction reviewed (via `/review`) before its alert is processed:** no card is sent. Covered by `TestAlertSkipsAlreadyReviewed` (Task 2).
2. **Enrich redelivery of an event that's already done:** no second alert. Covered by `TestNoAlertWhenAlreadyDone` (Task 1).
3. **A rolled-back enrich transaction:** no alert for a row that doesn't exist. Covered by `TestNoAlertWhenTxFails` (Task 1).
4. **One bad record in a batch of several:** only that record fails, and the others still send. Covered by `TestAlertBatchPartialFailure` (Task 2).
5. **An SQS event reaching the old webhook path, or the reverse:** the router must never treat one as the other. Covered by the `TestInvoke*` tests (Task 3).

---

### Task 1: Enrich sends a review alert after a `needs_review` commit (22b)

**Files:**
- Modify: `lambdas/internal/queue/message.go`: add the `ReviewAlert` type
- Modify: `lambdas/internal/queue/queue.go`: add `SendReviewAlert`, sharing the marshal/2 s/send code with `SendEvent` through a private `send(ctx, v any) error`
- Modify: `lambdas/internal/enrich/handler.go`: add the `Alerter` interface, the `Handler.Alerts` field and the `process` change
- Modify: `lambdas/cmd/enrich/main.go`: read the env var and build the alert queue
- Test: `lambdas/internal/enrich/handler_test.go`

**Interfaces:**
- Produces: `queue.ReviewAlert{UserID uuid.UUID \`json:"user_id"\`; TransactionID uuid.UUID \`json:"transaction_id"\`}` (Task 2 decodes this)
- Produces: `func (q *SqsQueue) SendReviewAlert(ctx context.Context, userID, txnID uuid.UUID) error`
- Produces: `enrich.Alerter interface { SendReviewAlert(ctx context.Context, userID, txnID uuid.UUID) error }`, plus a compile check `_ Alerter = (*queue.SqsQueue)(nil)`
- Produces: env var `REVIEW_ALERTS_QUEUE_URL` (Task 4 sets it)

- [ ] **Step 1: Add a `fakeAlerts` (records each call; optional `err`) to the test file and set `Alerts` in `newTestHandler` and every other `&Handler{...}` literal.**
- [ ] **Step 2: Write the failing tests:**
  - `TestAlertSentForNeedsReview`: an extraction that validates with a problem (e.g. `kind: transfer`) → exactly 1 alert, with `UserID` = the event's user and `TransactionID` = the key of the one row in `memStore.txns`.
  - `TestNoAlertForProvisional`: a clean extraction → 0 alerts.
  - `TestNoAlertWhenDiscarded`: a discarded extraction → 0 alerts.
  - `TestNoAlertWhenAlreadyDone`: the event's status is already `done` → 0 alerts.
  - `TestNoAlertWhenTxFails`: inject a failure on `MarkEventDone` → 0 alerts, and the record is in `BatchItemFailures`.
  - `TestAlertFailureIgnored`: `fakeAlerts.err` is set → no `BatchItemFailures`, the event ends up `done`, the log contains `"review alert failed"` and the transaction ID, and none of the payload strings from the existing secrets-leak test appear.
- [ ] **Step 3: Run the tests. Expected: they fail to compile (no `Alerts` field).** `cd lambdas && go test ./internal/enrich/`
- [ ] **Step 4: Implement.**
  - In `process`, declare `var alertTxnID uuid.UUID` before `InTx`. Inside the closure, after `MarkEventDone` succeeds, set it to `txnID` when the insert params' `Status == "needs_review"` (keep `insertParams(...)` in a variable to read it).
  - After the success log line, if `alertTxnID != uuid.Nil`, call `h.Alerts.SendReviewAlert`. On error, log with `WarnContext` `"review alert failed"`, `event_id` and `transaction_id`, plus `err`. Still return nil.
- [ ] **Step 5: Wire it up in `cmd/enrich/main.go`.**
  - Read `REVIEW_ALERTS_QUEUE_URL`. If it's empty, `setup` fails with `"%s is not set"`, like the LLM env vars.
  - Set `Alerts: &queue.SqsQueue{Client: sqs.NewFromConfig(cfg), Url: alertsURL}`.
- [ ] **Step 6: Run `cd lambdas && go vet ./... && go test ./...`. Expected: PASS, `gofmt -l .` empty.**
- [ ] **Step 7: Commit locally (no push).**

### Task 2: `GetTelegramIDByUserID` and the bot's alert handler (22c)

**Files:**
- Modify: `lambdas/internal/db/queries/telegram_links.sql`, then `sqlc generate`
- Modify: `lambdas/internal/bot/bot.go`: add the method to the `Links` interface
- Create: `lambdas/internal/bot/alerts.go`
- Test: `lambdas/internal/bot/alerts_test.go`; `bot_test.go` (`fakeLinks` gains the method)

**Interfaces:**
- Consumes: `queue.ReviewAlert` (Task 1); the existing `formatCard`, `cardKeyboard`, `Service.ReviewTransaction` and `review.ErrNotFound`
- Produces: query `-- name: GetTelegramIDByUserID :one` → `SELECT telegram_user_id FROM telegram_links WHERE user_id = sqlc.arg(user_id);` (`user_id` is UNIQUE, and `review_bot` already has SELECT). Go: `GetTelegramIDByUserID(ctx, userID uuid.UUID) (int64, error)`
- Produces: `func (h *Handler) HandleAlerts(ctx context.Context, ev events.SQSEvent) events.SQSEventResponse` (Task 3 calls it)

- [ ] **Step 1: Add the query and run `sqlc generate`. Add the method to `Links` and to `fakeLinks` (a new `chats map[uuid.UUID]int64`; missing → `pgx.ErrNoRows`).**
- [ ] **Step 2: Write the failing tests in `alerts_test.go`:**
  - `TestAlertSendsCard`: linked user, row `needs_review` → 1 `SendMessage` to the linked Telegram ID (a private chat's ID equals the user's ID), with text == `formatCard(row)` and markup == `cardKeyboard(txnID)`. No failures.
  - `TestAlertSkipsUnlinked`: not linked → 0 sends, no failures, `ReviewTransaction` not called.
  - `TestAlertSkipsNotFound`: `ReviewTransaction` returns `review.ErrNotFound` → 0 sends, no failures.
  - `TestAlertSkipsAlreadyReviewed`: row status `confirmed` → 0 sends, no failures.
  - `TestAlertSkipsBadBody`: body `"not json"` and a body with a nil UUID → 0 sends, no failures.
  - `TestAlertRetriesOnError`: a table over a links DB error, a `ReviewTransaction` error and a `SendMessage` error → that record's `MessageId` is in `BatchItemFailures`.
  - `TestAlertBatchPartialFailure`: 3 records where the middle one's send fails → 2 sends, exactly 1 failure (the middle `MessageId`).
- [ ] **Step 3: Run the tests. Expected: they fail to compile (no `HandleAlerts`).** `cd lambdas && go test ./internal/bot/`
- [ ] **Step 4: Implement `HandleAlerts` in `alerts.go`.**
  - Per record: decode the body. Then link lookup (`pgx.ErrNoRows` → skip). Then `ReviewTransaction` (`ErrNotFound` → skip). Then `Status != "needs_review"` → skip. Then `cardKeyboard`: an error here is deterministic, so log it and skip. Then `SendMessage`.
  - Any other error → append the record's `MessageId` to the failures and log `"review alert"` with `transaction_id` and `err`. Never log the card text.
- [ ] **Step 5: Run `cd lambdas && go vet ./... && go test ./...`. Expected: PASS, `gofmt -l .` empty.**
- [ ] **Step 6: Commit locally.**

### Task 3: The bot entry point routes SQS vs Function URL (22d, code)

**Files:**
- Create: `lambdas/internal/bot/invoke.go`
- Test: `lambdas/internal/bot/invoke_test.go`
- Modify: `lambdas/cmd/bot/main.go`: `lambda.Start(h.Invoke)`

**Interfaces:**
- Consumes: `Handle` (existing) and `HandleAlerts` (Task 2)
- Produces: `func (h *Handler) Invoke(ctx context.Context, payload json.RawMessage) (any, error)`

- [ ] **Step 1: Write the failing tests:**
  - `TestInvokeRoutesSQS`: an `events.SQSEvent` (one record, `EventSource: "aws:sqs"`, a valid alert) marshalled to JSON → the result is an `events.SQSEventResponse` and 1 card is sent.
  - `TestInvokeRoutesFunctionURL`: a Function URL POST with a wrong secret, marshalled → the result is an `events.LambdaFunctionURLResponse` with status 401.
  - `TestInvokeRejectsGarbage`: payload `[1,2]` → a non-nil error.
- [ ] **Step 2: Run them. Expected: they fail to compile.**
- [ ] **Step 3: Implement `Invoke`.**
  - Unmarshal into a probe `struct{ Records []struct{ EventSource string \`json:"eventSource"\` } \`json:"Records"\` }`.
  - If there is at least one record and the first `EventSource == "aws:sqs"`, unmarshal into `events.SQSEvent` and return `h.HandleAlerts(...)`.
  - Otherwise unmarshal into `events.LambdaFunctionURLRequest` and return `h.Handle(...)`.
  - Unmarshal errors are returned, wrapped with what was being decoded and never the payload.
- [ ] **Step 4: Change `cmd/bot/main.go` to `lambda.Start(h.Invoke)` and update its package comment (webhook and alert consumer).**
- [ ] **Step 5: Run `cd lambdas && go vet ./... && go test ./...`. Expected: PASS, `gofmt -l .` empty.**
- [ ] **Step 6: Commit locally.**

### Task 4: Terraform, docs, deploy and a real test (22a, 22d infra, 22e)

**Files:**
- Modify: `infra/main/sqs.tf`: alert queue, DLQ, redrive allow policy
- Modify: `infra/main/lambda_enrich.tf`: `sqs:SendMessage` statement and env `REVIEW_ALERTS_QUEUE_URL = aws_sqs_queue.review_alerts.url`
- Modify: `infra/main/lambda_bot.tf`: SQS statement, event source mapping, `reserved_concurrent_executions = 3`, updated comments (the "no queues" line, the header and the concurrency comment: at most 6 Neon connections)
- Modify: `CLAUDE.md`: the infra/main description gains "the review-alerts queue and DLQ", and the `bot` Lambdas line gains "also consumes the review-alerts queue"
- Modify: `docs/design.md`: row 22 → Done with the date

**Interfaces:**
- Consumes: the env var name from Task 1, and the Function URL/SQS routing from Task 3

- [ ] **Step 1: Queues in `sqs.tf`, mirroring the enrich pair.**
  - `aws_sqs_queue.review_alerts_dlq`: retention `345600`, SSE on.
  - `aws_sqs_queue.review_alerts`: retention `86400`, `visibility_timeout_seconds = 60` (6× the bot's 10 s timeout, per AWS guidance), `receive_wait_time_seconds = 20`, SSE on, and a redrive with `maxReceiveCount = 3`.
  - `aws_sqs_queue_redrive_allow_policy.review_alerts_dlq`.
- [ ] **Step 2: IAM, env vars and the mapping.**
  - IAM statements and the enrich env var as listed under Files.
  - `aws_lambda_event_source_mapping.bot_alerts`: batch 5, `["ReportBatchItemFailures"]`, `maximum_concurrency = 2`, `depends_on` the bot role policy.
- [ ] **Step 3: Build all four Lambdas (the CLAUDE.md commands), then `terraform -chdir=infra/main plan`.**
  - Expected: **4 to add** (2 queues, the redrive allow policy, the mapping), at least 4 to change (2 role policies, 2 functions; ingest/sweeper may also show build-stamp changes), **0 to destroy**.
- [ ] **Step 4: CLAUDE.md and design.md edits. Commit, then push. CI applies.**
- [ ] **Step 5: Real test.**
  - Make a small PayNow or NETS QR payment. A transfer always goes to `needs_review`, so a card should arrive in Telegram within about 10 s. Tap Approve and check it resolves.
  - Check `aws logs tail /aws/lambda/kinji-v2-bot --since 15m` (no `"review alert"` errors) and the DLQ depth: `aws sqs get-queue-attributes --queue-url <dlq url> --attribute-names ApproximateNumberOfMessages` → 0.
- [ ] **Step 6: Mark row 22 Done in design.md and commit.**
