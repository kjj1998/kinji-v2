# iPhone app, part 1: log in and review

2026-12-30. Status: approved. A Face ID lock was considered and left for later.

## Why

The owner wants a real app on their iPhone. It is easier to reach than the Telegram bot, which it may replace
later. The whole plan is in [the feasibility study](../../mobile-app-feasibility.md). This is its first step:
the smallest app that is useful every day, and proof that the login, the API and the install work.

## What it does

1. Log in with the kinji username and password, and stay logged in.
2. List the payments waiting for review, oldest first.
3. Approve a payment, or save it under another category and choose whether to remember the merchant.
4. Name or rename the merchant while reviewing.
5. Log out.

**Not in this part:** editing anything else about a payment, deleting and adding payments, the dashboard, settings, notifications, chat,
Android and the App Store.

## Approaches

| | Trade-off | |
|---|---|---|
| **A. JSON API on the web server** | Reuses the tested review logic and the login. The app stops when the droplet is down | **Chosen by the owner** |
| B. A new Go Lambda | Works without the droplet, but needs its own login, URL, and database and IAM roles | Not chosen |

## Screens

**Log in:** username, password and a button.

**Review:**

```
Review                          (menu)
2 payments to review

 Toast Box                      $12.50
 Sat 12 Dec, 08:41 · 1234
 low confidence
 Suggested: Food (62%)

 Category   [ Food            v ]
 [ Approve ]
```

- Picking another category changes the button to **Save as Travel**, and shows a switch: "Use this category
  for future payments from TOAST BOX SG". The switch is off by default, and hidden for Grab, as on the web.
- Tapping the merchant's name edits it in place. An unknown one says **Add a name**. The name is saved with
  the main button, which says **Save** when only the name changed. An emptied field means no change.
- When the name changed, the switch says "Use this name and category for future payments from COS SG0002". It
  is hidden when the bank sent no name, since there is nothing to recognise next time.
- With no category, Approve is off and the card says "Pick a category first."
- With no amount, the main button is off, whatever else was changed, and the card links to the review page on the web app.
- When nothing is waiting: "Nothing to review."
- The menu holds **Log out**.

The list loads when the app opens, when it comes back to the front, and when pulled down. A reload never
clears a name or category that was changed and not saved. The colours are the web app's; light mode only for now.

## The API

New routes under `web/src/routes/api/v1/`. They call the existing `loadReview`, `approveTransaction` and
`recategorize`, so the web and the app follow the same rules. `recategorize` gains an optional merchant name;
the web's review card doesn't send one, so it works as before.

| Request | Body | Answer |
|---|---|---|
| `GET /api/v1/review` | | `{ payments, categories }` |
| `POST /api/v1/review/{id}/approve` | `{ version }` | `{ result }` |
| `POST /api/v1/review/{id}/save` | `{ version, category, merchant?, remember }` | `{ result }` |

- Each payment has `id`, `version`, `occurredAt`, `merchant`, `merchantRaw`, `amountCents`, `currency`,
  `direction`, `category`, `card`, `notes`, `confidence` and `canRemember`. The server works out
  `canRemember`, so the Grab rule isn't copied into Swift.
- `merchant` is left out when the name didn't change. It is trimmed, and has the same length limit as on the web.
  The name, the category and the remembered merchant are saved together or not at all.
- `version` is text. The app sends it back exactly as it came.
- `result` is one of the existing answers: `saved`, `uncategorized`, `reviewed`, `changed`, `gone`, `invalid`.
- Errors are `{ "error": code }`: 401 `signed_out`, 400 `bad_request`, 503 `unavailable`.

**Old app versions must keep working.** Within `v1`, only add fields. The app treats a `result` it doesn't
know as "not saved" and reloads.

## Login

1. The app sends the username and password to Better Auth's existing `/api/auth/sign-in/username`.
2. Better Auth's `bearer` plugin returns a login token in the `set-auth-token` header.
3. The app keeps the token in the Keychain, readable only while the phone is unlocked, and never copied to
   another device or a backup. The password is never stored.
4. Every request sends `Authorization: Bearer <token>`.
5. Logging out ends the session on the server and deletes the token. If the server can't be reached, the
   token is still deleted from the phone.

A login lasts 7 days and renews with use, as on the web. After a 401, the app deletes the token and shows the
log in screen.

## Security

- **The API accepts only the login token, never a cookie.** Another website could make the browser send its
  cookie, but not this header.
- **Only signed tokens are accepted** (`requireSignature: true`), so a session token read from the database
  can't be used by itself.
- **The user comes from the token,** never from the request.
- **The app saves no payments on the phone.** They are only in memory, and API answers say
  `Cache-Control: no-store`.
- **HTTPS only,** except for a local test server in debug builds.
- Neither side logs tokens, passwords, merchants, amounts or notes. Server errors are logged by code only, as
  now.
- **Known trade-off:** the plugin also adds the token header to the web app's own login answers, where the
  page's scripts could read it. The web login cookie can't be read that way. It would matter only if someone
  managed to run their own script on kinji.dev.

## When something goes wrong

| What happens | What the app says |
|---|---|
| Wrong username or password | "Wrong username or password" |
| Too many attempts (429) | "Too many attempts. Try again in a minute." |
| No connection, or the server is down | "Couldn't reach kinji." with **Try again**. A list already shown stays |
| Reviewed somewhere else | The card leaves, with "Already reviewed" |
| Changed somewhere else | The card reloads, with "Not saved: this changed somewhere else." |
| Deleted somewhere else | The card leaves, with "This payment was deleted" |
| The category no longer exists | "That category no longer exists. Pick another." |

If the answer to a save gets lost, trying again is safe: the server says `reviewed` and nothing changes twice.

## The app's code

- Folder: `ios/`. Swift and SwiftUI, for iOS 18 and later, with no outside libraries.
- Parts: `APIClient` (requests), `TokenStore` (Keychain), `Session` (logged in or not), `ReviewModel` (the
  review rules), and the two screens. The first two sit behind protocols, so the rest is tested without a
  server.
- Bundle ID: `dev.kinji.app`. The Apple team ID goes in a git-ignored file, because the repo is public.

## Testing

- **API:** no token, a bad token, a cookie without a token, another user's payment, bad input, and every
  `result`, on the throwaway Postgres.
- **Login:** the real Better Auth, with sign in, a request and sign out, using no cookie or browser headers.
- **App:** unit tests for the review rules, amounts, dates and every error above. Then the whole flow in the
  simulator, against a local server with invented payments.
- **The owner, on their iPhone:** log in, review a real payment, reopen the app and log out.

## Putting it on the iPhone

1. Deploy the web change first, since the app needs the API.
2. Add an Apple ID in Xcode, connect the iPhone by cable, turn on Developer Mode and press Run.
3. With a free Apple account, install it again every 7 days. The $99-a-year membership removes that, and is
   needed for notifications later.

No database change, new infrastructure or monthly cost.
