# Bot: list transactions (row 23b) — short design

Approved 2026-12-19. Builds on row 23 (`2026-12-18-bot-typed-questions-design.md`).

## Intent

Typed questions like "show me all transactions for food last month" or "my last 5 Grab rides"
return the transactions themselves, not only a total. It's a fourth intent, `list`, on the
existing query spec, so it gets the same date, category and merchant handling, the same Go
validation, the same restating header and the same no-logging rule.

## Goals

- `list` intent: transactions under the filter, newest first.
- As many as fit in one Telegram message; a footer says how many there were and their total.
- An explicit number ("last 5") is respected.

## Non-goals

- **No [More] button** (decided 2026-12-19). It's possible later by packing the filter and an
  offset into `callback_data` (about 27 bytes left for the merchant); not now.
- No new filters (amount ranges, card, direction), no sorting other than newest first.
- `top` and `total` don't change; `top` keeps its 1–5 limit.

## Anti-goals

- The list and the footer disagree (a footer total that doesn't match the rows' rules).
- A reply Telegram rejects for being too long.
- Any question text, merchant typed, or model output in the logs.

## Approaches

1. **AI intent (chosen).** Same spec, one more enum value; the model already reads dates,
   categories and merchants from free text.
2. **Slash command** (`/list food last-month`): instant and free, but needs its own parser for
   category names, merchants and periods. Rejected: questions vary too much.
3. **[More] pagination** (packed `callback_data`, or a saved-query table): deferred; see non-goals.

## Design

- **Spec:** `intent` enum gains `list` (`llm.IntentList`). `limit` applies to `list` too;
  `order` stays `top` only. Schema descriptions and the prompt's intent section say so.
- **Query `ListTransactions :many`:** id, occurred_at, merchant, amount_cents, currency,
  direction, category. The same rows `SpendingTotal` counts: expense-category join, the user,
  `[start_at, end_at)`, the optional category and escaped merchant filters, both directions.
  `ORDER BY occurred_at DESC, id DESC LIMIT row_limit`.
- **`review.List(ctx, userID, f Filter, limit int)`:** clamps `limit` to 1–`MaxListRows`
  (exported const, 100). Wraps errors ("list transactions: %w").
- **Bot:** `answerQuestion`'s `list` branch: limit is `*spec.Limit`, or `review.MaxListRows` if
  nil. Calls `Service.List`, then `Service.Total` with the same filter for the footer, then
  sends `formatList`.
- **`formatList(f, rows, totals)`:**
  - Header `questionHeader("Transactions", f)`, e.g. `<b>Transactions · Food · 1–30 Nov 2026</b>`.
  - One line per row, same shape as `top`: `30 Nov  Toast Box  $6.80`; inflows (refunds) get
    a `+`: `28 Nov  NTUC  +$12.00`. Merchant escaped, "Unknown merchant" when missing.
  - Lines are added until the next one would push the message (with the footer) past
    `maxMessageUnits = 4000` UTF-16 code units, measured on the HTML. Telegram counts UTF-16
    units (an emoji is 2) after parsing, limit 4096; tags and escapes make the HTML overcount,
    so it stays under. (Counting runes was the first plan; a test with emoji merchants showed
    it could reach 4170 units.)
  - Footer: the count is the sum of `TxnCount` over the totals; the amounts are each
    currency's `formatAmount`, joined " · ". All shown: `43 transactions · $412.30`. Not all
    shown (cut by space or by the limit): `Showing 20 of 43 · $412.30`. Singular "1 transaction".
  - No rows: header + "No spending found." (same as the others).
- **Help text:** mentions listing, with an example ("Show my food transactions last month").

## Left to the builder

- Exact schema and prompt wording.
- Whether the footer's "of N" says "transactions" (e.g. `Showing 20 of 43 transactions`); keep
  it on one line.
