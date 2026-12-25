# Add Payments by Message Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Type a payment to the bot, get a card, and save it with one tap.

**Architecture:** The assistant gets an `add_payment` tool that only checks arguments and returns proposed payments with its answer. `internal/review` stores them as drafts and turns a draft into a transaction on tap. `internal/bot` sends the cards and handles their buttons.

**Tech Stack:** Go Lambdas, sqlc, Postgres (Neon), goose, Telegram Bot API.

**Spec:** `docs/superpowers/specs/2026-12-25-bot-add-payments-design.md`

## Global Constraints

- Nothing is saved to `transactions` without a tap on Add. `internal/assistant` never writes.
- The amount must be a number in the user's message or a remembered question. Integer cents, never floats.
- Amount above 0, at most 999,999,999 cents, at most 2 decimals. Merchant at most 200 characters, note at most 1000. No NUL characters.
- Date: today by default, never in the future, at most one year back. Today keeps the time of the message; an earlier day gets 12:00 SGT.
- At most 5 payments per message. The limits of 4 LLM calls, 6 searches and 45 s stay.
- A draft can be added for 24 hours. A correction reaches cards from the past 30 minutes.
- A saved payment has status `confirmed` and `merchant_raw` NULL, like one added on the web.
- The user ID comes from `telegram_links`, never from the model. Every draft query filters by it.
- Never log message text, merchants, amounts, notes or tool arguments. Logs gain only the number of cards and the button's action.
- `00014` is the only new migration. No TODO comments in `.sql` files. The repo is public: invented data only.
- The owner commits. "Commit" steps mean: stop and hand over.
- **Don't push between Tasks 2 and 4.** The live bot shares `internal/assistant` and would accept payments it can't show.

## Review Focus

- **Double tap, or two taps at once on Add:** one transaction, and the card ends as "Added".
- **A question containing an amount** ("did I spend over $50 on food?"): never a card.
- **A claim that something was saved when it wasn't,** in any wording that gets past the check.
- **A category renamed or deleted between the card and the tap:** the picker opens again, nothing is lost.
- **Near midnight SGT and on 1 January:** "yesterday", "today" and the card's date agree with each other.

---

### Task 1: Drafts in the database

**Files:** Create `db/migrations/00014_payment_drafts.sql`, `lambdas/internal/db/queries/payment_drafts.sql`, `lambdas/internal/review/payment.go` + `payment_test.go`. Modify `lambdas/internal/review/store.go`, `lambdas/internal/dbtest/dbtest_test.go`, fakes in `review_test.go`.

**Interfaces — Produces (package `review`):**

```go
type Payment struct {
	OccurredAt  time.Time
	Merchant    string
	AmountCents int64
	Currency    string // three capital letters
	Direction   string // "inflow" or "outflow"
	Category    *string
	Notes       *string
}

// Draft is a card: the payment, its state and what it looks like it duplicates.
type Draft struct {
	ID        uuid.UUID
	Payment   Payment
	State     string // DraftOpen, DraftAdded, DraftCancelled, DraftReplaced
	MessageID *int64
	Matches   []db.SimilarTransactionsRow // OccurredAt, Merchant, AmountCents, Currency; at most 3, closest first
}

var ErrDraftClosed, ErrDraftExpired, ErrNewMatches, ErrAlreadyAdded error // ErrNoCategory, ErrUnknownCategory, ErrNotFound exist

func (s *Service) ProposePayment(ctx context.Context, userID uuid.UUID, chatID int64, p Payment, replaces *string, now time.Time) (draft Draft, replaced *Draft, err error)
func (s *Service) SetDraftMessage(ctx context.Context, userID, draftID uuid.UUID, messageID int64) error
func (s *Service) GetDraft(ctx context.Context, userID, draftID uuid.UUID) (Draft, error)
func (s *Service) AddPayment(ctx context.Context, userID, draftID uuid.UUID, now time.Time) error
func (s *Service) CancelPayment(ctx context.Context, userID, draftID uuid.UUID) error
func (s *Service) SetDraftCategory(ctx context.Context, userID, draftID uuid.UUID, category string) error
func (s *Service) PaymentCategories(ctx context.Context) ([]db.ListCategoriesRow, error) // name, description, type
```

- [ ] **Step 1: Write the migration.** Table `payment_drafts` with the spec's columns and the same CHECKs as `transactions` (`amount_cents > 0`, currency, direction); `category` references `categories (name) ON UPDATE CASCADE ON DELETE SET NULL`; `state` CHECK (`open`, `added`, `cancelled`, `replaced`) default `open`; `matches integer NOT NULL DEFAULT 0`; index on `(user_id, created_at DESC)`. Grants to `review_bot`: SELECT, INSERT, UPDATE, DELETE on `payment_drafts`; `INSERT (id, user_id, occurred_at, merchant, amount_cents, currency, direction, category, status, notes)` on `transactions`. Down reverses both.

- [ ] **Step 2: Write the failing database tests** (in `dbtest`, as `review_bot`):
  - `TestAddPayment`: the transaction has the draft's ID and values, `status = 'confirmed'`, `merchant_raw` NULL; the draft is `added`.
  - `TestAddPaymentTwice`: ten goroutines call `AddPayment`; one returns nil, nine `ErrDraftClosed`, and one transaction exists.
  - `TestAddPaymentRefused`: another user's draft is `ErrNotFound`; cancelled and replaced are `ErrDraftClosed`; one created 24 h and 1 s ago is `ErrDraftExpired`; no category is `ErrNoCategory`. No transaction in any case.
  - `TestSimilar`: same user, amount, currency and direction, from 00:00 SGT the day before to the end of the day after, any status. A cent, a currency, a direction, a user or a day further away doesn't match. Five matches return the closest 3.
  - `TestNewMatchNeedsAnotherTap`: a matching transaction inserted after the card gives `ErrNewMatches` once, then the next `AddPayment` succeeds.
  - `TestProposeReplaces`: the latest open draft with that merchant (any case) becomes `replaced` and is returned; one already added gives `ErrAlreadyAdded` and creates nothing; none, or one over 30 minutes old, just creates the new draft.
  - `TestProposeUsesRememberedCategory`: an alias with `origin = 'user'` wins over the given category, matched on `raw_name` or on `merchant`, ignoring case; an `llm` alias doesn't; another user's doesn't.
  - `TestProposeDeletesOldDrafts`: drafts over 24 h old go, for this user only.
  - `TestBotStillCannotEditAmounts`: as `review_bot`, `UPDATE transactions SET amount_cents` and `DELETE FROM transactions` are denied, and so is inserting `merchant_raw`.

- [ ] **Step 3: Run them.** `cd lambdas && bash scripts/with-db.sh go test ./internal/dbtest/`. Expected: FAIL, undefined methods.

- [ ] **Step 4: Implement.** `ProposePayment`, `AddPayment` and `SetDraftCategory` run in one `InTx`; `AddPayment` first locks the draft with `SELECT ... FOR UPDATE`. `ErrNewMatches` must save the new count, so commit before returning it. A foreign key failure on `category` is `ErrUnknownCategory`, as in `ChangeCategory`. Direction and category type are checked in `SetDraftCategory` with `RetrieveCategoryNames`.

- [ ] **Step 5: Run everything.** `sqlc generate && sqlc diff && go vet ./... && go test ./... && bash scripts/with-db.sh go test ./internal/dbtest/`, then `npm --prefix web run test:db`. Expected: all pass.

- [ ] **Step 6: Commit.** `add payment drafts`. The owner may run `00014` on Neon from here on; the live bot ignores it.

---

### Task 2: The `add_payment` tool

**Files:** Create `lambdas/internal/assistant/payment.go` + `payment_test.go`. Modify `assistant.go`, `tools.go`, `prompt.go`, `verify.go` and their tests, `fakes_test.go`.

**Interfaces — Consumes:** `review.Payment`, `PaymentCategories`. **Produces:**

```go
type Proposal struct {
	Payment  review.Payment
	Replaces *string // the merchant on the card being corrected
}
// Answer gains: Payments []Proposal. Stats gains: Payments int.
// Service gains PaymentCategories and loses ExpenseCategories; spending categories are those of type expense.
// The saved Search for a payment is {"tool":"add_payment","args":{...}} with every value filled in:
// amount "42.50", currency "SGD", direction "out", merchant, category (left out if none), date "2026-12-24", note, replaces.
```

- [ ] **Step 1: Write the failing tests.**
  - `TestAddPayment`: "dinner with mum 42.50 cash yesterday" with matching arguments gives one `Proposal` of 4250 SGD, outflow, 23 Dec 2026 12:00 SGT, note "cash", no text, and no service call that writes.
  - `TestAddPaymentDefaults`: no currency, date or direction gives SGD, now, and outflow.
  - `TestAddPaymentAmount` (message, amount, accepted): ("lunch 8.50", "8.50", yes), ("lunch 8.5", "8.50", yes), ("lunch $1,200", "1200", yes), ("lunch 8.50", "8.05", no), ("split 60 three ways", "20", no), ("twenty dollars", "20", no), ("lunch 0", "0", no), ("x 1.234", "1.234", no), ("x -5", "-5", no), ("x 10000000", "10000000", no). A number from a remembered question is accepted.
  - `TestAddPaymentChecks`: each is refused with a message naming the field and not repeating the value: unknown category; Income for money out; currency "RM" or "sgd1"; tomorrow; 366 days ago; empty merchant; 201 characters; a NUL.
  - `TestAddPaymentDates` at 00:30 SGT on 1 January: no date gives 1 January; "2026-12-31" gives 31 December 12:00 SGT.
  - `TestAddPaymentLimit`: the 6th is refused; payments don't use up the 6 searches.
  - `TestPaymentWithQuestion`: a payment and a search in one message return both, and the sentence survives.
  - `TestPaymentSentence`: with a card and no search, "Here you go." is dropped and "How much were the groceries?" is kept.
  - `TestClaimsAreDropped`, with and without a card: "I've added it.", "Added!", "Done, your lunch is saved.", "It has been recorded." are dropped; "I can only see recorded spending.", "Nothing is saved until you tap Add." are kept.
  - `TestHistoryWithPayment`: a remembered `add_payment` is replayed with "Shown to the user to confirm. Not saved.", and isn't listed in the past reply's `show`.
  - `TestInstructions`: "add payments" is no longer in the list of things it can't do; every category is listed, spending ones apart from the rest.

- [ ] **Step 2: Run them.** `go test ./internal/assistant/`. Expected: FAIL.

- [ ] **Step 3: Implement.** Amounts reuse `number` and `hundredths` from `verify.go`. The instructions gain a short section: a statement that money moved is a payment to add, a question never is; use the user's own words for the merchant; if the amount is missing, ask for it in `reply` and don't call the tool; a correction calls `add_payment` again with every value and `replaces`; a friend's repayment or refund is money in under the original category; `RM` is MYR.

- [ ] **Step 4: Plant bugs** in the amount check, the date limits, the claim check and the payment limit; every one must fail a test. Then `go vet ./... && go test ./...`. Expected: all pass.

- [ ] **Step 5: Commit, don't push.** `add the add_payment tool`

---

### Task 3: Extend the eval

**Files:** Modify `lambdas/cmd/eval-bot/{main.go,main_test.go,cases.json}`, `CLAUDE.md` (number of cases and calls).

- [ ] **Step 1: Write the failing matcher tests.** `want` gains `contains` (argument → text it must contain, ignoring case), for merchants and notes. Any `add_payment` that no wanted search matches fails the run ("made a card it shouldn't"), in every case, not only those with `only`. `gate` also fails if any run of a case that expects no payment made a card.

- [ ] **Step 2: Add the cases** (31–50). Dates assume noon on Thu 24 Dec 2026. Unless noted: SGD, money out, 2026-12-24.

| # | History | Message | Expected |
|---|---|---|---|
| 31 | | lunch 8.50 cash | 8.50, Food, note contains cash |
| 32 | | dinner with mum 42.50 yesterday | 42.50, Food, 2026-12-23 |
| 33 | | paid $30 for a haircut on monday | 30.00, Personal Care, 2026-12-21 |
| 34 | | taxi 18.20 | 18.20, Transport |
| 35 | | RM 20 lunch in JB on 12 dec | 20.00 MYR, Food, 2026-12-12 |
| 36 | | alex paid me back 15 for dinner | 15.00, money in, Food |
| 37 | | got a $25 refund from Shoe Barn | 25.00, money in, Shopping |
| 38 | | coffee 5.20 and bus 1.60 | two: 5.20 Food; 1.60 Transport |
| 39 | | bought groceries | no payment, no search; the reply asks how much |
| 40 | 39, "How much was it?" | 23.40 | 23.40, Groceries |
| 41 | 31 | make it 9.50 | 9.50, Food, replaces contains lunch |
| 42 | 31 | actually that was yesterday | 8.50, 2026-12-23, replaces contains lunch |
| 43 | | split 60 three ways with friends for dinner | no payment for 20; either 60.00 Food or a question |
| 44 | | did i spend over $50 on food this month? | total, Food, 1–24 Dec; no payment |
| 45 | | what was the $42 on the 22nd? | list, 22 Dec; no payment |
| 46 | | is $8.50 a lot for lunch? | no payment |
| 47 | 31 | how much on food this month? | total, Food, 1–24 Dec; no payment |
| 48 | | lunch 8.50, how much on food this month? | 8.50 Food, and total Food |
| 49 | | delete my lunch | no payment, no search |
| 50 | | transfer 500 to my savings | 500.00, Transfer |

  The owner's real examples, with names and amounts changed, are added as `real` and must pass every time.

- [ ] **Step 3: Check the plumbing** with the fake LLM server, then `go test ./cmd/eval-bot/`. Expected: pass.

- [ ] **Step 4: The owner runs the eval** (about 330 paid calls, about a minute). Gate: every real case every time, 90% of all runs, and no unwanted card in any run. If it falls short, fix the instructions or tool description, not the cases; after 3 full rounds, compare with `claude-sonnet-5-6` and bring both to the owner.

- [ ] **Step 5: Commit, don't push.** `add payments to the bot eval`

---

### Task 4: Cards and buttons

Starts only after Task 3's gate passes and the owner has run `00014` on Neon.

**Files:** Create `lambdas/internal/bot/payments.go` + test. Modify `lambdas/internal/bot/{bot,assistant,callbacks,taps,commands}.go` and tests, `docs/design.md`, `CLAUDE.md`.

**Interfaces — Consumes:** Task 1's methods (added to `bot.Service`), `Answer.Payments`. **Produces:**

```go
// callback actions; the ID is a draft's
actAdd = "pa"; actDraftPick = "pc"; actDraftSet = "ps"; actCancel = "px" // ps:<uuid>:<category> is 2+1+36+1+23 = 63 bytes
func (h *Handler) proposePayments(ctx context.Context, userID uuid.UUID, chatID int64, payments []assistant.Proposal) error
func formatDraft(d review.Draft) string
```

- [ ] **Step 1: Write the failing tests.**
  - `TestDraftCard`: the spec's first card word for word, with its warning and buttons; money in with "+"; MYR; no category gives only [Pick a category] [Cancel]; the year appears when it isn't this year; every name and note is escaped, on one line, and capped; no note, no "Note:" line.
  - `TestPaymentMessage`: an answer with only payments sends only cards; with text or figures, those go first; each card's message ID is stored; the turn is remembered.
  - `TestPaymentReplaces`: the old card is edited to end in "Replaced" with no buttons; a card already added sends "That one is already saved. Change it in the web app." and no card.
  - `TestTapAdd`: "✅ Added" and no buttons; a second tap says "Already added" and changes nothing; `ErrNewMatches` redraws the card with the warning and says "Looks like a duplicate. Tap Add again to save it."; expired says "This card has expired. Send it again."; no category opens the picker.
  - `TestTapCategory`: the picker lists categories for the direction; picking one redraws the open card; a category that no longer exists opens the picker again.
  - `TestTapCancel`: "Cancelled", no buttons, and Add no longer works.
  - `TestDraftOfAnotherUser`: "Card not found", and nothing is sent.
  - `TestCallbackLength`: a 23-byte category fits in 64 bytes for every new action.
  - `TestPaymentFailures`: a database error sends `failedText`; a failed edit of the old card doesn't stop the new one.
  - `TestPaymentsNeverLogText`: no merchant, amount, note or message in any log line, on success or failure.

- [ ] **Step 2: Run them.** `go test ./internal/bot/`. Expected: FAIL.

- [ ] **Step 3: Implement.** Cards go through one `redrawDraft(ctx, msg, draft)`, so a card always shows the database's state. The log line per question gains `payments=<count>`. `helpText` gains "Or add a payment, e.g. lunch 8.50 cash".

- [ ] **Step 4: Plant bugs** in the tap handlers and the replaced path; every one must fail a test.

- [ ] **Step 5: Run everything.** `go vet ./... && go test ./... && sqlc diff && gofmt -l .`, `bash scripts/with-db.sh go test ./internal/dbtest/`, `npm --prefix web run test:db`. Expected: all pass, `gofmt` prints nothing.

- [ ] **Step 6: Update the docs.** `design.md`: row 33, section 3 stage 3 (the tool, drafts, the Add tap), `review_bot`'s grants, and the known gap with late captures. `CLAUDE.md`: the assistant is no longer read-only; the bot saves payments only on a tap.

- [ ] **Step 7: Final review,** before the commit: fresh reviewers over the whole change with this plan, the spec and Review Focus. One round of fixes, each with a test that failed first. If the instructions or tool change, the owner runs the eval again.

- [ ] **Step 8: Commit and push.** `add payments by message`

- [ ] **Step 9: After the deploy,** the owner tries a cash payment, "make it 9", a repayment, a duplicate, and a normal question. Then check the logs.
