# Add payments by message (row 33)

Status: Approved 2026-12-25. Builds on the assistant in `2026-12-24-bot-assistant-design.md`.

"My call" marks a choice the user hasn't discussed.

## Intent

Record any payment the automatic capture misses, by typing it to the bot: cash, bank transfers,
cards that aren't on the phone, a friend paying back, foreign cash, something remembered days later.
The web app can already add a payment, but only in SGD, and it means opening the site and filling in a form.

## Goals

- Type a payment the way you'd say it, and save it with one tap.
- Nothing is saved without that tap.
- Warn when the payment looks like one already recorded.
- Questions keep working as they do today.

## Not in this part

- Changing or deleting saved transactions by message (row 32). Use the web app.
- Merging duplicates. Bank messages that arrive **after** you add a payment by hand still create a
  second one: enrich doesn't compare payments yet (design.md, cross-source matching).
- Receipts, photos, voice, recurring payments, splitting a bill, converting currencies.

## Must never happen

- A payment saved without a tap, or saved twice by a double tap or a resent update.
- An amount the user didn't type.
- The bot saying a payment is saved when it isn't.
- Message text, merchants or amounts in the logs.

## Approaches

- **A. The assistant gets an "add payment" tool (chosen).** Natural typing and follow-ups ("make it
  45"). It can misread a question as a payment, but that only shows a card you can cancel.
- **B. A separate `/add` command.** Never misread, but you have to remember it, and no follow-ups.
- **C. Send the text through ingest and enrich.** Reuses the most code, but it is built to read bank
  messages and saves before asking.

The user picked A.

## What it looks like

```
You:  dinner with mum 42.50 cash yesterday
Bot:  Add this payment?
      Dinner with mum  $42.50
      Thu 24 Dec · Food
      Note: cash
      ⚠️ Looks like one you have: 24 Dec  Restaurant X  $42.50
      [✅ Add]  [✏️ Change category]  [Cancel]

(tap Add)
Bot:  Dinner with mum  $42.50
      Thu 24 Dec · Food
      Note: cash

      ✅ Added

You:  alex paid me back 15 for dinner
Bot:  Add this payment?
      Alex  +$15.00
      Fri 25 Dec · Food
      ...

You:  make it 18
Bot:  (the card above changes to "Replaced", and a new one shows +$18.00)

You:  bought groceries
Bot:  How much was it?
You:  23.40
Bot:  (card: Groceries  $23.40)
```

Go writes every card. A finished card keeps its details and loses its buttons.

## How it works

1. The model calls a new tool, `add_payment`, once per payment (at most 5 per message).
2. Go checks every argument (below). If one fails, the model is told which and may try again or ask.
3. `internal/assistant` returns the checked drafts with its answer. **It still writes nothing.**
4. The bot looks for likely duplicates, saves the drafts and sends one card each.
5. **Add** writes the transaction. **Change category** opens the usual picker, then returns to the
   card. **Cancel** closes it.

A message can both add and ask ("lunch 8.50, how much on food this month?"): the cards and the
figures are sent separately, and the figures don't include the unsaved payment. *(My call.)*

### `add_payment` arguments

| Argument | Rule |
|---|---|
| `amount` | A string such as "42.50". The number must be in the user's message, or in a remembered one for a follow-up. Above 0, at most 9,999,999.99, at most 2 decimals |
| `currency` | Three letters. SGD unless the user says otherwise ("RM 20" is MYR). Shown on the card, never converted |
| `direction` | Money out, or money in |
| `merchant` | Who or what it was for, as the user put it: "Lunch", "Alex". At most 200 characters |
| `category` | One that exists and fits the direction, or none if unclear |
| `date` | Today by default. Not in the future, and at most a year back |
| `note` | Anything else worth keeping, such as "cash". Optional |
| `replaces` | When correcting a card: the merchant written on it. Optional |

- **The amount check** means "split 60 three ways" and "twenty dollars" make the bot ask, because 20
  isn't in the message. *(My call: asking is better than a wrong amount.)*
- **Categories:** a merchant you've taught the bot to remember (by its bank name or its clean name) uses its category, ahead of the
  model's. With no category, the card offers only [Pick a category] and [Cancel], because a payment
  without one counts in no total. A correction ("make it 9") keeps the category you picked on the old
  card, unless the correction changes the category too.
- **Money in** follows the project's rule: a friend's repayment or a refund goes in the original
  category, so it reduces that spending. Salary is Income, cashback is Credit.
- **Time:** a payment made today gets the time of the message, an earlier one gets 12:00 Singapore
  time. *(My call.)*

### Duplicate warning

Go looks for transactions of the same user, amount, currency and direction, from the day before to
the day after, whatever their status. It shows the closest up to 3. It only warns: two $1.60 bus
rides are normal. The Add button carries the number of matches its card showed, so a quick double tap
can't skip a new warning. The check runs when the card is made and **again on Add**: if a new match has
appeared since, the card is redrawn with the warning and needs another tap. *(My call.)*

### Corrections

`replaces` closes the latest open card with that merchant (from the past 30 minutes) and shows a new
one. It names the card because one message can make several. If that card was already added, nothing changes and the bot says to edit it in the web app, because it isn't allowed to
change saved amounts.

### What the model may say

- Go drops any sentence claiming something was added or saved, with or without a card. Only a card
  can say that, after the tap.
- When it makes a card, Go also drops the rest of what it writes, unless it searched for something
  or is asking a question ("How much were the groceries?").
- The tool's result tells it: "Shown to the user to confirm. Not saved."
- When something is missing, it asks one short question. The answer arrives as a follow-up, using
  the existing memory (5 questions, 30 minutes).

## Storing it

New table `payment_drafts`, migration `00014`:

| Column | Notes |
|---|---|
| `id` | uuid; becomes the transaction's ID, so adding twice can't create two rows |
| `user_id` | references `users`, deleted with the user |
| `chat_id`, `message_id` | the card, so it can be marked "Replaced" |
| `occurred_at`, `merchant`, `amount_cents`, `currency`, `direction`, `category`, `notes` | as in `transactions` |
| `matches` | how many likely duplicates the card first showed (a record; Add compares the button's count) |
| `llm_category` | the model's category, so a correction can tell your pick from its suggestion (added in `00017`) |
| `state` | open, added, cancelled or replaced |
| `created_at` | timestamptz |

- **Add** runs in one database transaction: lock the draft, check it is open and belongs to the
  user, insert the transaction, mark the draft added.
- **The saved row** matches one added in the web app: status `confirmed`, no raw merchant.
- **Drafts older than a day** can't be added ("This card has expired. Send it again.") and are
  deleted when the next one is made.
- **Permissions:** `review_bot` gains INSERT on `transactions`, only the columns it fills, and
  SELECT, INSERT, UPDATE and DELETE on `payment_drafts`. It still can't change a saved amount or
  delete a transaction.
- One-time codes and messages over 500 characters are refused first, as today.

## The eval

About 20 more cases in `cmd/eval-bot`, on the same terms (invented data, 3 runs each):

- plain, dated, foreign, money in, two in one message, a correction, a missing amount and its answer
- questions that contain an amount and must **not** become a payment ("did I spend over $50 on
  food?", "what was the $42.50 on the 24th?")
- a payment and a question together; things it still can't do ("delete my lunch")

**To switch over:** the existing gate (every real question passes every time, 90% of all runs), and
no question ever creates a card in any run. The user is asked for real examples before this is built.

## Limits

No new infrastructure and nothing that costs money at rest. The same 4 LLM calls and 45 s per
message. Logs gain the number of cards made and which button was tapped, nothing else.

## Rollout

1. The migration first; the current bot ignores the new table.
2. The eval passes, then deploy.
3. Try in Telegram: a cash payment, a correction, a repayment, a duplicate, and a normal question.

Going back means reverting the commit. Added payments stay, like any other transaction.

## Left to the builder

Instruction and button wording, Go names, SQL, callback codes, and the invented eval data.
