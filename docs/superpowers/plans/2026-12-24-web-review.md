# Web Review Inbox (Slice 3) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `/review` lists the payments that need review, oldest first, and the owner clears each
one by approving, recategorizing (and remembering), editing or deleting it.

**Architecture:** As slice 2: the route loader calls server functions, which take `user_id` from
the session and run plain SQL as the `app` role. Each payment is a card. [Edit] opens the slice 2
drawer. The sidebar shows how many are waiting.

**Tech Stack:** Nothing new.

**Spec:** `docs/superpowers/specs/2026-12-19-web-app-design.md` (Review, Look and feel).
`docs/design.md` milestone 4, row 29.

## Global Constraints

- `user_id` comes from `requireSessionUserId()`, never from the request. Every query filters on it.
- Plain SQL, values only as template parameters, columns listed explicitly. No migrations: the `app` role already has every grant needed.
- Same end state as the bot's `ApproveTransaction`, `CorrectCategory` and `RememberMerchant` (`lambdas/internal/db/queries/review.sql`).
- Never log or return SQL error text, connection details, merchants, notes or amounts.
- `updated_at` travels as text (`version`), never as a JS `Date`.
- Copy: sentence case, plain verbs. Beni red only means "look at this".
- The owner commits. "Commit" steps mean: stop and hand over.

## Decisions made in this plan

- **One main button per card.** It reads [Approve] until another category is picked, then [Save as Food]. Both clear the payment from the inbox.
- **[Approve] needs a category.** The bot lets you approve without one, but that payment would leave the inbox and still count in no total. On the web the button is disabled, with "Pick a category first."
- **Recategorizing changes only the category**, like the bot, so it also works on a payment captured as $0.00. Fixing the amount is what [Edit] is for.
- **Nothing here acts on a payment that is already reviewed.** Approve and recategorize both require `status = 'needs_review'` and the version on screen.
- **After login you return to the page and filters you were on.** The path comes from the request's `Referer`, checked by `safeRedirect`. This replaces the fixed `/transactions`.
- **Browser Back with unsaved edits asks first**, which fixes a leftover from slice 2.

## Review Focus

1. **Already handled in Telegram:** the web changes nothing, says "Already reviewed", and the card goes. Pinned in Task 1.
2. **Two cards acted on quickly, one after the other:** each action applies to its own payment, and the second isn't lost when the list reloads. Checked in Task 3.
3. **The reply is lost after the server saved:** trying again says "Already reviewed", not an error, and nothing is applied twice. Checked in Task 3.
4. **The count can't be loaded:** the sidebar shows no number and every page still works. Pinned in Task 2.
5. **A crafted `Referer`** (another site, `//evil.com`, missing): login returns to `/`. Pinned in Task 2.

## File structure

```
web/src/server/db/review.ts            SQL and row types
web/src/server/db/review.db.test.ts    real-Postgres tests
web/src/server/review-logic.ts         input checks
web/src/server/review.ts               server functions
web/src/server/data-fn.ts              + returnPath
web/src/components/Confirm.tsx         moved out of TransactionDrawer.tsx
web/src/components/ReviewCard.tsx
web/src/routes/_authed/review.tsx      the page
web/src/routes/_authed.tsx             + the count
```

---

### Task 1: Queries

**Files:** Create `web/src/server/db/review.ts`, `review.db.test.ts`. Modify `web/src/server/db/transactions.ts` (export `columns`, `toRow`, and the alias upsert as `rememberMerchant(tx, …)`).

**Interfaces (produces):**

```ts
interface ReviewRow extends TransactionRow { confidence: number | null }
type ReviewOutcome = "saved" | "reviewed" | "gone"   // "reviewed": already handled elsewhere
listReview(sql, userId): Promise<ReviewRow[]>        // needs_review, occurred_at then id, ascending
countReview(sql, userId): Promise<number>
approveTransaction(sql, userId, id, version): Promise<ReviewOutcome | "changed" | "uncategorized">
recategorizeTransaction(sql, userId, id, version, category, remember): Promise<ReviewOutcome | "changed">
```

- [ ] **Step 1: Write the failing tests** (`npm run test:db`)

```
list: only needs_review, oldest first, id breaks ties, another user's rows never appear; confidence 0.62 reads as 0.62
count: matches the list
approve: needs_review -> provisional, reviewed_at and updated_at set, everything else unchanged
approve: category NULL -> "uncategorized", row untouched
approve and recategorize: status already provisional -> "reviewed", row untouched, no alias
approve and recategorize: still needs_review but a newer version -> "changed", row untouched
approve and recategorize: another user's id, or a deleted one -> "gone"
recategorize: sets category, provisional, reviewed_at; amount, merchant, llm_category unchanged; works at amount 0
recategorize + remember: alias under the normalized name with origin 'user'; merchant falls back to merchant_raw
recategorize + remember on NULL or GRAB* merchant_raw: saves, no alias
recategorize: if the alias can't be written, the category change is undone
```

- [ ] **Step 2:** `npm --prefix web run test:db`. Expected: FAIL, module not found.
- [ ] **Step 3: Implement.** When an UPDATE matches no row, one read by id and user tells the outcomes apart.
- [ ] **Step 4:** `test:db`, `typecheck`, `check`. Expected: PASS, with slice 2's tests unchanged.
- [ ] **Step 5: Commit**

### Task 2: Server functions, the count, and returning after login

**Files:** Create `web/src/server/review-logic.ts`, `review-logic.test.ts`, `web/src/server/review.ts`. Modify `web/src/server/data-fn.ts`, `data-fn.test.ts`.

**Interfaces (produces):**

```ts
returnPath(referer: string | null, host: string): string   // same host -> safeRedirect(path + query), else "/"
runAsUser(getUserId, work, returnTo?: () => string)         // returnTo is only called when signed out
getReviewPage()                                      // GET -> { rows: ReviewRow[]; categories: CategoryRow[] }
getReviewCount()                                     // GET -> number | null; null on any failure
approveReview({ id, version })                       // POST -> { result }
recategorizeReview({ id, version, category, remember }) // POST -> { result } | { result: "invalid" }
```

- [ ] **Step 1: Write the failing tests**

```
returnPath: "https://kinji.dev/transactions?month=2026-11" on host kinji.dev -> "/transactions?month=2026-11"
returnPath: another host, null, "garbage", "https://kinji.dev//evil.com", "https://kinji.dev/login" -> "/"
signed out: the redirect carries returnTo's path
parseRecategorize: empty, non-text or over-long category throws "Invalid request"; remember only for a real true
count: a failing query gives null and logs only the code
```

- [ ] **Step 2:** `npm --prefix web test`. Expected: FAIL.
- [ ] **Step 3: Implement.** SQLSTATE `23503` returns `invalid`. Slice 2's server functions also pass `returnTo`.
- [ ] **Step 4:** test, test:db, typecheck, check, build. Expected: pass; no server code in `.output/public`.
- [ ] **Step 5: Commit**

### Task 3: The page

**Files:** Create `web/src/components/Confirm.tsx`, `ReviewCard.tsx`. Modify `web/src/routes/_authed/review.tsx`, `web/src/routes/_authed.tsx`, `web/src/components/TransactionDrawer.tsx`.

- [ ] **Step 1: Move `Confirm` and `useOncePerEvent`** to `Confirm.tsx`. No behaviour change.
- [ ] **Step 2: Build the card.** Merchant and signed amount; date and card; "Suggested: Food (62%)" or "Needs category" in beni; the note. Category select, starting at the suggestion. When another category is picked and `canRemember` allows it: "Use this category for future payments from <merchant_raw>", unticked. Then the main button, [Edit] and [Delete].
- [ ] **Step 3: Build the page.** Title, "3 payments to review" ("1 payment to review"), the cards. Empty: "Nothing to review. New payments that need a look will show up here." Loader error: `LoadError`.
- [ ] **Step 4: Acting on a card.** That card is locked while its request runs; the others stay usable. Then:
  - `saved`: the card goes, focus moves to the next card, and the list and count refresh.
  - `reviewed`: "Already reviewed" and the card goes. `gone`: "This transaction was deleted." and the card goes.
  - `changed`: "This changed somewhere else. Here's the latest version." and the card reloads.
  - failed: "Couldn't save this. Check your connection, or try again in a minute.", and the picked category stays.
- [ ] **Step 5: The count.** `_authed` loads `getReviewCount`. The Review link shows it in white on beni when above 0, read out as "Review, 3 waiting". It refreshes after every action, in the drawer too.
- [ ] **Step 6: Back with unsaved edits.** The drawer uses `useBlocker` while its form is changed, with the same "Discard your changes?" dialog. Saving and the login redirect are never blocked.
- [ ] **Step 7: Check in a browser** on a throwaway Postgres, at 1280 px and 390 px: every outcome above; two cards in quick succession; a lost reply; a card approved with `psql` while on screen; keyboard only; Back with and without edits; expired session returns to `/review`. Rerun slice 2's browser checks.
- [ ] **Step 8:** test, test:db, typecheck, check, build. Expected: pass.
- [ ] **Step 9: Commit**

### Task 4: Ship

- [ ] **Step 1:** Final review by a fresh reviewer; fix what it finds. Update the spec with the decisions above.
- [ ] **Step 2: Owner:** push and approve the deploy.
- [ ] **Step 3: Owner, on kinji.dev:** approve one, recategorize one, then check that the bot's `/review` no longer lists them; approve one in Telegram while the web page is open, then try it on the web.
- [ ] **Step 4:** Mark row 29 Done with the date. Commit.

## Not in this slice

- Dashboard (row 30), settings (row 31), bulk approve, undo.
- Still open: login says "Wrong username or password" when the database is down; log out has no error handling; approving an old workflow run deploys the newest image; no favicon.

## Decisions made while building

- Task 2: returnPath lives in lib/redirect.ts beside safeRedirect, not data-fn.ts — in data-fn it made session.ts and data-fn.ts import each other — cost if wrong: none.
- Task 2: getReviewCount returns null when signed out too, instead of redirecting — the _authed guard already does that on each navigation — cost: none.
- Task 3: Back with unsaved edits stays on the page and asks; Discard closes the drawer without leaving, so leaving takes a second Back — resuming the blocked navigation breaks when Back is pressed twice — cost: one more press.
- Task 3: reloading or closing the tab with unsaved edits also asks (browser's own dialog) — same loss — cost: one extra prompt.
- Task 3: "Already reviewed" and "deleted" notices name the payment and show above the list, since the card is gone — cost: none.
- Final: "Already reviewed" notice above the list (Task 3) was wrong; now fixed to the bottom of the screen until dismissed.
- Final: Save as <category> on a $0.00 payment stays allowed (approved plan, same as bot) — cost: it leaves the inbox at $0.00.

## Left for later

- ~~bot: an old Telegram category picker can overwrite a web decision~~ Fixed 2026-12-24: `CorrectCategory` only updates `needs_review` rows, and the bot answers "Already reviewed".
- server-function wiring (session id, Referer/Host argument order) has no automated test; covered by the browser check only.
- identical button names across cards and Approve's reason not linked for screen readers; gold focus ring 1.92:1; notes unlabelled; "payment"/"transaction" mixed; drawer-saved card stays until reload; handled card flashes on return mid-save; a background refresh can change a suggestion just before a click.
