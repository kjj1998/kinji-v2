# Bot Typed Questions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Typed questions in the Telegram bot ("how much did I spend on food last month", "highest expense in shopping last month", "how much at Grab last month") get a reply that restates how the question was read and gives the answer.

**Architecture:** A non-command text goes to a new `llm.QueryParser` (one strict structured-output call). The bot validates the returned spec into a `review.Filter`, calls `review.Service.Total` or `Top` (fixed sqlc queries, scoped to the verified user), and formats the reply from a template.

**Tech Stack:** Go (openai-go through `openaicompat`, pgx, sqlc), Terraform, SSM.

**Spec:** `docs/superpowers/specs/2026-12-18-bot-typed-questions-design.md` (row 23 in `docs/design.md`).

## Global Constraints

- Intents: `total`, `top`, `unsupported`. Spec fields: `intent`, `start_date`, `end_date` (`YYYY-MM-DD`, both inclusive), `category` (expense category enum or null), `merchant`, `order` (`highest` | `lowest`), `limit`.
- Dates are Singapore dates: `[start_date 00:00 SGT, end_date + 1 day 00:00 SGT)` as UTC.
- `total` uses the `/spend` rules: expense categories only, refunds net off, one total per currency.
- `top` counts outflows in expense categories only. `limit` is clamped to 1–5 (default 1). `order` defaults to `highest`.
- Merchant filter: case-insensitive contains on `transactions.merchant` only; `%`, `_` and `\` are escaped.
- Never log the question text, the model's reply, the merchant typed, the API key or the token. Errors from the LLM client carry the status code only.
- Button taps, `/review` and `/spend` never call the LLM.
- No migration and no new grants (`review_bot` already has SELECT on `transactions` and `categories`).
- Model `claude-haiku-5-5` at `https://api.anthropic.com/v1/`; LLM request timeout 15 s, `MaxRetries` 1; bot Lambda timeout 30 s.
- **Don't push until Task 4.** Commit locally per task.

## Review Focus

1. **Last day of a range in SGT:** `end_date 2026-11-30` must include a payment at 30 Nov 23:30 SGT. Pinned by `TestPeriodFromDates` (Task 1).
2. **Merchant text with `%` or `_`:** matched literally, not as wildcards. Pinned by `TestEscapeLike` (Task 1).
3. **Model returns a bad spec** (reversed or unparseable dates, a category not in the list, `total` with no dates): the unsupported reply, and no query runs. Pinned by `TestQuestionInvalidSpec` (Task 3).
4. **Question text in logs:** never present, on success or failure. Pinned by `TestQuestionNeverLogsText` (Task 3).
5. **Non-text or empty messages** (a photo, a sticker): help text, no LLM call. Pinned by `TestQuestionSkipsEmptyAndCommands` (Task 3).

---

### Task 1: Queries and review operations

**Files:**
- Modify: `lambdas/internal/db/queries/review.sql`; then `sqlc generate`
- Modify: `lambdas/internal/review/period.go`: `PeriodFromDates` (replaces the `TODO R20d-P3` comment)
- Create: `lambdas/internal/review/query.go`: `Filter`, `Total`, `Top`, `ExpenseCategories`, `escapeLike`
- Modify: `lambdas/internal/review/store.go`: add the new queries to `Queries`
- Test: `lambdas/internal/review/period_test.go`, `lambdas/internal/review/query_test.go`, `fakeStore` in `review_test.go`

**Interfaces:**
- Produces: `func PeriodFromDates(start, end string) (Period, error)`. Label rules: one day `"18 Dec 2026"`; same month `"1–30 Nov 2026"`; same year `"1 Oct – 18 Dec 2026"`; else `"15 Dec 2025 – 18 Jan 2026"` (en dash).
- Produces: `type Filter struct { Period Period; Category *string; Merchant *string }`
- Produces: `func (s *Service) Total(ctx context.Context, userID uuid.UUID, f Filter) ([]db.SpendingTotalRow, error)`
- Produces: `func (s *Service) Top(ctx context.Context, userID uuid.UUID, f Filter, highest bool, limit int) ([]db.TopTransactionsRow, error)`
- Produces: `func (s *Service) ExpenseCategories(ctx context.Context) ([]db.ListExpenseCategoriesRow, error)`
- SQL:
  - `SpendingTotal`: add `count(*) AS txn_count` and `AND (sqlc.narg(merchant)::text IS NULL OR t.merchant ILIKE '%' || sqlc.narg(merchant) || '%' ESCAPE '\')`. `GetSpendingForPeriod` passes a null merchant (unchanged behaviour).
  - `TopTransactions :many`: `id, occurred_at, merchant, amount_cents, currency, category` from transactions joined to `categories` with `type = 'expense'`; `direction = 'outflow'`; user, `start_at`/`end_at`, optional category and merchant as above; `ORDER BY CASE WHEN sqlc.arg(highest)::bool THEN -t.amount_cents ELSE t.amount_cents END, t.occurred_at, t.id LIMIT sqlc.arg(row_limit)`.
  - `ListExpenseCategories :many`: `name, description FROM categories WHERE type = 'expense' ORDER BY name`.

- [ ] **Step 1: Write the SQL and run `sqlc generate`.** Expected: `go build ./...` fails only in `review_test.go` (fakeStore missing methods).
- [ ] **Step 2: Add `TopTransactions` and `ListExpenseCategories` to `fakeStore`, recording the params they receive.**
- [ ] **Step 3: Write the failing tests:**
  - `TestPeriodFromDates` (table):
    - `("2026-11-01","2026-11-30")` → Start `2026-10-31T16:00Z`, End `2026-11-30T16:00Z`, Label `"1–30 Nov 2026"`.
    - `("2026-12-18","2026-12-18")` → Label `"18 Dec 2026"`, End − Start = 24 h.
    - `("2026-10-01","2026-12-18")` → `"1 Oct – 18 Dec 2026"`; `("2025-12-15","2026-01-18")` → `"15 Dec 2025 – 18 Jan 2026"`.
    - Errors: `("2026-12-18","2026-12-01")`, `("2026-13-01","2026-13-02")`, `("","2026-12-01")`, `("18/12/2026","2026-12-18")`.
  - `TestEscapeLike`: `"50%_off\\"` → `"50\\%\\_off\\\\"`; `"Grab"` → `"Grab"`.
  - `TestTotalPassesFilter`: category and merchant `"grab_"` set → params have `Category` valid, `Merchant` = `"grab\\_"` valid, `StartAt`/`EndAt` from the period, `UserID` the caller's. Nil filters → both invalid.
  - `TestTopClampsLimit`: limit `0` → `RowLimit` 1; `3` → 3; `99` → 5. `highest` passes through.
  - `TestExpenseCategories`: returns the store's rows; a store error comes back wrapped (`errors.Is`).
  - Existing `TestGetSpendingForPeriod` still passes and its `SpendingTotal` params have `Merchant` invalid.
- [ ] **Step 4: Run and see them fail.** `cd lambdas && go test ./internal/review/`
- [ ] **Step 5: Implement** `PeriodFromDates` (parse with `time.ParseInLocation("2006-01-02", s, sgt)`), `escapeLike`, `Filter`, `Total`, `Top`, `ExpenseCategories`.
- [ ] **Step 6: Run.** `go vet ./... && go test ./...` Expected: PASS.
- [ ] **Step 7: Commit.**

### Task 2: `llm.QueryParser` and the `openaicompat` method

**Files:**
- Create: `lambdas/internal/llm/query.go` (types, constants), `lambdas/internal/llm/query_prompt.go`, `lambdas/internal/llm/query_schema.go`
- Modify: `lambdas/internal/llm/openaicompat/client.go`: shared `complete`, `ParseQuery`
- Modify: `lambdas/internal/llm/fake/fake.go`: add `QueryParser`
- Test: `lambdas/internal/llm/query_test.go`, `lambdas/internal/llm/openaicompat/client_test.go`

**Interfaces:**
- Produces:
  ```go
  const (IntentTotal = "total"; IntentTop = "top"; IntentUnsupported = "unsupported")
  const (OrderHighest = "highest"; OrderLowest = "lowest")

  type QueryParser interface {
      ParseQuery(ctx context.Context, in QueryInput) (QuerySpec, error)
  }
  type QueryInput struct {
      Text       string     // the user's message, never logged
      Today      time.Time  // formatted in SGT for the prompt as "2026-12-18 (Friday)"
      Categories []Category // expense categories only, with descriptions
  }
  type QuerySpec struct {
      Intent    string  `json:"intent"`
      StartDate *string `json:"start_date"`
      EndDate   *string `json:"end_date"`
      Category  *string `json:"category"`
      Merchant  *string `json:"merchant"`
      Order     *string `json:"order"`
      Limit     *int    `json:"limit"`
  }
  ```
- Produces: `func QuerySchema(categories []Category) map[string]any`, `func QuerySystemPrompt(categories []Category, today time.Time) string`, `func QueryUserMessage(text string) string`.
- Produces: `func (c *Client) ParseQuery(ctx context.Context, in llm.QueryInput) (llm.QuerySpec, error)`; schema name `"query_spec"`; compile check `_ llm.QueryParser = (*Client)(nil)`.
- Produces: `fake.QueryParser{Result llm.QuerySpec; Err error; Inputs []llm.QueryInput}`.
- Prompt rules that must be in the system prompt: today's date; no time range → first of this month to today; "this year" / "so far this year" → 1 January to today; `top` is for highest/lowest/biggest/smallest; anything else → `unsupported`; copy the merchant as typed.

- [ ] **Step 1: Write the failing tests** (`query_test.go`):
  - `TestQuerySchemaShape`: `required` is all 7 keys sorted; `additionalProperties` false; `intent` enum is the 3 intents; `category` is the nullable enum of the given names; `limit` type is `["integer","null"]`; the result encodes with `json.Marshal`.
  - `TestQuerySchemaMatchesSpec`: every `json` tag on `QuerySpec` is a property and vice versa (same approach as `TestSchemaMatchesExtraction`).
  - `TestQuerySystemPrompt`: with today `2026-12-18T02:00Z`, contains `"2026-12-18 (Friday)"`, each category name and description, `"first of this month"`; and `2026-12-17T17:00Z` (already 18 Dec in SGT) also gives `"2026-12-18"`. Same input twice → same string.
- [ ] **Step 2: Write the failing client tests** (`client_test.go`):
  - `TestParseQueryRequestShape`: the request has the system and user messages, `response_format.json_schema.name == "query_spec"`, `strict == true`.
  - `TestParseQueryDecodesReply`: a reply with `intent: "top"`, dates, `order: "lowest"`, `limit: 3` decodes into those pointers; nulls decode to nil.
  - `TestParseQueryErrors`: status 500 with a body containing `"secret-body"` → error contains `"status 500"` and not `"secret-body"`; unknown field in the reply → decode error; finish reason `length` → error.
  - Existing `TestExtract*` tests still pass unchanged.
- [ ] **Step 3: Run and see them fail.** `cd lambdas && go test ./internal/llm/...`
- [ ] **Step 4: Implement.** Move the request/response handling of `Extract` into `func (c *Client) complete(ctx context.Context, system, user, schemaName string, schema map[string]any, out any) error`, keeping every current error message. `Extract` and `ParseQuery` each build their prompts and call it. Reuse `enum`, `nullableEnum`, `nullableStr`, `sortedKeys` from `schema.go`; add a `nullableInt` helper.
- [ ] **Step 5: Run.** `go vet ./... && go test ./...` Expected: PASS.
- [ ] **Step 6: Commit.**

### Task 3: Bot answers typed questions

**Files:**
- Create: `lambdas/internal/bot/questions.go`: `answerQuestion`, `toFilter`, `questionHelpText`
- Modify: `lambdas/internal/bot/commands.go`: default branch of `handleMessage`
- Modify: `lambdas/internal/bot/bot.go`: `Service` gains `Total`, `Top`, `ExpenseCategories`; `Handler` gains `Parser llm.QueryParser`
- Modify: `lambdas/internal/bot/format.go`: `formatTotal`, `formatTop`
- Test: `lambdas/internal/bot/questions_test.go`, `fakeService` in `bot_test.go`, the help-text test at `bot_test.go:586`

**Interfaces:**
- Consumes: Task 1's `PeriodFromDates`, `Filter`, `Total`, `Top`, `ExpenseCategories`; Task 2's `llm.QueryParser`, `QuerySpec`, intent/order constants, `fake.QueryParser`.
- Produces: `func (h *Handler) answerQuestion(ctx context.Context, userID uuid.UUID, chatID int64, text string) error`
- Produces: `func toFilter(spec llm.QuerySpec, categories []string) (review.Filter, error)`: errors say which check failed (`"missing dates"`, `"bad dates"`, `"unknown category"`) and never include the spec's text values.
- Produces: `func formatTotal(f review.Filter, rows []db.SpendingTotalRow) string`, `func formatTop(f review.Filter, highest bool, rows []db.TopTransactionsRow) string`.
- Reply copy:
  - Header, bold, parts joined by `" · "`: for top, `Highest`/`Lowest` first; then merchant as typed (escaped), category, period label. A total with no merchant or category starts with `All spending`.
  - Total lines: `"$412.30 across 18 transactions"` (`"1 transaction"` when one), one line per currency, via `formatAmount`.
  - Top lines: `"14 Nov  Uniqlo  $89.90"` (SGT date `"2 Jan"`, `"Unknown merchant"` when null).
  - No rows: header, then `"No spending found."`
  - `questionHelpText`: says it can answer totals and highest/lowest by category, merchant and dates, with two example questions, then the `helpText` commands.

- [ ] **Step 1: Extend `fakeService` with `Total`, `Top`, `ExpenseCategories` (record filter, highest, limit; canned rows; optional errors). Add `Parser: &fake.QueryParser{}` in `newTestEnv`. Change the help-text test so `"hello"` is no longer in its list.**
- [ ] **Step 2: Write the failing tests** (`questions_test.go`):
  - `TestQuestionTotal`: spec `total`, `2026-11-01`–`2026-11-30`, category `Food`; rows `[{SGD, 41230, 18}]` → one message `"<b>Food · 1–30 Nov 2026</b>\n$412.30 across 18 transactions"`; the filter's category is `Food`, merchant nil.
  - `TestQuestionTotalMerchant`: merchant `"Grab"`, no category → header `"<b>Grab · 1–30 Nov 2026</b>"`; filter merchant `"Grab"`.
  - `TestQuestionTop`: spec `top`, `order: lowest`, `limit: 3`, category `Shopping` → `Top` called with `highest=false`, `limit=3`; reply header `"<b>Lowest · Shopping · 1–30 Nov 2026</b>"` and one line per row.
  - `TestQuestionDefaults`: `top` with nil order and nil limit → `highest=true`, `limit=1`.
  - `TestQuestionNoRows`: empty rows → header + `"No spending found."`
  - `TestQuestionUnsupported`: intent `unsupported` → `questionHelpText`; neither `Total` nor `Top` called.
  - `TestQuestionInvalidSpec` (table: reversed dates, `"2026-13-01"`, nil dates on `total`, category `"Nonsense"`) → `questionHelpText`, no query, log line `"question unsupported"` with a `reason`.
  - `TestQuestionParserError`: parser `Err` set → `failedText` sent, webhook 200.
  - `TestQuestionParserInput`: the parser got the message text, `Today == e.now`, and only the expense categories from `ExpenseCategories` (names and descriptions).
  - `TestQuestionSkipsEmptyAndCommands`: `""`, `"/unknown"`, `"/start"` → `helpText`; parser never called.
  - `TestQuestionNeverLogsText`: question `"secret question grab"` and merchant `"grab"`, across success, unsupported and parser-error runs → logs contain neither string.
  - `TestQuestionEscapesHTML`: merchant `"<b>&"` → header has `"&lt;b&gt;&amp;"`.
- [ ] **Step 3: Run and see them fail.** `cd lambdas && go test ./internal/bot/`
- [ ] **Step 4: Implement.** In `handleMessage`'s default branch: text that is non-empty and doesn't start with `/` goes to `answerQuestion`; everything else keeps `helpText`. `answerQuestion`: load expense categories → `Parser.ParseQuery` → on error return it (existing `failedText` path) → `unsupported` or `toFilter` error: log `InfoContext "question unsupported"` with `reason`, send `questionHelpText` → `Total` or `Top` → send the formatted reply.
- [ ] **Step 5: Run.** `go vet ./... && go test ./...` Expected: PASS.
- [ ] **Step 6: Commit.**

### Task 4: Wiring, infra, docs, deploy

**Files:**
- Modify: `lambdas/cmd/bot/main.go`: env vars `LLM_BASE_URL`, `LLM_MODEL`, `LLM_API_KEY_PARAM`; build `openaicompat.New(Config{..., Timeout: 15 * time.Second, MaxRetries: 1})`; set `Parser`; package comment cites row 23
- Modify: `infra/main/lambda_bot.tf`: SSM `aws_ssm_parameter.bot_llm_api_key` (`/kinji-v2/bot/llm-api-key`, `SecureString`, `value_wo = "placeholder"`, `value_wo_version = 1`); its ARN in the role's SSM read statement; locals `bot_llm_base_url`, `bot_llm_model`; the three env vars; `timeout = 30` with the comment updated
- Modify: `docs/design.md`: row 23 note (no eval, intents `total`/`top`/`unsupported`, merchant filter); section 3 stage 2 intents; section 7 "Bot questions" marked dropped for stage 2; the "move up only if the stage 2 or 3 eval" line reworded

- [ ] **Step 1: Write the Go and Terraform changes.** Run `go vet ./... && go test ./...`, `terraform -chdir=infra/main fmt -check` and `validate`.
- [ ] **Step 2: Update `docs/design.md`.**
- [ ] **Step 3: Commit, push.** On the CI run page the plan summary should read **1 to add, at least 2 to change, 0 to destroy** (the parameter; the Lambda and the role policy). Anything destroyed: stop.
- [ ] **Step 4: Approve the apply, then immediately set the real key in the console** (`/kinji-v2/bot/llm-api-key`). Until then the bot fails init (the placeholder guard), so webhook updates and alerts wait; Telegram and SQS retry them.
- [ ] **Step 5: Real test in Telegram:** the five questions from the spec plus "how much did I spend at Grab last month". Each reply's header shows the right category, merchant and dates. `aws logs tail /aws/lambda/kinji-v2-bot --since 15m` shows no question text.
- [ ] **Step 6: Mark row 23 Done in `docs/design.md` with the date; commit.**
