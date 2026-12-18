# Bot stage 2: typed questions (row 23)

Status: Proposed 2026-12-18. Implements design.md section 3 "Review bot", stage 2.

## Intent

Ask the Telegram bot spending questions in plain words instead of only `/spend`. One LLM call
turns the text into a query spec; Go validates it, runs a fixed sqlc query and formats the reply.
Same split as enrich: the LLM extracts, Go verifies.

No eval set (changes design.md row 23 and section 7 "Bot questions"). Quality is judged by use:
every reply restates how the question was read, so a wrong date, category or merchant is visible
at once.

## Questions it must answer

From the user, verbatim:

- how much did i spend on food last month
- how much did i spend on personal care in jun 2026
- Total spending on food so far this year
- what is the highest expense in shopping last month
- what is the lowest transaction in food last month

Plus a merchant filter: "how much did I spend at Grab last month".

## Goals, non-goals, anti-goals

- **Goals:** totals and highest/lowest transactions, filtered by any mix of one category, one
  merchant and one date range.
- **Non-goals:** breakdowns by category or merchant (`/spend` does categories), review questions
  (`/review` does that), follow-ups and multi-step questions (stage 3, row 26), writes of any
  kind, an eval set.
- **Anti-goals:** the model writing SQL, doing arithmetic, choosing the user, or retyping amounts
  and merchant names in the reply. A reply that hides how the question was read.

## Approaches

- **A. The model writes the dates (chosen).** The prompt carries today's date in Singapore time;
  the spec has `start_date` and `end_date` (`YYYY-MM-DD`, both inclusive). Covers any phrasing
  ("last month", "Jun 2026", "since 1 Oct", "last 2 weeks") with no extra code. Risk: a wrong
  date, made visible by the echoed reply.
- **B. The model picks a named period** (`last_month`, `month:2026-06`, `year_to_date`) and Go
  computes the dates. Exact date math, but every new phrasing needs code. Rejected: less coverage
  for more code.
- **C. No LLM, regex parsing.** Rejected: brittle, and drops the AI part of the project.

## The query spec

The model's strict structured output (every field present; unused fields are null):

| Field | Type | Meaning |
|---|---|---|
| `intent` | `total` \| `top` \| `unsupported` | Sum of spending, or the highest/lowest transactions, or neither |
| `start_date` | string \| null | `YYYY-MM-DD`, inclusive |
| `end_date` | string \| null | `YYYY-MM-DD`, inclusive |
| `category` | enum of expense category names \| null | Category filter |
| `merchant` | string \| null | Merchant as the user typed it, e.g. `grab` |
| `order` | `highest` \| `lowest` \| null | For `top` only |
| `limit` | integer \| null | For `top` only: how many rows the user asked for |

Prompt rules: today's date (Singapore) is given; no time range means the current month so far;
"this year" means 1 January to today. The category enum holds **expense categories only** (with
descriptions in the prompt), since both intents count expenses only. *(My call: an income
category in the enum could only ever return zero.)*

## How Go handles it

1. **Routing.** A text message that doesn't start with `/` goes to the parser. Unknown `/`
   commands still get the help text. `/review`, `/spend` and button taps are unchanged and never
   call the LLM.
2. **Validation.** Dates must parse and `start_date <= end_date`; both are required for `total`
   and `top`. The category must exist (Go checks against the loaded list, not just the schema).
   `order` defaults to `highest`; `limit` is clamped to 1-5, default 1. A spec that fails
   validation gets the same reply as `unsupported`, and the reason is logged (not the text).
3. **Dates to timestamps.** `start_date` 00:00 Singapore to the day after `end_date` 00:00
   Singapore, as a half-open UTC range, the same shape `Period` already uses.
4. **Merchant match.** Case-insensitive contains on the cleaned `transactions.merchant` column;
   `%`, `_` and `\` in the user's text are escaped first. Rows with a NULL merchant never match.
   *(My call: cleaned column only, not `merchant_raw`, so "grab" doesn't match on bank codes.)*
5. **Queries** (fixed sqlc, scoped to the verified user):
   - **total:** same rules as `/spend` (`SpendingTotal`): expense categories only, refunds net
     off, one total per currency. Gains an optional merchant filter and a transaction count.
   - **top:** new query. Outflows in expense categories only (so a refund is never "lowest"),
     optional category and merchant, ordered by `amount_cents` (desc or asc), then `occurred_at`,
     `id`; `LIMIT` 1-5. *(Mixed currencies sort by raw cents; acceptable at current volume.)*
6. **Reply** (HTML, existing escaping), always restating the reading:

   ```
   Food · 1–30 Nov 2026
   S$412.30 across 18 transactions
   ```
   ```
   Highest in Shopping · 1–30 Nov 2026
   14 Nov  Uniqlo  S$89.90
   ```
   With a merchant the header reads e.g. `Grab · Transport · 1–30 Nov 2026`. No matches gives the
   header plus "No spending found." `unsupported` gets a fixed reply listing what can be asked,
   with a pointer to `/spend` and `/review`.
7. **Failures.** LLM error or timeout: the existing "something went wrong" reply. The webhook
   still returns 200 (no Telegram redelivery loop).

## Where the code goes

- **`internal/llm`:** a second interface beside `Extractor`, e.g.
  `QueryParser.ParseQuery(ctx, QueryInput) (QuerySpec, error)`, with its own prompt and schema.
  `QueryInput` carries the text, today's date and the expense categories.
- **`internal/llm/openaicompat`:** `Client` implements both. The request/response handling in
  `Extract` moves into a shared private helper so error handling (status code only, no bodies)
  stays in one place.
- **`internal/review`:** the operations package keeps owning queries and user scoping: a filter
  type (period, optional category, optional merchant) and two methods, total and top. The bot maps
  the validated spec onto it. A constructor builds a `Period` from two dates.
- **`internal/bot`:** the default branch of `handleMessage`, validation, the reply formatters, a
  `Parser` field on `Handler`.
- **`db/queries/review.sql`:** extend `SpendingTotal`, add the top query, and a category query
  that includes descriptions. `review_bot` already has SELECT on transactions and categories: no
  migration, no new grants.
- **`cmd/bot` and `infra/main/lambda_bot.tf`:** new SSM SecureString `/kinji-v2/bot/llm-api-key`
  (write-only placeholder, real key set in the console), `LLM_BASE_URL`, `LLM_MODEL`
  (`claude-haiku-5-5`, same as enrich), `LLM_API_KEY_PARAM`; the bot role may read the new
  parameter; Lambda timeout 10 s to 30 s. LLM request timeout 15 s, `MaxRetries` 1. No cost at
  rest.
- **`docs/design.md`:** row 23 note (no eval, intents as built), section 3 stage 2 intents,
  section 7 "Bot questions" removed or marked dropped, and the "move up only if the stage 2 or 3
  eval" line reworded.

## Rules carried over

- Never log the question text, the model's reply, the API key or the token. Logs carry IDs,
  intent and validation reasons only. LLM errors carry the status code only.
- The user ID comes from `telegram_links`, never the model.
- Money math stays in Postgres in integer cents.

## Left to the builder

Exact prompt wording, Go type and function names, file split inside each package, reply copy for
`unsupported`, and test layout (fake parser through the interface, as with enrich).
