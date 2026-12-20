# Web App Foundation (Slice 1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A deployed, logged-in, empty web app on the droplet in place of Kinji. That means the
Better Auth tables, the `app` role, a login page, an authenticated shell with the nav, and CI
that tests, builds and deploys it.

**Architecture:** TanStack Start (Node server) in `/web`. Server functions and Better Auth
talk to Neon as the `app` role. The app ships as a Docker image on GHCR, and the droplet runs it
with `docker compose` behind Caddy. Migrations stay in `db/migrations` (goose).

**Tech Stack:** TanStack Start + React + TypeScript, Mantine, Better Auth (username plugin),
postgres.js (app queries), `pg` Pool (Better Auth), Vitest, Biome, Node 24 LTS, npm, Docker,
Caddy 2, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-12-19-web-app-design.md` (Auth, Look and feel, Schema
changes, Deployment, Build order 1). Also `docs/design.md` milestone 4, row 27.

## Global Constraints

- Single user. Sign-up disabled (`emailAndPassword.disableSignUp: true`). `user_id` always comes from the session, never from the client.
- No TypeScript ORM, no type codegen. Plain SQL via postgres.js, values only as template parameters, with hand-written row types next to each query. Nothing in `/web` alters the schema.
- Never log or return in errors: `DATABASE_URL`, `BETTER_AUTH_SECRET`, passwords, session tokens, cookies, the `Authorization` header.
- Droplet secrets live only in a root-owned mode-600 `.env` on the droplet. They never go in git, the image or CI logs.
- No personal identifiers in the repo: the domain and ACME email come from droplet env (`SITE_ADDRESS`, `ACME_EMAIL`), not committed files.
- Migrations: new files only (next numbers `00010`, `00011`). Roles are created `NOLOGIN`; login is enabled by hand.
- Third-party GitHub Actions are pinned by commit SHA with a version comment, as in `.github/workflows/ci.yml`.
- Droplet is linux/amd64, 512 MB RAM plus 1 GB swap (Kinji's `infra/cloud-init.yaml`). The image is built in CI for `linux/amd64`, never on the droplet.

## Review Focus

1. **Wrong password or unknown username:** the same generic message ("Wrong username or password") either way, so login doesn't reveal which usernames exist. Pinned by `loginErrorMessage` tests (Task 5).
2. **Logged-out visit to a protected page:** redirect to `/login?redirect=<path>`, then back after login. The redirect only accepts same-site paths (no `//evil.com`, no `https://…`). Pinned by `safeRedirect` tests (Task 5).
3. **Sign-up endpoint called directly:** refused. Pinned by an `authOptions` test (Task 4) and a manual `curl` in Task 7.
4. **Neon cold or unreachable:** `/health` still answers 200 (it never touches the DB), and the login page shows the generic error, not a crash. Pinned by the `/health` handler test (Task 5).
5. **Misconfigured droplet env** (missing or `placeholder` secret, short auth secret): startup fails with a message naming the variable, never its value. Pinned by `loadServerEnv` tests (Task 2).

---

## File structure

```
db/migrations/00010_better_auth.sql      session, account, verification
db/migrations/00011_app_role.sql         app role + grants
mise.toml                                + node = "24"
.gitignore                               + web/node_modules, web/.output, web/.env*, …
web/                                     TanStack Start app (scaffolded)
  package.json  biome.json  tsconfig.json  vite.config.ts  vitest.config.ts  Dockerfile  .dockerignore
  src/server/env.ts             loadServerEnv / serverEnv
  src/server/db/client.ts       parseInt8, createSql, sql
  src/server/db/enums.ts        unions mirroring CHECK constraints
  src/server/auth.ts            authOptions, auth (Better Auth)
  src/server/session.ts         requireUserId, getSessionUserId (server fn)
  src/lib/auth-client.ts        Better Auth React client
  src/lib/redirect.ts           safeRedirect
  src/lib/login.ts              loginErrorMessage
  src/theme.ts                  tokens, Mantine theme (Kintarō's bib palette)
  src/components/KinjiMark.tsx  logo: gold bib with 金 + wordmark
  src/routes/…                  login, _authed layout + 4 placeholder pages, api/auth/$, health
  scripts/set-password.ts       CLI (DB side)
  scripts/set-password-lib.ts   validatePassword, normalizeUsername
deploy/compose.yaml   deploy/Caddyfile
.github/workflows/web.yml
CLAUDE.md                                /web commands
docs/design.md                           row 27 Done (after Task 7)
```

---

### Task 1: Migrations (Better Auth tables and the `app` role)

**Files:**
- Create: `db/migrations/00010_better_auth.sql`, `db/migrations/00011_app_role.sql`

**Interfaces:**
- Produces: the tables and grants below, which Tasks 4 and 6 rely on.

- [ ] **Step 1: Write `00010_better_auth.sql`** (goose Up/Down, comments in the style of `00001_init.sql`)

  Better Auth's core schema in snake_case. Every `id uuid PRIMARY KEY DEFAULT uuidv7()`, and every `created_at`/`updated_at timestamptz NOT NULL DEFAULT now()`:
  - `session`: `user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE`, `token text NOT NULL UNIQUE`, `expires_at timestamptz NOT NULL`, `ip_address text`, `user_agent text`. Index on `user_id`.
  - `account`: `user_id` (same FK), `account_id text NOT NULL`, `provider_id text NOT NULL`, `access_token`, `refresh_token`, `id_token text`, `access_token_expires_at`, `refresh_token_expires_at timestamptz`, `scope text`, `password text`, `UNIQUE (provider_id, account_id)`. Index on `user_id`.
  - `verification`: `identifier text NOT NULL`, `value text NOT NULL`, `expires_at timestamptz NOT NULL`. Index on `identifier`.
  - Down drops all three.

- [ ] **Step 2: Write `00011_app_role.sql`**

  `CREATE ROLE app NOLOGIN;` with the same header comment as `00006_enrich_role.sql` (enable by hand with `ALTER ROLE app WITH LOGIN PASSWORD …`). Then `GRANT USAGE ON SCHEMA public`, and exactly these grants from the spec:
  - `users`: SELECT; UPDATE (`name`, `username`, `display_username`, `image`, `email_verified`, `updated_at`)
  - `session`, `account`, `verification`: SELECT, INSERT, UPDATE, DELETE
  - `transactions`: SELECT, INSERT, DELETE; UPDATE (`merchant`, `category`, `amount_cents`, `direction`, `occurred_at`, `notes`, `status`, `reviewed_at`, `updated_at`)
  - `categories`, `merchant_aliases`: SELECT, INSERT, UPDATE, DELETE
  - `api_tokens`: SELECT, INSERT; UPDATE (`revoked_at`)
  - `telegram_links`: SELECT, DELETE
  - Nothing on `capture_events` or `transaction_sources`. `telegram_link_codes` comes in slice 5.
  - Down: `REVOKE ALL` on each table and the schema, then `DROP ROLE app`.

- [ ] **Step 3: Verify against a throwaway Postgres 18**

  ```sh
  docker run -d --rm --name kinji-mig -e POSTGRES_PASSWORD=postgres -p 55432:5432 postgres:18
  until docker exec kinji-mig pg_isready -U postgres; do sleep 1; done
  U=postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable
  goose -dir db/migrations postgres "$U" up
  goose -dir db/migrations postgres "$U" down-to 9 && goose -dir db/migrations postgres "$U" up
  docker exec kinji-mig psql -U postgres -c '\dp session' -c '\dp transactions'
  docker rm -f kinji-mig
  ```
  Expected: `up` reaches version 11, down-to 9 and back up both succeed, and `\dp` shows the `app` grants above.

- [ ] **Step 4: Commit** `db/migrations/00010_better_auth.sql db/migrations/00011_app_role.sql`: "add Better Auth tables and app role". (Not applied to Neon until Task 7.)

---

### Task 2: Scaffold `/web`, env loader, DB client and enums

**Files:**
- Modify: `mise.toml` (add `node = "24"`), `.gitignore` (add `web/node_modules/`, `web/.output/`, `web/dist/`, `web/.env`, `web/.env.*`, `web/.tanstack/`)
- Create: `/web` via the TanStack Start scaffolder (React, TypeScript, npm; no add-ons beyond file-based routing), then add Mantine (`@mantine/core`, `@mantine/hooks`, PostCSS preset as in Mantine's TanStack Start guide), Biome (copy Kinji's `frontend/biome.json`), Vitest, `postgres`
- Create: `web/src/server/env.ts`, `web/src/server/db/client.ts`, `web/src/server/db/enums.ts`
- Test: `web/src/server/env.test.ts`, `web/src/server/db/client.test.ts`

**Interfaces:**
- Produces:
  - `interface ServerEnv { databaseUrl: string; authSecret: string; authUrl: string }`
  - `loadServerEnv(env: Record<string, string | undefined>): ServerEnv`, which reads `DATABASE_URL`, `BETTER_AUTH_SECRET`, `BETTER_AUTH_URL`
  - `serverEnv(): ServerEnv` (memoized over `process.env`)
  - `parseInt8(value: string): number`, `createSql(url: string): postgres.Sql`, `sql` (lazy singleton from `serverEnv().databaseUrl`)
  - `enums.ts`: `DIRECTIONS = ["inflow","outflow"] as const`, `TRANSACTION_STATUSES = ["provisional","confirmed","flagged","needs_review"] as const`, `CATEGORY_TYPES = ["expense","income","credit","transfer"] as const`, `TOKEN_SCOPES = ["ingest"] as const`, plus `type Direction = (typeof DIRECTIONS)[number]` etc. Each has a comment naming its migration (`00005_transactions.sql`, `00001_init.sql`).
  - npm scripts: `dev`, `build`, `start`, `test` (`vitest run`), `typecheck` (`tsc --noEmit`), `check` (`biome check .`)

- [ ] **Step 1: Scaffold and add dependencies.** Commit the scaffold on its own so later diffs stay readable.

- [ ] **Step 2: Write the failing tests**

  ```ts
  // env.test.ts
  const ok = { DATABASE_URL: "postgres://u:p@h/db", BETTER_AUTH_SECRET: "x".repeat(32), BETTER_AUTH_URL: "https://example.test" };
  test("loads valid env", () => expect(loadServerEnv(ok)).toEqual({ databaseUrl: ok.DATABASE_URL, authSecret: ok.BETTER_AUTH_SECRET, authUrl: ok.BETTER_AUTH_URL }));
  test.each(["DATABASE_URL", "BETTER_AUTH_SECRET", "BETTER_AUTH_URL"])("missing %s names it", (k) =>
    expect(() => loadServerEnv({ ...ok, [k]: undefined })).toThrow(k));
  test.each(["DATABASE_URL", "BETTER_AUTH_SECRET"])("placeholder %s rejected", (k) =>
    expect(() => loadServerEnv({ ...ok, [k]: "placeholder" })).toThrow(k));
  test("short secret rejected", () => expect(() => loadServerEnv({ ...ok, BETTER_AUTH_SECRET: "short" })).toThrow("BETTER_AUTH_SECRET"));
  test("errors never contain values", () => {
    const bad = { ...ok, BETTER_AUTH_SECRET: "s3cr3t-but-short" };
    expect(() => loadServerEnv(bad)).toThrow(expect.objectContaining({ message: expect.not.stringContaining("s3cr3t") }));
    const badUrl = { ...ok, DATABASE_URL: "placeholder", BETTER_AUTH_SECRET: "y".repeat(40) };
    expect(() => loadServerEnv(badUrl)).toThrow(expect.objectContaining({ message: expect.not.stringContaining("y".repeat(40)) }));
  });

  // client.test.ts
  test("parses int8", () => { expect(parseInt8("0")).toBe(0); expect(parseInt8("123456")).toBe(123456); expect(parseInt8("-5")).toBe(-5); });
  test("rejects unsafe int8", () => expect(() => parseInt8("9007199254740993")).toThrow());
  ```

- [ ] **Step 3: Run** `npm --prefix web test`. Expected: FAIL (modules missing).

- [ ] **Step 4: Implement**
  - `loadServerEnv`: the secret needs at least 32 characters, and `BETTER_AUTH_URL` must parse as a URL. Messages name the variable only.
  - `parseInt8`: `Number(value)`, throwing unless `Number.isSafeInteger`.
  - `createSql(url)`: `postgres(url, { prepare: false, max: 5, types: { int8: { to: 20, from: [20], parse: parseInt8, serialize: (x: number) => String(x) } } })`. `prepare: false` because the URL is Neon's pooled (PgBouncer) endpoint.
  - `sql`: created on first use, so tests and builds never need env.

- [ ] **Step 5: Run** `npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run check && npm --prefix web run build`. Expected: all pass.

- [ ] **Step 6: Commit** "add web env loader, db client and enums".

---

### Task 3: set-password CLI

**Files:**
- Create: `web/scripts/set-password-lib.ts`, `web/scripts/set-password.ts`
- Test: `web/scripts/set-password-lib.test.ts`
- Modify: `web/package.json` (script `set-password`: runs the TS file with `tsx`, or the built JS in the image; see Task 6)

**Interfaces:**
- Consumes: `createSql`, `serverEnv` (Task 2)
- Produces:
  - `validatePassword(pw: string): string | null`: returns an error message or null. Minimum 12 characters, maximum 128.
  - `normalizeUsername(input: string): { username: string; displayUsername: string }`: trims. `username` is lowercased. Allowed characters are `[a-zA-Z0-9_.]`, 3–30 long. Throws otherwise.
  - `npm run set-password -- --email <email> --username <name>`

- [ ] **Step 1: Write the failing tests**

  ```ts
  test("password too short", () => expect(validatePassword("a".repeat(11))).not.toBeNull());
  test("password ok", () => expect(validatePassword("a".repeat(12))).toBeNull());
  test("password too long", () => expect(validatePassword("a".repeat(129))).not.toBeNull());
  test("username lowercased, display keeps case", () =>
    expect(normalizeUsername("  JunJie ")).toEqual({ username: "junjie", displayUsername: "JunJie" }));
  test.each(["ab", "has space", "x".repeat(31), "semi;colon"])("rejects %j", (u) => expect(() => normalizeUsername(u)).toThrow());
  ```

- [ ] **Step 2: Run** `npm --prefix web test`. Expected: FAIL.

- [ ] **Step 3: Implement the lib, then the CLI.** The CLI:
  1. Parses `--email` and `--username`.
  2. Prompts for the password twice with no echo (`node:readline` and muted output). The password is never accepted as an argument or env var.
  3. Validates the password.
  4. Hashes it with Better Auth's own `hashPassword` (`better-auth/crypto`), so login can verify it.
  5. In one transaction:
     - Finds the user by email. If there isn't exactly one, it exits with "user not found".
     - Sets `username`/`display_username` where `username IS NULL`. If the user already has a different username, it exits with a message.
     - Upserts the `account` row (`provider_id = 'credential'`, `account_id = user id`, `password = hash`). Since `(provider_id, account_id)` is unique, a second run changes the password.
  6. Prints "Password set for <username>". It never prints the email, the hash or the password.

  If the installed Better Auth's credential-account convention differs (check its docs for `provider_id`/`account_id`), follow the docs and note it in the commit.

- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run typecheck`. Expected: PASS.

- [ ] **Step 5: Commit** "add set-password CLI".

---

### Task 4: Better Auth server config and session helper

**Files:**
- Create: `web/src/server/auth.ts`, `web/src/server/session.ts`, `web/src/lib/auth-client.ts`, the Better Auth route at `web/src/routes/api/auth/$.ts`
- Test: `web/src/server/auth.test.ts`, `web/src/server/session.test.ts`

**Interfaces:**
- Consumes: `serverEnv` (Task 2)
- Produces:
  - `authOptions: BetterAuthOptions`, a plain exported object
  - `auth = betterAuth(authOptions)`, created lazily if `serverEnv()` would otherwise run at import
  - `class UnauthorizedError extends Error`
  - `requireUserId(getSession: () => Promise<{ user: { id: string } } | null>): Promise<string>`
  - `getSessionUserId`: a `createServerFn` (GET) returning `string | null` from `auth.api.getSession({ headers })`
  - `authClient`: `createAuthClient({ plugins: [usernameClient()] })`

- [ ] **Step 1: Write the failing tests**

  ```ts
  // auth.test.ts (authOptions must be importable without env: database built lazily, or this test stubs env)
  test("sign-up disabled", () => expect(authOptions.emailAndPassword?.disableSignUp).toBe(true));
  test("maps users table", () => {
    expect(authOptions.user?.modelName).toBe("users");
    expect(authOptions.user?.fields).toMatchObject({ emailVerified: "email_verified", createdAt: "created_at", updatedAt: "updated_at" });
  });
  test("DB generates ids", () => expect(authOptions.advanced?.database?.generateId).toBe(false));

  // session.test.ts
  test("returns user id", async () => expect(await requireUserId(async () => ({ user: { id: "u1" } }))).toBe("u1"));
  test("no session throws UnauthorizedError", async () => await expect(requireUserId(async () => null)).rejects.toBeInstanceOf(UnauthorizedError));
  ```

- [ ] **Step 2: Run** `npm --prefix web test`. Expected: FAIL.

- [ ] **Step 3: Implement `authOptions`:**
  - `database: new Pool({ connectionString: serverEnv().databaseUrl, max: 3 })`
  - `secret`, `baseURL` from env
  - `emailAndPassword: { enabled: true, disableSignUp: true, minPasswordLength: 12 }`
  - `plugins: [username(), tanstackStartCookies()]`, with `tanstackStartCookies` last. The username plugin's `schema.user.fields` maps `displayUsername: "display_username"`.
  - `user: { modelName: "users", fields: { emailVerified: "email_verified", createdAt: "created_at", updatedAt: "updated_at" } }`
  - `session`, `account`, `verification`: `fields` mapping every camelCase column in Task 1 to its snake_case name
  - `advanced: { database: { generateId: false } }`
  - Rate limiting left at Better Auth's default (on in production)
  - Mount the handler for GET and POST at `/api/auth/$` with the installed TanStack Start's server-route API, as Better Auth's "TanStack Start" integration page shows.

- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run typecheck`. Expected: PASS.

- [ ] **Step 5: Commit** "add Better Auth config and session helper".

---

### Task 5: Theme, login page, authenticated shell and `/health`

**Files:**
- Create: `web/src/theme.ts`, `web/src/components/KinjiMark.tsx`, `web/src/lib/redirect.ts`, `web/src/lib/login.ts`, routes `login.tsx`, `_authed.tsx` (layout: guard plus Mantine `AppShell` with navbar), `_authed/index.tsx`, `_authed/transactions.tsx`, `_authed/review.tsx`, `_authed/settings.tsx`, and a `health` server route
- Modify: `web/src/routes/__root.tsx` (MantineProvider with `theme`, Mantine CSS, font imports), `web/package.json` (`@fontsource/schibsted-grotesk`, `@fontsource/noto-serif-jp`)
- Test: `web/src/theme.test.ts`, `web/src/lib/redirect.test.ts`, `web/src/lib/login.test.ts`, `web/src/routes/health.test.ts`

**Interfaces:**
- Consumes: `getSessionUserId`, `authClient` (Task 4)
- Produces:
  - `tokens`: a const object with the spec's Look and feel hexes: `indigo #1B2340`, `ink2 #565E78`, `ink3 #8E94A8`, `gold #E6B422`, `goldText #7A5B00`, `goldSoft #FBF1CF`, `beni #D7003A`, `beniSoft #FBE3E8`, `tokiwa #2E7D5B`, `tokiwaSoft #E0F0E8`, `mist #F3F4F7`, `panel #FFFFFF`, `rule #E7E9F0`, `barMuted #CBD1E4`, `navText #C9CFE3`
  - `theme = createTheme({...})`: custom 10-shade colours `kin` (shade 5 = `tokens.gold`), `tetsukon` (shade 9 = `tokens.indigo`), `beni` (shade 6 = `tokens.beni`), `tokiwa` (shade 6 = `tokens.tokiwa`); `primaryColor: "kin"`; `fontFamily` Schibsted Grotesk; `defaultRadius: "md"` (12 px cards)
  - `<KinjiMark />`: the bib badge (CSS `clip-path: polygon(0 0,100% 0,100% 62%,50% 100%,0 62%)`, gold, 金 in indigo, Noto Serif JP 800) plus the wordmark "kinji"
  - `safeRedirect(target: string | undefined): string`
  - `loginErrorMessage(error: unknown): string`
  - `healthResponse(): Response` (used by the health route)

- [ ] **Step 1: Write the failing tests**

  ```ts
  // redirect.test.ts
  test.each([["/transactions", "/transactions"], ["/review?x=1", "/review?x=1"], [undefined, "/"], ["", "/"],
             ["//evil.com", "/"], ["https://evil.com", "/"], ["/\\evil.com", "/"], ["javascript:alert(1)", "/"], ["/login", "/"]])
    ("safeRedirect(%j) = %j", (input, want) => expect(safeRedirect(input)).toBe(want));

  // login.test.ts
  test.each([{ code: "INVALID_USERNAME_OR_PASSWORD" }, { code: "USER_NOT_FOUND" }, new Error("boom"), undefined])
    ("generic message for %j", (e) => expect(loginErrorMessage(e)).toBe("Wrong username or password"));
  test("rate limited", () => expect(loginErrorMessage({ status: 429 })).toBe("Too many attempts. Try again in a minute."));

  // theme.test.ts
  test("tokens match the spec", () => expect(tokens).toMatchObject({ indigo: "#1B2340", gold: "#E6B422", beni: "#D7003A", tokiwa: "#2E7D5B", mist: "#F3F4F7" }));
  test("custom colours have 10 shades and pin the spec hexes", () => {
    for (const c of ["kin", "tetsukon", "beni", "tokiwa"]) expect(theme.colors?.[c]).toHaveLength(10);
    expect(theme.colors?.kin?.[5]).toBe("#E6B422");
    expect(theme.colors?.tetsukon?.[9]).toBe("#1B2340");
    expect(theme.primaryColor).toBe("kin");
  });

  // health.test.ts
  test("health is 200 ok without DB", async () => {
    const r = healthResponse();
    expect(r.status).toBe(200);
    expect(await r.text()).toBe("ok");
  });
  ```

- [ ] **Step 2: Run** `npm --prefix web test`. Expected: FAIL.

- [ ] **Step 3: Implement**
  - **`_authed` layout `beforeLoad`:** calls `getSessionUserId()`. If it returns null, it throws a redirect to `/login?redirect=<current path + search>`.
  - **`login.tsx`:**
    - Mantine form with Username and Password.
    - Submits with `authClient.signIn.username`.
    - On error, shows `loginErrorMessage(error)`.
    - On success, navigates to `safeRedirect(search.redirect)`.
    - A visitor who is already logged in goes straight to `/`.
  - **Shell look (spec, Look and feel):** Mantine `AppShell` with a 208 px navbar in `tokens.indigo`, `<KinjiMark />` at the top, page background `tokens.mist`. Active link: gold background with indigo text; inactive links in `tokens.navText`. Below 960 px the navbar collapses behind a burger.
  - **Login page look:** centred white card on mist, `<KinjiMark />` above the form. Primary button gold with indigo text (gold text on white fails contrast). The error is shown in beni.
  - **Navbar:**
    - Links: Dashboard `/`, Transactions, Review, Settings.
    - The display name from the session.
    - [Log out] calls `authClient.signOut()`, then navigates to `/login`.
  - **Placeholder pages:** a title plus "Coming soon".
  - **`/health`:** `healthResponse()` only, with no DB import.
  - **Logging:** no `console.log` of form values or errors that might carry them.

- [ ] **Step 4: Run** `npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run check`. Expected: PASS.

- [ ] **Step 5: Manual check locally** against a Neon **branch**, not the main branch:
  1. Run Task 1's migrations on the branch, enable `app` login there, and put its pooled URL plus a generated secret in `web/.env` (gitignored).
  2. Run `npm run set-password`, then `npm run dev`.
  3. Check that:
     - wrong password shows the generic message
     - correct login lands on `/`
     - `/transactions` while logged out redirects and then returns after login
     - logout works

- [ ] **Step 6: Commit** "add login, authenticated shell and health route".

---

### Task 6: Docker image, compose, Caddy, CI and CLAUDE.md

**Files:**
- Create: `web/Dockerfile`, `web/.dockerignore`, `deploy/compose.yaml`, `deploy/Caddyfile`, `.github/workflows/web.yml`
- Modify: `CLAUDE.md` (fill "Still to be filled in: … for `/web`"; add `web.yml` to the CI description), `.github/workflows/ci.yml` (no change unless `db/**` should also trigger `web.yml`; leave it)

**Interfaces:**
- Produces: image `ghcr.io/kjj1998/kinji-v2-web:<git sha>` and `:latest`; compose services `web` and `caddy`.

- [ ] **Step 1: Write `web/Dockerfile`**
  - Multi-stage `node:24-alpine`: `npm ci`, `npm run build`, then a runtime stage with production deps and `.output` only.
  - Runs as the `node` user and exposes 3000. `CMD` starts the built server.
  - The set-password script is runnable in the image (`docker compose run --rm web npm run set-password -- …`). Either compile it into the build or include `tsx`; pick whichever keeps the runtime image smaller.
  - No secrets as `ARG`/`ENV`.

- [ ] **Step 2: Write `deploy/compose.yaml`**
  - **`web`:** image `ghcr.io/kjj1998/kinji-v2-web:latest`, `restart: unless-stopped`, `env_file: .env`. Healthcheck: `wget -qO- http://localhost:3000/health`. Memory limit `256m`.
  - **`caddy`:** `caddy:2`, ports 80 and 443, mounts `./Caddyfile`, volumes `caddy_data` and `caddy_config`. Env `SITE_ADDRESS`, `ACME_EMAIL` from `.env`.

- [ ] **Step 3: Write `deploy/Caddyfile`**

  ```
  { email {$ACME_EMAIL} }
  {$SITE_ADDRESS:localhost} {
    encode zstd gzip
    reverse_proxy web:3000
  }
  ```

- [ ] **Step 4: Verify locally**
  ```sh
  docker build --platform linux/amd64 -t kinji-v2-web:test web
  ```
  Then run it with the Task 5 `.env` and `curl localhost:3000/health`. Expected: `ok`.

- [ ] **Step 5: Write `.github/workflows/web.yml`**
  - **Triggers:** push to `main` on paths `web/**`, `deploy/**`, `.github/workflows/web.yml`, plus `workflow_dispatch`. Top-level `permissions: contents: read`.
  - **`test` job:** checkout, mise (node), `npm ci`, `check`, `typecheck`, `test`, `build`. All in `web/`.
  - **`image` job** (`needs: test`, `permissions: packages: write`):
    - log in to GHCR with `GITHUB_TOKEN`
    - build-push for `linux/amd64`, tagged with the sha and `latest`, using the GHA cache
  - **`deploy` job** (`needs: image`, `environment: production`):
    - SSH to the droplet with secrets `SSH_HOST`, `SSH_USER`, `SSH_KEY`, Kinji's pattern, with the action pinned by SHA
    - on the droplet: `cd ~/kinji-v2 && git pull --ff-only && cd deploy && docker compose pull web && docker compose up -d && docker image prune -f`
  - Never echo env or secrets.

- [ ] **Step 6: Update CLAUDE.md**, replacing "Still to be filled in" with a `/web` section:
  - `npm --prefix web ci | test | typecheck | check | build | dev`
  - local `.env` is gitignored, and uses a Neon branch, never main
  - `set-password` on the droplet: `cd ~/kinji-v2/deploy && docker compose run --rm web npm run set-password -- --email … --username …`
  - the deploy path (push to main → `web.yml`)
  - droplet secrets in `~/kinji-v2/deploy/.env`, mode 600, keys `DATABASE_URL`, `BETTER_AUTH_SECRET`, `BETTER_AUTH_URL`, `SITE_ADDRESS`, `ACME_EMAIL`
  - the "keeping hand-written types honest" rules from the spec (explicit columns, copy nullability, nullable or defaulted new columns, update `enums.ts` when a CHECK changes)

- [ ] **Step 7: Commit** "add web Docker image, droplet compose and deploy workflow".

---

### Task 7: Cutover (the owner runs this; Claude guides)

Manual and outward-facing. Each step is confirmed with the owner before it runs.

- [ ] **Step 1: Migrate Neon.** Follow CLAUDE.md's goose commands over the direct URL as the owner role: `status`, then `up` (expect 00010 and 00011).
- [ ] **Step 2: Enable `app`.** Run `ALTER ROLE app WITH LOGIN PASSWORD '<generated>'` in the Neon SQL editor, then copy the **pooled** URL for `app`.
- [ ] **Step 3: GitHub.** Create the `production` environment with secrets `SSH_HOST`, `SSH_USER`, `SSH_KEY` (Kinji's values or a new deploy key).
- [ ] **Step 4: Prepare the droplet.**
  - `git clone https://github.com/kjj1998/kinji-v2 ~/kinji-v2`
  - create `~/kinji-v2/deploy/.env` (mode 600) with the five keys. `BETTER_AUTH_URL=https://<domain>`, and the secret comes from `openssl rand -base64 48`.
- [ ] **Step 5: First deploy.** Push to `main` (or `workflow_dispatch`) and let `web.yml` build the image. If the droplet can't pull, make the GHCR package `kinji-v2-web` public. It holds no secrets.
- [ ] **Step 6: Switch over.**
  - `cd ~/kinji && docker compose down`. Kinji's volumes and R2 backup stay.
  - `cd ~/kinji-v2/deploy && docker compose up -d`.
- [ ] **Step 7: Set the password.** `docker compose run --rm web npm run set-password -- --email <email> --username <name>`.
- [ ] **Step 8: Check.**
  - `https://<domain>/health` returns `ok`
  - wrong password shows the generic message
  - login works, the nav renders, logout works
  - this returns an error, not a new user: `curl -X POST https://<domain>/api/auth/sign-up/email -H 'content-type: application/json' -d '{"email":"a@b.c","password":"xxxxxxxxxxxx","name":"x"}'`
- [ ] **Step 9: Mark it Done.** Mark design.md row 27 **Done <date>** with a one-line note (owner commits).
