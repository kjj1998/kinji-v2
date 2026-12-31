# iPhone app, part 2: transactions

2026-12-30. Status: approved. Builds on
[part 1](2026-12-30-ios-app-design.md): its login, security and API rules all still apply.

## Why

Part 1 only clears the review list. To look up, fix or add a payment, the owner still opens the web app. This
part brings that to the phone.

## What it does

1. Shows all payments, one month at a time, newest first.
2. Shows one category only, if you want.
3. Searches every month by merchant name.
4. Adds, edits and deletes a payment.
5. Fills in a missing amount from the review list, without the web app.

**Not in this part:** the dashboard and its totals, settings, undoing a match, receipts, and working offline.

## Approaches

| How search works | Trade-off | |
|---|---|---|
| **A. Every month** | Needs a new query, and a limit on the results | **Chosen by the owner** |
| B. The month on screen | The web app's filter as it is, but you must know which month to look in | Not chosen |

The API itself had one sensible way: more routes like part 1's, on the same server, calling the web app's
existing code.

## Screens

The mockups are in `.superpowers/brainstorm/ios-app/mockups2.html` (not in git).

**Tabs:** Review and Transactions. The app opens on Review. Its tab shows the number of payments waiting.
Log out is in the menu on both tabs.

**Transactions:**

- Payments are grouped by day, in Singapore time. Each row has the merchant, category, time and amount. One
  that needs review says so.
- The arrows move one calendar month at a time. They stop at the oldest and newest months that have payments;
  the current month always counts as one of these.
- If the list was showing the current month, it moves on when a new month starts. A month chosen on purpose
  stays.
- The filter button lists the categories. The chosen one stays on screen with a × to remove it, and stays on
  when the month changes.
- The list loads when the tab first opens, when the app comes back to the front, when pulled down, and after a
  change made in the app.

**Search:**

- Finds the text in the merchant's name and in the name the bank sent. It ignores the month and category
  chosen on the list.
- Starts at 2 characters, once typing has paused for 0.3 seconds.
- Shows the newest 100 matches, grouped by month. If there are more, the last line says "Showing the newest
  100. Type more to narrow it down."
- Tapping a result opens the edit form. After saving, the results are still there, and up to date.

**Edit and add:** the same form.

- Merchant, category, money out or in, amount, date and time, and notes. The limits and error messages are the
  web app's. Each error shows under its field.
- The date picker always uses Singapore time, wherever the phone is.
- Editing offers "Use this name and category for future payments from …" by the web app's rule: only when the
  name or category changed, and never for Grab.
- Editing a payment that needs review marks it reviewed, as on the web.
- Add starts at now and money out. It is always in SGD. Afterwards the list shows the month it was added to.
- Closing with unsaved changes asks first, also when the sheet is swiped down.
- Deleting always asks first.

**Review:** on a card with no amount, **Add it** opens this form. A name or category already changed on the
card is carried into it.

## The API

New routes under `web/src/routes/api/v1/`. They call the web app's `loadPage`, `saveFromForm`,
`createFromForm`, `getTransaction` and `deleteTransaction`. Only the search query is new.

| Request | Body | Answer |
|---|---|---|
| `GET /transactions?month=2026-12&category=Food` | | `{ month, months, categories, payments }` |
| `POST /transactions/search` | `{ text }` | `{ payments, more }` |
| `GET /transactions/{id}` | | `{ payment }`, null if deleted |
| `POST /transactions` | `{ id, form }` | `{ result, errors? }` |
| `POST /transactions/{id}/save` | `{ version, form, remember }` | `{ result, errors? }` |
| `POST /transactions/{id}/delete` | `{ version }` | `{ result }` |

- A payment has part 1's fields plus `status`, and without `confidence`.
- `form` is the web form's text: `{ merchant, category, amount, direction, occurredAt, notes }`, with
  `occurredAt` in Singapore time, such as `2026-12-30T14:41`. The server checks it with the web app's
  `validateForm`, so the rules live in one place.
- `result` is `saved`, `deleted`, `changed`, `gone` or `invalid`. `errors` comes with `invalid` and has a
  message per field.
- Without `month`, the answer is for the current month in Singapore. An unreadable month counts as missing.
- Search is a POST, so a merchant's name never ends up in a URL, where a server log could keep it.
- Search text is trimmed, cut to 200 characters, and matched as plain text, so `%` finds a `%`. Fewer than 2
  characters is `bad_request`.
- Errors, `Cache-Control: no-store`, login tokens and logging are as in part 1.

The `app` database role already has the access these need. No migration.

## When something goes wrong

| What happens | What the app does |
|---|---|
| A field is wrong | Shows the message under it. Nothing is saved |
| Changed somewhere else | Shows the latest version, with "This changed somewhere else. Here's the latest version." |
| Deleted somewhere else, while saving | Says "This payment was deleted" and closes the form. The list reloads |
| Deleted somewhere else, while deleting | Nothing to say: that is what was asked for |
| No connection while saving an edit | "Couldn't save this. Check your connection, then try again." The form stays |
| No connection while adding | "Couldn't confirm that this saved. Try again: it won't be added twice." |
| No connection while deleting | "Couldn't delete this. Check your connection, then try again." |
| No connection while loading | "Couldn't reach kinji." with **Try again**. A list already shown stays |
| The login ended | The log in screen. An unsaved form is lost |

- **Adding twice is impossible for one form.** The app makes the payment's ID when the form opens, and sends
  the same ID on every try.
- **If an edit's answer got lost,** trying again says "Your last try may have gone through. Here's the latest
  version."
- A slow answer for a month, category or search that is no longer on screen is ignored.

## The app's code

- `APIClient` gains one method per route.
- `TransactionsModel` holds the list, month, filter and search. `TransactionFormModel` holds one form: what
  changed, saving, deleting and errors. Both are tested without a server.
- New screens: the tabs, the list, search and the form. The category picker is reused.
- `ReviewModel` moves up to the tabs, because the badge and both lists need it. A change on one tab reloads the
  other.
- Payments stay in memory only, and the cover still hides them when the app leaves the screen.

## Testing

- **API:** no token, a cookie alone, another user's payment for every route, bad input, every `result`, and
  search (both names, `%` and `_`, 100 and 101 matches), on the throwaway Postgres.
- **App:** unit tests for the month arrows, day groups, search timing, late answers, unsaved changes, dates with
  the phone in another time zone, and every row of the table above.
- **In the simulator:** every screen in the mockups **and every empty screen**, at the normal and the largest
  text size. Part 1 missed an empty screen.
- **The owner, on their iPhone:** find an old payment, edit one, add one and delete it.

No new infrastructure, dependency or monthly cost.
