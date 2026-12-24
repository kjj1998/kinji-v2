# Web Settings (Slice 5) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `/settings` manages the iPhone's tokens, remembered merchants, categories and the Telegram link, so none of them needs a command line or the Neon console.

**Architecture:** One page with four tabs, loaded by one server function and changed by small ones, as in slices 2 to 4. Linking Telegram adds one table and teaches the bot `/start <code>`: the web app stores a code's hash, the bot swaps it for a link in one transaction.

**Tech Stack:** Nothing new.

**Spec:** `docs/superpowers/specs/2026-12-19-web-app-design.md` (Settings, Schema changes, Bot change). `docs/design.md` milestone 4, row 31.

## Global Constraints

- `user_id` comes from `requireSessionUserId()`, never from the request. Plain SQL, columns listed explicitly, values only as template parameters.
- A token or link code exists in plain text only in the one response that creates it. Never in a log, an error, a URL of ours, or the database. The bot never logs message text.
- `app` can't read `api_tokens.token_hash`, so no `SELECT *` or `RETURNING *`.
- Never edit an applied migration. `00012` is the only new one.
- Token: `kji_` + base64url without padding of 32 random bytes; stored as SHA-256 of the whole string.
- Category names: at most 23 bytes (the bot's button limit).
- Copy: sentence case, plain verbs. Beni only for what can't be undone.
- The owner commits. "Commit" steps mean: stop and hand over.

## Decisions made in this plan

- **Food, Credit and Transfer can't be renamed, deleted or change type.** Enrich's instructions to the LLM mention them by name (`lambdas/internal/llm/prompt.go`), so they would quietly go wrong. Their descriptions can change. The page says why.
- **A category in use can't be deleted**, and the page says by what: "Used by 12 payments and 3 remembered merchants." It also counts payments where it was only the LLM's first guess (`llm_category`), which the database protects too.
- **Changing a type asks first**, with the number of payments it recounts: past totals change as well.
- **Descriptions are one line, at most 300 characters.** They go into every LLM request.
- **Names that differ only in capitals or spaces count as the same category.**
- **Editing or deleting a remembered merchant affects new payments only.** After a delete, the LLM decides again and may remember a new answer.
- **Revoking asks first and takes effect at once.** For the last active token it adds: "Your iPhone will stop recording payments until you give it a new token."
- **One link code at a time:** a new one replaces the last. It works once, for 10 minutes.
- **A Telegram account or user that is already linked is never moved by a code.** The bot says to unlink in Settings first.
- **The bot answers strangers only when they send a code-shaped `/start`.** Anything else from an unlinked sender still gets silence.
- **The bot's username is a setting,** `TELEGRAM_BOT_USERNAME` in the droplet's `.env`. It isn't secret. Without it the Telegram tab says linking isn't set up, and everything else works.
- **`mint-token` stays** for creating the first user and as a fallback.

## Review Focus

1. **The reply that carries a new token is lost:** the token shows in the list as never used, and can be revoked. No second one appears from a retry the owner didn't ask for. Checked in Task 1.
2. **A category is renamed while its old name is on screen elsewhere** (an open drawer, a Telegram picker): a clear message or a failed tap, never a wrong category. Pinned in Task 3.
3. **A link code used twice, late, or by two people at once:** exactly one link, and no hint about which codes exist. Pinned in Task 4.
4. **Code letters are case-sensitive,** but the bot lowercases command arguments today: the code must come from the raw text. Pinned in Task 4.
5. **The migration hasn't run when the new code deploys:** only the Telegram tab may fail, not the page. Pinned in Task 5.

## File structure

```
db/migrations/00012_telegram_link_codes.sql
lambdas/internal/db/queries/telegram_links.sql   + UseLinkCode
lambdas/internal/bot/link.go                     /start <code>
lambdas/cmd/bot/store.go                         + the linking transaction
web/src/server/token.ts                          generate and hash
web/src/lib/settings.ts                          tabs and limits
web/src/lib/category-form.ts                     name, type and description checks
web/src/server/db/settings.ts                    SQL and row types
web/src/server/settings-logic.ts, settings.ts    input checks, server functions
web/src/components/settings/                     TokensTab, MerchantsTab, CategoriesTab, TelegramTab
web/src/routes/_authed/settings.tsx              the page
```

---

### Task 1: The page and ingest tokens

**Files:** Create `web/src/server/token.ts` and test, `web/src/lib/settings.ts`, `web/src/server/db/settings.ts`, `settings.db.test.ts`, `web/src/server/settings-logic.ts`, `settings.ts`, `web/src/components/settings/TokensTab.tsx`. Modify `web/src/routes/_authed/settings.tsx`. Delete `web/src/components/ComingSoon.tsx`.

**Interfaces (produces):**

```ts
generateToken(): string;  hashToken(token: string): Buffer
interface TokenRow { id: string; name: string; createdAt: string; lastUsedAt: string | null; revokedAt: string | null }
listTokens(sql, userId): Promise<TokenRow[]>                 // active first, then newest
createToken(sql, userId, name): Promise<{ token: string }>
revokeToken(sql, userId, id): Promise<"revoked" | "gone">    // gone: not the user's, or already revoked
getSettings(): Promise<SettingsPage>                         // { tokens }, grows in Tasks 2, 3 and 5
```

- [ ] **Step 1: Write the failing tests**

```
hash: "kji_test" gives the hex constant already pinned in token_test.go
generate: matches ^kji_[A-Za-z0-9_-]{43}$; two differ
list: only this user's; active before revoked; never contains a hash
create: the stored hash is hashToken(token), scope ingest; the name is trimmed, 1 to 50 characters
create then ingest's own lookup (GetActiveTokenByHash, read from the .sql.go file) finds it; after revoke it doesn't
revoke: twice -> "gone"; another user's -> "gone" and untouched
```

- [ ] **Step 2:** `npm --prefix web test`, `run test:db`. Expected: FAIL.
- [ ] **Step 3: Implement** the functions above.
- [ ] **Step 4: The page.** Tabs Tokens, Merchants, Categories, Telegram, the open one in the URL (`?tab=`). `keepLast`, `StaleNotice` and `LoadError` as on the other pages.
- [ ] **Step 5: The tab.** Name, created, last used ("Never used"), and [Revoke] or "Revoked 3 Dec". [New token] asks for a name, then shows the token with [Copy] and "Copy it now. You won't be able to see it again." It closes only with [Done], not Escape or a click outside.
- [ ] **Step 6: Check in a browser:** create, copy, revoke, the last-token warning, a lost reply (Review Focus 1), double click on Create, phone width. The token appears nowhere in the server log.
- [ ] **Step 7:** All checks and build. Expected: pass; `generateToken` not in `.output/public`.
- [ ] **Step 8: Commit**

### Task 2: Remembered merchants

**Files:** Create `web/src/components/settings/MerchantsTab.tsx`. Modify `settings.ts`, `settings-logic.ts`, `server/settings.ts` and the DB tests.

**Interfaces (produces):**

```ts
interface AliasRow { rawName: string; merchant: string; category: string; origin: "user" | "llm"; version: string }
listAliases(sql, userId): Promise<AliasRow[]>                // by merchant, then rawName
updateAlias(sql, userId, { rawName, version, merchant, category }): Promise<"saved" | "changed" | "gone" | "missing_category">
deleteAlias(sql, userId, { rawName, version }): Promise<"deleted" | "changed" | "gone">
```

- [ ] **Step 1: Write the failing tests**

```
update: sets merchant, category, origin 'user', updated_at; raw_name never changes
update: an old version -> "changed"; deleted -> "gone"; an unknown category -> "missing_category"; none of them writes
update and delete: another user's alias with the same raw_name is untouched
merchant: trimmed, 1 to 200 characters
```

- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement**, version handling as in `updateTransaction`.
- [ ] **Step 4: The tab.** A filter box (matches the shown name, the bank's name or the category), then per merchant: shown name, bank's name, category, "Set by you" or "Learned", [Edit] in a dialog, [Delete] with a question. Above: "How new payments are named and categorized. Changes here don't touch past payments."
- [ ] **Step 5: Check in a browser:** filter, edit, delete, changed elsewhere, 300 merchants, long names, none at all, phone width.
- [ ] **Step 6:** All checks and build. Expected: pass.
- [ ] **Step 7: Commit**

### Task 3: Categories

**Files:** Create `web/src/lib/category-form.ts` and test, `web/src/components/settings/CategoriesTab.tsx`. Modify the settings files, `CLAUDE.md`, `docs/design.md`. Delete `db/data/categories.sql`.

**Interfaces (produces):**

```ts
const FIXED = ["Food", "Credit", "Transfer"]
interface CategorySettingsRow { name: string; type: CategoryType; description: string; payments: number; merchants: number; guesses: number }
validateCategory(form, others: string[]): { ok: true; value } | { ok: false; errors }
listCategorySettings(sql): Promise<CategorySettingsRow[]>    // guesses: only llm_category uses it
addCategory(sql, value): Promise<"saved" | "taken">
updateCategory(sql, original: { name, type, description }, value): Promise<"saved" | "taken" | "changed" | "fixed">
deleteCategory(sql, name): Promise<"deleted" | "in_use" | "gone" | "fixed">
```

- [ ] **Step 1: Write the failing tests**

```
validate: 23 bytes passes, 24 fails; accents count as 2; empty or ":" fails; line breaks become spaces; "food " against "Food" -> taken
validate: description 1 to 300 characters on one line
rename: transactions, llm_category and aliases follow; updated_at of the transactions is unchanged
update: when the row no longer matches `original` -> "changed", nothing written
fixed: renaming, retyping or deleting Food, Credit or Transfer -> "fixed"; changing the description works
delete: used by a payment, by an alias, or only as a guess -> "in_use"; unused -> "deleted"
every name in FIXED appears in lambdas/internal/llm/prompt.go, and no other category's name does as a whole word
saving a transaction under a name that was just renamed -> the existing "missing category" message
```

- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement.** The database's refusals (23505, 23503) decide "taken" and "in_use"; the counts are only for the message.
- [ ] **Step 4: The tab.** Name, type, description, "12 payments". [Add category], [Edit], [Delete]. Above: "The descriptions tell the AI which category to pick, so spell out what belongs where." Changing a type asks: "Shopping becomes Transfer? 42 payments will move out of your spending, including past months."
- [ ] **Step 5: Retire the file.** Delete `db/data/categories.sql`. `CLAUDE.md` and `docs/design.md` say categories change in Settings.
- [ ] **Step 6: Check in a browser:** add, rename and then see it on the dashboard and in the drawer, change a type, delete refused and allowed, phone width.
- [ ] **Step 7:** All checks and build. Expected: pass.
- [ ] **Step 8: Commit**

### Task 4: The link codes table and the bot

**Files:** Create `db/migrations/00012_telegram_link_codes.sql`, `lambdas/internal/bot/link.go`, `link_test.go`. Modify `queries/telegram_links.sql`, `internal/bot/bot.go`, `cmd/bot/store.go`, `cmd/bot/main.go`.

**Interfaces (produces):**

```sql
telegram_link_codes (code_hash bytea PRIMARY KEY CHECK (octet_length(code_hash) = 32),
  user_id uuid NOT NULL UNIQUE REFERENCES users (id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now())
-- app: SELECT, INSERT, DELETE. review_bot: SELECT, DELETE here, INSERT on telegram_links.
```

```go
// Linker swaps a code for a link in one transaction.
type Linker interface { Link(ctx context.Context, codeHash []byte, telegramID int64) error }
var ErrBadCode, ErrAlreadyLinked error
```

Code: 32 random bytes as base64url without padding, so 43 characters; the hash is SHA-256 of that text.

- [ ] **Step 1: Write the failing Go tests**

```
/start <43 characters> from an unlinked sender: Link gets sha256 of the code exactly as typed, capitals kept
replies: "Linked. Send /review to see what needs a category." / "This link doesn't work any more. Create a new one in Settings." / "Already linked. To change it, unlink in Settings first."
/start with no code, a short one or bad characters, from an unlinked sender: no reply and no Link call
a linked sender: /start gives help as today; /start <code> says already linked, without a Link call
a group chat: ignored; a store failure: the usual "Something went wrong", and the code isn't in the log
```

- [ ] **Step 2:** `go test ./internal/bot`. Expected: FAIL.
- [ ] **Step 3: Implement.** `UseLinkCode`: `DELETE ... WHERE code_hash = $1 AND expires_at > now() RETURNING user_id`, then `LinkTelegram`; a unique violation rolls both back and is `ErrAlreadyLinked`. `route` handles a code before it looks up the link.
- [ ] **Step 4: Prove the SQL** on a throwaway Postgres as `review_bot`: works once, then not; expired is refused; two at the same moment give one link; an already linked account keeps its link and the code stays unused; the role still can't read `users`. Migration goes up, down and up.
- [ ] **Step 5:** `go vet`, `go test ./...`, `gofmt`, `sqlc diff`, `npm --prefix web run test:db`. Expected: pass.
- [ ] **Step 6: Commit**

### Task 5: The Telegram tab

**Files:** Create `web/src/components/settings/TelegramTab.tsx`. Modify the settings files, `web/src/server/env.ts` and test, `deploy/compose.yaml` (comment), `CLAUDE.md`.

**Interfaces (produces):**

```ts
telegramBotUsername(env): string | null                      // 5 to 32 of [A-Za-z0-9_], a leading @ dropped
type TelegramStatus = { linked: true; since: string } | { linked: false } | "unavailable"
createLinkCode(sql, userId, now): Promise<{ code: string; expiresAt: string } | "linked">
unlinkTelegram(sql, userId): Promise<void>
```

- [ ] **Step 1: Write the failing tests**

```
create: only the hash is stored; expires 10 minutes after now; a second call replaces the first; linked -> "linked"
round trip: the bot's UseLinkCode SQL (read from the .sql.go file) accepts the web app's code and returns this user
unlink: only this user's; twice is fine
status: the codes table missing -> "unavailable", and the other tabs still load
username: "@kinji_bot" -> "kinji_bot"; missing or odd -> null
```

- [ ] **Step 2:** Run. Expected: FAIL.
- [ ] **Step 3: Implement** the functions above.
- [ ] **Step 4: The tab.** Not linked: [Link Telegram], then [Open Telegram] to `https://t.me/<bot>?start=<code>` in a new tab, "Works once, until 14:32." The page checks again when you come back to it. Linked: "Linked since 6 Dec" and [Unlink], which asks: "The bot will stop answering you and sending review alerts."
- [ ] **Step 5: Check in a browser** with a fake username: both states, a code replaced, coming back after the link appears, no username set.
- [ ] **Step 6:** All checks and build, and rerun the browser checks of the other pages. Expected: pass; no code or token in any log.
- [ ] **Step 7: Commit**

### Task 6: Ship

- [ ] **Step 1:** Final review by one fresh reviewer; fix what it finds. Update the spec with the decisions above.
- [ ] **Step 2: Owner, in this order:**
  1. Run the migration on Neon with `goose up`, before pushing.
  2. Add `TELEGRAM_BOT_USERNAME=<your bot>` to `~/kinji-v2/deploy/.env` on the droplet.
  3. Push. Approve `ci` (the plan should show only Lambda code), then `web`.
- [ ] **Step 3: Owner, on kinji.dev:** make a token, put it in the Shortcut and record a payment, then revoke the old one. Unlink Telegram and link it again. Rename a category and rename it back.
- [ ] **Step 4:** Mark row 31 Done with the date. Commit.

## Changed after the review

- Unlinking also cancels an open link code.
- A category the AI ever picked first can't be deleted, only renamed, and the page says so straight away.
- After a rename, the page names other descriptions that still use the old name.
- The bot redraws an old picker when its category was renamed or deleted.
- A new token can't be lost to Back or a reload without a warning, and a failed copy says so.
- Focus returns to the button pressed after a dialog closes. An expired Telegram link is taken away.

## Not in this slice

- Changing the password or profile, exporting data, applying a merchant's new category to past payments, merging categories, more than one Telegram account.
