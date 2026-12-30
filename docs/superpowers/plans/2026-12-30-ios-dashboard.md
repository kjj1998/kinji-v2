# iPhone App, Part 3 (Dashboard) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Show a month's spending in the iPhone app.

**Architecture:** One JSON route turns the web dashboard's `loadDashboard` result into text and bar sizes. The app draws it, and works out nothing itself.

**Tech Stack:** As in part 1.

**Spec:** `docs/superpowers/specs/2026-12-30-ios-dashboard-design.md`

## Global Constraints

- The Global Constraints of part 1 (`2026-12-30-ios-app.md`) and part 2 (`2026-12-30-ios-transactions.md`) all apply. No migration, no new dependency, and the web app looks and behaves as before.
- Every number comes from `loadDashboard`. The app adds nothing up.
- The owner commits. "Commit" steps mean: stop and hand over.

## Review Focus

- **A slow answer for an old month:** ignored, and the old month's numbers never appear under a new month's name.
- **The app left open into a new month:** it moves on to the new month.
- **A category tapped while Transactions has a search open:** the category's list shows, not the search.
- **Refunds larger than spending, $0.00, or $1,234,567:** no negative bar, no cut-off amount.
- **Another person's payments:** in no figure.

---

### Task 1: The API

**Files:** Create `web/src/server/api-dashboard.ts` and its test, `web/src/routes/api/v1/dashboard.ts`. Modify `web/src/server/api.ts`, `web/src/lib/dashboard.ts` (`Mark` gains `time`, `name`, `amount`) and their tests.

**Interfaces — Produces:** `toApiDashboard(page: DashboardPage): ApiDashboard`, with the spec's fields; `apiDashboard(request, deps?)`.

- [ ] **Step 1: Failing tests.** Only a bearer token counts; a bad month means the current one; another user's payments count nowhere; the amounts equal the web dashboard's; an empty month has empty lists.
- [ ] **Step 2:** Implement. Run the unit and database tests, `typecheck`, `check` and `build`. Expected: all pass.

### Task 2: The app's model

**Files:** Create `ios/Kinji/DashboardModel.swift` and its tests. Modify `Models`, `APIClient`, `TransactionsModel`.

**Interfaces — Produces:**

```swift
@MainActor @Observable final class DashboardModel { var month: Month?; var page: DashboardPage?; func load() async; func canShow(_ month: Month) -> Bool; func show(_ month: Month) async; var day: String?; func toggle(_ day: String) }
extension TransactionsModel { func open(_ month: Month, _ category: String?); var isSearchOpen: Bool }
```

- [ ] **Step 1: Failing tests** for the spec's "App" line and its "When something goes wrong" table.
- [ ] **Step 2:** Implement. Expected: TEST SUCCEEDED, no warnings.

### Task 3: The screen

**Files:** Create `ios/Kinji/{DashboardView,MonthBar}.swift`. Modify `MainTabs`, `TransactionsView`.

- [ ] **Step 1:** Build it from the mockups. Buttons at least 44 points, VoiceOver names, text that scales.
- [ ] **Step 2:** Open every mockup, every empty screen, a very large amount and the largest text size in the simulator. Check that nothing is saved on the phone.

### Task 4: Review and hand over

- [ ] **Step 1:** One fresh reviewer. Fix what matters, test first.
- [ ] **Step 2:** Update `ios/README.md`, `CLAUDE.md` and `docs/design.md`. Hand over the commit command.
