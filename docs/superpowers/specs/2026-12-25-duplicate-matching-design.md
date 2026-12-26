# Automatic duplicate matching

Status: Approved 2026-12-25. Closes the gap left by `2026-12-25-bot-add-payments-design.md`.

"My call" marks a choice the user hasn't discussed.

## Intent

One purchase counts once, even when kinji hears about it twice, so the totals can be trusted without
hunting for duplicates. Today a payment typed in Telegram or on the web is counted again when its bank
message arrives.

## Goals

- A bank message for a payment you already added is attached to it. No second payment is created.
- You are told about every match, and one tap undoes it.
- The matching rule lives in one place, so statement import can reuse it later.

## Not in this part

- Different amounts: "RM 20 lunch" charged in SGD, tips, a bill typed as your share only.
- Two bank messages about one purchase. Only bank SMS is captured today, so this hasn't come up.
- Bank message first, typed payment second: the Add card already warns about that.
- Merging duplicates that already exist. Delete those on the web.
- Statement import.

## Must never happen

- A bank payment that disappears: it is saved by itself, or attached to one of your payments.
- One of your payments absorbing two bank messages.
- A match changing your amount, name, category, note or date.
- Merchants, amounts or notes in the logs.

## Approaches

- **A. Match on arrival (chosen).** Enrich attaches the bank message instead of creating a payment.
  Totals are never wrong, even briefly, and only merchant searches change (they also look at the
  bank's name). Undoing needs the bank's details,
  so they are kept in a small table.
- **B. Save both, hide one.** Undo is easy, but every total, list and chart in the bot and the web app
  must skip hidden rows, and one that doesn't is wrong.
- **C. Let the model decide.** It could compare names, but it costs more, is harder to test, and its
  mistakes are hard to explain.

The user picked A, and to be told about each match with a way to undo it.

## What it looks like

```
Bot:  🔗 Matched with a payment you added
      Dinner with mum  $42.50
      Thu 24 Dec · Food
      Bank: RESTAURANT X PTE LTD · 1234
      [Not the same]

(tap Not the same)
Bot:  Kept as two payments
      Dinner with mum  $42.50
      Thu 24 Dec · Food

      RESTAURANT X PTE LTD  $42.50
      Thu 24 Dec · Food
```

If the bank's payment needs review, its usual review card follows.

## The rule

A bank message matches a payment when all of these hold:

- You added it yourself, in Telegram or on the web, and no bank message is attached to it.
- The amount, currency and direction are the same.
- It is dated from the day before the bank message arrived to the day after, in Singapore time. This is
  the window the Add card uses.
- Its note doesn't contain the word "cash": the bank can't know about that one.

Names aren't compared: "Dinner with mum" never looks like "RESTAURANT X PTE LTD".

Nothing is matched when the bank message's amount, currency or direction failed one of enrich's checks.

**When several match, the closest in time is used. This differs from what was discussed (asking).**
They all have the same amount and direction, so the overall total is right whichever is chosen, and when
the second bank message arrives it takes the other one. Asking would mean counting the payment twice
until you answer. The worst case is the bank's name attached to the wrong one of two equal payments.

## What a match does

In the same database transaction that finishes the bank event:

1. The event is linked to your payment (`transaction_sources`, which already allows several per
   payment).
2. Your payment gains the bank's raw merchant name and card. Everything else stays as you wrote it.
3. The bank's version is saved in `payment_matches`.

No review alert is sent, even if the bank's payment would have needed one: you already said what it was.
The bot is sent a match alert through the existing alerts queue.

The merchant is remembered from the bank message as it is today. Your typed name and category are
**not** learned for that bank name, because "Dinner with mum" isn't what the restaurant is called.
*(My call.)*

## Not the same

In one database transaction: the match is locked and checked, the bank's payment is created exactly as
it would have been without the match, the event link moves to it, and the raw name and card are removed
from yours. A second tap redraws the message and says "Already kept as two". The button doesn't expire. *(My call.)*

If you changed your payment since, those changes stay: the bank's payment comes from the saved details.
If you deleted it, there is nothing left to split, and the bot says so.

## Storing it

New table `payment_matches`, migration `00015`:

| Column | Notes |
|---|---|
| `capture_event_id` | primary key: one match per bank message |
| `user_id` | references `users`, deleted with the user |
| `transaction_id` | your payment; the row goes when the payment is deleted |
| the bank's payment | the columns enrich writes to `transactions` |
| `state` | matched or separated |
| `created_at` | timestamptz |

**Permissions**

- `enrich`: INSERT on `payment_matches`. It can already update transactions.
- `review_bot`: SELECT and UPDATE of `state` on `payment_matches`; UPDATE of `transaction_id` on
  `transaction_sources`; INSERT and UPDATE of a few more transaction columns (raw name, card, and the
  model's category and confidence). It still can't change a saved amount or delete a transaction.

**At the same moment:** matching, Add and Not the same take one lock per user. Two bank messages can't
take the same payment, and a payment added while its bank message is being read is either matched or
warned about.

## When something fails

- Enrich is retried as today. The event is finished in the same transaction as the match, so a retry
  can't match twice.
- If the match alert can't be queued, the match stays and the failure is logged, as for review alerts.
  You wouldn't be told about that one. *(My call: rare, and the total is still most likely right.)*
- Without a linked Telegram account, matches happen without a message.

## Testing

- The rule and the undo run on a real Postgres as the real roles: each condition just inside and just
  outside, the closest of several, two bank messages at once, Add at the same time as a bank message,
  Not the same tapped twice, and a payment edited or deleted since.
- After every match and undo, a test compares the totals with the expected ones.
- No model call or instruction changes, so there is no new eval.

## Logs

Enrich gains the outcome `matched`. The bot logs that the button was tapped. IDs only.

## Rollout

1. The migration first; the current Lambdas ignore it.
2. Deploy. It applies to bank messages that arrive from then on.
3. Check with a real purchase: type it before the bank message arrives.

Going back means reverting the commit. Payments already matched stay as they are.

## Left to the builder

SQL, Go names, the alert's format, the callback code, and small wording.
