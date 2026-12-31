# Design notes

Decisions, reasoning, and open questions for the expenses tracker rework. Each decision is
marked **Decided** (chosen explicitly) or **Proposed** (recommended and not yet pushed back on,
but not explicitly confirmed). Revisit Proposed items before building on them.

## 1. Goal and scope

Record each payment as it happens instead of waiting for the monthly bank or card statement.
Kinji (the previous version) only imported transactions by having an LLM extract them from
uploaded PDF statements. Statements stay useful, but as the monthly source of truth that
real-time captures are checked against.

The project is also an AI engineering portfolio vehicle, so features should be real and used,
and their quality should be measurable (see section 7).

**Current focus (Decided 2026-12-15): card payments and OCBC account payments.** Apple Pay and other
card use on UOB credit cards (bank SMS), plus PayNow and NETS QR paid from the OCBC app (OCBC
account SMS, section 3). Widened from "Apple Pay only" once PayNow turned out to be capturable
with the same SMS path and no backend change. Other payment flows come later (section 8).

## 2. Architecture

```mermaid
flowchart TB
    subgraph phone["iPhone (Shortcuts)"]
        sms["Bank SMS automation<br/>(the capture path)"]
        notif["Notification trigger<br/>(planned, iOS 27)"]
        wallet["Wallet trigger<br/>(disabled 2026-11-30)"]
    end

    tg["Telegram"]
    llm["LLM API"]
    db[("Postgres (Neon)")]

    subgraph aws["AWS ap-southeast-1"]
        ingest["Ingest Lambda<br/>(Go, Function URL)"]
        queue["SQS enrich queue"]
        dlq["Dead-letter queue"]
        enrich["Enrich Lambda (Go)"]
        sched["EventBridge Scheduler<br/>(hourly)"]
        sweeper["Sweeper Lambda (Go)"]
        bot["Review bot Lambda<br/>(Go, Function URL)"]
    end

    web["TanStack Start app<br/>(DigitalOcean droplet, Caddy)<br/>tokens, dashboard, review inbox"]

    sms -- "HTTPS POST, Bearer ingest token" --> ingest
    notif -.-> ingest
    wallet -.-> ingest
    ingest -- "insert raw event" --> db
    ingest -- "send event_id" --> queue
    queue -- "after 5 failed receives" --> dlq
    queue --> enrich
    enrich -- "extract and categorize" --> llm
    enrich -- "write transaction" --> db
    enrich -. "review alert" .-> tg
    sched --> sweeper
    sweeper -- "find stale pending events" --> db
    sweeper -- "re-queue event_id" --> queue
    tg -- "webhook" --> bot
    bot -- "replies, buttons" --> tg
    bot -- "questions, tool results" --> llm
    bot -- "reviews, spending queries" --> db
    web -.-> db
```

The TypeScript app and the Go Lambdas meet only at the Postgres schema and the
`api_tokens` table (the app creates tokens; ingest verifies them). Dashed arrows are planned or
disabled. The diagram is Mermaid: GitHub renders it in the Markdown view; in VS Code, a Mermaid
preview extension (e.g. "Markdown Preview Mermaid Support") renders it in the Markdown preview.

## 3. Components

### iPhone Shortcuts (capture)

- **Wallet automation** (Decided; **disabled 2026-11-30**, it wasn't working at all. The bank
  SMS automation is the only capture path for now. Revisit with the notification trigger.):
  Shortcuts > Automation > + > Wallet. Called "Transaction"
  before iOS 26. Needs iOS 17+. Pick the cards to track, enable Run Immediately.
  The Shortcut Input is a transaction with fields Transaction, Card, Merchant, Amount, Name.
  Action: Get Contents of URL, POST, JSON body, `Authorization: Bearer <token>` header.
- **Notification automation** (Proposed): iOS 27 "When I receive a notification from [app]",
  with up to three filters on message, title, subtitle. Point it at the Wallet app and the card
  issuer's app. Sends app name, title, subtitle, body, received time.
- **SMS automation** (Decided 2026-11-11, working 2026-11-12): Shortcuts > Automation > + >
  Message, Message Contains `was made with your`, Run Immediately (sender left as Any if the
  bank's alphanumeric sender ID can't be picked). Actions: Format Date (Current Date, ISO 8601
  with time), then Get Contents of URL with a JSON body `{source: "bank_sms", sender, text,
  received_at}` (sender and text are the Shortcut Input's Sender and Content). Covers in-app and
  website Apple Pay (and non-Apple Pay card use), which the Wallet trigger misses. Needed no new
  infrastructure: `00004_capture_events_bank_sms.sql` widens the `source` CHECK, and ingest's
  allowlist gained `bank_sms`. Example (UOB, redacted): "A transaction of SGD 93.46 was made with
  your UOB Card ending 1234 on 11/12/25 at SHOPEE SG MP. If unauthorised, call 24/7 Fraud Hotline
  now". The SMS has a date (DD/MM/YY) but no time, so `received_at` is the only timestamp. The
  filter phrase excludes card bill payments ("You made/scheduled a bill payment(s) of SGD ...
  to UOB Cards ..."), which are transfers, not expenses. The same sender also sends OTPs: the
  filter keeps most of them on the phone, and the ingest OTP check drops the rest (a purchase SMS
  has a 4-digit number but no OTP keyword, so it is not dropped; covered by a handler test). Set
  the bank's alert threshold to the minimum.
- **OCBC account SMS** (Decided 2026-12-15, working 2026-12-15): PayNow and NETS QR payments from
  the OCBC app, which never touch a card, so neither the Wallet trigger nor the UOB filter sees
  them. OCBC can send these alerts by SMS (OCBC app > Profile & app settings > notifications). A
  second automation, a copy of the UOB one with only the filter changed: Message Contains
  `OCBC FRANK Account`, the one phrase both alerts share (the Message filter has no OR; a filter
  per alert wording would be the alternative). Same `bank_sms` body, so no backend change. Examples
  (redacted): "A PayNow transfer of SGD 1.00 was made from your OCBC FRANK Account (-XXXXXX) to
  JOHN TAN using his/her Mobile ( +******1234) at 23:23 PM on 14 Dec 2026. ..." and "A NETS QR
  payment of SGD 4.20 to ABC123 was made using funds from your OCBC FRANK Account (-XXXXXX) at
  11:55am on 15 Dec 2026. ...". Unlike UOB's, these include a time. Enrich reads the PayNow as
  kind `transfer` (always `needs_review`: the alert never says what it was for, so pick the real
  category in the bot, or keep Transfer, which `/spend` leaves out) and the NETS QR as a purchase
  from a terminal code (`ABC123`), usually low confidence; Remember works well for a terminal
  code but rarely for a person. The account number is not a card: the `card` schema description
  says so (`PromptVersion` `2026-12-14`). The shortcut's only header is
  `Authorization`: an extra header made the request fail before it reached Lambda, with a bare
  HTML "502 Bad Gateway" and no invocation (found 2026-12-15).
- **OCBC card SMS** (Decided 2026-12-22): charges on an OCBC card send a different alert that
  neither filter above matches. A third automation, another copy with only the filter changed:
  Message Contains `was charged at` (narrower than `to your card`, which bill-payment or refund
  texts could match; OTP texts don't contain it). Same `bank_sms` body, so no backend change.
  Example (redacted): "OCBC: SGD60.00 was charged at 10:47 on 22-Dec-26 to your card (-1234) at
  SHAW THEATRES. If you did not make this request, please contact us ...". Includes a time and
  the card's last 4 digits.
- **OCBC deposit SMS** (Decided 2026-12-22): money coming into the OCBC account, mainly friends
  paying back their share of something you paid for. A fourth automation, another copy with only
  the filter changed: Message Contains `was deposited in your account`. Same `bank_sms` body, so
  no backend change. Example (redacted): "OCBC: SGD 15.00 was deposited in your account (-XXXXXX)
  at 10:54 AM on 22 Dec 2026. Log in to OCBC Online Banking for details." The alert never names
  the payer or the purpose, so enrich reads it as an inflow `transfer` with no merchant, always
  `needs_review`: pick the original category in the bot (a repayment is an inflow in what was
  paid for, section 4). Remember can't help, since there is no raw merchant to key on. Every
  deposit matches, not only repayments: salary goes to Income, moving your own money to Transfer.
  The merchant stays "Unknown merchant"; naming it (e.g. the friend) is done in the web app's
  transaction edit, not the bot (decided 2026-12-22: the name is only for lists and the dashboard).
- Optional local journal: an "Append to Text File" action writing the same JSON to iCloud Drive
  before the POST, so failed requests can be replayed.

Known limitations of the Wallet trigger (reported by other developers):
- Fires only for in-store contactless taps. In-app and website Apple Pay do not trigger it
  (confirmed 2026-11-11 with a web purchase). The SMS automation covers this gap; the
  notification trigger is still planned.
- Merchant sometimes arrives blank and amount as 0.0.
- Often times out waiting for Wallet's transaction record, which can arrive hours late.
- Needs mobile data enabled for the Wallet app.
- Shortcuts do not retry. A failed POST loses the event until statement reconciliation.

### Ingest Lambda (Go, Function URL, auth type NONE)

1. Hash the bearer token (SHA-256), look it up in `api_tokens` (scope `ingest`, not revoked).
   Unknown or missing token: 401, no DB write.
2. Drop anything that looks like an OTP or security code (notification sources).
3. Insert the raw payload into `capture_events` with a dedupe key, `ON CONFLICT DO NOTHING`.
   A duplicate still returns 202.
4. Send `{event_id}` to SQS. If the send fails, still return 202: the event is durable in
   Postgres and the sweeper will re-queue it.
5. Return 202. Never call the LLM here.

Settings: reserved concurrency ~5 (it is a public URL), CloudWatch log retention ~14 days,
pgx pool created outside the handler and reused across warm invocations, Neon pooled
connection string read from SSM Parameter Store at cold start.

Request body (Decided): a small envelope, stored whole as `payload`. Ingest reads only
`source` (checked against the allowed values); everything else is parsed later by enrich.

```json
{ "source": "wallet_tap", "sent_at": "2026-10-31T12:34:56+08:00",
  "data": { "merchant": "...", "amount": "...", "card": "...", "name": "..." } }
```

Payload storage (Decided 2026-11-09): `jsonb`, not byte-exact. Postgres parses the body, so key
order, whitespace and duplicate keys are normalized; the data is unchanged. Enrich and evals read
fields, and `jsonb` can be queried and indexed. Consequence: the v1 dedupe key (below) is hashed
from the raw request bytes before insert and cannot be recomputed from a stored row. Rejected:
`json` or `text`/`bytea` for byte-exact storage, since nothing needs the original bytes.

Dedupe key, milestone 1 (Decided): SHA-256 of `user_id`, `source`, and the raw body bytes.
Catches exact resends without guessing field formats before real payloads exist.

Dedupe key, later (Proposed): hash of user, source, and the source's identifying fields with the
timestamp truncated to the minute. For Wallet taps: card, merchant, amount, `tapped_at`.
For notifications: app, title, body, received time. Switch once real `capture_events` rows show
the field formats; existing rows keep their old keys.

### SQS queue and dead-letter queue

- Standard queue. Messages carry only `{event_id}`; the event itself lives in Postgres.
- Redrive to the DLQ after about 5 receives.
- Visibility timeout at least 6x the enrich function timeout.

### Enrich Lambda (Go, SQS trigger)

- Batch processing with `ReportBatchItemFailures`, so one bad message does not retry the batch.
- Timeout around 60 s to allow for the LLM call.
- Handler rules (Decided 2026-11-23), in `internal/enrich/handler.go`:
  - Batch size 5, records processed one at a time. Deadline guard: before each record, if
    less than 10 s of the invocation is left, that record and the rest are reported as batch
    failures unprocessed and come back after the visibility timeout. A record started with
    10-20 s left can still hit the Lambda timeout mid-call (the LLM client allows 20 s); the
    whole batch is then redelivered, which is safe because finished events are skipped
    before the LLM call.
  - The handler never returns a top-level error (that would retry the whole batch). A body
    that isn't an event message, or an event ID that doesn't exist, is acknowledged and
    logged, not retried: redelivery can't fix it.
  - An event already `done` or `discarded` is acknowledged without calling the LLM.
  - The model's own category is also stored, before aliases, in `llm_category` (Proposed
    2026-11-30, row 20), so corrections and alias overrides never erase what the model said.
  - Merchant aliases: a `user` alias replaces merchant and category and clears the category
    and transfer problems; an `llm` alias replaces them but clears nothing. Change (Proposed
    2026-11-30, milestone 3): a `user` alias also clears the low-confidence problem, since you
    decided merchant and category yourself; the amount, card and currency checks still apply.
    This is what makes a review correction stick for the next payment at that merchant. A new alias is
    remembered only when there was none, merchant_raw, merchant and category are all set,
    and validation found no problems. `raw_name` is normalized by trimming, collapsing
    whitespace and uppercasing.
  - Logs carry the event ID, source, outcome, problem count and attempts, never the payload
    or extracted values.
- Deployment (Decided 2026-11-27, `infra/main/lambda_enrich.tf`): concurrency is capped on
  the event source mapping (`scaling_config.maximum_concurrency = 2`, the lowest AWS allows),
  not with reserved concurrency on the function. Reserved concurrency would let the poller
  keep fetching while Lambda throttles the invocations, and each throttled receive counts
  toward the DLQ's 5. SDK retries are off (`MaxRetries: 0`) because SQS already retries;
  stacked retries could outlast the 60 s timeout.
- Per event (Decided 2026-11-14): load the raw payload, have the LLM extract the fields, check
  them in Go, apply `merchant_aliases`, then write the transaction. No hand-written parser per
  source or bank: message formats change and new banks appear, and one path handles SMS, Wallet
  taps and notifications alike. One LLM call per event does extraction and categorization
  together (structured output); at ~300 events/month this costs cents with a small model.
- The LLM extracts, Go verifies. Output: `kind` (purchase, refund, bill_payment, transfer,
  declined, other), `direction` (inflow, outflow; added 2026-11-15, since `kind` alone can't
  tell a PayNow sent from one received), `amount` as written in the message (a string, e.g.
  `"93.46"`), `currency` (ISO), `card` (last 4), `date`, `merchant_raw`, `merchant`, `category`
  (enum built from `categories`), `confidence`. Missing fields come back as `null` (strict
  structured output requires every field). Go checks that the amount, card and raw merchant
  appear in the message text, that the currency is a 3-letter code, that `direction` agrees with
  `kind` (purchase is outflow, refund is inflow), and that the category exists. Go converts the
  amount string to cents (never via float). A failed check or low
  confidence still writes the transaction, as `needs_review` with the reason in `notes`. Kinds
  that are not money movements (declined, other) mark the event `discarded`.
  - Validation rules (Decided 2026-11-21), in `internal/enrich/validate.go`, a pure function
    with no DB or I/O:
    - `occurred_at` is `received_at` (Changed 2026-11-22). The extracted `date` is not used
      or checked for now: most alerts arrive within seconds of the payment. A 3-day date
      window (to use the message's date for late-posted alerts and catch DD/MM swaps) was
      planned and dropped as unnecessary. Revisit if late postings land purchases in the
      wrong month.
    - An empty or unparseable amount on a money-moving kind is stored as 0 cents, like the
      Wallet zero-amount case. Thousands commas (`"1,234.50"`) are accepted and stripped.
    - "Appears in the message" is checked against the payload's decoded string values, not the
      raw JSON text (escaping would break the match), as a plain substring match. A boundary
      check (so `"3.46"` would not match inside `93.46`) was written and dropped as unnecessary
      for now (2026-11-22); add it back if evals show truncated amounts or cards passing.
    - Confidence below a named threshold (0.7 until evals set it) goes to review.
    - Every `transfer` goes to review for now (payments to or from a person, section 4).
    - Values the table's CHECKs would reject are replaced (invalid currency with `SGD`,
      out-of-range confidence with NULL) and noted, so the insert never fails.
- `merchant_aliases` overrides the LLM's merchant and category afterwards, so a user correction
  always wins. It no longer saves LLM calls (extraction needs the call anyway).
- Extraction accuracy (section 7) is the main eval and decides the model.
- Cross-source matching: one purchase can produce a Wallet tap event, a Wallet notification,
  and a bank notification. Between automatic sources this is still deferred: `bank_sms` (online) and
  `wallet_tap` (in-store) rarely overlap, so each event writes its own transaction.
- Matching a bank message to a typed payment (Decided 2026-12-25, row 35; design in
  `docs/superpowers/specs/2026-12-25-duplicate-matching-design.md`): when the user already added the
  payment, enrich attaches the event to it instead of writing a second one. The amount, currency and
  direction must be equal, the date within a day (`internal/daywindow`), the payment without a bank
  message, and its note without the word "cash". The closest in time wins. The payment keeps
  everything the user wrote and gains the bank's raw name and card. The bank's version is kept in
  `payment_matches`; the bot says so, and "Not the same" creates the separate payment from it. A lock per
  user (`LockUserPayments`) orders matching, Add and Not the same. Different amounts never match.
  Merchant searches (bot and web) also look at the bank's name, so "how much at Noodle House?" counts
  a payment typed as "Dinner with mum". Known limit: deleting a matched payment on the web deletes the
  bank's version with it.
- Writes must be idempotent (at-least-once delivery): the LLM call happens outside the DB
  transaction; inside it, the event row is locked (`FOR UPDATE`) and its status re-checked
  before writing, and the link insert uses `ON CONFLICT (capture_event_id) DO NOTHING`.
- Blank merchant or zero amount from the Wallet trigger: store as `needs_review`, do not drop.
- Low confidence goes to review.
- LLM access is provider-neutral (Decided 2026-11-14). `internal/llm` defines an `Extractor`
  interface with kinji's own `Input` and `Extraction` types, plus the shared prompt and the output
  JSON schema; no SDK type leaves an adapter package. The schema is hand-written in Go
  (Decided 2026-11-15), not reflected from `Extraction`: the category enum comes from the
  database at run time, so a reflected schema could not include it anyway, and strict mode's rules
  (every field required, `additionalProperties: false`, `null` for missing fields) are easier to
  see in a small map. A test checks that the schema's properties match `Extraction`'s json tags,
  so the two cannot drift. First adapter:
  `internal/llm/openaicompat` (official OpenAI Go SDK, `openai-go`) against any OpenAI-compatible
  Chat Completions endpoint: Anthropic's compatibility layer now, and OpenAI, Gemini, OpenRouter,
  DeepSeek or a self-hosted model (Ollama, vLLM) by changing config. A fake adapter for tests.
  A native adapter (e.g. the Anthropic Go SDK) can be added behind the same interface if the
  compatibility layer's limits start to matter. The eval runner takes the same interface, so
  providers and models are compared on the same labelled events.
- Configured by env vars on the Lambda: `LLM_BASE_URL` (e.g. `https://api.anthropic.com/v1/`),
  `LLM_MODEL` (e.g. `claude-haiku-5-5`), and `LLM_API_KEY_PARAM` (SSM name of the key). Switching
  model or provider is a Terraform env change, plus a new key in SSM for a new provider.
- Anthropic's OpenAI compatibility layer, per its docs (checked 2026-11-14): meant mainly for
  testing and comparing models, "not considered a long-term or production-ready solution for most
  use cases". What kinji needs works: `response_format` with `json_schema` and `strict: true` is
  supported (structured outputs). Not available through it: effort control (`reasoning_effort`
  is ignored, so the model's default effort applies), prompt caching, returned thinking, and
  native refusal handling. Acceptable at kinji's size; the Go checks above don't depend on the
  provider.

### Sweeper Lambda

EventBridge Scheduler. Re-queues `capture_events` still `pending` after a threshold. A
lightweight outbox pattern: covers the gap when ingest wrote the event but the SQS send failed.

- Hourly (Changed 2026-11-28; was "every few minutes"). Each run wakes Neon, which then stays
  up about 5 minutes before scaling to zero. Every 5 minutes would keep compute on all month
  (about 180 CU-hours at 0.25 CU, over the free plan's 100); hourly costs about 15. A failed
  send is rare, so waiting up to an hour for it is acceptable.
- `pending` only (Decided 2026-11-28). An event in `processing` or `failed` already had a
  message: SQS retries it up to 5 times, then the DLQ holds it. Re-queuing those too would
  retry forever, and with a lasting cause (no API credits, provider down) each sweep would pay
  for more failing LLM calls. Recovery from the DLQ is by hand: fix the cause, then a DLQ
  redrive in the SQS console.
- Cutoff 5 minutes, at most 100 events per run, oldest first. The cutoff comes from Go, not
  `now()` in SQL, so tests can check it. Sending an event whose message is still queued is
  harmless: enrich's status check, row lock and `ON CONFLICT` make the second delivery a no-op.
- Read-only: role `sweeper` has SELECT on `capture_events (id, status, received_at)` and
  nothing else (no payload, no writes). Enrich owns every status change.

### Review bot (Telegram) (Proposed 2026-11-30)

Reviews `needs_review` transactions and answers questions about spending, from Telegram. Replaces
the review inbox until the web app exists, and is built before it. Built in stages (milestone 3):

1. **Commands and buttons, no LLM.** `/review` lists pending reviews 5 at a time, each with
   Approve and Change category; changing a category asks "Remember this merchant?" (yes saves a
   `user` alias). `/spend` and `/spend last-month` give totals by category. Enrich pushes a
   message when it writes a `needs_review` transaction. Button taps never call the LLM.
2. **One structured-output call for typed questions** (rows 23 and 23b, 2026-12-18 to 2026-12-24).
   The LLM turned the text into one query spec and Go ran one query. Replaced by stage 3: it read
   every message on its own, so "What are the 4 transactions" after a total listed the wrong ones.
3. **Tool-use loop** (`internal/assistant`; design in
   `docs/superpowers/specs/2026-12-24-bot-assistant-design.md`).
   - **Part 1, read-only** (Decided 2026-12-24, row 26): the model picks searches (total, list,
     breakdown, comparison, income), Go checks the arguments and runs fixed sqlc queries, the model
     reads the results and searches again or replies. At most 4 LLM calls, 6 searches and 45 s.
   - **Memory:** the last 5 answered questions from the past 30 minutes (`bot_turns`): the question,
     the searches and the sentence, never the figures, so a follow-up searches again. Older rows are
     deleted when the next question arrives. The row is claimed by Telegram's `update_id` before
     answering, so a resent update isn't answered twice. The price: if the Lambda dies midway,
     that question gets no reply and has to be asked again.
   - **The reply:** a short sentence by the model, then blocks of figures by Go, each under a bold
     header saying which merchant, category and dates were searched. Every number in the sentence
     must appear in a result or in the user's own questions, or Go drops the sentence. This doesn't
     catch a real number described wrongly, so a reply that used a result always shows a block.
   - **Refused before storing or sending to the model:** anything that looks like a one-time code
     (`internal/otp`, shared with ingest), and questions over 500 characters.
   - **Logs:** update ID, tool names, counts, tokens, time and outcome. Never the text.
   - **Adding payments** (Decided 2026-12-25, row 33; design in
     `docs/superpowers/specs/2026-12-25-bot-add-payments-design.md`): "lunch 8.50 cash" gets a card
     with Add, Change category and Cancel. The model only proposes, through the `add_payment` tool.
     Go checks every field, and the amount must be a number the user typed. The payment waits in
     `payment_drafts` and becomes a transaction only on the tap, once, with the draft's ID. It is
     `confirmed` with no raw merchant, like one added on the web. The card warns when a payment of
     the same amount exists from the day before to the day after; one that appears later needs a
     second tap. Cards last a day. "Make it 9" replaces the card; a saved payment is changed on the
     web. Go drops any sentence saying something was added or saved: only a card says that.
     A bank message that arrives later is matched to it (row 35, Enrich Lambda above).
   - **Part 2, changes** ("approve all the Grab ones except #3"): every write is shown back with a
     Confirm button and runs only after the tap. Not designed yet (row 32).

Design rules:

- **No model-written SQL, and the model never touches the database.** The model only sees tool
  descriptions and returns a request; Go validates the arguments and runs a fixed sqlc query, or
  shows a card for the user to confirm.
  The user ID comes from the verified sender, never from the model. Postgres does all money
  math in integer cents; the model never does arithmetic.
- **The bot formats records itself** (lists, review cards, confirmations), so amounts, merchant
  names and dates are never retyped by the model and buttons can be attached. The model writes
  only a short sentence, checked (stage 3) and escaped; messages use HTML with one escaping
  function (merchant names contain `*`, `_` and `.`). The model sees up to 20 rows of a result
  (date, merchant, category, amount), which it needs to say why spending changed; never notes,
  card digits or IDs (Changed 2026-12-24; was only "shown 4 rows").
- **One operations package** (e.g. `internal/review`: `PendingReviews`, `Approve`,
  `SetCategory(remember)`, `Spending(spec)`, ...) holds the queries, validation, user scoping and
  the confirm-before-write rule. Stage 1 handlers call it directly, stage 3's tools
  dispatch to the same methods, and an MCP server can wrap it later.
- **Approve** moves `needs_review` to `provisional` (reviewed, not yet matched to a statement);
  `confirmed` stays reserved for statement reconciliation. Approve and Change category also set
  `reviewed_at` (row 20), the only record that you checked it.
  A payment without a category can't be approved, in the bot or on the web: it would leave the
  review list and still count in no total. Its card offers only [Pick a category].
- **Infrastructure:** a Go Lambda behind a Function URL as Telegram's webhook, no always-on
  compute. It checks Telegram's `X-Telegram-Bot-Api-Secret-Token` header, then looks the sender's
  Telegram user ID up in `telegram_links` (Decided 2026-12-06) to get their `users.id`; unlinked
  senders get no reply and a 200. Replies go to the update's `chat.id`; the stored ID is for
  messages the bot starts (review alerts). Links are created from the web
  app's settings page with `/start <code>` (section 8), or by `mint-token link-telegram`. SSM SecureStrings for the bot token, the webhook secret, its own
  LLM API key and its database URL. Timeout 60 s (a question may take 45 s). Private
  chats only.
- **Its own Postgres role**, `review_bot`: SELECT on transactions, categories and
  merchant_aliases; UPDATE only `status`, `merchant`, `category`, `notes`, `reviewed_at`,
  `updated_at` on transactions; INSERT and UPDATE on merchant_aliases; SELECT and
  INSERT on `telegram_links`; SELECT and DELETE on `telegram_link_codes`; SELECT, INSERT and DELETE
  on `bot_turns`, and UPDATE of its `searches` and `reply`; all four on `payment_drafts`, and INSERT on
  transactions for the columns a typed payment fills. To undo a match (row 35): SELECT and UPDATE of
  `state` on `payment_matches`, UPDATE of `transaction_id` on `transaction_sources`, INSERT of
  `merchant_raw`, `card`, `llm_category` and `confidence` on transactions, and UPDATE of the first two.
  It can't change a saved amount or delete a transaction. Scoped to the linked user
  in every query.
- **Review alerts from enrich** (Decided 2026-12-15): a card in Telegram as soon as enrich writes a
  `needs_review` transaction, so captures get categorized on the spot instead of waiting for
  `/review`. Through a queue, not a direct call: enrich gets no bot token and no Telegram link
  data, and the bot stays the only component that talks to Telegram.
  - **Queue:** `kinji-v2-review-alerts` (standard SQS) with DLQ `kinji-v2-review-alerts-dlq`
    (3 receives). Body is IDs only, `{"user_id": ..., "transaction_id": ...}`: no amounts,
    merchants or message text. Short retention (1 day; DLQ 4 days): an old alert is worth less
    than `/review`.
  - **Enrich:** after the commit succeeds, and only when it inserted a transaction with status
    `needs_review`, send one alert (2 s timeout, like `internal/queue`). A send failure is logged
    (event and transaction IDs only) and ignored: it never fails or retries the record. Redelivery
    can't re-alert, because an already-done event returns before inserting. If the send is lost
    (failure, or a crash between commit and send), the transaction still shows in `/review`.
    Needs `sqs:SendMessage` on the alert queue and its URL as an env var; nothing else.
  - **Bot:** the same `kinji-v2-bot` Lambda also consumes the queue. Its entry point tells the two
    event shapes apart: a Function URL request goes to the webhook as now, an SQS batch to a new
    alert handler. Per message: find the user's Telegram ID (new query
    `GetTelegramIDByUserID`; `review_bot` already has SELECT on `telegram_links`), skip if not
    linked; fetch the row with `ReviewTransaction`, skip if not found or no longer `needs_review`
    (already handled in `/review`); send the same card as `/review` (`formatCard`, `cardKeyboard`)
    to that chat. Skips are successes (message deleted); a Telegram or DB error is a batch item
    failure, retried, then the DLQ. Duplicates (SQS at-least-once) are possible and harmless:
    either card works, and the status check makes them rare.
  - **Infra:** event source mapping batch 5, `ReportBatchItemFailures`, `maximum_concurrency = 2`.
    Visibility timeout 360 s, 6x the bot's, so a failed alert is retried after 6 minutes.
    Bot reserved concurrency 2 -> 3 so alerts can't take every slot from webhook taps (at most 6
    Neon connections). Bot role gains receive/delete/get-attributes on the alert queue only;
    enrich role gains send on it only. Both within the permissions boundary.
  - **Not now:** quiet hours, digests, alerts for `provisional` rows, linking alerts to a
    specific capture source.
- **Teaching without retraining** (in order of reliability): (1) `user` merchant aliases with the
  enrich rule change above; (2) later, past corrections for similar merchants added to the
  enrich prompt as examples (plain text or `pg_trgm` matching first, embeddings only if that
  isn't enough); (3) better category descriptions, found from the corrections; fine-tuning is
  not worth it at about 300 events a month. Corrections also become the labelled eval set
  (section 7).
- LLM access through a small provider-neutral chat interface with tool support, like
  `Extractor`. Start on Haiku; move up only if the bot eval (section 7) shows wrong tools
  or arguments.

### Postgres (Neon free plan) (Proposed)

- Region `ap-southeast-1`, same as the Lambdas.
- Free plan at time of decision (Oct 2026): permanent, no card, 1 GB storage per project,
  100 CU-hours per project per month, compute scales to zero after 5 minutes idle and resumes in
  a few hundred ms.
- pgvector available for later merchant similarity and semantic search.
- One Postgres role per component: `ingest` (insert events, read token hashes), `enrich`
  (read events and update only their progress columns; read categories; write transactions,
  links and aliases; INSERT on `payment_matches`; no DELETE), `sweeper`, `app`, and a migration role.

### Web app (TanStack Start on its own droplet) (Decided 2026-12-20)

Full design: `docs/superpowers/specs/2026-12-19-web-app-design.md`. Single user, a dashboard
(Kinji's Overview, ported) and an admin portal (tokens, Telegram linking, aliases, categories),
plus transaction editing and a web review inbox. Built in five slices (milestone 4).

- Replaces Kinji on its domain, behind Caddy. Kinji's transactions are not imported; they come
  back later through statement reading (section 8).
- Hosting (changed 2026-12-22, was "Kinji's droplet"): a new droplet tracked in this repo,
  `infra/droplet` (512 MB, sgp1, reserved IP, own state key), instead of reusing `kinji-prod`,
  which belongs to the Kinji repo's Terraform. Found during cutover: Kinji's firewall allowed no
  outbound 5432, so it couldn't reach Neon. The new firewall allows outbound 53, 80, 443, 5432
  (Neon) and NTP; inbound 22 from anywhere (GitHub runners have no fixed IPs; keys only), 80, 443
  and 443/udp. DNS is a Cloudflare A record (DNS only, not proxied, so Caddy gets its own
  certificate), set by hand. Kinji's droplet is destroyed from the Kinji repo after cutover; its
  R2 backup stays.
- Data access: TanStack Start server functions query Neon directly as the `app` role, with plain
  SQL through postgres.js and hand-written row types next to each query. No ORM, no type
  codegen; the schema stays in goose migrations.
- Droplet secrets (`app` DB URL, Better Auth secret) in a mode-600 `.env` on the droplet: it has
  no AWS identity, and SSM would need long-lived IAM keys on disk.
- Look and feel (2026-12-20, chosen from mockups): a headline sentence over Kinji's stat cards
  and card grid, with the "Kintarō's bib" palette (tetsukon indigo, kin-iro gold, beni red only
  for "needs attention") and a gold 金 bib logo. Tokens are in the design doc.
- Auth via Better Auth (Proposed) instead of hand-rolled sessions. Requirement: username and
  password login now; Google, GitHub and Microsoft social login later. Better Auth covers both
  (email/password plus the `username` plugin; social providers are config). The `users` table in
  `00001_init.sql` already matches its user model, mapped to snake_case, so `api_tokens`
  references the right table from day one. Its `session`, `account` and `verification` tables
  arrive in a later migration with the web app; passwords and social logins both live in
  `account`, so adding a provider needs no schema change.
- Sign-up disabled; the owner's existing `users` row gets a password from a one-off script.
- Settings page to create and revoke ingest tokens (shown once, stored hashed).
- Review inbox for `needs_review` transactions, the same set as the bot's `/review`
  (2026-12-20; was provisional, flagged and `needs_review`). Corrections behave as in the bot:
  "remember" updates `merchant_aliases`, and `llm_category` keeps the original guess as the label.
- Edit any transaction field the user sees (merchant, category, amount, direction, time, notes),
  delete, and add by hand. Split ("my share") dropped: repayments already net out as inflows.
- Installable as a PWA (later) (home-screen web apps on iOS support push notifications, for later
  "what was this for?" prompts).

### CI/CD (GitHub Actions) (Decided 2026-11-29)

One workflow, `.github/workflows/ci.yml`, triggered by a push to `main` that touches
`lambdas/`, `infra/main/`, `infra/bootstrap/` (validated only, never applied), `db/` or the
workflow itself. There are no pull requests: all work is
pushed straight to `main`, so the push is the trigger and CI runs after the code lands. A failing
check blocks the deploy, so broken code never reaches AWS, but `main` can be briefly broken.

- `test` (no AWS access): `go vet`, `go test`, `sqlc diff` (generated code matches the queries),
  `terraform fmt -check`, `terraform validate` on each stack. Tool versions come from `mise.toml`.
- `plan` (needs `test`): builds the three binaries, `terraform plan -out` with a read-only role.
  The plan is printed in the job log and passed to `apply` as an artifact.
- `apply` (needs `plan`): runs in the `production` environment, which requires my approval.
  I read the plan in the `plan` job's log, approve, and exactly that saved plan is applied with
  the deploy role. Same as deploying from the laptop (build, plan, read, apply), and keeps the
  rule that no unreviewed plan is applied. A `concurrency` group allows one deploy at a time.
- AWS access through GitHub OIDC, no long-lived keys. The OIDC provider and both roles live in
  `infra/bootstrap`, so the pipeline can't change its own permissions. The plan role is
  read-only plus the state bucket; the deploy role's trust is limited to
  `repo:kjj1998@51501425/kinji-v2@1435721189:environment:production` (GitHub's immutable
  subject format: owner and repo IDs, so a recreated repo with the same name doesn't match), so
  only the gated job can assume it.
- The deploy role can create IAM roles, which on its own would make it an administrator (create
  a role with an Allow `*` policy that trusts itself, then assume it). So every role
  `infra/main` creates carries the permissions boundary `kinji-v2-lambda-boundary` (logs, the
  `/kinji-v2/*` parameters, the `kinji-v2-*` queues, invoking `kinji-v2-*` functions; nothing
  from IAM, STS or KMS). The deploy role may create a role or change its inline policy only when
  that role carries exactly this boundary, may pass roles only to Lambda and Scheduler, and has
  explicit Denies on the CI roles, the boundary policy, the OIDC provider, and removing any
  role's boundary. Widening the boundary is a hand-applied bootstrap change.
- Both CI roles can read the secret SSM parameters (Accepted 2026-11-29). Refreshing an
  `aws_ssm_parameter` calls `GetParameter` with decryption even with `value_wo`, so whoever
  plans `infra/main` must be able to decrypt. Rejected: `-refresh=false` (no drift detection);
  moving the parameters to a hand-applied stack (importing a parameter stores its decrypted
  value in state, unlike creating it with `value_wo`); unmanaging them (Terraform would no
  longer create or track them). Mitigations: every action pinned to a commit SHA, the roles
  trusted only from `main` (plan) and the `production` environment (apply), `ssm:GetParameter`
  limited to the five `/kinji-v2/*` parameters, and the state itself holds no secret values.
- Public repo: Actions minutes, environments and required reviewers are free. The job logs and
  the plan artifact are public. They show the account ID, ARNs, resource names, policies and
  SSM parameter names, but no secret values (`value_wo` keeps them out of state and plans).
  The artifact is kept 1 day. Never use `pull_request_target`.
- Migrations stay manual for now: running them in CI would mean giving GitHub the Neon owner
  password for a step that runs every few weeks. Revisit with the owner URL in SSM, readable
  only by the deploy role.
- Built in stages: `test` first, then the OIDC provider, plan role and `plan` job, then the
  deploy role, environment and `apply` job.

## 4. Data model (draft)

Milestone 1 needs only `users`, `api_tokens`, and `capture_events`.

```
users             id (uuid v7), name, email, email_verified, image, username,
                  display_username, created_at, updated_at   (Better Auth's user model)

api_tokens        id, user_id, token_hash (unique), scope ('ingest'), name,
                  created_at, last_used_at, revoked_at

capture_events    id (uuid v7), user_id, source ('wallet_tap' | 'wallet_notification' |
                  'bank_notification' | 'bank_sms'), payload (jsonb, unmodified but normalized),
                  dedupe_key (unique), status ('pending' | 'processing' | 'done' |
                  'failed' | 'discarded'), attempts, last_error, received_at, processed_at

categories        name (PK), description, type ('expense' | 'income' | 'credit' |
                  'transfer'), created_at   (global, not per user; seeded in 00005)

transactions      id, user_id, occurred_at, merchant_raw, merchant, amount_cents (>= 0),
                  currency, direction ('inflow' | 'outflow'), category (FK -> categories,
                  nullable), card, status ('provisional' | 'confirmed' | 'flagged' |
                  'needs_review'), confidence, notes, created_at, updated_at

transaction_sources  capture_event_id (PK), transaction_id   (many events -> one transaction;
                  statement lines join here too once reconciliation exists)

payment_matches   capture_event_id (PK), user_id, transaction_id (the typed payment), the columns
                  enrich would have written to transactions, state ('matched' | 'separated'),
                  created_at

merchant_aliases  user_id, raw_name (normalized), merchant, category (FK -> categories),
                  origin ('user' | 'llm'), created_at, updated_at; PK (user_id, raw_name)
```

Categories (Decided 2026-11-13): a table, not a CHECK, so the list changes with an `INSERT` or
`UPDATE` (from the web app's settings page) and no migration, while
foreign keys from `transactions.category` and `merchant_aliases.category` still reject names
that are not in it. `ON UPDATE CASCADE` makes a rename follow through; deleting a category in
use is refused. Seeded with Kinji's 14 plus `Travel` (airfare and trip bookings, kept out of
Transport so trips don't distort everyday spending). `description` is what the enrich prompt
shows the LLM, with the boundaries between categories spelled out; the LLM's answer is
constrained to an enum of the names and validated in Go, and anything unknown or low-confidence
goes to `needs_review`. Global rather than per user while there is one user. `Personal Care`
(grooming services) added 2026-12-14.

The web app's settings page owns the list (Decided 2026-12-24). It replaced
`db/data/categories.sql`, a hand-run upsert (still in git history), so changes are no longer
tracked in git, and a new database starts with the migration's 15. Food, Credit and Transfer keep
their name and type: enrich's prompt names them, so a rename would quietly break its rules. Their
descriptions can change. A category the LLM ever picked first can't be deleted, only renamed,
because `transactions.llm_category` keeps that record.

Type lives on the category, not the transaction (Decided 2026-11-13), as in Kinji, where it was
derived from the category: `expense` counts toward total spent, `income` toward income and net
savings, `credit` (cashback, interest) toward net savings only, `transfer` nowhere. Storing it
per transaction would let a row say `Food` + `transfer`; deriving it (one join on a 15-row
table) makes that impossible and lets a rule change fix all history with one `UPDATE`. Paying
the credit card bill from the bank account is a `Transfer`; counting it would double every card
purchase. The same applies to e-wallet top-ups and moves between own accounts.

Categorize by purpose, not payment channel (Decided 2026-11-13). PayNow and refunds take the
category of what they paid for: a refund, or a friend paying back their share of a meal, is an
`inflow` in `Food`, so net Food is your real share without special reimbursement logic.
`Transfer` is only for money that stays yours (own accounts, loans to or from people, card bill
payments). Payments to or from a person default to `needs_review`, since an alert shows only a
name; regular payees (landlord, tutor) become `merchant_aliases` after the first review.
Direction values are lowercase like every other CHECK in the schema (Kinji used uppercase).

Transaction lifecycle: `provisional` when captured in real time, `confirmed` when matched to a
statement line, `flagged` when it never appears on the statement, `needs_review` when data is
incomplete or confidence is low.

## 5. Key decisions and why

| Decision | Status | Why |
|---|---|---|
| Full rework instead of evolving Kinji | Decided | Owner wants frontend and backend in one language; Kinji's React SPA + Go BFF split also duplicated types and endpoints across both |
| TypeScript full-stack app (TanStack Start) | Decided: TS full-stack. Proposed: TanStack Start over Next.js | Start is the smallest jump from Kinji's Vite + React + TanStack Query stack; Server Components are optional; Mantine runs client-side and fits awkwardly in Next's App Router. Next.js remains the alternative with more jobs and ecosystem. TanStack Start 1.0 went stable on 13 Oct 2026 |
| Worker in Go on Lambda | Decided | Go fits the infra/MLOps direction. TS and Go meet only at a queue message and the schema, a much smaller contract than Kinji's request/response boundary |
| Shortcut posts to an ingest Lambda, not the web app | Decided | Capture keeps working if the droplet is down or mid-deploy |
| Store raw payloads before any parsing | Proposed | Nothing is lost when the LLM is slow or down; events can be replayed when prompts or models change; real payloads become eval cases |
| Neon free plan for Postgres | Proposed | $0, reachable over TLS from Lambda without a VPC, pgvector, free branches for test databases |
| SQS + DLQ + sweeper | Proposed | Retries and failure visibility without running servers; sweeper covers a failed SQS send after the DB write |
| Wallet trigger first, notification trigger next | Changed 2026-11-30 | The Wallet automation wasn't working at all and is disabled; the bank SMS automation (since 2026-11-12) is the capture path. Notification trigger still planned |
| Telegram links stored in the database, not config | Decided 2026-12-06 | The app is meant to have sign-up, so the bot is multi-user from the start: a `telegram_links` table (Telegram user ID ↔ `users.id`) replaces a single allowed ID in Lambda config. Keeps a personal identifier out of the public repo and CI, and the bot's code doesn't change when a second user arrives. Costs one primary-key lookup per update |
| Review and questions in a Telegram bot, built before the web app | Proposed 2026-11-30 | Reviews happen where alerts already arrive, with one tap for the common case. Staged: buttons and commands (no LLM), then one structured-output call per question, then a tool-use loop only for multi-step questions. Each step is the simplest thing that works, chosen from evals; one operations package means no stage is a rewrite |
| Postgres 18 on Neon | Decided | Built-in `uuidv7()` for time-ordered ids, no extension needed |
| Better Auth for web app auth | Decided 2026-12-20 | Username/password now, Google/GitHub/Microsoft later without schema changes; schema stays in goose migrations rather than its CLI |
| goose for migrations | Decided | Go-native, so migrations can be embedded in a Go binary for CI; sqlc reads goose's annotated SQL files and ignores the Down sections. dbmate was the alternative |
| LLM extracts fields, Go verifies; provider-neutral `Extractor` interface, first adapter OpenAI-compatible | Decided 2026-11-14 | No parser per message format or bank; Go checks that amount, card and merchant appear in the text, so an invented number can't reach a transaction. One interface lets models and providers be swapped by config and compared in evals |
| CI/CD: push to `main` runs test, plan, then apply after my approval | Decided 2026-11-29 | No PRs (solo, one branch), so the approval gate on the `production` environment is the review step: what is applied is exactly the plan that was read. Free on a public repo. Merge-triggered applies and auto-apply were rejected because the applied plan would be one nobody read |
| Two milestones: raw capture first, enrichment second | Proposed | Proves the riskiest parts (payload, auth, Lambda to Neon) and collects real payloads before writing parsers |

## 6. Milestones and setup dependencies

### Milestone 1: tap to raw row in `capture_events`

| # | What | Depends on | Notes |
|---|---|---|---|
| 1 | AWS account, budget alert, admin access for Terraform | - | **Done 2026-10-25.** Budget alert first; a public URL is the one way this can cost money. `infra/bootstrap`: $5/month COST budget, emails at 80% actual and 100% forecasted. Terraform runs as SSO profile `admin` |
| 2 | Terraform state backend: S3 bucket with `use_lockfile` | 1 | **Done 2026-10-25.** No DynamoDB lock table needed. Bucket `kinji-v2-tfstate-271407076537` (versioned, SSE, public access blocked, TLS-only policy, noncurrent versions expire after 90 days); bootstrap state at `bootstrap/terraform.tfstate` |
| 3 | Neon project in `ap-southeast-1` | - | **Done 2026-10-27.** Can be done in parallel with 1-2. Created by hand in the console, not Terraform |
| 4 | Migrations: `users`, `api_tokens`, `capture_events` | 3 | **Done 2026-10-27** (`00001_init.sql`). goose, sequential SQL files in `db/migrations`, run over Neon's direct (unpooled) connection string |
| 5 | Per-component Postgres roles | 4 | **Done 2026-10-28** (`00002_roles.sql`: `ingest`, `mint_token`). Created NOLOGIN by SQL, login and password enabled by hand. Fixed 2026-11-07 (`00003_ingest_dedupe_select.sql`): `INSERT ... ON CONFLICT (dedupe_key)` also needs SELECT on the conflict-target column, so `ingest` got `SELECT (dedupe_key)`. The fake-store unit tests can't catch missing grants; only a real query as the real role does. 2026-11-12: `00004_capture_events_bank_sms.sql` widens the `capture_events.source` CHECK with `bank_sms` (Down fails if `bank_sms` rows exist, by design) |
| 6 | `cmd/mint-token` CLI | 4, 5 | **Done 2026-10-31.** `create` / `revoke` subcommands; connects as `mint_token` with the URL from SSM. Creates the user and prints a token once; replaces the web app's settings page for now. Token format (Decided): `kji_` + base64url (no padding) of 32 random bytes; `token_hash` is SHA-256 of the full string including the prefix. The prefix makes leaked tokens easy to grep and to flag in secret scanners |
| 7 | SSM SecureString with the ingest role's pooled connection string | 1, 5 | **Done 2026-10-28.** Also `/kinji-v2/mint-token/database-url` for the CLI, read at run time so the passwords live only in SSM. First resource in the main stack (`infra/main`, state key `main/terraform.tfstate`). Terraform creates `/kinji-v2/ingest/database-url` with write-only `value_wo = "placeholder"` and `value_wo_version = 1`; the real value is then set in the console. Write-only values never reach state, unlike `value` + `ignore_changes`, which still reads the decrypted value back into state on refresh. Bumping `value_wo_version` (or replacing the resource) resets it to the placeholder |
| 8 | Ingest Lambda code | 4 | **Done 2026-11-06.** Envelope body and milestone 1 dedupe key as in section 3 (Ingest Lambda). `internal/ingest` holds the handler behind a `Store` interface (tested with a fake store); `cmd/ingest` reads the connection string from SSM at cold start (parameter name from `DATABASE_URL_PARAM`) and uses a pgx pool with `MaxConns` 2. Responses: 405, 400 (bad body or source), 413 (over 16 KiB), 401 (every auth failure, one generic message), 500, and 202 with `status` `accepted`, `duplicate` or `dropped` (OTP-like payload, not stored). Dedupe key is SHA-256 of a `v1` tag, user ID, source and raw body, with separators. A failed `last_used_at` update is logged but still returns 202 |
| 9 | Terraform: IAM role, function, Function URL, reserved concurrency, log retention | 2, 7, 8 | **Done 2026-11-07** (`infra/main/lambda_ingest.tf`). Role can only write logs and read its own parameter. Function `kinji-v2-ingest`: arm64, timeout 10 s for Neon cold starts, reserved concurrency 5, log group created by Terraform with 14-day retention. Code is a local zip: `archive_file` zips `lambdas/build/ingest/bootstrap` (per-Lambda folder since 2026-11-14; was `lambdas/bootstrap`) and `source_code_hash` triggers redeploys, so the binary must be built before `plan`. How CI deploys code is open until step 17. Function URL with auth `NONE` (the bearer token is the auth) needs two permissions: `lambda:InvokeFunctionUrl` (condition: URL auth type `NONE`) and `lambda:InvokeFunction` limited to `invoked_via_function_url`, so the direct Invoke API stays closed. Verified with `curl`: accepted, duplicate, 401, 405, OTP dropped, `last_used_at` set |
| 10 | Wallet automation in Shortcuts | 6, 9 | **Disabled 2026-11-30**: built, but it wasn't working at all. The bank SMS automation (section 3) captures payments instead |

After step 10: pay normally for about a week and inspect real rows before writing parsers.

### Milestone 2: raw event to categorized transaction

| # | What | Depends on | Notes |
|---|---|---|---|
| 11 | SQS queue + DLQ | 2 | **Done 2026-11-09** (`infra/main/sqs.tf`). `kinji-v2-enrich`: standard, SSE-SQS, visibility 360 s (6x a planned 60 s enrich timeout), long polling 20 s, default 4-day retention, redrive after 5 receives. DLQ `kinji-v2-enrich-dlq`: 14-day retention, redrive-allow limited to the enrich queue. The redrive-allow policy is a separate `aws_sqs_queue_redrive_allow_policy` resource; setting it inline on the DLQ while the main queue's `redrive_policy` points at the DLQ is a dependency cycle |
| 12 | Ingest sends `{event_id}`; grant it `sqs:SendMessage` on that queue only | 9, 11 | **Done 2026-11-09.** Message body is `internal/queue.EventMessage` (`{"event_id": "<uuid>"}`), shared with enrich and the sweeper. Handler depends on a `Queue` interface (fake in tests); `cmd/ingest` implements it with the SQS client, a 2 s timeout per send, queue URL from `ENRICH_QUEUE_URL` (checked at cold start). Sent only for new rows: not for duplicates or dropped payloads. A failed send is logged with the event ID and still returns 202; the row stays `pending` for the sweeper. IAM: one extra statement, `sqs:SendMessage` on the enrich queue only (not the DLQ; SSE-SQS needs no KMS permissions). Verified with `curl`: accepted, then 1 message available on the queue |
| 13 | `transactions`, `transaction_sources`, `merchant_aliases`; enrich role | 4 | **Done 2026-11-14.** `00005_transactions.sql` adds `categories` (seeded), `transactions`, `transaction_sources` and `merchant_aliases` (see section 4 for the category, type and categorize-by-purpose decisions). `transaction_sources.capture_event_id` is the primary key, so an event links once and enrich's `ON CONFLICT (capture_event_id) DO NOTHING` makes redelivery harmless. `merchant_aliases` PK `(user_id, raw_name)` is the upsert target; `raw_name` is normalized in Go; a `user` row is never overwritten by an `llm` one. `00006_enrich_role.sql`: `enrich` NOLOGIN, SELECT on `capture_events` with UPDATE only on `status`, `attempts`, `last_error`, `processed_at` (raw payloads can't be changed), SELECT on `categories`, SELECT/INSERT/UPDATE on `transactions` and `merchant_aliases`, SELECT/INSERT on `transaction_sources`, no DELETE. Login, password and its SSM parameter wait for step 15 |
| 14 | LLM API key in SSM | 1 | **Done 2026-11-14** (`infra/main/ssm.tf`). `/kinji-v2/enrich/llm-api-key` (provider-neutral name; currently an Anthropic key) and `/kinji-v2/enrich/database-url` (placeholder until step 15 enables `enrich` login), both `SecureString` with write-only `value_wo`. Direct provider rather than Bedrock for now. Key named `kinji-v2-enrich`, pasted straight into the SSM console. Cost cap: prepaid API credits with auto-reload off (per-workspace spend limits are not generally available in the Anthropic Console); when credits run out, enrich fails, messages go to the DLQ and events stay in Postgres for redrive. Enrich's IAM read access to `/kinji-v2/enrich/*` comes with step 15 |
| 15 | Enrich Lambda with SQS trigger | 11, 13, 14 | **Done 2026-11-27** (`internal/llm`, `internal/enrich`, `cmd/enrich`, `infra/main/lambda_enrich.tf`). Logic is tested without AWS: `openaicompat` against an `httptest` server, `Validate` as a pure function, and the handler against an in-memory store and a fake extractor (rollback, redelivery, partial batches, deadline guard, aliases, and a check that logs never contain message content). `cmd/enrich` builds the handler once per cold start: both secrets from SSM (fails init if either is unset or still `placeholder`), a 2-connection pool with a ping, the LLM client with SDK retries off (SQS retries instead), and `InTx` via `pgx.BeginFunc`. `enrich` role given a login; its pooled URL is in SSM. Function `kinji-v2-enrich`: arm64, 60 s timeout, 128 MB, no reserved concurrency, 14-day logs. Role can write its logs, read the two enrich parameters, and receive/delete on the enrich queue only. Event source mapping: batch 5, `ReportBatchItemFailures`, `maximum_concurrency = 2` (at most 4 Neon connections and 2 LLM calls in flight). Verified on deploy: the 3 events already queued from step 12 testing were processed, 2 provisional and 1 needs_review, each on its first attempt; rows checked by hand in Postgres; queue and DLQ empty. Cold start 0.3-1.3 s, 2-3 s per record, 48 MB peak |
| 16 | Sweeper Lambda + EventBridge Scheduler | 11, 13 | **Done 2026-11-28** (migration `00007_sweeper_role.sql`, query `ListStalePendingEvents`, `internal/sweeper`, `cmd/sweeper`, `infra/main/lambda_sweeper.tf`). The SQS sender moved from `cmd/ingest` to `internal/queue` so ingest and the sweeper share it. Handler: one query (pending, older than 5 min, oldest first, at most 100), then one send per ID; a failed send is logged and the loop continues; a deadline guard (3 s margin) stops sending before the timeout. One `sweep done` summary line per run (found, sent, failed, skipped, more), and an error return when anything failed or was skipped, so the run counts in the Errors metric. Tested with a fake store and queue: query params, empty run, send failure, query failure, deadline guard (including mid-loop), and the summary line. `cmd/sweeper`: database URL from SSM (fails init if unset or still `placeholder`), 1-connection pool with a ping. Role `sweeper` given a login; its pooled URL is in SSM. Function `kinji-v2-sweeper`: arm64, 60 s timeout, 128 MB, reserved concurrency 1, 14-day logs, async retries off (`maximum_retry_attempts = 0`). Role can write its logs, read its one parameter, and `sqs:SendMessage` on the enrich queue only. Schedule `rate(1 hour)`, no flexible window, Scheduler retries off; Scheduler has its own role (trusts `scheduler.amazonaws.com` for this account only) that can invoke only this function. Verified on deploy: the first scheduled run failed at init on the placeholder (as designed); after the URL was set, the next run found and sent 13 stale pending events, enrich wrote all 13, and the run after found 0. Queue and DLQ empty. Cold start about 1.2 s (mostly the Neon connection), runs 20-230 ms, 39 MB peak |
| 17 | GitHub Actions: test, build, Terraform, migrations, via GitHub OIDC | after 9 | **Done 2026-11-30** (`.github/workflows/ci.yml`, `infra/bootstrap/github_oidc.tf`). Design in section 3 (CI/CD). `test` (vet, test, `sqlc diff`, fmt, validate both stacks), `plan` (builds the three binaries, saved plan plus zips as a 1-day artifact, summary line on the run page), `apply` (only when the plan has changes, `production` environment with me as required reviewer and deployments from `main` only, applies the saved plan). Every action pinned to a commit SHA, `contents: read` by default, one `terraform-main` concurrency group. OIDC provider, plan role (`kinji-v2-ci-plan`, read-only) and deploy role (`kinji-v2-ci-deploy`, permissions boundary plus explicit Denies) in bootstrap; the four `infra/main` roles carry the boundary (added from the laptop 2026-12-13; until then CI could deploy code but not change those roles' policies). Verified: plan role assumed from `main`, plan and approved apply ran in Actions. Migrations stay manual |

The notification trigger can be added any time after milestone 1: a second Shortcuts automation
on iOS 27 plus a `source` field in ingest. The enrich step then needs to parse notification text.

### Milestone 3: review in Telegram, and learning from corrections (Proposed 2026-11-30)

Design in section 3 (Review bot).

| # | What | Depends on | Notes |
|---|---|---|---|
| 18 | Look at why transactions land in review | 15 | **Done 2026-11-30.** 17 transactions: 12 provisional, 5 `needs_review` (29%, the baseline for row 24). All 5 for low confidence only: no failed checks, no transfers. Merchants: `MYACTIVESG PLUS` 3 (Health), `COS SG0002` 1 (Shopping), `Grab* A-A4COVHCGXACJAV` 1 (Transport); every guess looked right. Every confidence was exactly 0.60, so Haiku uses it as "not sure" rather than a calibrated probability (row 25). Rows 19 plus two `user` aliases would have left 1 of 17 in review (Grab). Grab should stay in review: its raw name has a per-payment reference, and "Grab*" covers rides, food and groceries, so no alias fits it |
| 19 | Enrich: a `user` alias also clears low confidence | 15 | **Done 2026-12-05**, checked on a real charge (`provisional`). Testable with aliases added by SQL, before the bot exists |
| 20 | `review_bot` Postgres role, queries, `internal/review` | 13 | **Done 2026-12-05** (`00008_review_bot.sql`, `queries/review.sql`, `internal/review`, `internal/merchant`); `llm_category` checked on a real charge. Pending reviews, approve, set category, remember merchant, spending by category over SGT date ranges. Fake-store tests, like enrich. Migration also adds `transactions.reviewed_at timestamptz` (NULL until you approve or correct it in the bot), so a human-checked transaction can be told apart from one enrich accepted on its own: reviewed rows are verified labels for evals (rows 25, 26), and `provisional` alone can't say which. Set by Approve and Change category, never by enrich. Also adds `transactions.llm_category text REFERENCES categories (name) ON UPDATE CASCADE`: the model's own category, captured **before** aliases are applied and never changed afterwards, because `category` gets overwritten by an alias or a correction. Then a reviewed row is a complete eval example (raw SMS, the model's guess, `confidence`, your answer), which row 25's calibration check needs. Needs an enrich change: keep the model's category in `Outcome` before `applyAlias`, and write it in the transaction insert (enrich's table-level INSERT grant already covers the new column; `review_bot` gets no UPDATE on it). Rows written before the migration keep NULL: whether an alias replaced their guess can't be recovered |
| 21 | Bot Lambda, stage 1: webhook, auth, `/review`, buttons, `/spend` | 20 | **Done 2026-12-13** (`00009_telegram_links.sql`, `internal/telegram`, `internal/bot`, `cmd/bot`, `infra/main/lambda_bot.tf`). `telegram_links (telegram_user_id bigint PRIMARY KEY, user_id uuid NOT NULL UNIQUE REFERENCES users ON DELETE CASCADE, created_at)`; SELECT for `review_bot`, INSERT for `mint_token`; `mint-token link-telegram --email <email> --telegram-id <n>` links an existing user. `internal/telegram`: minimal Bot API client (update types, `sendMessage`, `editMessageText`, `answerCallbackQuery`, HTML parse mode); the token never appears in errors or logs. `internal/bot`: `Handle` checks the secret header in constant time (401 otherwise, 405 for non-POST), then always returns 200 so Telegram never retries a failure; private chats only; unlinked senders get no reply (their taps are answered empty so the spinner stops). `/review` sends a header, up to 5 cards with [Approve] [Change category], and a [More] footer when there are more; `/spend` and `/spend last-month` total spending for the SGT month; anything else gets help. Buttons carry `callback_data` (`a:`, `c:`, `s:`, `r:`, `m`, at most 64 bytes, so category names are capped at 23 bytes); each tap re-fetches the row (the Lambda is stateless) and redraws the card in place; Change category shows a picker for the row's direction, then asks "Remember this merchant?" unless there is no merchant or it is a `GRAB*` one. Every tap is answered exactly once; already-reviewed and not-found are toasts, not logged errors. Data-derived text is HTML-escaped once; message text is never logged. Tested with fake service, sender and links (auth, ignored updates, commands, every tap path, failures), checked by planting bugs. `cmd/bot`: token, webhook secret and DB URL from SSM (fails init if unset or still `placeholder`), 2-connection pool with a ping, `InTx` via `pgx.BeginFunc`. `review_bot` given a login; its pooled URL is in SSM. Function `kinji-v2-bot`: arm64, 10 s timeout (raise to ~30 s for stage 2's LLM calls), 128 MB, reserved concurrency 2, 14-day logs, public Function URL (auth NONE; the secret header is the check). Role carries the permissions boundary and can write its logs and read its three parameters only; the first role created by CI. Webhook set with `setWebhook` (`secret_token`, `allowed_updates` message and callback_query). Verified from Telegram: help, `/review`, approve, change category with and without remember, `/spend` |
| 22 | Review alerts from enrich | 21 | Queue the bot consumes (Decided 2026-12-15, section 3 "Review alerts from enrich"). Steps: 22a queue, DLQ and IAM in Terraform; 22b enrich sends after a `needs_review` commit; 22c `GetTelegramIDByUserID` query and the bot's alert handler; 22d bot entry point routes SQS vs Function URL, event source mapping, reserved concurrency 3; 22e deploy and a real test (a PayNow arrives as a card) |
| 23 | Stage 2: query spec for typed questions | 21 | **Done 2026-12-19**, verified from Telegram with the typed questions (section 3 stage 2; `docs/superpowers/specs/2026-12-18-bot-typed-questions-design.md`). `TopTransactions` and `ListExpenseCategories` queries, `SpendingTotal` gains a merchant filter and a count; `review.Total`, `Top`, `ExpenseCategories`, `PeriodFromDates`; `llm.QueryParser` with a strict schema and prompt, `openaicompat.ParseQuery` sharing `Extract`'s request code; `internal/bot/questions.go` routes any non-command text to it. Bot gets its own `/kinji-v2/bot/llm-api-key`, Haiku, 15 s per try with one retry, Lambda timeout 30 s. No eval (Decided 2026-12-18): the header restates every reading, so a wrong spec is obvious in use; add one if misreads become common or before changing models. Tested with fake parser and service, checked by planting bugs |
| 23b | Stage 2: list transactions | 23 | **Done 2026-12-19**, verified from Telegram (`docs/superpowers/specs/2026-12-19-bot-list-transactions-design.md`). `list` intent ("show my food transactions last month", "my last 5 grab rides"); `ListTransactions` query (the rows `SpendingTotal` counts, both directions, `occurred_at DESC, id DESC`); `review.List` clamps to `MaxListRows` (100); the bot calls `List` then `Total` with the same filter and `formatList` fills one message: rows added while the HTML stays within 4000 UTF-16 units (an emoji is 2; counting runes overran with emoji merchants), refunds shown with `+`, footer `43 transactions · $412.30` or `Showing N of 43 · ...`. No [More] button (Decided 2026-12-19): the Lambda is stateless and Telegram returns only `callback_data` (64 bytes), so a page needs the filter and offset packed into it (about 27 bytes left for the merchant; no button when it doesn't fit) or a saved-query table. Add the packed button if one message is often not enough. No migration or infra change. Tested with fake service (budget filled with plain, HTML-heavy and emoji merchants), checked by planting bugs |
| 24 | Corrections as prompt examples in enrich | 19 | Measure the review rate before and after |
| 25 | Extraction eval on the corrected set | 21 | The section 7 extraction eval, with corrections as labels; also checks confidence calibration and sets the threshold |
| 26 | Stage 3, part 1: read-only assistant | 23 | **Done 2026-12-24**, live, checked by the owner in Telegram (section 3 stage 3; `docs/superpowers/plans/2026-12-24-bot-assistant.md`). `00013_bot_turns.sql`, `internal/assistant` (loop, tools, reply check), `internal/llm.Chatter`, `cmd/eval-bot` (90 of 90 runs on Haiku), the bot's SQL tested on a throwaway Postgres in CI. Replaces stage 2's `QueryParser` |
| 32 | Stage 3, part 2: changes by message | 26 | Approve, recategorize and rename from a typed message, each behind a Confirm button. Needs its own design |
| 33 | Add payments by message | 26 | **Deployed 2026-12-25.** The owner checked that questions still work; adding, correcting and the duplicate warning are not yet tried live (section 3 stage 3; `docs/superpowers/plans/2026-12-25-bot-add-payments.md`). `00014_payment_drafts.sql`, the `add_payment` tool, cards in `internal/bot/payments.go`, 21 more eval cases (150 of 153 runs on Haiku, no unwanted card) |
| 34 | Summaries and budgets | 26 | A weekly summary, category budgets and warnings. Needs its own design |
| 35 | Match bank messages to typed payments | 33 | **Deployed 2026-12-26**, not yet tried with a real purchase (section 3, Enrich Lambda; `docs/superpowers/plans/2026-12-25-duplicate-matching.md`). `00015_payment_matches.sql`, `internal/enrich/match.go`, `internal/review/match.go`, `internal/bot/matches.go` |
| 36 | iPhone app, part 1: log in and review | 29 | Design approved 2026-12-30 (`docs/superpowers/specs/2026-12-30-ios-app-design.md`). **Done 2026-12-30**, on the owner's iPhone. Native Swift app in `ios/`, using a JSON API on the web server. The later parts are in `docs/mobile-app-feasibility.md` |
| 37 | iPhone app, part 2: transactions | 36 | **Done 2026-12-30**, on the owner's iPhone. Design approved 2026-12-30 (`docs/superpowers/specs/2026-12-30-ios-transactions-design.md`). List, search every month, add, edit and delete |
| 38 | iPhone app, part 3: dashboard | 37 | **Done 2026-12-30**, on the owner's iPhone. Design approved 2026-12-30 (`docs/superpowers/specs/2026-12-30-ios-dashboard-design.md`). Spending summary, categories, week, trend and changes, from one new API route |
| 39 | iPhone app, part 4: chat | 26, 33, 38 | **In progress:** the Lambda and the API are built, the app is next. Design approved 2026-12-31 (`docs/superpowers/specs/2026-12-31-ios-chat-design.md`). The bot's assistant in the app, through a new read-only Lambda that the web server calls. The conversation is never stored |

### Milestone 4: web app (Decided 2026-12-20)

Design: `docs/superpowers/specs/2026-12-19-web-app-design.md`. Rows 24 and 25 wait until after it.

| # | What | Depends on | Notes |
|---|---|---|---|
| 27 | Foundation | 20 | **Done 2026-12-22**, live at the domain and checked there (HTTPS, login, logout, login guard, sign-up refused). `/web` scaffold (TanStack Start, Mantine, Biome), Better Auth tables and `app` role migrations, `set-password`, login, authenticated shell, Docker image, CI, deploy to a new droplet (`infra/droplet`) replacing Kinji, `/web` commands in CLAUDE.md |
| 28 | Transactions page | 27 | **Done 2026-12-24**, live, confirmed by the owner (`docs/superpowers/plans/2026-12-23-web-transactions.md`). Grid, filters in the URL, edit drawer (rename, recategorize, remember, optimistic concurrency on `updated_at`), delete, add. SQL is tested on a throwaway Postgres as the `app` role (`npm run test:db`), also in CI |
| 29 | Web review inbox | 28 | **Done 2026-12-24**, live (`docs/superpowers/plans/2026-12-24-web-review.md`). `needs_review` cards: approve, recategorize (remember), edit in the shared drawer, delete; count in the sidebar. A failed refresh keeps the page and unsaved edits; login returns to the page you were on |
| 30 | Dashboard | 27 | **Done 2026-12-24**, live (`docs/superpowers/plans/2026-12-24-web-dashboard.md`). Any month: headline, stat cards, categories, trend, week, changes, merchants, recent. The current month is compared with the same days of the one before. One query, arithmetic in pure functions; a test runs the bot's own `/spend` SQL to keep the totals equal. Other currencies get their own panel and are never converted |
| 31 | Settings | 27 | **Done 2026-12-24**, live (`docs/superpowers/plans/2026-12-24-web-settings.md`). Tokens (create, shown once, revoke), remembered merchants, categories (replaced `db/data/categories.sql`; Food, Credit and Transfer keep their name and type) and Telegram linking (`00012_telegram_link_codes.sql`, bot `/start <code>`, `TELEGRAM_BOT_USERNAME` on the droplet) |

## 7. Evals and measurement

- **Capture accuracy:** each monthly statement grades real-time capture. Report matched,
  missed (on statement, never captured), and flagged (captured, not on statement), per source.
- **Source comparison:** after a few weeks of running both triggers, compare which source
  caught which payments and how late. Decide from data whether the Wallet trigger is still needed.
- **Extraction accuracy:** amount, merchant, and card extracted from notification text, checked
  against confirmed transactions.
- **Categorization:** user corrections in the review inbox (the Telegram bot for now) are
  labelled data.
- **Confidence calibration:** at the threshold, what share of auto-accepted transactions were
  later corrected? Sets the threshold from data instead of the guessed 0.7.
- **Learning curve:** review rate per week, before and after merchant memory and prompt examples.
- **Bot questions** (`lambdas/cmd/eval-bot`, 2026-12-24): 30 questions, 7 of them real, each with
  the searches that count as right, asked 3 times each with the real model on invented data. Scored
  on the searches and their arguments, plus words a reply must not contain; the wording is read by
  eye. Gate: every real question passes every time, and 90% of all runs. Haiku passed 90 of 90.
  The instructions were tuned on these same questions, so add each one the bot gets wrong in use.
- Later: tracing and cost per event; a local model for extraction compared against the API on
  the same eval set; possibly fine-tuning a small categorizer on accumulated corrections.

## 8. Later slices

### Statement reconciliation (next after Apple Pay)

Kinji's PDF extraction becomes reconciliation, and runs asynchronously: upload PDF to S3, the
S3 event triggers a Go Lambda that extracts and reconciles, the UI polls for status. (Kinji
parsed synchronously inside the upload request, which can exceed serverless request limits.)

Match statement lines to provisional transactions on: same card, exact amount (or close for
foreign currency), date within a couple of days, similar merchant name. Matched become
`confirmed`; unmatched statement lines are inserted as missed captures; unmatched provisional
transactions become `flagged`.

### Other payment flows

| Flow | Likely capture channel | Notes |
|---|---|---|
| Apple Pay tap (credit cards) | Wallet trigger, Wallet/bank notification, bank SMS | Current focus; bank SMS working (Wallet trigger disabled) |
| Apple Pay in apps and websites | Bank SMS (Wallet trigger does not fire) | SMS automation, working since 2026-11-12 |
| PayNow QR, NETS QR | Bank outgoing-payment alert | Current focus: OCBC account SMS, working since 2026-12-15. Payee is often the business's registered name or a NETS terminal code, not the stall name: merchant aliases (Remember in the bot) |
| Shopee / Lazada | Order confirmation (email or app notification) + card/wallet alert | One charge, many items; vouchers mean item prices don't sum to the charge; refunds come later |
| SimplyGo EZ-Link top-up | Card alert or top-up receipt | Count the top-up as transport spend, never also the fares |
| PayNow to friends (bill splits) | Bank outgoing-payment alert | Captured by the OCBC account SMS since 2026-12-15; every person-to-person transfer goes to `needs_review`, and the bot's Change category is the "what was this for?" prompt. Categorized by purpose: your share is an outflow in e.g. Food, a friend's repayment an inflow in Food (section 4), so totals need no link; linking a repayment to the original charge for display is open |
| GIRO deductions (insurance) | Expected entry from schedule; bank alert if sent | Confirm on match; flag if amount changes or it is missing |

Singapore banks must send outgoing-payment alerts above a user-set threshold (MAS E-Payments
User Protection Guidelines); setting the threshold to the minimum makes alerts a reliable channel.

### Telegram bot: linking through the web app (built 2026-12-24)

The bot itself moved to milestone 3 (section 3, Review bot). It is multi-user from the start:
links live in `telegram_links` (row 21), created from the settings page or by
`mint-token link-telegram`. No password login:
Telegram identifies the sender of every update (numeric user id), and the webhook's secret
token proves the update came from Telegram. Auth is a one-time link from a logged-in web
session: settings page issues a short-lived, single-use code as `t.me/<bot>?start=<code>`; the
bot receives `/start <code>` and stores telegram user id ↔ `users.id`. Unlinked senders get nothing,
unless they send a code-shaped `/start`: then the bot says whether it worked, never why not.

- Link storage: the `telegram_links` table (Decided 2026-12-06, row 21); `users` does not change.
  A Better Auth `account` row (`provider_id = 'telegram'`) was the alternative; revisit only if
  Better Auth needs to see the link. Codes are in `telegram_link_codes` (`00012`), as
  hashes, one per user, valid once for 10 minutes. Unlinking also cancels an open code.
- `users.email` is NOT NULL, so Telegram-only sign-up without an email is not supported. Linking
  an existing account is the intended flow.
- Questions were first planned (2026-11-14) as LLM tool use over fixed sqlc queries with a
  read-only role. Superseded 2026-11-30 by the staged design in section 3 (Review bot): the
  bot now also writes (reviews), with its own limited-write role, and the tool-use loop is the
  last stage, not the first.

## 9. Open questions

- What does the Wallet trigger actually send for `amount` (e.g. "S$12.30" vs "12.3"),
  `merchant`, and `name`? How do overseas charges look? Answer from real `capture_events` rows.
- ~~Does the Wallet transaction trigger fire for online and in-app Apple Pay?~~ Answered
  2026-11-11: no, in-person taps only. The bank does send an SMS for the card in use, so online
  purchases are covered by the SMS automation (section 3), added 2026-11-12 before milestone 2
  so SMS rows collect alongside Wallet taps while waiting for real data.
- Do the Wallet app and each card issuer's app send a notification for in-app and web
  Apple Pay? What does the text look like?
- Can the iOS 27 notification trigger target the Wallet app on this phone?
- Time window for matching two automatic sources, given Wallet records can arrive hours late. (Typed
  payments use the day before to the day after, row 35.)
- LLM provider and model for enrich. Proposed 2026-11-14: Anthropic direct, Claude Haiku 5.5 with
  structured output (category enum built from `categories`), since it is short extraction at
  ~300 events/month (cents per month); Claude Sonnet 5.5 for the Telegram bot's tool use. Effort
  can't be set through the OpenAI compatibility layer, so Haiku runs at its default. Confirm with
  an eval on 30-50 labelled real events, comparing shortlisted models (possibly OpenAI or Gemini
  paid tiers, or Bedrock, which would replace the API key with IAM and fall under the AWS budget
  alert). Pick the cheapest model that clears the accuracy bar; fix category descriptions before
  upsizing.
  - Stay with Anthropic as the first target (Proposed 2026-11-17): the key, prepaid cap and
    auto-reload-off setup already exist, and any small model is cheap enough at this volume that
    accuracy on real messages (only known after evals) is what decides. Flexibility comes from
    the `Extractor` interface and env config, not the starting provider, so switching later costs
    the same. Risk: Anthropic describes its compatibility layer as not production-ready; if it
    breaks, add a native adapter or point the config at another provider.
  - Second provider is an eval candidate, not a decision: run the same labelled events through
    one other OpenAI-compatible endpoint (e.g. OpenAI's own API, the reference implementation
    `openai-go` targets). This also proves the swap works. Each new provider is another company
    that receives bank SMS text, plus a new key and spend cap.
  - Not now: OpenRouter (one key for many models, handy for broad evals, but a middleman that sees
    financial messages, plus a markup); self-hosted Ollama or vLLM (keeps data local, but needs
    always-on or GPU compute, which costs money at rest; not worth it at this volume).
- What counts as "spending" in the bot's totals (Proposed 2026-11-30): outflows minus inflows
  in `expense` categories, so refunds and friends' repayments net out (section 4); `transfer`,
  `income` and `credit` excluded. Open: whether `needs_review` rows count (proposed: yes, with
  a "includes N unreviewed" note).
- Bill splits paid by PayNow: when reviewing a transfer you paid for a group, is the whole
  amount the category's outflow (with friends' repayments as inflows later), or only your share?
  The section 4 rule implies the whole amount; confirm before the bot's review flow handles
  transfers.
- ~~Exact-match aliases may not fit merchants whose raw name varies per payment~~ Answered
  2026-11-30 (row 18): exact match is enough for now. The one varying name, Grab, is also
  multi-purpose (rides, food, groceries), so it shouldn't be remembered at all; the bot's
  "Just this once" option covers it. `COS SG0002` may vary by store; revisit prefix aliases only
  for a single-purpose merchant that shows the problem.
- ~~TS DB library (Drizzle vs Kysely)~~ Answered 2026-12-20: neither; plain SQL with postgres.js
  and hand-written row types (section 3, Web app).
- ~~Confirm Better Auth when the web app starts~~ Confirmed 2026-12-20.
- Whether to add a custom domain for ingest later (Function URLs need CloudFront for that).
  The raw Function URL is stable for the life of the function, so it is fine in the Shortcut for now.

## 10. Rejected alternatives

| Alternative | Why not |
|---|---|
| Evolve Kinji in place | Owner wants one language for UI and server and a clean rework |
| Shortcut posts to the web app's ingest route | Capture would depend on the droplet being up |
| Shortcut sends directly to SQS | Shortcuts can't realistically sign AWS requests, and storing an AWS secret on the phone is a bad idea; the only copy would live in SQS (max 14 days) |
| API Gateway to SQS service integration | API keys aren't meant for auth; raw event wouldn't reach Postgres until the worker runs |
| AWS Aurora / RDS for Postgres | Puts the DB in a VPC, so the Lambdas join the VPC and then need a NAT gateway to reach the LLM API, which costs more per month than the droplet |
| Postgres self-hosted on the droplet | Lambda has no fixed outbound IP, so 5432 would be open to the internet; backups become manual. Viable only if the worker writes results back through an app endpoint instead of the DB |
| DigitalOcean managed Postgres | Paid (from about $15/month) with the same Lambda access problem |
| ~~Native iOS app now~~ | Reversed 2026-12-30 (row 36): the owner wants an app that is easier to reach than the Telegram bot and may replace it. Capture stays with the Shortcut |
| Synchronous LLM call in ingest | The Shortcut runs at the payment terminal; ingest must be fast and never lose an event because the LLM is slow |
