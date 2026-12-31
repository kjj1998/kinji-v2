# kinji for iPhone

A SwiftUI app for [kinji.dev](https://kinji.dev). It clears the review list, shows a month's spending, lists,
searches, adds, edits and deletes payments, and answers typed questions about them. It has no outside libraries. The designs are
[part 1, log in and review](../docs/superpowers/specs/2026-12-30-ios-app-design.md),
[part 2, transactions](../docs/superpowers/specs/2026-12-30-ios-transactions-design.md),
[part 3, dashboard](../docs/superpowers/specs/2026-12-30-ios-dashboard-design.md) and
[part 4, chat](../docs/superpowers/specs/2026-12-31-ios-chat-design.md).

## Install it on your iPhone

You need Xcode 27, an Apple ID, and an iPhone with iOS 18 or later.

1. In Xcode, open **Settings, Apple Accounts** and add your Apple ID. Xcode then makes you a signing
   certificate.
2. Copy `ios/Config/Local.example.xcconfig` to `ios/Config/Local.xcconfig` and fill in your team ID. Git
   ignores this file. Don't pick a team in Xcode's **Signing & Capabilities** tab: that writes your team ID
   into the project file, which is public.
3. Connect the iPhone by cable. Unlock it and tap **Trust**.
4. On the iPhone, turn on **Settings, Privacy & Security, Developer Mode**. The phone restarts.
5. Open `ios/Kinji.xcodeproj`, pick your iPhone at the top, and press **Run**.
6. If the iPhone says the developer isn't trusted, open **Settings, General, VPN & Device Management**, tap
   your Apple ID and trust it. Then open the app.

With a free Apple account, the app stops opening after 7 days. Connect the phone and press **Run** again.
A paid membership makes that a year.

If Xcode says the bundle ID isn't available, another Apple account has already registered `dev.kinji.app`.

## Test it

```sh
xcodebuild test -project ios/Kinji.xcodeproj -scheme Kinji \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -derivedDataPath ios/build
```

The app always uses kinji.dev. To use a test server on your Mac instead, run a debug build in the simulator
with the environment variable `KINJI_SERVER=http://localhost:3000` (in Xcode: **Product, Scheme, Edit
Scheme, Run, Arguments**). Only `localhost` is accepted, and release builds ignore it.

## The code

| File | What it does |
|---|---|
| `APIClient.swift` | Sends the requests. Keeps no cache and no cookies |
| `TokenStore.swift` | Keeps the login token in the Keychain |
| `Session.swift` | Knows whether you're logged in |
| `ReviewModel.swift` | The review list, its unsaved changes, and what happens after each save |
| `DashboardModel.swift` | The month on the dashboard and its figures, which all come from the server |
| `TransactionsModel.swift` | The transactions list: month, category and search |
| `TransactionFormModel.swift` | One add or edit form, from opening to closing |
| `ChatModel.swift` | The conversation, and the payments typed into it. Cleared when the app closes or you log out |
| `PaymentFormat.swift` | Amounts, dates, and what each card offers |
| `PrivacyCover.swift` | Hides payments when the app leaves the screen |
| `LoginView`, `MainTabs`, `DashboardView`, `MonthBar`, `ReviewView`, `PaymentCard`, `TransactionsView`, `TransactionFormView`, `ChatView`, `CategoryPicker` | The screens |

Payments and the chat are only ever in memory. When the app leaves the screen, a cover hides them, because iOS saves a
picture of the app at that moment.

The API is `web/src/server/api.ts`. Installed apps can be older than the server, so within `v1` only add
fields.
