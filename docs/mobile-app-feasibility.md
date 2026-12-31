# Mobile app: feasibility study

2026-12-29, updated 2026-12-31. Direction: a native iPhone app in Swift. The first three parts (log in and review, transactions, and the dashboard) are built, in `ios/`.

**Question:** can everything in the web app also be a mobile app, and what would it take?

**Answer:** yes, as a native iPhone app written in Swift with SwiftUI, Apple's own toolkit for building
screens. It needs only Xcode.

**Goals:** everything the web app does, and later most of what the Telegram bot does. The bot stays for alerts
(decided 2026-12-31, below).

## How it fits together

1. The app calls a JSON API on the web server, over HTTPS. It never connects to the database.
2. The API uses the same logic and queries as the web pages (`*-logic.ts`, `db/`).
3. The web app, Lambdas and iPhone Shortcut stay as they are. iOS doesn't let apps read SMS, so the Shortcut
   still captures payments.

## What must be built

| Part | Work | Size |
|---|---|---|
| JSON API | About 20 endpoints. Today's server functions are internal to TanStack Start | Medium |
| Login | Better Auth's `bearer` plugin, with the token kept in the iPhone's Keychain | Small to medium |
| Screens | Login, dashboard, transactions, review, settings. About 4,250 lines on the web today | Large |
| Form and text rules | The parts of `web/src/lib` the screens need, rewritten in Swift | Medium |
| Undo a match | "Not the same" exists only in the bot | Small to medium |
| Chat | A chat screen, and an endpoint for the Go assistant, which only the bot calls today | Large |

## Order

1. **Login and review.** The smallest useful app. It also proves the API, the login and the build.
2. **Transactions:** list, add, edit and delete.
3. **Dashboard.**
4. **Settings.**
5. **Undo a match.**
6. **Chat.**

Built so far, 2026-12-31: 1, 2, 3 and 6 (chat moved ahead of settings).

## Alerts stay in Telegram

Decided 2026-12-31. The bot already sends an alert as soon as a payment needs review, for free. So the bot isn't
retired, and the app has no notifications.

| Other way | Why not |
|---|---|
| Apple's push service | Needs the $99 a year membership |
| The app checks for payments on a timer | iOS doesn't allow it. Background refresh runs when iOS chooses, perhaps hours later, and not after the app is swiped closed |
| The bank SMS shortcut runs an action in the app | Not chosen. Whether it runs on a locked phone is untested, and it stops when the 7-day install runs out |
| Web notifications from kinji.dev | Not chosen. Needs a second kinji icon on the Home Screen, and opens the website |

## Costs and risks

- **Apple Developer Program, $99 a year.** Without it, the app must be reinstalled every 7 days. It is also
  needed for Apple's push service. Not paid for now.
- **Features are built twice,** once for the web and once for the app.
- **Old app versions must keep working** when the server changes. Version the API, and only add to it.
- **The API is a new way in from the internet.** Every endpoint takes the user from the login token, never
  from the request.
- **A login lasts 7 days** and renews with use.

## Options not chosen

- **Installable website:** much less work, but not the app that is wanted.
- **Kotlin (Compose Multiplatform):** one codebase for iPhone and Android, but Android isn't needed, and it adds
  Android Studio and a layer between the app and iOS.
- **React Native:** close to the web app's language, but the screens would be rewritten anyway.
- **Native shell around the website:** Capacitor says loading a live site is "not intended for use in
  production".

## Sources

- [Kotlin: supported platforms](https://kotlinlang.org/docs/multiplatform/supported-platforms.html)
- [Better Auth: bearer](https://better-auth.com/docs/plugins/bearer) and
  [sessions](https://better-auth.com/docs/concepts/session-management)
- [Apple: compare memberships](https://developer.apple.com/support/compare-memberships/) and
  [program fee](https://developer.apple.com/programs/whats-included/)
- [Capacitor: `server.url`](https://capacitorjs.com/docs/config)
