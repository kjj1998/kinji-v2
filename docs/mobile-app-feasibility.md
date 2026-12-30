# Mobile app: feasibility study

2026-12-29. Status: parked. If it is picked up again, the direction is a Kotlin app for the iPhone.

**Question:** can everything in the web app also be a mobile app, and what would it take?

**Answer:** yes, with Compose Multiplatform: one Kotlin codebase, including the screens, compiled to a real
iPhone app. It is stable on iOS and supports iOS 14 and later. Android could be added from the same code.

**Goals:** everything the web app does, and later everything the Telegram bot does, so the bot can be retired.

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
| Form and text rules | The parts of `web/src/lib` the screens need, rewritten in Kotlin | Medium |
| Notifications | Apple's push service, a table of devices, and a sender that reads the review-alerts queue | Medium |
| Undo a match | "Not the same" exists only in the bot | Small to medium |
| Chat | A chat screen, and an endpoint for the Go assistant, which only the bot calls today | Large |

Most of the code is Kotlin. The app also has a small Xcode project, and some iPhone features, such as widgets,
need Swift.

## Order

1. **Login and review.** The smallest useful app. It also proves the API, the login and the build.
2. **Transactions:** list, add, edit and delete.
3. **Dashboard.**
4. **Settings.**
5. **Notifications and undo a match.**
6. **Chat.**
7. **Retire the bot,** once the app has replaced it in daily use.

## Costs and risks

- **Apple Developer Program, $99 a year.** Without it, the app must be reinstalled every 7 days. It is needed
  for notifications, so it can wait until step 5.
- **Features are built twice,** once for the web and once for the app.
- **Old app versions must keep working** when the server changes. Version the API, and only add to it.
- **The API is a new way in from the internet.** Every endpoint takes the user from the login token, never
  from the request.
- **A login lasts 7 days** and renews with use.

## Options not chosen

- **Installable website:** much less work, but not the app that is wanted.
- **React Native:** close to the web app's language, but the screens would be rewritten anyway.
- **Native shell around the website:** Capacitor says loading a live site is "not intended for use in
  production".

## Sources

- [Kotlin: supported platforms](https://kotlinlang.org/docs/multiplatform/supported-platforms.html) and
  [versions](https://kotlinlang.org/docs/multiplatform/compose-compatibility-and-versioning.html)
- [Better Auth: bearer](https://better-auth.com/docs/plugins/bearer) and
  [sessions](https://better-auth.com/docs/concepts/session-management)
- [Apple: compare memberships](https://developer.apple.com/support/compare-memberships/) and
  [program fee](https://developer.apple.com/programs/whats-included/)
- [Capacitor: `server.url`](https://capacitorjs.com/docs/config)
