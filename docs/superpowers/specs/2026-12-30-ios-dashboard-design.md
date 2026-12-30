# iPhone app, part 3: dashboard

2026-12-30. Status: approved. Builds on [part 1](2026-12-30-ios-app-design.md) and
[part 2](2026-12-30-ios-transactions-design.md): their login, security and API rules all still apply.

## Why

The app can review and edit payments, but "how much have I spent this month?" still needs the web app. This
part answers it on the phone.

## What it does

1. Shows one month's spending, income and savings, and how they compare with the month before.
2. Shows where the money went: by category, by day for a week, and by month for six months.
3. Leads to the payments behind a category, and to payments that need a category.

**Not in this part:** top merchants and recent payments (they stay on the web app), budgets, a Home Screen
widget, and working offline.

## Approaches

**How much of the web dashboard**

| Option | Trade-off | |
|---|---|---|
| **A. The main parts, plus a weekly chart** | A shorter scroll. The rest stays on the web app | **Chosen by the owner** |
| B. Everything | Nearly twice as long. Recent payments repeat the Transactions tab | Not chosen |

**The weekly chart**

| Option | Trade-off | |
|---|---|---|
| **1. A bar for each day** | Easy to read and tap. No comparison with an earlier week | **Chosen by the owner** |
| 2. Compared with the week before | Thin bars, and one big purchase skews it | Not chosen |
| 3. Split by category | Small amounts are hard to see. Repeats the category panel | Not chosen |

**Who works out the numbers:** the server, with the web dashboard's code. Working them out again in Swift could
make the two disagree.

## The screen

The mockups are in `.superpowers/brainstorm/ios-app/mockups3.html` (not in git).

**Dashboard is the first tab**, and the app opens on it. Review keeps its badge. Log out is in the menu.

From top to bottom:

1. **Month.** The arrows work as in Transactions. The two tabs keep separate months.
2. **Summary.** The web app's two sentences, such as "You've spent $1,284.30 in December, across 47 payments."
3. **Needs a category.** Only when there are such payments. **Review them** opens the Review tab. If some of them
   aren't in Review, it opens Transactions for that month instead, as on the web.
4. **Income, saved and savings rate.** Income and saved are in whole dollars, to fit. Total spent is in the
   summary, so it isn't repeated.
5. **Spending by category.** The top 5. Tap one to open Transactions with that month and category chosen.
6. **This week.** A bar for each of the last 7 days, and their total. Tap a day to list its payments underneath;
   tap it again to close the list. For an earlier month, it shows that month's last 7 days.
7. **Monthly trend.** Six months, ending with the one on screen. Tap a bar to go to that month. The current
   month is striped, because it isn't over.
8. **Biggest changes.** The three categories that changed most.
9. **Other currencies.** Only when there are any. They are never converted or added to the totals.

Two differences that could look like mistakes:

- "This week" is money out, without subtracting refunds, and includes payments that have no category yet. The
  monthly total subtracts refunds and leaves those payments out. The panel says "Money out".
- A trend bar from before your first payment can't be tapped, because the arrows don't go there either.

It loads when the tab opens, when the app comes back to the front, when pulled down, and after a change made in
the app.

**Accessibility:** each bar is one item for VoiceOver, such as "Wed 16 Dec, 3 payments, $58.15 out".
Colour is never the only sign: changes also have + or −. At the largest text sizes, the three figures stack, and
both bar charts become lists of rows.

## The API

One new route, `GET /api/v1/dashboard?month=2026-12`. It calls the web app's `loadDashboard`.

| Field | What it holds |
|---|---|
| `month`, `months`, `isCurrent` | As in `/transactions`, and whether the month is still going |
| `headline`, `comparison` | The two sentences. `headline` is `{ before, amount, after }`, so the amount can be bold |
| `uncategorized` | `{ count, allInReview }` |
| `figures` | Income, saved and savings rate: `{ label, value, badge }`. `badge` is `{ text, tone }` or null. Empty when there is nothing to show |
| `categories` | `{ name, cents, amount }` |
| `week` | `{ title, range, total, days }`, or null without payments. A day is `{ day, weekday, cents, amount, label, payments }`; a payment is `{ time, name, amount, inflow, needsReview }` |
| `trend` | `{ month, cents, amount }`. Empty when nothing was spent in all six months |
| `changes`, `comparedWith` | `{ name, note, amount, tone }`, and what they are compared with |
| `otherCurrencies` | `{ currency, note, amount }` |

- Without `month`, or with an unreadable one, the answer is for the current month in Singapore.
- Sentences, percentages and amounts arrive as text, so their rules stay on the server. `cents` is only for the
  size of a bar.
- The web dashboard's `Mark` gains the time, name and amount as separate fields. The web page looks the same.
- Errors, `Cache-Control: no-store`, login tokens and logging are as in part 1.

The `app` database role already has the access this needs. No migration.

## When something goes wrong

| What happens | What the app does |
|---|---|
| No connection | "Couldn't reach kinji." with **Try again**. Numbers already on screen stay |
| No connection while changing month | The new month's name, no numbers, and **Try again**. Never the old month's numbers |
| Nothing spent in the month | The summary says so. The category and change panels are hidden. The week and the trend stay, if they have anything to show |
| No payments at all yet | The summary, and nothing else |
| Refunds are larger than spending | The web app's sentence, "You got back … more than you spent". No bar goes below zero |
| The login ended | The log in screen |

A slow answer for a month no longer on screen is ignored.

## The app's code

- If the app was showing the current month, it moves on when a new month starts.
- `DashboardModel` holds the month, the numbers and the chosen day. It is tested without a server.
- `DashboardView` holds the panels. The month bar moves out of `TransactionsView`, so both tabs share it.
- Bars are plain SwiftUI shapes. Apple's Charts library isn't needed for charts this simple.
- `TransactionsModel` gains a way to open at a month and category.
- Numbers stay in memory only, and the cover hides them when the app leaves the screen.

## Testing

- **API:** no token, a cookie alone, another user's payments, a bad month, and the same totals as the web
  dashboard for the same data, on the throwaway Postgres.
- **App:** unit tests for the month arrows, late answers, choosing a day, opening a category, and every row of the
  table above.
- **In the simulator:** every mockup, every empty screen, one very large amount, and the largest text size.
- **The owner, on their iPhone:** compare the numbers with kinji.dev for this month and an earlier one.

No new infrastructure, dependency or monthly cost.
