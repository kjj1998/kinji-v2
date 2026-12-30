# Enrich

**Job:** turn a stored bank message into a transaction.

**Triggered by:** the enrich queue, up to 5 events at a time.

**Input:** an event's ID.

**Output:** a new transaction, bank details added to a payment you typed, or a discarded event.

```mermaid
flowchart LR
    queue[["Enrich queue"]] --> llm("Ask the LLM")
    llm --> check("Check the answer")
    check -->|money moved| alias("Apply the<br/>remembered merchant")
    check -->|no money moved| discarded["Discarded"]
    alias --> match("Did you already<br/>type this payment?")
    match -->|yes| attached["Bank details added<br/>to your payment"]
    match -->|no, no problems| provisional["Saved as<br/>provisional"]
    match -->|no, has problems| review["Saved as needs review,<br/>and the bot asks you"]

    classDef step fill:#dbeafe,stroke:#2563eb,color:#1e3a8a
    classDef store fill:#dcfce7,stroke:#16a34a,color:#14532d
    classDef stopped fill:#fef3c7,stroke:#d97706,color:#78350f
    class llm,check,alias,match step
    class queue,attached,provisional store
    class discarded,review stopped
```

## The LLM call

Enrich makes one LLM call per message, to turn free text into fixed fields.
Code: [`prompt.go`](../../lambdas/internal/llm/prompt.go),
[`schema.go`](../../lambdas/internal/llm/schema.go),
[`client.go`](../../lambdas/internal/llm/openaicompat/client.go).

**It sends:**

1. Instructions and the category list, as the `system` message.
2. The bank message, its source and when it arrived, as the `user` message.
3. A JSON schema that the reply must follow.

**It gets back** 10 fields: kind, direction, amount, currency, card, date, merchant (as written and cleaned
up), category and confidence.

**The schema controls the shape, not the truth.** It makes sure `amount` is a string, not that it is the
right amount. Go checks the values afterwards.

**The amount, card and raw merchant are copied exactly,** so that Go can look for them in the message.

**The merchant comes back twice.** `merchant_raw` ("TOAST BOX SG") can be checked against the message.
`merchant` ("Toast Box") is nicer to read, but can't be.

**The date is asked for but not used.** The model gets the arrival time to help it read "11/12/26" the right
way round. For now, the transaction is saved with the arrival time instead, because most messages arrive
within seconds of the payment.

**Each call stands alone.** The model remembers nothing, so one message can't affect how the next is read.

**If the call fails,** enrich returns an error and the queue tries again. A timeout (20 seconds), a cut-off
reply, a refusal and broken JSON all count as failures.

## Checking the answer

Go checks the reply before anything is saved.
Code: [`validate.go`](../../lambdas/internal/enrich/validate.go), `Validate`.

| Result | When | What happens |
|---|---|---|
| Discard | The kind is `declined`, `other` or unknown | No transaction is saved |
| Needs review | At least one check failed | Saved, and the bot asks you |
| Provisional | Every check passed | Saved without asking |

| Field | Sent to review if |
|---|---|
| Direction | It doesn't fit the kind, such as a purchase with money coming in |
| Amount | It is missing, isn't a valid amount, or isn't in the message |
| Currency | It isn't 3 capital letters (SGD is used instead) |
| Card | It isn't 4 digits, or isn't in the message |
| Merchant | It is missing, or the raw name isn't in the message |
| Category | It is missing, or isn't in the list |
| Confidence | It is below 0.7, or outside 0 to 1 |
| Kind | It is a transfer: these always go to review |

**A failed check never loses a payment.** The money was probably spent, so it is saved for you to fix.
Trying again wouldn't help much: the same message would probably get the same answer.

**The checks don't catch everything:**

- **The wrong number from the right message.** If the model returns the available balance instead of the
  amount, the number is in the message, so the check passes.
- **A believable wrong category.** "Travel" for a meal is a real category, so only the confidence could send
  it to review.

## Remembered merchants

A remembered merchant is an **alias**: a raw name with the merchant and category to use for it.
Code: [`alias.go`](../../lambdas/internal/enrich/alias.go).

After the checks, enrich looks for an alias:

1. Tidy the raw name: capital letters, single spaces.
2. If there is an alias, use its merchant and category instead of the model's.
3. If you made the alias, also clear the problems it answers: a missing or unknown category, a transfer to a
   person, and low confidence.
4. If there is no alias and every check passed, save the model's answer as one, together with the payment.

| Origin | Saved when | Clears problems? |
|---|---|---|
| `llm` | A new merchant's message passes every check | No: it is only the model's earlier guess |
| `user` | You choose to remember a merchant, or edit one in Settings | Yes: you already said what it is |

**Your answer wins.** It replaces an `llm` alias. The model never overwrites an alias that exists.

**A wrong first answer sticks.** If the model confidently picks "Travel" for a restaurant, every later visit
gets Travel too, without a review. Fix it on the web app: edit the merchant in Settings, and correct the
payments already saved.

**An alias says nothing about the amount.** If the amount check fails, the payment still goes to review.

## Matching a payment you typed

If you told the bot about a payment before its bank message arrived, enrich adds the bank's details to your
payment instead of saving a second one.
Code: [`match.go`](../../lambdas/internal/enrich/match.go),
[`payment_matches.sql`](../../lambdas/internal/db/queries/payment_matches.sql).

A typed payment matches only if:

- the amount, currency and direction are exactly the same
- it is dated the same day, the day before or the day after, in Singapore time
- it has no bank message yet
- its notes don't contain the word "cash"

If several match, the closest in time wins. If the amount, currency or direction failed its check, enrich
doesn't look.

**Merchant names aren't compared.** You type "chicken rice"; the bank writes the shop's registered name.

**So it can match the wrong payment.** If you pay $5 cash for lunch without noting it as cash, then $5 by card
for coffee, the coffee is attached to the lunch. Tap **Not the same** in the bot to separate them.

**Your payment wins.** Its merchant, category and time stay, and the bank's raw name and card are added. The
bank's version is kept in `payment_matches`, so "Not the same" can save it as its own payment.

## Running it safely

Code: [`handler.go`](../../lambdas/internal/enrich/handler.go), `process`.

**Everything is saved together or not at all:** the payment, its link to the event, the alias and the `done`
status are one database transaction.

**The LLM call comes first, outside that transaction,** so a slow reply doesn't hold a lock.

**Two locks prevent duplicates:**

| Lock | Protects against |
|---|---|
| `LockCaptureEvent` | The same message being handled twice at once |
| `LockUserPayments` | A bank message arriving just as you add the same payment in the bot |

The web app's Add form doesn't take the second lock, so that clash is still possible there.

**One failure doesn't hold up the others.** Only the events that failed go back to the queue.

**Alerts go out after saving.** If one can't be sent, the payment is still saved, and still shows up under
review if it needs one.

## Check yourself

1. The model returns the available balance instead of the amount. Which check catches it?
2. The model confidently picks the wrong category for a new shop. What happens on your next visit?
3. Why does enrich check the event's status again after the LLM call?
