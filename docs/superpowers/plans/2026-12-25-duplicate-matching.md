# Automatic Duplicate Matching Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Attach a bank message to the payment the user already typed, tell them, and let one tap undo it.

**Architecture:** Enrich looks for a match inside the transaction that finishes the event. On a match it links the event instead of inserting a payment, and keeps the bank's version in `payment_matches`. The bot sends the match message from the existing alerts queue. `internal/review` undoes a match.

**Tech Stack:** Go Lambdas, sqlc, Postgres (Neon), goose, SQS, Telegram Bot API.

**Spec:** `docs/superpowers/specs/2026-12-25-duplicate-matching-design.md`

## Global Constraints

- A candidate has no row in `transaction_sources`, a NULL `merchant_raw`, the same user, amount, currency and direction, and no whole word "cash" in its notes (any case).
- Window: 00:00 SGT the day before the event's `received_at` to the end of the day after. The closest in time wins, then the lowest ID.
- No matching when the bank message's amount, currency or direction failed a check, or its amount is 0.
- A match changes only `merchant_raw`, `card` and `updated_at` on the user's payment.
- A bank payment is always either saved by itself or attached. One payment has at most one bank message.
- Matching, Add and Not the same first take the same per-user lock: `pg_advisory_xact_lock(hashtextextended(user_id::text, 0))`.
- `review_bot` still can't change a saved amount or delete a transaction.
- Logs and errors hold IDs and outcomes only: never merchants, amounts or notes.
- `00015` is the only new migration. No TODO comments in `.sql` files. The repo is public: invented data only.
- The owner commits. "Commit" steps mean: stop and hand over.
- **Don't push between Tasks 1 and 3:** the live bot would skip match alerts, so matches would be silent.

## Review Focus

- **Two equal purchases, one typed, two bank messages:** one match and one new payment, never two on one.
- **The bank message arrives while Add is being tapped:** matched or warned about, never two silent copies.
- **Not the same, twice or at once:** one new payment, and the totals are right.
- **Near midnight SGT and on 1 January:** the window's edges.
- **A category renamed or deleted between the match and the undo:** the bank's payment is still created, and goes to review if it has no category.

---

### Task 1: Match on arrival

**Files:** Create `db/migrations/00015_payment_matches.sql`, `lambdas/internal/db/queries/payment_matches.sql`, `lambdas/internal/enrich/match.go`, `lambdas/internal/dbtest/match_test.go`. Modify `lambdas/internal/enrich/{handler,validate}.go` and tests, `lambdas/internal/queue/{message,queue}.go`, `lambdas/scripts/with-db.sh`.

**Interfaces — Produces:**

```go
// queue
type ReviewAlert struct {
	UserID        uuid.UUID  `json:"user_id"`
	TransactionID uuid.UUID  `json:"transaction_id"`
	MatchedEvent  *uuid.UUID `json:"matched_event,omitempty"` // set when a bank message was matched to the transaction
}
func (q *SqsQueue) SendMatchAlert(ctx context.Context, userID, txnID, eventID uuid.UUID) error

// enrich
// Outcome gains: Matchable bool // amount, currency and direction all passed their checks, and the amount isn't 0
// Alerter gains SendMatchAlert. TxQueries gains LockUserPayments, FindMatch, AttachBankDetails, InsertPaymentMatch.

// db (sqlc)
LockUserPayments(ctx, userID uuid.UUID) error
FindMatch(ctx, FindMatchParams) (uuid.UUID, error) // UserID, AmountCents, Currency, Direction, OccurredAt, StartAt, EndAt; pgx.ErrNoRows when none
```

- [ ] **Step 1: Write the migration.** `payment_matches`: `capture_event_id` uuid PRIMARY KEY, references `capture_events` ON DELETE CASCADE; `user_id` references `users` ON DELETE CASCADE; `transaction_id` references `transactions` ON DELETE CASCADE, indexed; then `occurred_at`, `merchant_raw`, `merchant`, `amount_cents`, `currency`, `direction`, `category`, `llm_category`, `card`, `status`, `confidence`, `notes` with the types and CHECKs of `transactions`, both categories `ON UPDATE CASCADE ON DELETE SET NULL`; `state` CHECK (`matched`, `separated`) default `matched`; `created_at`. Grants: `enrich` INSERT; `review_bot` SELECT and UPDATE (`state`) here, UPDATE (`transaction_id`) on `transaction_sources`, INSERT (`merchant_raw`, `card`, `llm_category`, `confidence`) and UPDATE (`merchant_raw`, `card`) on `transactions`. Down reverses all of it.

- [ ] **Step 2: Give the tests the enrich role.** `with-db.sh` also creates `enrich_test` IN ROLE `enrich` and exports `TEST_ENRICH_URL`. `match_test.go` runs the real `enrich.Handler` over that pool, with a fake extractor and fake alerts.

- [ ] **Step 3: Write the failing tests.**
  - `TestMatch`: a typed payment, then a bank message for it. One transaction remains, with the typed name, amount, category, note, date and status, plus the bank's raw name and card. The event is `done` and linked to it, `payment_matches` holds the bank's version, and only a match alert is sent, even when the bank's version is `needs_review`.
  - `TestMatchRule` (each gives a separate payment): a cent more; USD; money in; another user; the last second before the window and the first after it; note "Cash" and "paid cash"; a payment that came from a bank message. These do match: note "cashback deal", both edges of the window, and one added on the web (same columns, own ID).
  - `TestMatchClosest`: of three equal payments the closest is used; the next bank message takes the next closest; the fourth becomes its own payment.
  - `TestMatchTwoAtOnce`: two events for one typed payment, handled at the same time: one match, one new payment.
  - `TestMatchRedelivered`: the same event three times: one match, one alert.
  - `TestMatchKeepsAliases`: the bank's raw name is remembered with the model's name and category, never the typed ones.
  - `TestNotMatchable` (unit, `validate_test.go`): each amount, currency or direction problem, and amount 0, gives `Matchable` false; no category, a transfer or low confidence leaves it true.
  - `TestMatchAlertFails` (unit): logged, and the record isn't retried.
  - `TestMatchNeverLogsText` (unit): no merchant, amount or note in any log line.

- [ ] **Step 4: Run them.** `cd lambdas && go test ./internal/enrich/ && bash scripts/with-db.sh go test ./internal/dbtest/`. Expected: FAIL.

- [ ] **Step 5: Implement.** In `process`, after `LockCaptureEvent` and before `InsertTransaction`: if `Matchable`, lock the user, find a match (`FOR UPDATE`), and either attach or fall through to today's path. The day window is computed as in `review.similar`; move that helper to one shared place. The log's `outcome` is `matched`.

- [ ] **Step 6: Plant bugs** in every condition of the rule, the lock and the alert choice; each must fail a test. Then `sqlc diff`, `go vet ./... && go test ./...`, the database tests, and `npm --prefix web run test:db`. Expected: all pass.

- [ ] **Step 7: Commit, don't push.** `match bank messages to typed payments`

---

### Task 2: Undo a match

**Files:** Create `lambdas/internal/review/match.go`. Modify `lambdas/internal/review/{store,payment}.go`, `lambdas/internal/db/queries/payment_matches.sql`, `lambdas/internal/dbtest/match_test.go`, the fake in `review_test.go`.

**Interfaces — Produces (package `review`):**

```go
type Match struct {
	EventID       uuid.UUID
	TransactionID uuid.UUID
	Yours         Payment // as it is now
	BankMerchant  string  // the raw name, "" when the message had none
	BankCard      string
	Separated     bool
}

var ErrAlreadySeparated error // ErrNotFound: no such match for this user, or the payment was deleted

func (s *Service) GetMatch(ctx context.Context, userID, eventID uuid.UUID) (Match, error)
// SeparateMatch saves the bank's payment by itself and returns its ID.
func (s *Service) SeparateMatch(ctx context.Context, userID, eventID uuid.UUID) (uuid.UUID, error)
```

- [ ] **Step 1: Write the failing tests** (real Postgres, as `review_bot`):
  - `TestSeparate`: the new payment equals the one enrich writes without a match, column by column (run both ways and compare). The event is linked to it, the user's payment has no raw name or card and is otherwise unchanged, and the state is `separated`.
  - `TestSeparateTotals`: spending is counted once after a match and twice after separating.
  - `TestSeparateTwice`: ten at once: one succeeds, nine `ErrAlreadySeparated`, one new payment.
  - `TestSeparateAfterEdit`: an amount, name or category changed since stays; the bank's payment has its own values.
  - `TestSeparateRefused`: another user's match and a deleted payment are `ErrNotFound`, and nothing is created.
  - `TestSeparateCategoryGone`: a renamed category follows; a deleted one gives `needs_review` with no category.
  - `TestAddWaitsForMatching`: Add tapped while a bank message for the same payment is being saved gives `ErrNewMatches`, not a second payment.
  - `TestBotStillCannotEditAmounts` still passes; add an `INSERT` with `reviewed_at`, which is refused.

- [ ] **Step 2: Run them.** Expected: FAIL.

- [ ] **Step 3: Implement.** `AddPayment` and `SeparateMatch` call `LockUserPayments` first in their transaction.

- [ ] **Step 4: Plant bugs** in the user scoping, the state check, both locks and the clearing of the bank's details. Then run the full set from Task 1 Step 6. Expected: all pass.

- [ ] **Step 5: Commit, don't push.** `undo a match`. The owner runs `00015` on Neon.

---

### Task 3: The message and the button

**Files:** Create `lambdas/internal/bot/matches.go` + test. Modify `lambdas/internal/bot/{alerts,bot,callbacks,taps}.go` and tests, `docs/design.md`, `CLAUDE.md`.

**Interfaces — Consumes:** `ReviewAlert.MatchedEvent`, `GetMatch`, `SeparateMatch`. **Produces:** callback `nm:<event>`.

- [ ] **Step 1: Write the failing tests.**
  - `TestMatchMessage`: the spec's message word for word, with its button. Without a card the "Bank:" line has only the name, without a name only the card, and with neither the line is left out. Names are escaped, on one line and capped.
  - `TestMatchAlert`: sent to the linked chat. An unlinked user, a deleted payment or a match already separated is skipped. A database or Telegram error is retried. An alert without `matched_event` behaves as today.
  - `TestTapNotTheSame`: the message becomes the spec's "Kept as two payments" with both payments and no button; a review card follows only when the bank's payment is `needs_review`.
  - `TestTapNotTheSameAgain`: "Already kept as two", and nothing is sent. A deleted payment: "That payment was deleted".
  - `TestTapNotTheSameRedrawFails`: the popup still says "Kept as two", and the failure is logged.
  - `TestMatchesNeverLogText`: no name, amount or note in any log line, on success or failure.

- [ ] **Step 2: Run them.** Expected: FAIL.

- [ ] **Step 3: Implement,** reusing `formatPayment`, `formatCard`, `cardKeyboard` and the tap helpers.

- [ ] **Step 4: Plant bugs,** then run the full set from Task 1 Step 6 and build all four Lambdas. Expected: all pass.

- [ ] **Step 5: Update the docs.** `design.md`: a new row 35, the enrich section's cross-source paragraph, the known gap under "Adding payments", both roles' grants, and the open question on the time window. `CLAUDE.md`: the alerts queue also carries match alerts.

- [ ] **Step 6: Final review,** before the commit: fresh reviewers over the whole change with this plan, the spec and Review Focus. One round of fixes, each with a test that failed first.

- [ ] **Step 7: Commit and push.** `tell the user about matches`

- [ ] **Step 8: After the deploy,** the owner types a real purchase before its bank message arrives and checks the message. Then check the logs and queues.
