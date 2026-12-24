# Web app design

Date: 2026-12-19. Status: draft for approval.

## Intent

A web app for one person (the owner) that is both a **dashboard** for looking at spending and an
**admin portal** for running kinji-v2. Today, admin work happens through `mint-token`, hand-run
SQL (`db/data/categories.sql`) and the AWS console, and there is nowhere to see spending at a
glance or fix a transaction beyond its category. The dashboard ports Kinji's Overview page, which
the owner already likes, onto v2's Postgres data.

Capture does not depend on the web app (design.md: the Shortcut posts to the ingest Lambda), so
the droplet being down never loses a payment.

## Goals

1. **Dashboard:** Kinji's Overview reworked (headline sentence, stat cards, card grid, day
   strips), by SGT month.
2. **Transactions:** a filterable table of every transaction, with editing of every user-facing
   field, delete, and manual add.
3. **Review:** a full review inbox on the web, alongside the Telegram bot.
4. **Settings:** ingest tokens, Telegram linking, merchant aliases and categories.
5. **Login:** username and password.

## Non-goals (this version)

- More than one user. Every page is scoped to the logged-in user; there are no roles and no
  admin-only pages. An admin role is a separate change if someone else ever signs up.
- Public sign-up. Sign-up is disabled (see Auth).
- Split / "my share of a shared bill". Dropped: repayments already arrive as inflows in the
  original category (CLAUDE.md), so a share column would double-count in totals.
- Statement upload, Kinji's Monthly Summary card (it came from statements), split and merge of
  transactions, CSV export, capture health, viewing raw capture payloads, PWA, social login,
  budgets, eval dashboards. All stay in design.md as later work.
- Currencies other than SGD in the dashboard and in manual add.

## Anti-goals

- The web app must not become part of the capture path.
- No TypeScript ORM, and nothing in `/web` owns or alters the schema. Migrations stay in
  `db/migrations` (goose).
- No secret (DB URL, auth secret, ingest token, link code) in logs, errors, git, or the client
  bundle. No message or SMS text in logs.
- No behaviour that disagrees with the bot: the same transaction approved, recategorized or
  remembered from either place ends up in the same state.

## Constraints

- **Stack (design.md, Decided/Proposed):** TanStack Start (TypeScript, React), Mantine, on the
  existing DigitalOcean droplet behind Caddy. Better Auth for auth. Biome for lint and format,
  as in Kinji. AG Grid Community for the transactions table, as in Kinji, themed with the
  palette in Look and feel.
- **Database:** Neon Postgres, pooled connection string, a new `app` role with the minimum
  grants below (CLAUDE.md: one role per component).
- **Money:** integer cents. Amounts typed in dollars are parsed as strings into cents, never
  through floats.
- **Time:** stored UTC, shown and entered in SGT (+08:00). A "month" is an SGT calendar month,
  as a half-open UTC range, the same as the bot.
- **Free-tier cost:** nothing new that costs money at rest. The droplet already exists.

## Approaches considered (data access)

| Approach | Outcome |
|---|---|
| Server functions + Kysely (types from `kysely-codegen`) | Rejected: types need a live DB or a throwaway Postgres in a script. |
| Server functions + Drizzle (introspect only) | Rejected: a second copy of the schema in TS, `drizzle-kit push` one command from altering Neon, and the dashboard's aggregates would be raw `sql` anyway. |
| A Go API Lambda that the web app calls | Rejected: a second hop and cold start per page, its own auth handshake, two backends for one screen. |
| sqlc with a TypeScript plugin | Rejected: the plugin is maintained only by forks; static queries fit the filterable grid poorly. |
| Generated row types (Kanel, pgtyped) over plain SQL | Rejected by the owner: the codegen pipeline (throwaway Postgres, CI diff check) is more machinery than the app needs. |
| **Plain SQL with postgres.js and hand-written row types** | **Chosen.** Same as Kinji's approach (hand-written types), minus the BFF layer. |

### How the chosen approach works

- TanStack Start **server functions** run on the droplet and query Neon directly with
  `postgres` (postgres.js) tagged templates. Values are always parameters, never concatenated.
  Optional filters are nested `sql` fragments.
- Each query has a **hand-written row type next to it**, in the same file. The type mirrors
  the migration: nullable columns are `T | null`. Server functions carry their types into React,
  so there is no second, client-side copy.
- CHECK-constraint values (`direction`, `status`, category `type`) live as TS unions in one file,
  `web/src/server/db/enums.ts`, with a comment naming the migration each mirrors.
- `int8` values (`amount_cents`, `count(*)`) are parsed to `number` by a postgres.js type
  setting. Cents stay below 2^53.
- Rules for keeping types honest (go into CLAUDE.md with `/web`): list columns explicitly (no
  `SELECT *`); copy nullability from the migration; new columns are nullable or have a default;
  when a CHECK changes, update `enums.ts`.

## Auth (Better Auth)

- Username and password (Better Auth's email/password plus `username` plugin). `users` already
  matches its user model (`00001_init.sql`), mapped to snake_case in the auth config.
- A new migration adds Better Auth's `session`, `account` and `verification` tables, written by
  hand from Better Auth's documented schema (snake_case), not generated by its CLI.
- **Sign-up disabled** (`disableSignUp`). The owner's `users` row already exists (created by
  `mint-token`); a one-off script, `web/scripts/set-password.ts`, creates its `account` row with
  a Better Auth password hash and sets `username`/`display_username` if they are NULL (the
  `username` plugin logs in by that column). Run by hand on the droplet or locally; the password is read from
  a prompt, never an argument.
- Better Auth uses the same `pg` connection settings as the app (`app` role).
- Every server function reads the session first and takes `user_id` from it, never from the
  client. No session means an auth error and a redirect to `/login`.

## Pages

```
/login
/                 Dashboard
/transactions     Table, edit drawer, add, delete
/review           Inbox
/settings         Tokens · Telegram · Aliases · Categories (tabs)
```

### Dashboard (`/`)

The "hybrid" layout chosen from mockups on 2026-12-20: a headline sentence, then Kinji's stat
cards and card grid, plus a week of day strips. Colours and type are in Look and feel below.

```
You've spent $1,272.40 in December, across 96 payments.          [ December 2026 ▾ ]
$558 less than by 20 November. Income so far is $5,200.00.
┌ Total income ┐┌ Total spent ↓30% ┐┌ Net savings ↑18% ┐┌ Savings rate ┐   (one-line note under each)
[● 3 payments need a category. They aren't in the totals above yet.   Review them ]  (only when > 0)
┌ Spending by category (top 5)   ┐  ┌ Biggest changes vs November (top 3) ┐
┌ Monthly trend (6 months)       ┐  ┌ Top merchants (top 5)               ┐
┌ This week (day strips)         ┐  ┌ Recent payments (5)                 ┐
```

Definitions, all for the selected SGT month, SGD only:

- **Comparison period:** for the current month, "last month" means the same days of the previous
  month (1–20 Nov when today is 20 Dec, clamped to the previous month's length), so a partial
  month is never compared with a whole one. For a past month, it is the whole previous month.
  This applies to the headline, the stat badges and Biggest changes.
- **Headline:** "You've spent <Total spent> in <Month>, across <n> payments." (n = expense-type
  transactions in the month). The line under it gives the comparison ("$558 less than by 20
  November" / "more than") and the month's income.
- **Total spent:** expense-type categories, outflows minus inflows. The same rule as the bot's
  `SpendingTotal` (`review.sql`). Badge: % change against the comparison period; down is good.
- **Total income:** income-type categories, inflows minus outflows. No badge.
- **Net savings:** income plus credit (net inflows) minus Total spent. Transfers are excluded
  everywhere (category type rule in design.md section 4). Badge: % change against the comparison
  period; up is good.
- **Savings rate:** Net savings / Total income; shown as "–" when income is 0.
- **Notes under the stat cards** say what each is compared with or how it is worked out (e.g.
  "vs 1–20 Nov", "Income + credit − spent").
- **Uncategorized** transactions (category NULL, normally `needs_review`) count in no total. The
  review banner shows how many exist in the month and links to `/review`.
- **Spending by category:** the top 5 expense categories by net spend, as bars; the largest in
  the accent colour, the rest muted.
- **Monthly trend:** Total spent for the selected month and the 5 before it, each a whole month,
  with its amount above the bar. The selected month is in the accent colour, hatched and labelled
  "so far" while it is still in progress.
- **This week:** the last 7 SGT days of the selected month (ending today for the current month).
  One row per day: a 24-hour ruler with a mark for each payment at its SGT time of day, height
  growing with the square root of the amount, and the day's total of outflows (transfers left
  out) on the right. Marks for `needs_review` payments use the attention colour; inflows are
  muted. Replaces Kinji's "Daily Trend" by weekday.
- **Biggest changes:** per expense category, selected month minus the comparison period; top 3
  by absolute change; each row shows both amounts ("$264.90, up from $168.70"); "Nothing last
  month" when the comparison was 0.
- **Top merchants:** top 5 merchants by net expense spend, ranked; rows with no merchant are
  left out.
- **Recent payments:** the 5 newest transactions in the month, any category, with SGT day and
  time ("Today 10:42"). Uncategorized ones carry a "Needs category" tag.
- **Month picker:** every month that has transactions, plus the current month, newest first.

### Transactions (`/transactions`)

- AG Grid, as in Kinji: columns date (SGT), merchant, category, amount (`+` and green for
  inflows), status, notes. Filters: month (default current), category, merchant text. Sorted
  newest first. Read-only cells; clicking a row opens the **edit drawer**.
  Below 960 px, each row is merchant over category and date, plus the amount.
- **Edit drawer** (Mantine Drawer), shared with `/review`. Fields: merchant, category (any),
  amount (dollars), direction, date and time (SGT), notes. Read-only: `merchant_raw`, card,
  currency, status, `llm_category`.
- **Save** needs a category and an amount above 0 (a row saved without a category would leave the
  inbox and count in no total). It writes the changed fields, sets `reviewed_at = now()` and `updated_at = now()`, and
  moves `needs_review` to `provisional` (any other status is unchanged). This matches the bot's
  `CorrectCategory`.
- **Remember checkbox**, shown when merchant or category changed: upserts `merchant_aliases`
  (`raw_name` = normalized `merchant_raw`, the new merchant and category, `origin = 'user'`),
  exactly like the bot's `RememberMerchant`. Hidden when `merchant_raw` is NULL, the normalized
  name starts with `GRAB*`, or the category is empty, the same conditions as the bot
  (`review.go`). Normalization mirrors `merchant.NormalizeRawName`: trim, collapse whitespace,
  uppercase.
- **Optimistic concurrency:** the drawer keeps the `updated_at` it loaded, and the UPDATE
  includes `AND updated_at = <loaded>`. If no row matches, the drawer says the transaction
  changed elsewhere (e.g. in Telegram) and reloads it.
- **Delete:** a confirm dialog, then a hard `DELETE`. Its `transaction_sources` rows go with it
  (FK cascade); capture events stay. This also loses the row's `llm_category` label.
- **Add:** the same drawer, empty. Inserts with `status = 'confirmed'`, `currency = 'SGD'`,
  `merchant_raw`, `card` and `confidence` NULL. No capture event and no source link. The drawer
  makes the id, so a retry never adds a second row: it updates the first one, unless that was
  edited elsewhere meanwhile.

### Review (`/review`)

- Lists `needs_review` transactions, oldest first (the same set and order as the bot's
  `/review`).
- Each item: one main button, a category picker (with the remember checkbox), [Edit] (opens the
  drawer, keeping a category picked on the card), [Delete]. The main button is [Approve] until
  another category is picked, then [Save as <category>], which changes only the category.
- Approve only acts while the row is still `needs_review`, like the bot's `ApproveTransaction`.
  Unlike the bot's, it needs a category (without one the payment would count in no total) and an
  amount (enrich stores 0 when it couldn't read one).
- Acting on an item already handled elsewhere changes nothing, says "Already reviewed" with the
  category it was saved under, and drops it from the list.
- For half a second after a card leaves, clicks on the other main buttons are ignored: the next
  card moves up, and a double click would approve it unseen.
- The sidebar shows how many are waiting. If that can't be loaded, it shows no number.

Both pages: Back, reload or closing the tab with unsaved edits in the drawer asks first. If a
refresh fails, the page stays as it was, with a message and [Try again]. Logging in again returns to
the page and filters you were on.

### Settings (`/settings`)

- **Ingest tokens:** list (name, created, last used, revoked); create; revoke. Created tokens use
  the format from design.md row 6: `kji_` + base64url (no padding) of 32 random bytes;
  `token_hash` = SHA-256 of the full string. Shown once in a copy box, never stored or logged.
  A test pins the TS hash to the value `mint-token` produces for the same input.
- **Telegram:** shows whether this user is linked. [Link Telegram] creates a single-use code
  valid for 10 minutes and shows `t.me/<bot>?start=<code>`. [Unlink] deletes the
  `telegram_links` row and any open code. Needs a new table and a bot change (below).
- **Merchant aliases:** list, filter, edit merchant and category (sets `origin = 'user'`),
  delete. Changes affect new payments only.
- **Categories:** list with name, type, description; add; edit description and type; rename
  (follows through by `ON UPDATE CASCADE`); delete (refused by the FK while in use, shown as a
  message). Names are capped at 23 bytes, the bot's `callback_data` limit. A note on the page
  says descriptions are what the enrich LLM reads, and type changes recount history. Once this
  ships, `db/data/categories.sql` retires (design.md section 4). Food, Credit and Transfer keep
  their name and type, because enrich's prompt names them. A category the LLM ever picked first
  can't be deleted, only renamed (`transactions.llm_category` keeps that record).

## Look and feel (Decided 2026-12-20)

Chosen from mockups: the hybrid dashboard layout above with the **Kintarō's bib** palette. The
name kinji (金時) carries the idea that time is money and money is time; the palette draws on
Kintoki (Kintarō), the golden boy of folklore, and his red bib marked 金.

- **Palette** (one Mantine theme; these values are the source of truth):

  | Token | Hex | Use |
  |---|---|---|
  | Tetsukon indigo | `#1B2340` | navbar background, primary text |
  | Ink 2 / Ink 3 | `#565E78` / `#8E94A8` | secondary and tertiary text |
  | Kin-iro gold | `#E6B422` | the accent: spending bars, the active nav item, the selected month, the logo |
  | Gold text | `#7A5B00` | gold-family text on light backgrounds (raw gold fails contrast as text) |
  | Gold soft | `#FBF1CF` | rank badges, gold tints |
  | Beni red | `#D7003A` (soft `#FBE3E8`) | needs attention: review markers and counts, spending that went up |
  | Tokiwa green | `#2E7D5B` (soft `#E0F0E8`) | good: savings up, spending down, money coming in |
  | Mist | `#F3F4F7` | page background |
  | Panel | `#FFFFFF` | cards |
  | Rule | `#E7E9F0` | dividers |
  | Muted bars | `#CBD1E4` | non-highlighted bars, inflow marks |
  | Nav text | `#C9CFE3` | inactive nav items on indigo |

  Red never decorates; it always means "look at this". Good and bad never rely on gold alone.
- **Logo:** a bib-shaped badge (square top, pointed bottom) in gold with 金 in indigo, set in
  Noto Serif JP, followed by the wordmark "kinji". No red in the logo; no tagline.
- **Type:** Schibsted Grotesk for everything (400, 500, 700, 800), tabular figures for amounts;
  Noto Serif JP only for the 金 in the logo. Both self-hosted (`@fontsource`), so pages make no
  requests to Google.
- **Layout:** a 208 px indigo sidebar (Dashboard, Transactions, Review with a red count,
  Settings) on desktop; it collapses to a burger menu below 960 px, where stat cards go two
  across and the grid goes one column. Cards are white, 12 px radius, no shadow, on the mist
  background.
- **Voice:** sentence case, plain verbs ("Review them", "Save changes"), errors say what
  happened and what to do.
- Mockups (not committed): `.superpowers/brainstorm/…/content/palettes-v3.html`.

## Schema changes (new migrations)

1. **Better Auth tables:** `session`, `account`, `verification` (snake_case, FKs to `users`).
2. **`app` role** (NOLOGIN, like the others) with:
   - `users`: SELECT; UPDATE on profile columns Better Auth writes (`name`, `username`,
     `display_username`, `image`, `email_verified`, `updated_at`).
   - `session`, `account`, `verification`: SELECT, INSERT, UPDATE, DELETE.
   - `transactions`: SELECT, INSERT, DELETE; UPDATE on `merchant`, `category`, `amount_cents`,
     `direction`, `occurred_at`, `notes`, `status`, `reviewed_at`, `updated_at`.
   - `transaction_sources`: none (deletes cascade under the table owner's rights).
   - `categories`: SELECT, INSERT, UPDATE, DELETE.
   - `merchant_aliases`: SELECT, INSERT, UPDATE, DELETE.
   - `api_tokens`: SELECT, INSERT; UPDATE on `revoked_at`.
   - `telegram_links`: SELECT, DELETE.
   - `telegram_link_codes`: SELECT, INSERT, DELETE.
3. **`telegram_link_codes`:** `code_hash bytea PRIMARY KEY` (SHA-256 of the code), `user_id`
   (FK, cascade), `expires_at`, `created_at`. The plaintext code exists only in the link shown
   once. `review_bot` gets SELECT and DELETE on it and INSERT on `telegram_links`.

## Bot change (Go, slice 5 only)

`/start <code>` in the bot: hash the code, look it up unexpired, insert `telegram_links`
(sender's Telegram id ↔ `user_id`), delete the code, reply "Linked". In one transaction. Unknown
or expired codes get a generic reply; the code is never logged. Until then `mint-token
link-telegram` keeps working.

## Deployment

- **Replaces Kinji** on the droplet (owner, 2026-12-20): v2 takes over Kinji's domain and
  Caddy site; Kinji's BFF, static frontend and Litestream services are removed from the
  droplet's compose. Kinji's repo and its R2 backup are left as they are.
- `/web` builds to a Node server in a Docker image, built and pushed to GHCR by GitHub Actions,
  pulled on the droplet by `docker compose`, behind Caddy (Kinji's pattern).
- Droplet secrets (`DATABASE_URL` for `app`, pooled; `BETTER_AUTH_SECRET`) live in a
  root-owned `.env` with mode 600 on the droplet, set by hand, never in git, the image, or CI
  logs (owner, 2026-12-20). SSM was rejected here: the droplet has no AWS identity, so it would
  need an IAM user's long-lived access keys on disk, which only moves the secret and adds an AWS
  dependency at startup. SSM stays the rule for AWS components.
- CLAUDE.md gains the `/web` build, test, migrate and deploy commands.

## Testing

- Vitest for pure logic: SGT month ranges, dollar-string to cents parsing, raw-name
  normalization (same cases as the Go tests), token format and hash (a fixed vector shared with
  Go), dashboard calculations (percent change, savings rate with zero income, "New" changes).
- Server functions: tests with a fake `sql` where the logic matters (session check, `user_id`
  scoping, concurrency mismatch, already-reviewed). Real-SQL tests are the slice plan's call.
- Manual check on the droplet for each slice before it is marked Done.

## Build order (one plan per slice, each shippable)

1. **Foundation:** scaffold `/web` (TanStack Start, Mantine, Biome), the Better Auth and `app`
   role migrations, `set-password`, login and logout, an empty authenticated shell with the nav,
   Docker image, CI, droplet and Caddy, CLAUDE.md commands.
2. **Transactions:** the grid, filters, edit drawer (with remember and concurrency check),
   delete, add.
3. **Review:** the inbox, reusing the drawer.
4. **Dashboard:** the Overview port.
5. **Settings:** tokens, aliases, categories, Telegram linking (with the codes table and the bot
   change).

## Left to the builder

Component structure, file layout under `/web` beyond the paths named here, query wording,
TanStack Query vs route loaders for fetching, grid column widths, exact copy for messages,
Docker and compose details, which Better Auth version, and how the session cookie is configured
(secure, HttpOnly, SameSite=Lax at minimum).

## Kinji's history

Not imported directly (owner, 2026-12-20). Past transactions come back later through the bank
statement reading feature (design.md, later work). Until then the dashboard's trends start when
v2 capture began.
