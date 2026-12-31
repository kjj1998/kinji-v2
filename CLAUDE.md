# CLAUDE.md

Personal expenses tracker that records each payment as it happens, starting with Apple Pay.
It is a full rework of https://github.com/kjj1998/kinji (React SPA + Go BFF + SQLite), and
doubles as an AI engineering portfolio project.

Read `docs/design.md` before making architectural changes. It records what was decided,
why, what was rejected, and what is still open. Update it when a decision changes.

## Stack

- **Web app:** TanStack Start (TypeScript, React, Mantine), runs on a DigitalOcean droplet behind Caddy.
  Owns auth, API token issuance, dashboard, and the review inbox. Not in the capture path.
  Also serves the iPhone app's JSON API (`/api/v1`, `web/src/server/api.ts`), which reads only the
  `Authorization` header. Within `v1`, only add fields: installed apps can be older than the server.
- **iPhone app:** Swift 6 and SwiftUI, iOS 18+, no outside libraries. Shows the dashboard, reviews
  payments, lists, searches, adds, edits and deletes them, and has a chat that answers questions and adds typed
  payments. The dashboard's figures and sentences come
  from the server as text (`web/src/server/api-dashboard.ts`): the app adds nothing up.
  Keeps payments and the chat only in memory, and the login token in the Keychain.
- **Lambdas:** Go on AWS Lambda, `provided.al2023` runtime, arm64, binary named `bootstrap`.
  - `ingest`: Function URL that the iPhone Shortcut calls. Stores raw events.
  - `enrich`: SQS consumer. Parses and categorizes events with an LLM, writes transactions.
  - `sweeper`: EventBridge Scheduler job. Re-queues events stuck in `pending`.
  - `bot`: Function URL that Telegram calls (webhook). The review bot: `/review`, buttons, `/spend`,
    and typed questions answered by an LLM assistant (`internal/assistant`). The assistant never writes:
    a payment typed to it becomes a card, saved only when the user taps Add.
    Also consumes the review-alerts queue: enrich sends one alert per `needs_review` transaction,
    and the bot sends its card. When a bank message matches a payment the user typed, enrich attaches
    it instead of writing a second one, and the alert says so (undo: "Not the same").
  - `chat`: Function URL that the web server calls for the iPhone app's chat, with a shared secret. Runs the
    same `internal/assistant` as the bot and returns cards as text (`internal/chat`). Its database role can
    only read. Nothing of the conversation is stored: the app keeps it and sends back the recent turns.
- **Queues:** SQS standard queues, each with a dead-letter queue: `enrich` (capture events) and
  `review-alerts` (enrich to the bot).
- **Database:** Postgres on Neon (free plan, `ap-southeast-1`). Use the pooled connection string.
- **Infra:** Terraform. AWS region `ap-southeast-1`. S3 state backend with `use_lockfile`.
- **CI/CD:** GitHub Actions, authenticating to AWS through GitHub OIDC (no long-lived AWS keys).
  `ci.yml` tests and deploys the Lambdas and infra; `web.yml` tests the web app, pushes its image
  to GHCR and deploys it to the droplet over SSH.

## Repo layout

```
/web            TanStack Start app
/ios            iPhone app (Xcode project)
/lambdas        Go module
  cmd/ingest    Function URL handler
  cmd/enrich    SQS consumer
  cmd/sweeper   re-queues stuck events
  cmd/bot       Telegram review bot webhook
  cmd/chat      answers the iPhone app's questions
  cmd/eval-bot  scores the bot's assistant on fixed questions, by hand (paid LLM calls)
  cmd/mint-token  CLI that creates a user and prints an ingest token (first user and fallback; Settings does it otherwise)
  internal/     sqlc-generated DB code, event types, LLM client, shared logic
/db/migrations  SQL migrations: the single source of truth for the schema
/infra          Terraform
/docs           design notes
```

## Commands

Terraform version is pinned in `mise.toml`. Each folder under `/infra` is its own root module
with its own state.

**Each `/infra` folder must use its own backend `key`** (`<folder>/terraform.tfstate`). When
creating a stack by copying another's `versions.tf`, change the key. A shared key makes one stack
plan to destroy the other's resources, because they are in state but not in its config.
Read the plan summary line before applying; don't use `-auto-approve` on an unreviewed plan.

**`/infra/bootstrap`** (state bucket + budget alert; applied rarely, state in its own S3 bucket):

```sh
aws sso login --profile admin && export AWS_PROFILE=admin
terraform -chdir=infra/bootstrap init
terraform -chdir=infra/bootstrap plan
terraform -chdir=infra/bootstrap apply
```

Needs `infra/bootstrap/terraform.tfvars` (gitignored) with `alert_email`. Backend blocks only
take literals, so the bucket name is hardcoded in `versions.tf`.

**`/infra/main`** (app infrastructure: SSM parameters, the ingest, enrich, sweeper, bot and chat Lambdas, the sweeper's schedule, the enrich and review-alerts SQS queues and DLQs; state key
`main/terraform.tfstate`):

```sh
terraform -chdir=infra/main init
terraform -chdir=infra/main plan
terraform -chdir=infra/main apply
```

Secret SSM parameters use write-only `value_wo = "placeholder"` with `value_wo_version = 1`;
the real value is set in the console and never reaches state. Don't bump `value_wo_version`
(it resets the value to the placeholder), and don't use `value` + `ignore_changes` (refresh
reads the decrypted value into state).

**`/infra/droplet`** (the web app's DigitalOcean droplet, reserved IP and firewall; state key
`droplet/terraform.tfstate`; not run by CI):

```sh
read -s DIGITALOCEAN_TOKEN && export DIGITALOCEAN_TOKEN   # plus AWS_PROFILE for the state bucket
terraform -chdir=infra/droplet init
terraform -chdir=infra/droplet plan
terraform -chdir=infra/droplet apply
```

Needs `infra/droplet/terraform.tfvars` (gitignored) with `admin_ssh_public_key` and
`deploy_ssh_public_key` (public keys only). cloud-init runs on first boot only and `user_data` is
ignored afterwards: a change would replace the droplet and lose its `.env` and certificates.
DNS (Cloudflare A record to the `ip_address` output, DNS only) is set by hand.

**`/lambdas`** (Go module; run from `lambdas/`):

```sh
go vet ./... && go test ./...
sqlc generate                    # after changing db/migrations or internal/db/queries
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/ingest/bootstrap ./cmd/ingest
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/enrich/bootstrap ./cmd/enrich
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/sweeper/bootstrap ./cmd/sweeper
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/bot/bootstrap ./cmd/bot
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/chat/bootstrap ./cmd/chat
```

```sh
bash scripts/with-db.sh go test ./internal/dbtest/   # the bot's and chat's SQL on a throwaway Postgres (Docker + goose)
```

The bot eval asks the assistant 51 fixed questions and payments, 3 times each, with the real model and invented
data. Run it after changing the assistant's instructions, tools or model. It makes about 330 paid LLM
calls, so it isn't in CI; results go to `lambdas/build/eval-bot.json`. `-case 14` runs one question,
`-model <id>` tries another model:

```sh
read -s LLM_API_KEY && export LLM_API_KEY
bash scripts/with-db.sh go run ./cmd/eval-bot
unset LLM_API_KEY
```

Each Lambda builds to its own folder, `lambdas/build/<name>/bootstrap` (swap `ingest` for the
`cmd/` name in both places). The binary must be named `bootstrap` for `provided.al2023`, so a
shared output path would let one Lambda's build overwrite another's and deploy the wrong code.
`lambdas/build/` is gitignored.

Deploy a Lambda: build its binary (above), then `terraform -chdir=infra/main plan` and `apply`.
Terraform zips `lambdas/build/<name>/bootstrap` into `infra/main/build/<name>.zip` (gitignored) and
redeploys when its hash changes, so a stale binary deploys stale code. Any change under `internal/`
that the Lambda imports changes its hash, even if behaviour is the same. `plan` zips every Lambda in
`infra/main`, so build all of them first: a missing binary fails the plan, and an old one redeploys
old code. Logs: `aws logs tail /aws/lambda/kinji-v2-<name> --since 15m`.

The enrich trigger starts polling as soon as it exists or is re-enabled, so anything already on the
queue is processed (real LLM calls). Check the queue and DLQ depth before an apply that touches it:
`aws sqs get-queue-attributes --queue-url <url> --attribute-names ApproximateNumberOfMessages ApproximateNumberOfMessagesNotVisible`.

**`/db`** (goose; run from the repo root over Neon's **direct** connection string as the owner
role, not a component role):

```sh
read -s DIRECT_URL      # paste; keeps the owner password out of shell history
goose -dir db/migrations postgres "$DIRECT_URL" status
goose -dir db/migrations postgres "$DIRECT_URL" up
unset DIRECT_URL
```

Never edit an applied migration; add a new file. When a query changes, check the role's grants:
`ON CONFLICT (col)` needs SELECT on `col`, and `RETURNING` needs SELECT on the returned columns.

After adding a migration, also run `npm --prefix web run test:db`: CI only runs it when `web/**`,
`deploy/**` or `web.yml` changes.

**`/web`** (TanStack Start; Node version from `mise.toml`):

```sh
npm --prefix web ci
npm --prefix web test && npm --prefix web run typecheck && npm --prefix web run check
npm --prefix web run test:db     # SQL tests on a throwaway Postgres (Docker + goose), never Neon
npm --prefix web run build       # .output/server (Nitro) + .output/cli/set-password.mjs
npm --prefix web run dev         # http://localhost:3000, reads web/.env
```

`web/.env` (gitignored) holds `DATABASE_URL`, `BETTER_AUTH_SECRET` (`openssl rand -base64 32`) and
`BETTER_AUTH_URL`, and optionally `TELEGRAM_BOT_USERNAME`, `CHAT_URL` and `CHAT_SECRET`. Point it at a **Neon branch**, never the main branch. The web app adds no
migrations of its own; schema changes still go through `/db/migrations`.

Deploy: push to `main` touching `web/**` or `deploy/**` runs `web.yml` (test, image to
`ghcr.io/kjj1998/kinji-v2-web`, then SSH deploy after approval in the `production` environment).
On the droplet the stack lives in `~/kinji-v2/deploy` (`compose.yaml`: `web` + `caddy`). Its
secrets are in `~/kinji-v2/deploy/.env`, mode 600, owned by the user that runs `docker compose`
(the deploy SSH user; compose reads the file as that user), never in git, the image or CI:
`DATABASE_URL`, `BETTER_AUTH_SECRET`, `BETTER_AUTH_URL`, `SITE_ADDRESS`, `ACME_EMAIL`, and
`TELEGRAM_BOT_USERNAME` (not a secret; without it, Settings can't link Telegram), and `CHAT_URL` and
`CHAT_SECRET` (the chat Lambda's address and shared secret; without them only the app's chat fails).

Set or change the login password (sign-up is disabled; prompts with no echo):

```sh
cd ~/kinji-v2/deploy
docker compose run --rm web node .output/cli/set-password.mjs --email <email> --username <name>
```

Keeping the hand-written row types honest (no ORM, no codegen): list columns explicitly (no
`SELECT *`); copy nullability from the migration; new columns are nullable or have a default;
when a CHECK changes, update `web/src/server/db/enums.ts`. Data queries start with
`requireSessionUserId()`: `user_id` comes from the session, never the request.

**`/ios`** (iPhone app; not in CI. Installing it on a phone: `ios/README.md`):

```sh
xcodebuild test -project ios/Kinji.xcodeproj -scheme Kinji \
  -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -derivedDataPath ios/build
```

The Apple team ID goes in `ios/Config/Local.xcconfig` (gitignored), never in the project file. Xcode
writes it into `project.pbxproj` if you pick a team in the Signing tab: don't commit that.

## Conventions

- **Money** is stored as integer cents with a currency code (default `SGD`). Never use floats for amounts.
- **Timestamps** are stored in UTC. Display in Singapore time (+08:00).
- **Schema** changes only go through SQL files in `/db/migrations`. Go types come from sqlc.
  The web app uses plain SQL (postgres.js) with hand-written row types next to each query, copying
  nullability from the migrations; no TypeScript ORM, and nothing in `/web` alters the schema.
- **Raw first:** the ingest Lambda stores the payload unmodified, as `jsonb`: the same data as
  received, though Postgres normalizes key order and whitespace. All parsing and cleanup happens in
  `enrich`. Raw payloads are kept so events can be replayed for evals.
- **Idempotency everywhere:** SQS delivers at least once, the phone may retry, and one purchase can
  arrive from several sources. Every write must be safe to repeat.
- **LLM calls sit behind an interface**, so logic can be tested without calling the API and the
  provider can be swapped (e.g. a self-hosted OpenAI-compatible model later).
- **Each component has its own Postgres role and IAM role** with the minimum permissions it needs.
- **Categories** live in the `categories` table (name, description, type), seeded from Kinji's list
  plus Travel and Personal Care. Change them in the web app (Settings, Categories), not a migration.
  Food, Credit and Transfer keep their name and type, because `internal/llm/prompt.go` names them:
  update `FIXED` in `web/src/lib/category-form.ts` if that changes. Transactions reference
  categories by foreign key and
  take their type (expense, income, credit, transfer) from the category. Categorize by what the
  money was for, not the payment channel: a refund or a friend's repayment is an inflow in the
  original category.

## Rules

- Never log the `Authorization` header, API tokens, connection strings, or API keys.
- Never commit secrets. Secrets live in SSM Parameter Store as `SecureString` (not Secrets Manager).
- Never store or forward one-time passwords or security codes from bank notifications.
  Ingest drops anything that looks like an OTP before storing it.
- The ingest Lambda never calls the LLM and must return quickly (202).
- Ask before adding anything that costs money at rest: NAT gateways, VPCs for the Lambdas, RDS or
  Aurora, Secrets Manager, provisioned concurrency, or always-on compute.
- Keep `ingest` reserved concurrency low (around 5) and CloudWatch log retention set (around 14 days).
