# Ingest

**Job:** receive a message from the iPhone, store it unchanged, and put its ID on a queue. It never
reads the amount or the merchant.

**Triggered by:** the iPhone Shortcut, which calls ingest's public URL.

**Input:** a JSON message with a `source`, such as `bank_sms`.

**Output:** a row in `capture_events` with status `pending`, and its ID on the enrich queue.

## Steps

Code: [`handler.go`](../../lambdas/internal/ingest/handler.go), `Handle`.

1. Refuse anything that isn't a `POST`, or has a body over 16 KiB.
2. Check the token, which says whose message this is.
3. Check that the body is JSON with a known `source`.
4. Drop it if it looks like a one-time code.
5. Store it. If it is a duplicate, stop here.
6. Put its ID on the queue.
7. Reply `202`.

```mermaid
flowchart TD
    phone[iPhone Shortcut] --> request{"POST, up to 16 KiB?"}
    request -- no --> bad["4xx: nothing stored"]
    request -- yes --> token{"Valid token?"}
    token -- no --> bad
    token -- yes --> source{"Known source?"}
    source -- no --> bad
    source -- yes --> otp{"Looks like a one-time code?"}
    otp -- yes --> dropped["202 dropped: nothing stored"]
    otp -- no --> store[("Store in capture_events")]
    store -- fails --> error["500: nothing stored"]
    store -- already there --> duplicate["202 duplicate: not queued"]
    store -- new --> queue["Put its ID on the queue"]
    queue --> accepted["202 accepted"]
    queue -. "if this fails, the sweeper queues it later" .-> accepted
```

## Rules

### The token: is this request from me?

Ingest has a public URL, so every request must carry a token in its `Authorization` header.
Code: [`token.go`](../../lambdas/internal/token/token.go),
[`handler.go`](../../lambdas/internal/ingest/handler.go) (`Handle`, `activeToken`).

1. Check the token's shape: it starts with `kji_` and is 47 characters long.
2. Hash it with SHA-256.
3. Look for that hash in `api_tokens`. The row says which user sent the message.

**Only the hash is stored.** Someone who steals the `api_tokens` table can't send payments. They would
have the hashes, not the tokens, and ingest hashes whatever it is sent, so sending a hash doesn't match.

**The shape is checked first** so that a bad request stops straight away, without a database query.

**If the phone is lost, revoke the token** in Settings. The lookup only accepts rows where
`revoked_at IS NULL`, so the next request gets a 401.

### The one-time code check: is this a login code?

Banks also send login codes by SMS, and the Shortcut may forward them. They must never be stored.
Code: [`otp.go`](../../lambdas/internal/otp/otp.go).

A message is dropped if its body has both:

- a keyword, such as "OTP", "passcode" or "do not share"
- a code: 4 to 8 digits in a row, or two halves like `123 456`

**The keyword does most of the work.** The check covers the whole body, and every body has a
`received_at` date. Its year already counts as a code.

**It can drop a real purchase.** "SGD 25.00 at SHOP. Do not share your card details" is dropped. That is
the better mistake: a leaked login code lets someone into an account, but a lost purchase can be typed
to the bot. The drop is silent, with only a log line, so nothing tells you to do that.

### The duplicate check: have I stored this before?

The phone may send the same request twice, for example after losing its connection.
Code: [`dedupe.go`](../../lambdas/internal/ingest/dedupe.go).

Ingest hashes the user, the source and the whole body into a key. The database allows each key once, so
a second insert does nothing.

**Two real purchases are both stored**, even for the same amount at the same shop. Their `received_at`
differs, so their keys differ.

**It only catches exact copies.** If the Shortcut runs twice for one SMS, `received_at` differs and both
are stored. That becomes two transactions, and nothing later catches it.

**A duplicate still gets a `202`.** An error would tell the phone that sending failed, so it might try
again. The message is already stored, so there is nothing to retry.

## When it fails

| What fails | Reply | What happens next |
|---|---|---|
| Bad request, token or source | `4xx` | Nothing is stored. |
| Storing | `500` | There is no copy, so the phone must send it again. |
| Queueing | `202` | The message is safe in the database. The sweeper queues it within about an hour. |

**Sending it again doesn't fix a queueing failure.** The second copy is a duplicate, so ingest stops
before the queue. Only the sweeper fixes it.

**Ingest doesn't call the LLM itself.** The phone would have to wait for it, and a failed call would need
the phone to try again. With a queue, ingest replies quickly and the retry happens without the phone.

## Check yourself

1. Someone steals the `api_tokens` table. Why can't they send payments?
2. Which kind of duplicate does ingest miss?
3. Storing works but queueing fails. How does the message still get processed?
