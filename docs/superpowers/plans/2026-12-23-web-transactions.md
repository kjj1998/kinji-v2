# Web Transactions Page (Slice 2) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `/transactions` lists a month's transactions with filters, and lets the owner edit
(including renaming the merchant), remember, delete and add them.

**Architecture:** The route loader calls server functions, which take `user_id` from the session
and run plain SQL as the `app` role. Query functions take `sql` as an argument, so tests run them
against a real throwaway Postgres. One form module validates input in both the drawer and the
server. Filters live in the URL.

**Tech Stack:** As slice 1, plus `ag-grid-community` and `ag-grid-react` 37 (MIT). Dates use the
native `datetime-local` input, so no `@mantine/dates`. Route loaders, so no TanStack Query.

**Spec:** `docs/superpowers/specs/2026-12-19-web-app-design.md` (Transactions, Look and feel,
Constraints). `docs/design.md` milestone 4, row 28.

## Global Constraints

- `user_id` comes from `requireSessionUserId()`, never from the request. Every query filters on it.
- Plain SQL, values only as template parameters, columns listed explicitly, row types beside the query. No ORM or codegen, no migrations in this slice.
- Money is integer cents. Dollar strings are parsed as strings, never through floats.
- Stored in UTC, shown and entered in SGT (+08:00). A month is an SGT calendar month as a half-open UTC range.
- Never log or return SQL error text, connection details, merchants, notes or amounts. Log the SQLSTATE only.
- Same end state as the bot (`lambdas/internal/review/review.go`, `queries/review.sql`) for category changes and remembered merchants.
- `app` may UPDATE only: `merchant, category, amount_cents, direction, occurred_at, notes, status, reviewed_at, updated_at`.
- Copy: sentence case, plain verbs. Errors say what happened and what to do.
- The owner commits. "Commit" steps mean: stop and hand over.

## Decisions made in this plan

- **`updated_at` travels as text** (`updated_at::text AS version`, compared with `updated_at = ${version}::text::timestamptz`). A JS `Date` drops microseconds; checked on Postgres 18, comparing with one matches 0 rows, so every save would look like a conflict.
- **Saving needs a category and an amount above 0.** Save moves a row out of `needs_review`, so a row saved without a category would leave the inbox and still count in no total. Merchant may be blank (stored as NULL).
- **Editing keeps the seconds.** The input has minute precision, so `occurred_at` only changes when its minute does.
- **Add is safe to repeat:** the drawer creates the id when it opens, and the INSERT uses `ON CONFLICT (id) DO NOTHING`, so a double click or retry adds one row.
- **SQL is tested on real Postgres**, in a throwaway container with the real migrations and a login role in `app`. This also tests the grants.

## Review Focus

1. **The row changed in Telegram while the drawer was open:** nothing is overwritten; the drawer says so and reloads the row. Pinned in Task 2.
2. **The database is unreachable or a query fails:** the page shows a plain message, and the browser never receives SQL text or a hostname (TanStack Start sends `error.message` to the client). Pinned in Task 3.
3. **A payment just before or after midnight SGT on the 1st** lands in the right month. Pinned in Tasks 1 and 2.
4. **`%`, `_` or `\` in the merchant filter** matches literally. Pinned in Task 2.
5. **The session expires while the drawer is open:** Save goes to `/login`, not a crash. Pinned in Task 3.

## File structure

```
web/src/lib/money.ts                 parseDollars, formatDollars, formatAmount
web/src/lib/sgt.ts                   month ranges, datetime-local <-> UTC, display
web/src/lib/merchant.ts              normalizeRawName, canRemember
web/src/lib/transaction-form.ts      form type and validation, shared by client and server
web/src/server/db/transactions.ts    SQL and row types
web/src/server/db/transactions.db.test.ts   real-Postgres tests
web/src/server/data-fn.ts            runAsUser: session, redirect, safe errors
web/src/server/transactions.ts       server functions
web/src/components/TransactionsGrid.tsx, TransactionDrawer.tsx
web/src/routes/_authed/transactions.tsx
web/scripts/test-db.sh  web/vitest.db.config.ts
```

---

### Task 1: Money, time, merchant and form rules

**Files:** Create `web/src/lib/{money,sgt,merchant,transaction-form}.ts`, each with a `.test.ts`.

**Interfaces (produces):**

```ts
// money.ts
parseDollars(s: string): number | null            // cents; null when not a valid amount
formatDollars(cents: number): string              // 123456 -> "1234.56" (for the input)
formatAmount(cents: number, currency: string): string // "$1,234.56"; "USD 12.30"
// sgt.ts
type Month = string                               // "2026-12"
parseMonth(s: unknown): Month | null
currentMonth(now: Date): Month
monthRange(m: Month): { start: Date; end: Date }  // half-open, UTC instants
monthLabel(m: Month): string                      // "December 2026"
toSgtInput(iso: string): string                   // "2026-12-22T10:42"
fromSgtInput(s: string): string | null            // UTC ISO string
formatSgt(iso: string): string                    // "Tue 22 Dec, 10:42" (as the bot)
// merchant.ts
normalizeRawName(s: string): string
canRemember(merchantRaw: string | null): boolean
// transaction-form.ts
interface TransactionForm { merchant: string; category: string; amount: string; direction: string; occurredAt: string; notes: string }
interface TransactionValues { merchant: string | null; category: string; amountCents: number; direction: Direction; occurredAt: string; notes: string | null }
type FormErrors = Partial<Record<keyof TransactionForm, string>>
validateForm(raw: unknown): { ok: true; values: TransactionValues } | { ok: false; errors: FormErrors }
```

- [ ] **Step 1: Write the failing tests**

```ts
// money
"12.30"->1230  "12"->1200  "12.3"->1230  "0.07"->7  " $1,234.56 "->123456  "0.29"->29
null: "" "abc" "1.234" "-5" "1e3" "1,2,3" "." "NaN"
formatAmount(123456,"SGD")="$1,234.56"  formatAmount(1230,"USD")="USD 12.30"  formatDollars(5)="0.05"
// sgt
monthRange("2026-12") = 2026-11-30T16:00:00.000Z .. 2026-12-31T16:00:00.000Z
currentMonth(new Date("2026-11-30T16:00:00Z"))="2026-12"; one ms earlier = "2026-11"
parseMonth: "2026-13", "2026-1", "x", undefined, 202612 -> null
fromSgtInput("2026-12-22T00:30")="2026-12-21T16:30:00.000Z"; toSgtInput reverses it
fromSgtInput: "2026-02-30T10:00", "", "garbage" -> null
formatSgt("2026-12-22T02:42:00Z")="Tue 22 Dec, 10:42"
// merchant: the nine cases in lambdas/internal/merchant/normalize_test.go, plus
canRemember: null, "  ", "GRAB*123", "grab*x" -> false; "GRAB", "SHOPEE SG MP" -> true
// form
valid form -> trimmed values, blank merchant and notes -> null
errors, exact copy:
  category ""           "Pick a category"
  amount "abc" or "0"   "Enter an amount above 0, like 12.30"
  amount "10000000"     "Amounts can be up to 9,999,999.99"
  occurredAt ""         "Enter a date and time"
  direction "sideways"  "Pick money out or money in"
  merchant 201 chars    "Keep the merchant to 200 characters"
  notes 1001 chars      "Keep notes to 1,000 characters"
null, "x", {} -> ok: false, no throw
```

- [ ] **Step 2:** `npm --prefix web test`. Expected: FAIL, modules not found.
- [ ] **Step 3: Implement the four modules.** SGT is a fixed `+08:00` offset, no `Intl` time zone lookup. `parseDollars` matches `^\$?(\d+|\d{1,3}(,\d{3})+)(\.\d{1,2})?$` after trimming, then builds cents from the digit strings.
- [ ] **Step 4:** `npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run check`. Expected: all pass.
- [ ] **Step 5: Commit**

### Task 2: Queries, tested on real Postgres

**Files:** Create `web/src/server/db/transactions.ts`, `transactions.db.test.ts`, `web/scripts/test-db.sh`, `web/vitest.db.config.ts`. Modify `web/package.json` (`"test:db": "bash scripts/test-db.sh"`), `web/vitest.config.ts` (exclude `*.db.test.ts`), `.github/workflows/web.yml`.

**Interfaces:**
- Consumes: `monthRange`, `normalizeRawName`, `canRemember`, `TransactionValues`.
- Produces:

```ts
interface TransactionRow { id: string; occurredAt: string; merchantRaw: string | null; merchant: string | null;
  amountCents: number; currency: string; direction: Direction; category: string | null; card: string | null;
  status: TransactionStatus; llmCategory: string | null; notes: string | null; version: string }
interface TransactionFilter { month: Month; category?: string; merchant?: string }
listTransactions(sql, userId, filter): Promise<TransactionRow[]>       // newest first, id breaks ties
getTransaction(sql, userId, id): Promise<TransactionRow | null>
listMonths(sql, userId): Promise<Month[]>                              // SGT months with rows, newest first
listCategories(sql): Promise<{ name: string; type: CategoryType }[]>
updateTransaction(sql, userId, id, version, values, remember): Promise<"saved" | "changed" | "gone">
deleteTransaction(sql, userId, id, version): Promise<"deleted" | "changed" | "gone">
addTransaction(sql, userId, id, values): Promise<void>
```

- [ ] **Step 1: Write `test-db.sh`.** Start `postgres:18` on a random localhost port, wait until ready over TCP, run `goose up` from `db/migrations`, create a LOGIN role `web_test IN ROLE app`, run `vitest run --config vitest.db.config.ts` with `TEST_ADMIN_URL` and `TEST_APP_URL`, and remove the container in a `trap`. The same script runs locally and in CI.
- [ ] **Step 2: Write the failing tests.** Seed with the admin URL, call every function with the app URL.

```
list: a row at 2026-11-30T15:59:59Z is in "2026-11"; one at 16:00:00Z is in "2026-12"
list: another user's rows never appear; category and merchant filters combine
list: merchant filter "50%" finds "50% OFF" and not "500 STORE"; "a_b" doesn't find "axb"
list: a row with NULL merchant is found by its merchant_raw
update: updated_at '…10:00:00.123456+00' saves, using the version from listTransactions
update: needs_review -> provisional; confirmed stays confirmed; reviewed_at set; llm_category unchanged
update: stale version -> "changed", row untouched, no alias written
update: another user's id -> "gone", row untouched
update: same minute keeps 10:42:37; a new minute is written
update + remember: alias has the normalized raw_name, new merchant and category, origin 'user';
  it replaces an 'llm' alias; blank merchant falls back to merchant_raw
update + remember on NULL or GRAB* merchant_raw: saves, writes no alias
delete: removes the row and its transaction_sources, keeps the capture_event; stale -> "changed"
add: status confirmed, SGD, merchant_raw/card/confidence NULL; same id twice -> one row
listMonths: distinct SGT months, newest first
```

- [ ] **Step 3:** `npm --prefix web run test:db`. Expected: FAIL, module not found.
- [ ] **Step 4: Implement.** Update and alias upsert share one `sql.begin`. The alias upsert is the bot's `RememberMerchant`; `canRemember` is checked against the stored `merchant_raw`, never the client's. When no row matches, a second read by id and user tells "changed" from "gone".
- [ ] **Step 5:** `npm --prefix web run test:db`. Expected: PASS.
- [ ] **Step 6: Add to CI.** In the `test` job, `install_args: node aqua:pressly/goose`, and `npm run test:db` after `npm test`. Run `docker run --rm -v "$PWD:/repo" -w /repo rhysd/actionlint`. Expected: clean.
- [ ] **Step 7: Commit**

### Task 3: Server functions

**Files:** Create `web/src/server/data-fn.ts`, `data-fn.test.ts`, `web/src/server/transactions.ts`, `transactions.test.ts`.

**Interfaces (produces):**

```ts
runAsUser<T>(getUserId: () => Promise<string>, work: (userId: string) => Promise<T>): Promise<T>
parseId(raw: unknown): string            // a UUID, else throws "Invalid request"
// server functions
getTransactionsPage({ month?, category?, merchant? }) // GET -> { month, months, categories, rows }
getTransactionById({ id })                            // GET -> TransactionRow | null
saveTransaction({ id, version, form, remember })      // POST -> { result: "saved"|"changed"|"gone" } | { result: "invalid", errors }
removeTransaction({ id, version })                    // POST -> { result: "deleted"|"changed"|"gone" }
createTransaction({ id, form })                       // POST -> { result: "saved" } | { result: "invalid", errors }
```

- [ ] **Step 1: Write the failing tests**

```
runAsUser: UnauthorizedError -> throws a redirect to /login with search.redirect "/transactions"; work not called
runAsUser: work throws Error("connect ECONNREFUSED ep-x.neon.tech") -> rejects with exactly
  "Couldn't reach the database. Try again in a minute."; the log has the code and not "neon.tech"
runAsUser: a redirect thrown by work passes through unchanged
parseId: accepts a uuid; "1", "", null, {} throw "Invalid request"
months in the page data always include the current month, newest first, no duplicates
an invalid month in the URL falls back to the current month
```

- [ ] **Step 2:** `npm --prefix web test`. Expected: FAIL.
- [ ] **Step 3: Implement.** Each handler is `runAsUser(requireSessionUserId, …)` around one query. The server runs `validateForm` itself; the client's check is only for speed. SQLSTATE `23503` (category deleted meanwhile) returns `invalid` with "Pick a category".
- [ ] **Step 4:** test, typecheck, check, build. Expected: pass, and `grep -rl "merchant_aliases" web/.output/public` finds nothing.
- [ ] **Step 5: Commit**

### Task 4: The list and filters

**Files:** Create `web/src/components/TransactionsGrid.tsx`. Modify `web/src/routes/_authed/transactions.tsx`, `web/package.json`.

**Interfaces:** Produces `TransactionsGrid({ rows, onOpen }: { rows: TransactionRow[]; onOpen: (row: TransactionRow) => void })`.

- [ ] **Step 1:** Install `ag-grid-community` and `ag-grid-react`. Register only the modules used, and load the grid in the browser only (`ClientOnly` plus a lazy import), so other pages don't download it.
- [ ] **Step 2: Build the page.** Title, [Add transaction], then filters: month select, category select ("All categories"), merchant text (300 ms debounce). Filters are search params `month`, `category`, `merchant`, validated in `validateSearch`.
- [ ] **Step 3: Build the grid.** Date, merchant (falls back to `merchant_raw`, then "Unknown merchant" in ink 3), category ("Needs category" in beni when NULL), amount (right-aligned, tabular; inflows `+` and tokiwa), status, notes. Read-only cells. Click or Enter opens the row. Below 960 px, hide status and notes. Theme from `tokens`.
- [ ] **Step 4: States.** Empty month: "No transactions in December 2026." Empty with filters: "Nothing matches these filters." and [Clear filters]. Loader error: the message and [Try again].
- [ ] **Step 5: Check in a browser** against a throwaway Postgres with seeded rows, at 1280 px and 390 px wide: filters change the URL and survive reload and Back; Enter opens a row; no console errors.
- [ ] **Step 6:** test, typecheck, check, build. Expected: pass.
- [ ] **Step 7: Commit**

### Task 5: The drawer (edit, remember, delete, add)

**Files:** Create `web/src/components/TransactionDrawer.tsx`. Modify `web/src/routes/_authed/transactions.tsx`.

**Interfaces:** Produces `TransactionDrawer({ mode, categories, onClose, onDone })`, where `mode` is `{ kind: "edit"; row: TransactionRow } | { kind: "add" }`. Slice 3 (`/review`) reuses it.

- [ ] **Step 1: Build the form.** Editable: merchant, category (all, grouped by type), amount, money out / money in, date and time (SGT), notes. Edit mode also shows, read-only: name from the bank (`merchant_raw`), card, currency, status, first guess (`llm_category`). Add defaults to money out and now.
- [ ] **Step 2: Remember.** Show "Use this merchant and category for future payments from <merchant_raw>" when merchant or category changed, `canRemember(row.merchantRaw)`, and a category is set. Unticked by default.
- [ ] **Step 3: Save.** [Save changes] is disabled until something changes; [Add transaction] in add mode. Buttons show loading while pending. Then:
  - `saved`: close and refresh the list.
  - `invalid`: errors under their fields.
  - `changed`: "This transaction changed somewhere else, maybe in Telegram. Here's the latest version." and reload the row.
  - `gone`: "This transaction was deleted." and refresh the list.
  - thrown: show the message, keep what was typed.
- [ ] **Step 4: Delete.** Confirm dialog: "Delete this transaction? This can't be undone." with [Delete] and [Cancel].
- [ ] **Step 5: Closing with unsaved changes** asks "Discard your changes?".
- [ ] **Step 6: Check in a browser** with a throwaway Postgres: rename an "Unknown merchant" inflow (no remember box); recategorize and remember, then see the alias row; change the row with `psql` while the drawer is open, then save; delete the session row, then save (goes to login); stop Postgres, then save (plain message, form kept); double-click Add (one row); keyboard only; 390 px wide.
- [ ] **Step 7:** test, test:db, typecheck, check, build. Expected: pass.
- [ ] **Step 8: Commit**

### Task 6: Ship

**Files:** Modify `CLAUDE.md` (`test:db` command), `docs/design.md` (row 28), the spec (the save rules above).

- [ ] **Step 1:** Update the docs. Final review of the whole slice, then fix what it finds.
- [ ] **Step 2: Owner:** push and approve the `web` deploy.
- [ ] **Step 3: Owner, on kinji.dev:** rename a real "Unknown merchant" deposit; recategorize one and tick remember; add a test transaction and delete it; confirm the bot's `/spend` agrees.
- [ ] **Step 4:** Mark row 28 Done with the date. Commit.

## Not in this slice

- Review inbox (row 29) and dashboard (row 30).
- Carried over from slice 1: login says "Wrong username or password" when the database is down; log out has no error handling; approving an old workflow run deploys the newest image.

## Decisions made while building

Each with its reason and what it costs if wrong.

- Task 1: normalizeRawName follows Go's exact space set and one-to-one uppercasing (checked by running Go), not JS trim/toUpperCase — a different key would make a remembered merchant never match — cost if wrong: none.
- Task 1: NUL characters are dropped from form text — Postgres text rejects them, which would surface as a database error — cost if wrong: none.
- Task 2: merchant filter searches coalesce(merchant, merchant_raw), i.e. the name the page shows — cost if wrong: searching the bank's name of a renamed merchant finds nothing.
- Task 3: logic and input checks live in transactions-logic.ts, transactions.ts holds only server functions — routes import the latter, and helpers exported beside a server function can reach the browser bundle — cost if wrong: one extra file.
- Task 3: fixed a slice 1 bug here: auth.ts pg Pool had no 'error' listener, so a dropped idle connection was an uncaughtException dump (host, user) — test RED→GREEN, and proved with a real drop — cost if wrong: none.
- Task 4: below 960px the grid is two columns (merchant over category · date; amount), not the wide columns minus status and notes — at 390px the amount was off screen — cost if wrong: none.
- Task 4: load failures show one fixed message (LoadError), not the error's own — it can be the browser's or Better Auth's; also set on _authed, whose session lookup fails first when the DB is down (it replaces the sidebar too) — cost if wrong: less specific text.
- Task 4: Figures component: only digits are tabular — the font's tabular figures widen "." and "," — cost if wrong: none; dashboard reuses it.
- Task 4: [Add transaction] and what opening a row does move to Task 5 — nothing to open yet; click/Enter to be checked there — cost: rows look clickable but do nothing until Task 5.
- Task 5: TransactionDrawer also takes `opened`, and keeps `mode` while sliding shut — otherwise its content vanishes mid-animation — cost: slice 3 passes one more prop.
- Task 5: a request that fails shows "Couldn't save this. Check your connection, or try again in a minute.", not the thrown message — offline gives the browser's "Failed to fetch" — cost: none.
- Task 5: after "changed", the latest version replaces what was typed (spec: reloads it) — cost: the edit is retyped.
- Task 5: Drawer and Modal are white via the theme; fields are 16px below 960px (iPhone Safari zoom; not checked on a real iPhone) — cost: none.
- Final: draft lost when the session expires stands (spec: redirect to login) — cost: retype.
- Final: a 0.00 capture needs an amount before it can be recategorized; stands (plan) — cost: one more field.
- Final: drawer can't be closed during a request; stands, since closing would hide the outcome — cost: a hung connection holds it until the browser gives up.
