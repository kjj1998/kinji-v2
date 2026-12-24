# Web Dashboard (Slice 4) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `/` shows, for any month, what was spent, earned and saved, how that compares with the month before, and where the money went.

**Architecture:** One query reads six months of the user's transactions with each category's type. Pure functions turn those rows into one `Dashboard` object on the server, and only that object goes to the browser. Every number therefore comes from the same rows, and all the arithmetic is tested without a database.

**Tech Stack:** Nothing new. The charts are HTML and CSS; no chart library.

**Spec:** `docs/superpowers/specs/2026-12-19-web-app-design.md` (Dashboard, Look and feel, Testing). `docs/design.md` milestone 4, row 30. Approved mockup (not committed): `.superpowers/brainstorm/81087-1797722642/content/palettes-v3.html`, "Kintarō's bib".

## Global Constraints

- `user_id` comes from `requireSessionUserId()`, never from the request. Plain SQL, columns listed explicitly, values only as template parameters. No migrations: `app` can already read both tables.
- Integer cents throughout. Rounding to whole dollars or percent happens only when text is made.
- Months and days are SGT (+08:00), as half-open UTC ranges.
- **Total spent uses the bot's rule** (`SpendingTotal` in `lambdas/internal/db/queries/review.sql`): expense-type categories, outflows minus inflows, any status.
- Never log or return SQL error text, connection details, merchants, notes or amounts.
- Colours only from `theme.ts`. Beni means "look at this", tokiwa means good. No meaning by colour alone: badges carry an arrow, tags carry words.
- Copy: sentence case, plain verbs.
- The owner commits. "Commit" steps mean: stop and hand over.

## Decisions made in this plan

- **The browser never works out "today".** The server sends labels ready to show ("Today 10:42"). Otherwise the server's page and the browser's could disagree around midnight or in another time zone.
- **Current month compared with the same days:** on 20 December, with all of 1–20 November. On 31 March, with all of February.
- **No percentage when the earlier amount is zero or negative, or the new one is negative**; the badge is left out. Above 999% it says "over 999%". A change that rounds to 0% shows "0%" in grey.
- **Other currencies** (chosen by the owner from mockups, 2026-12-24): never converted, and left out of every SGD total and chart. An "Other currencies" panel, only in months with such spending, has a row per currency: total spent by the same rule, number of payments, main category. Income in another currency only shows in Recent payments, which lists every currency.
- **Payments waiting for review with a suggested category do count**, as in the bot. Only those without a category don't.
- **This week** is the 7 days ending today, so early in a month it reaches into the month before. For a past month the panel is called "Last 7 days of November". Transfers have no mark, to match the day's total.
- **Categories and merchants whose refunds cancel out their spending** are left out of the ranked lists. They still count in the totals.
- **Merchants go by the name the Transactions page shows:** the cleaned-up name, else the bank's.
- **Small text uses ink 2, not the mockup's ink 3**, which is too faint to read at that size.

## Changed after the review (2026-12-24)

- Nothing says "you haven't spent anything" when there are uncounted payments: "No SGD spending in December yet.", "No spending counted in December yet."
- The notice says "They aren't in the totals above yet", because This week's day totals do include them. It links to Transactions when Review doesn't list one of them.
- This week: pointing at, tapping or focusing a day lists that day's payments. Single marks were too close together to pick out.
- "None in" became "$0.00 in", "mostly" became "most spent on", and names have their year when that isn't this one.
- Not done: the bot still lets you approve a payment without a category; text sizes are in px, so they ignore the browser's font size setting; bars and gold marks are under 3:1 on white (approved palette); a payment dated later this month already counts, as in `/spend`.

## Review Focus

1. **The first days of a month, and the 29th to 31st:** the comparison covers the right days and never runs into the next month. Pinned in Task 1.
2. **Refunds larger than spending:** no "-$20.00 spent", negative bar or nonsense percentage. Pinned in Task 1.
3. **A month with nothing in it, or no month before it:** every panel says so plainly; no `NaN`, `Infinity` or empty box. Pinned in Tasks 1 and 4.
4. **A browser outside Singapore:** same days, times and marks, and no hydration warning. Checked in Tasks 3 and 4.
5. **The total differs from the bot's `/spend`:** pinned in Task 2 by running the bot's own SQL on the same rows.

## File structure

```
web/src/lib/sgt.ts                     + addMonths, sgtDay, comparisonRange
web/src/lib/money.ts                   + formatWholeDollars
web/src/lib/dashboard.ts               the arithmetic
web/src/lib/dashboard-text.ts          sentences, badges, day labels
web/src/server/db/dashboard.ts         the query
web/src/server/dashboard-logic.ts      loadDashboard
web/src/server/dashboard.ts            server function
web/src/components/dashboard/          Panel, StatCards, CategoryBars, MonthlyTrend, WeekStrips,
                                       OtherCurrencies, BiggestChanges, TopMerchants, RecentPayments
web/src/routes/_authed/index.tsx       the page
```

---

### Task 1: The arithmetic and the words

**Files:** Create `web/src/lib/dashboard.ts`, `dashboard-text.ts` and a test for each. Modify `web/src/lib/sgt.ts`, `money.ts` and their tests.

**Interfaces (produces):**

```ts
// sgt.ts
addMonths(month: Month, n: number): Month
sgtDay(at: Date): string                                   // "2026-12-20"
comparisonRange(month: Month, now: Date): { start: Date; end: Date; throughDay: number | null }
                                                           // throughDay: null when it is a whole month
// money.ts
formatWholeDollars(cents: number): string                  // 127240 -> "$1,272"

// dashboard.ts
interface DashboardRow {
  id: string; occurredAt: Date; merchant: string | null; merchantRaw: string | null;
  amountCents: number; currency: string; direction: Direction;
  category: string | null; type: CategoryType | null; status: TransactionStatus;
}
interface Totals { spent: number; income: number; saved: number; payments: number }  // payments: expense rows
interface Dashboard {
  month: Month; isCurrent: boolean;
  now: Totals; before: Totals;                             // before: the comparison period
  uncategorized: number;                                    // count in the month, any currency
  otherCurrencies: { currency: string; cents: number; payments: number; mainCategory: string | null; categories: number }[];  // most payments first
  categories: { name: string; cents: number }[];           // top 5
  changes: { name: string; cents: number; beforeCents: number }[];                   // top 3
  trend: { month: Month; cents: number }[];                // 6, oldest first
  merchants: { name: string; cents: number }[];            // top 5
  week: { day: string; cents: number; marks: { minute: number; cents: number; kind: "spent" | "review" | "in"; label: string }[] }[];  // 7, oldest first
  recent: { id: string; name: string | null; when: string; category: string | null; amount: string; inflow: boolean }[];               // 5
}
buildDashboard(rows: DashboardRow[], month: Month, now: Date): Dashboard

// dashboard-text.ts
headline(d: Dashboard, now: Date): { before: string; amount: string | null; after: string }  // amount is set in bold
comparison(d: Dashboard, now: Date): string                // the line under the headline
change(now: number, before: number, goodWhen: "up" | "down"): { text: string; tone: "good" | "bad" | "same" } | null
savingsRate(t: Totals): string
```

- [ ] **Step 1: Write the failing tests.** `now` is `2026-12-20T04:00:00Z` (20 Dec, 12:00 SGT) unless said.

```
addMonths: ("2026-01", -1) -> "2025-12"; ("2026-12", 1) -> "2027-01"
comparisonRange:
  2026-12 on 20 Dec -> [2026-10-31T16:00Z, 2026-11-20T16:00Z), throughDay 20
  2026-03 on 31 Mar -> all of February, throughDay null
  2026-12 at 2026-11-30T16:30Z (1 Dec 00:30 SGT) -> 1 November only, throughDay 1
  2026-10 (past) -> all of September, throughDay null
totals: outflow 5000 Food, inflow 1500 Food, inflow 520000 Income, inflow 300 Credit, outflow 9999 Transfer,
  outflow 700 uncategorized, outflow 800 Food in USD
  -> spent 3500, income 520000, saved 516800, payments 2, uncategorized 1, otherCurrencies USD 800
totals: needs_review with a category counts
SGT edges: 2026-11-30T15:59:59Z is November, 16:00:00Z is December
categories: 6 with spending -> the top 5, largest first, ties by name; net zero or negative left out
changes: Shopping 26490 vs 16870 first, Food 41230 vs 47370 second, Health 6870 vs 0 included; equal amounts left out;
  a category only in the comparison period appears with cents 0
changes: a payment on 21 November is not in the comparison on 20 December
trend: 6 months ending with the selected one, months without rows are 0
merchants: summed by shown name, refunds subtracted, blank names left out, falls back to merchantRaw
week: 7 days ending 20 Dec; a payment at 10:42 SGT has minute 642; needs_review -> "review"; inflow -> "in" and not in
  the day's total; transfer has no mark; uncategorized outflow is in the total
week on 3 Dec starts 27 Nov; for November (past) it is 24-30 Nov
recent: 5 newest; "Today 10:42", "Yesterday 18:36", "Fri 18 Dec, 09:00"; USD shows "USD 8.00"; inflow "+$18.00"
no rows: zeros, empty lists, 6 trend months and 7 days, nothing NaN

headline: "You've spent $1,272.40 in December, across 96 payments."; one -> "across 1 payment."
headline, past month: "You spent $1,830.00 in November, across 80 payments."; another year -> "December 2025"
headline, nothing: "You haven't spent anything in December yet." / "You didn't spend anything in October."
headline, refunds win: "You got back $20.00 more than you spent in December."
comparison: "$558 less than by 20 November. Income so far is $5,200.00."; past: "$558 more than in October. Income was $5,200.00."
comparison: under $1 apart -> "About the same as by 20 November."; nothing spent then -> only the income sentence
comparison: no income -> "No income yet." / "No income."
change: (127240, 183000, "down") -> "↓ 30%", good; (120, 100, "down") -> "↑ 20%", bad; (120, 100, "up") -> good;
  (1001, 1000, "up") -> "0%", same; before 0 or negative -> null
savingsRate: 394000 of 520000 -> "75.8%"; income 0 -> "–"; overspent -> "-12.0%"
formatWholeDollars: 127240 -> "$1,272"; 49 -> "$0"; -2050 -> "-$21"
```

- [ ] **Step 2:** `npm --prefix web test`. Expected: FAIL, modules not found.
- [ ] **Step 3: Implement.** Bucket rows by SGT month and day once, then derive everything from the buckets.
- [ ] **Step 4:** test, typecheck, check. Expected: PASS.
- [ ] **Step 5: Commit**

### Task 2: The query and server function

**Files:** Create `web/src/server/db/dashboard.ts`, `dashboard.db.test.ts`, `web/src/server/dashboard-logic.ts`, `dashboard.ts`.

**Interfaces:**

```ts
listDashboardRows(sql, userId, start: Date, end: Date): Promise<DashboardRow[]>   // LEFT JOIN categories
interface DashboardPage extends Dashboard { months: Month[]; headline; comparison: string; comparedWith: string }
loadDashboard(sql, userId, month: Month | null, now: Date): Promise<DashboardPage>
getDashboard({ month?: string })        // GET, through runAsUser with currentPage
```

- [ ] **Step 1: Write the failing tests** (`test:db`)

```
rows: only this user's, start included, end excluded; category NULL -> type null; type comes from categories
loadDashboard: month null -> the current SGT month; months include it when it has no rows
loadDashboard: a payment 5 months back is in trend, 6 months back is not
agrees with the bot: read `spendingTotal` from lambdas/internal/db/review.sql.go, run it as admin on a mixed set
  (refund, transfer, income, uncategorized, USD, needs_review, both month edges); its SGD row equals now.spent and now.payments
```

- [ ] **Step 2:** `npm --prefix web run test:db`. Expected: FAIL.
- [ ] **Step 3: Implement.** Read from the start of `addMonths(month, -5)` to the end of `month`. `comparedWith` is "vs 1–20 Nov" or "vs November". A bad `month` means the current one, as on Transactions.
- [ ] **Step 4:** test, test:db, typecheck, check, build. Expected: pass; no server code in `.output/public`.
- [ ] **Step 5: Commit**

### Task 3: Headline, stat cards, month picker

**Files:** Create `web/src/components/dashboard/Panel.tsx`, `StatCards.tsx`. Modify `web/src/routes/_authed/index.tsx`.

- [ ] **Step 1: The route.** `?month=` in the URL through `parseMonth`; `keepLast` keyed by month with `StaleNotice`; `LoadError`. The page dims while another month loads, as Transactions does.
- [ ] **Step 2: The top.** The headline is the `h1` (32 px, 24 px on a phone, amount in bold), with the month picker on the right (below it on a phone) and the comparison line underneath.
- [ ] **Step 3: Four cards,** two across below 960 px. Notes: "Salary and other income", `comparedWith`, "Income + credit − spent", "Of income". Badges on Total spent (down is good) and Net savings (up is good).
- [ ] **Step 4: The notice.** "3 payments need a category. They aren't counted in any total yet." with [Review them] to `/review`, singular for one. Only when above 0.
- [ ] **Step 5: Check in a browser** at 1280 and 390 px, with the browser set to New York time: numbers against `psql`, changing month, Back, reload, an empty month, a failed refresh, no console warnings.
- [ ] **Step 6:** test, test:db, typecheck, check, build. Expected: pass.
- [ ] **Step 7: Commit**

### Task 4: The panels

**Files:** Create the remaining files in `web/src/components/dashboard/`. Modify `web/src/routes/_authed/index.tsx`.

- [ ] **Step 1: Layout.** Two columns, 7 to 5, as in the mockup: Spending by category, Monthly trend, This week on the left; Other currencies (when there are any), Biggest changes, Top merchants, Recent payments on the right. One column below 960 px. Each panel title is an `h2`.
- [ ] **Step 2: Spending by category.** Name, bar scaled to the largest, amount. The largest is gold, the rest muted.
- [ ] **Step 3: Monthly trend.** Six columns with whole dollars above. The selected month is gold; while in progress it is hatched and labelled "Dec so far". A month at or below zero has no bar but keeps its amount.
- [ ] **Step 4: This week.** Per day: label, a ruler from 00:00 to 24:00 with marks, the total. Mark height is √(amount ÷ the week's largest), at least 3 px. Hovering a mark shows its label ("12:30 Koufu $5.60"). Hour labels underneath. Screen readers get "Wed 16 Dec, 6 payments, $90.00" per day instead of the marks.
- [ ] **Step 5: The three lists.** Biggest changes: "$264.90, up from $168.70" with +$96.20 in beni; down in tokiwa; "None in 1–20 Nov" in plain ink when there was nothing before ("Nothing last month" would be wrong when the spending came later that month). Top merchants: numbered. Recent payments: name or "Unknown merchant", "Today 10:42, Food", the amount (inflow green with +), and the "Needs category" tag.
  Other currencies: "MYR", "5 payments, mostly Food", "MYR 118.00", with "Not in the totals above" beside the title.
  One category only: "3 payments, all Food"; one payment: "1 payment, Food".
- [ ] **Step 6: Empty panels** say why: "No spending in December yet.", "Nothing to compare with yet.", "No payments in December."
- [ ] **Step 7: Check in a browser**, as Task 3, plus: long merchant and category names, one payment only, one very large payment beside small ones, keyboard and headings, screenshots beside the mockup.
- [ ] **Step 8:** All checks, and rerun the Transactions and Review browser checks. Expected: pass.
- [ ] **Step 9: Commit**

### Task 5: Ship

- [ ] **Step 1:** Final review by one fresh reviewer; fix what it finds. Update the spec with the decisions above.
- [ ] **Step 2: Owner:** push and approve the deploy.
- [ ] **Step 3: Owner, on kinji.dev:** the current month's Total spent equals `/spend` in Telegram, and last month's equals `/spend last-month`; check one past month, and the page on the iPhone.
- [ ] **Step 4:** Mark row 30 Done with the date. Commit.

## Not in this slice

- Settings (row 31), budgets, year view, converting other currencies, clicking a category or merchant to see its transactions.
