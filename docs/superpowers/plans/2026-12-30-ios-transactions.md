# iPhone App, Part 2 (Transactions) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** List, search, add, edit and delete payments in the iPhone app.

**Architecture:** Six more JSON routes on the web server call the web app's existing transaction code; only the search query is new. The app gets a tab bar, a list model and a form model, all tested without a server.

**Tech Stack:** As in part 1.

**Spec:** `docs/superpowers/specs/2026-12-30-ios-transactions-design.md`

## Global Constraints

- Part 1's Global Constraints (`2026-12-30-ios-app.md`) all apply. No migration, no new dependency, and the web app behaves as before.
- Merchant search text travels in a POST body, never a URL, and is never logged.
- Form rules live only in `web/src/lib/transaction-form.ts`. The app shows the server's messages.
- Dates are Singapore time, whatever the phone's time zone.
- Search: 2 to 200 characters, newest 100, after a 0.3 second pause.
- The owner commits. "Commit" steps mean: stop and hand over.

## Review Focus

- **A slow answer for an old month, category or search:** ignored.
- **Save tapped twice, or Add retried after a lost answer:** one payment.
- **Sheet swiped down with unsaved changes, or while saving:** never loses them silently.
- **An amount typed as `1,234.5`, `$5`, or with a comma decimal keyboard:** saved right or refused, never misread.
- **A payment edited here that is also on the review list:** both tabs agree afterwards.

---

### Task 1: The API

**Files:** Modify `web/src/server/api.ts`, `transactions-logic.ts`, `db/transactions.ts` and their tests. Create `web/src/routes/api/v1/transactions/{index,search}.ts`, `$id/{index,save,delete}.ts`.

**Interfaces — Produces:**

```ts
export type ApiTransaction = Omit<ApiPayment, "confidence"> & { status: TransactionStatus };
apiTransactions(request, deps?)            // { month, months, categories, payments }
apiSearch(request, deps?)                  // { payments, more }
apiTransaction(request, id, deps?)         // { payment }
apiAdd(request, deps?)                     // { result, errors? }
apiSaveTransaction(request, id, deps?)     // { result, errors? }
apiDelete(request, id, deps?)              // { result }
// db/transactions.ts: newest first; asks for one row more than `limit` to work out `more`
searchTransactions(sql, userId, text: string, limit: number): Promise<{ rows: TransactionRow[]; more: boolean }>
```

- [ ] **Step 1: Failing tests.** Unit: no token and a cookie alone are 401 for all six, without touching the database; bad ids, versions, JSON and 1-character searches are 400; the path's id wins over one in the body; `no-store`; errors name no merchant. Database: another user's payment is `gone` or null everywhere and absent from search; every `result`; an add sent twice gives one row; search finds both names, any case, `%` and `_` as text, across months, newest first; 100 rows give `more: false` and 101 give `true`.
- [ ] **Step 2:** Run both suites. Expected: the new tests fail.
- [ ] **Step 3:** Implement. Run both suites, `typecheck`, `check`, `build`. Expected: all pass.
- [ ] **Step 4: Commit**, push, approve the deploy.

### Task 2: The app's models

**Files:** Modify `ios/Kinji/{APIClient,Models,PaymentFormat,ReviewModel}.swift`. Create `TransactionsModel.swift`, `TransactionFormModel.swift` and tests.

**Interfaces — Produces:**

```swift
struct Month: Hashable, Comparable { init?(_ text: String); var text: String; var title: String; func moved(by: Int) -> Month }
struct TransactionForm: Codable, Equatable { var merchant, category, amount, direction, occurredAt, notes: String }
@MainActor @Observable final class TransactionsModel { func load() async; func step(_ by: Int) async; func filter(_ category: String?) async; var searchText: String; func search() async; func reload() async }
@MainActor @Observable final class TransactionFormModel { var form: TransactionForm; var isChanged: Bool; func save() async; func delete() async; var outcome: Outcome? }
```

- [ ] **Step 1: Failing tests** for each line under "App" in the spec's Testing section, and every row of its "When something goes wrong" table.
- [ ] **Step 2:** Implement, run the tests. Expected: TEST SUCCEEDED, no warnings.

### Task 3: The screens

**Files:** Create `ios/Kinji/{MainTabs,TransactionsView,TransactionFormView}.swift`. Modify `KinjiApp`, `ReviewView`, `PaymentCard`, `CategoryPicker`.

- [ ] **Step 1:** Build the screens from the mockups. Buttons at least 44 points, VoiceOver names, text that scales.
- [ ] **Step 2:** In the simulator against a local server, open every mockup screen **and every empty and error screen**, at normal and largest text size. Do every row of the spec's table that a person can cause. Check the rows in the database.
- [ ] **Step 3:** Check that nothing is saved in the app's folder and that the iOS snapshot shows only the cover.

### Task 4: Finish

- [ ] **Step 1:** Update `ios/README.md`, `CLAUDE.md`, `docs/design.md` (row 37).
- [ ] **Step 2:** One fresh reviewer checks the whole change. Fix what matters, test first.
- [ ] **Step 3: Commit.** The owner tries it on their iPhone; then mark row 37 done.
