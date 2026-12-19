# Bot List Transactions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** "Show me all transactions for food last month" gets the transactions themselves, newest first, as many as fit in one Telegram message, with a count-and-total footer.

**Architecture:** A fourth intent, `list`, on row 23's query spec. The bot validates it with the existing `toFilter`, calls a new `review.List` (fixed sqlc query, same rows as `SpendingTotal`) and `review.Total` for the footer, and `formatList` fills the message up to a rune budget.

**Tech Stack:** Go (pgx, sqlc, openai-go through `openaicompat`).

**Spec:** `docs/superpowers/specs/2026-12-19-bot-list-transactions-design.md` (row 23b; builds on `2026-12-18-bot-typed-questions-design.md`).

## Global Constraints

- Intents: `total`, `top`, `list`, `unsupported`. `order` is for `top` only; `limit` applies to `top` and `list`.
- `list` rows = the rows `SpendingTotal` counts: expense categories, both directions, same date and filter rules. Newest first (`occurred_at DESC, id DESC`).
- `list` limit: the model's number clamped to 1–`review.MaxListRows` (100); nil → 100. `top` keeps 1–5.
- Message budget: `maxMessageUnits = 4000` UTF-16 code units (Telegram's unit; an emoji is 2), measured on the final HTML.
- Footer: `43 transactions · $412.30` when every row is shown; `Showing 20 of 43 · $412.30` otherwise; "1 transaction"; currencies joined " · ".
- Inflows show `+` before the amount. Merchant escaped; "Unknown merchant" when missing.
- No [More] button. No migration, no new grants, no infra change.
- Never log the question text, merchant typed, or model output.
- No TODO comments in `.sql` files (they leak into sqlc output).

## Review Focus

1. **A month with 150 food transactions:** the reply stays under 4,096 characters and the footer says `Showing N of 150`. Pinned by `TestFormatListFillsBudget` (Task 3).
2. **Long or HTML-heavy merchants** (`A&W <Jewel>` repeated): the budget is measured after escaping, so it still fits. Pinned by `TestFormatListFillsBudget` (escaped rows) (Task 3).
3. **Refunds in the list:** shown with `+`, and the footer total is net, matching `total`. Pinned by `TestQuestionList` (Task 3).
4. **"last 5 Grab rides"** (explicit limit): 5 rows, footer `Showing 5 of 12`. Pinned by `TestQuestionListLimit` (Task 3).
5. **`list` with `order` set by the model:** ignored, still newest first. Pinned by `TestQuestionListIgnoresOrder` (Task 3).

---

### Task 1: Query and `review.List`

**Files:**
- Modify: `lambdas/internal/db/queries/review.sql`; then `sqlc generate`
- Modify: `lambdas/internal/review/store.go`, `lambdas/internal/review/query.go`
- Test: `lambdas/internal/review/query_test.go`, `fakeStore` in `review_test.go`

**Interfaces:**
- Produces: `db.ListTransactionsRow{ID, OccurredAt, Merchant pgtype.Text, AmountCents, Currency, Direction, Category pgtype.Text}`; `review.MaxListRows = 100`; `func (s *Service) List(ctx, userID uuid.UUID, f Filter, limit int) ([]db.ListTransactionsRow, error)`.

- [ ] **Step 1: `ListTransactions :many`** in `review.sql`: the columns above; `SpendingTotal`'s join and WHERE (no direction filter); `ORDER BY t.occurred_at DESC, t.id DESC LIMIT sqlc.arg(row_limit)`. Run `sqlc generate`. Add `ListTransactions` to `Queries` in `store.go` and to `fakeStore` (record params, canned rows, optional error).
- [ ] **Step 2: Write the failing tests:**
  - `TestListClampsLimit`: `0` → `RowLimit` 1; `20` → 20; `500` → 100.
  - `TestListPassesFilter`: category set and merchant `"grab_"` → `Category` valid, `Merchant` `"grab\\_"`, period and user passed through.
  - `TestListError`: store error comes back wrapped (`errors.Is`), message contains `"list transactions"`.
- [ ] **Step 3: Run, see them fail.** `cd lambdas && go test ./internal/review/`
- [ ] **Step 4: Implement `List`** (clamp, `optionalText`, `merchantPattern`, wrap).
- [ ] **Step 5: Run.** `go vet ./... && go test ./...` → PASS. Commit.

### Task 2: `list` in the query spec

**Files:**
- Modify: `lambdas/internal/llm/query.go`, `query_schema.go`, `query_prompt.go`
- Test: `lambdas/internal/llm/query_test.go`

**Interfaces:**
- Produces: `llm.IntentList = "list"`; `Intents` = `total, top, list, unsupported` (this order).

- [ ] **Step 1: Update the tests:** `TestQuerySchemaFields` wants the intent enum `total, top, list, unsupported`; `TestQuerySystemPrompt` wants the prompt to contain `"list"` and `"newest first"`.
- [ ] **Step 2: Run, see them fail.** `go test ./internal/llm/`
- [ ] **Step 3: Implement:**
  - the constant and `Intents`
  - `descQueryIntent` adds `list: the transactions themselves ("show my food transactions last month", "my last 5 grab rides")`
  - `descQueryLimit` covers `top` and `list`
  - the prompt's Intent section: three kinds of question; `list` returns transactions newest first; `order` only for `top`
- [ ] **Step 4: Run.** `go vet ./... && go test ./...` → PASS. Commit.

### Task 3: Bot `list` branch and `formatList`

**Files:**
- Modify: `lambdas/internal/bot/bot.go` (`Service.List`), `questions.go`, `format.go`
- Test: `lambdas/internal/bot/questions_test.go`, `format_test.go`, `fakeService` in `bot_test.go`

**Interfaces:**
- Consumes: `review.List`, `review.MaxListRows`, `llm.IntentList` (Tasks 1–2); `review.Total`, `questionHeader`, `formatAmount`.
- Produces: `func formatList(f review.Filter, rows []db.ListTransactionsRow, totals []db.SpendingTotalRow) string`; `const maxMessageUnits = 4000`.

- [ ] **Step 1: Extend `fakeService` with `List`** (records filter and limit, canned rows, optional error).
- [ ] **Step 2: Write the failing tests:**
  - `TestQuestionList`: spec `list`, Nov, category `Food`; rows `[30 Nov Toast Box 680 outflow, 28 Nov NTUC 1200 inflow]`; totals `[{SGD, -520, 2}]` → `"<b>Transactions · Food · 1–30 Nov 2026</b>\n30 Nov  Toast Box  $6.80\n28 Nov  NTUC  +$12.00\n2 transactions · -$5.20"`. `List` called with limit 100; `Total` with the same filter.
  - `TestQuestionListLimit`: `limit: 5`, 5 rows, totals count 12 → `List` limit 5, footer `Showing 5 of 12 · …`.
  - `TestQuestionListIgnoresOrder`: `order: lowest` on `list` → `List` still called; no `Top` call.
  - `TestQuestionListNoRows`: → header + `"No spending found."`
  - `TestQuestionListServiceErrors`: `List` or `Total` failing → `failedText`.
  - `TestFormatListFillsBudget` (table: 150 plain rows; 150 rows with merchant `A&W <Jewel> Restaurant Pte Ltd`) → at most 4000 UTF-16 units (and ≤ 4096 after unescaping), the footer is the last line and says `Showing N of 150`, N equals the number of row lines, and N > 50 for plain rows.
  - `TestFormatListOneTransaction`: footer `1 transaction · $6.80`.
  - `TestFormatListCurrencies`: totals SGD and USD → footer ends `$412.30 · USD 20.00`.
  - Extend `TestQuestionNeverLogsText` and `TestQuestionEscapesHTML` with a `list` case.
- [ ] **Step 3: Run, see them fail.** `go test ./internal/bot/`
- [ ] **Step 4: Implement:**
  - `Service.List` in the interface.
  - `answerQuestion` accepts `llm.IntentList`. Its branch: limit = `*spec.Limit` or `review.MaxListRows`; `List`, then `Total`; send `formatList`.
  - `formatList`: build the footer first, then add rows while `header + rows + next + footer` stays within `maxMessageUnits`. "Showing" when fewer rows are shown than the footer's count.
  - `questionHelpText` gains "Show my food transactions last month".
- [ ] **Step 5: Run.** `go vet ./... && go test ./...` → PASS. Commit.

### Task 4: Docs, deploy, real test

- [ ] **Step 1: `docs/design.md`:** section 3 stage 2 adds `list`; add row 23b (no [More], decided 2026-12-19; how to add it later).
- [ ] **Step 2: Push.** CI plan: **0 to add, 1 to change, 0 to destroy** (the bot Lambda's code).
- [ ] **Step 3: Real test in Telegram:** "show me all transactions for food last month", "my last 5 grab transactions", a category with more rows than fit. Check headers, `+` refunds, footers. `aws logs tail /aws/lambda/kinji-v2-bot --since 15m` shows no question text.
