# iPhone app, part 4: chat

2026-12-31. Status: approved. Builds on [part 1](2026-12-30-ios-app-design.md) and the
bot's assistant ([questions](2026-12-24-bot-assistant-design.md),
[payments](2026-12-25-bot-add-payments-design.md)): their rules still apply.

"My call" marks a choice the owner hasn't discussed.

## Why

Typed questions and typed payments work only in Telegram. This part puts them in the app, next to the payments
they are about.

## What it does

1. Answers typed questions about spending, with follow-ups.
2. Turns a typed payment into a card, saved only when you tap **Add**.
3. Opens a payment from an answer, to edit it.

**Not in this part:** approving, renaming or deleting by message, budgets, investment advice, voice, notifications,
answers that appear word by word, and sharing a conversation with Telegram. The bot stays as it is.

## Must never happen

- The new Lambda writes to the database.
- The app or the model chooses whose payments are read.
- An amount in an answer that didn't come from the database. The assistant's check stays as it is.
- Questions, answers, merchants, amounts or notes in a log, or saved by the server or the phone. A payment you
  add is saved, as always.
- A code that looks like a one-time password sent to the LLM.

## Approaches

**How the app reaches the assistant**

| Option | Trade-off | |
|---|---|---|
| **A. A new Lambda, called by the web server** | One more Lambda, database role and set of secrets. The bot and the app can't block each other | **Chosen by the owner** |
| B. The bot's Lambda | Less to set up. App questions would share three slots with Telegram taps and alerts | Not chosen |
| C. Rewrite it in TypeScript | No extra hop. About 2,000 lines to keep in step, and the eval wouldn't cover it | Not chosen |

**Where the conversation is kept**

| Option | Trade-off | |
|---|---|---|
| **In the app's memory only** | Clears when the app closes. Old answers can't be read again | **Chosen by the owner** |
| In the database, as the bot does | Could be shown again later, but questions would be stored | Not chosen |

## The screen

The mockups are in `.superpowers/brainstorm/ios-app/mockups4.html` (not in git).

**Chat is the fourth tab.** The app still opens on Dashboard.

- **Empty:** one line saying what it does, and four examples. Tapping an example sends it.
- **Your message** is on the right. The answer is a short sentence, one or more cards, or both.
- **An answer card** has a title saying what was searched and for which dates, then a total, rows, or both.
  Comparisons and breakdowns have bars.
- **Tapping a payment** in an answer opens the edit form. The answer itself doesn't change afterwards: it shows
  what was true when you asked.
- **One question at a time.** You can type the next one while waiting, and send it once the answer arrives.
- **Limit:** 500 characters, as in the bot. **Send** is off above it, and a line says why.

### Adding a payment

1. Type it, for example "Dinner with mum 42.50 cash yesterday". You can send up to 5 payments in one message.
2. Each payment gets a card with the name, amount, date, note and category.
3. If you already have a payment with the same amount within a day of it, the card shows it as a warning. It
   doesn't stop you adding.
4. Change the category on the card, or type a correction such as "Make it 45". The old card then says
   "Replaced", and a new one appears.
5. Tap **Add**. The card says "Added", and tapping it opens the edit form. **Cancel** closes the card.

- Without a category, **Add** is off until you pick one.
- A category you chose for this merchant before wins over the assistant's guess, as in the bot.
- If you correct a payment you already added, no new card appears. The app says it is already saved, and to tap
  it to change it.
- If you correct a payment whose **Add** got no answer, the new card changes that payment if it was saved. If the
  currency is what changed, the app asks you to try the first card again, because a saved payment's currency can't
  change.
- The amount must be a number you typed. If it's missing, the assistant asks.

### How long the chat lasts

- It stays while the app is open, including when you change tab or switch to another app for a while.
- It clears when the app closes or you log out. iOS can also close an app it hasn't shown for some time.
- Follow-ups use the last 5 questions from the past 30 minutes, as in the bot. Older ones stay on screen.

## How a question travels

1. The app sends the question and the recent turns to `POST /api/v1/chat`, with your login token.
2. The web server checks the token, and gets your user ID from it.
3. It passes the user ID, question and turns to the chat Lambda, with a shared secret. The login token stops here.
4. The Lambda checks the secret and the input, then refuses anything that looks like a one-time code.
5. The assistant (`internal/assistant`, unchanged) picks searches, runs them and writes the answer.
6. The Lambda turns the results into cards made of text, and the web server passes them back.

**Adding** doesn't use the Lambda. The app calls `POST /api/v1/transactions`, the Add form's route, with an ID it
made for the card. Tapping twice, or trying again after a lost answer, saves one payment.

## The API

`POST /api/v1/chat` with `{ text, history }`. `history` holds the `turn` from each earlier answer, oldest first.

| Answer field | What it holds |
|---|---|
| `text` | The sentence, or null |
| `cards` | `{ title, totals, sections, footer }`. A total is `{ amount, note }`, one for each currency. A section is `{ title, rows }` |
| `rows` | `{ id, name, note, amount, tone, share }`. `id` is there when the row is a payment. `share` is 0 to 1 for a bar, or null |
| `payments` | `{ merchant, amount, amountText, currency, direction, occurredAt, dateText, category, notes, similar, replaces }`. `similar` is a list of `{ text }` |
| `turn` | What a follow-up needs: the time, the question, the sentence and the searches. The app sends it back unread. Null when nothing should be remembered, such as after a one-time code |

- Every amount, date and title arrives as text. The app adds nothing up.
- **Turns come from the phone, so the Lambda doesn't trust them.** At most 5, with limits on every length, and
  only the assistant's own tool names. A changed turn could only confuse your own answer: it can't reach another
  user's payments, because the user ID never comes from the phone.
- `GET /api/v1/categories` gives the category picker its list. *(My call: today the app gets it only with
  Review or Transactions, which may not have loaded.)*
- `POST /api/v1/transactions` gains an optional `currency`, a three-letter code, SGD when missing. The bot
  accepts "RM20 lunch", but this route saves only SGD today. The web form doesn't change.
- Errors are as in part 1. An answer that fails or takes too long is `503 unavailable`.

**Time limits:** 45 seconds for the assistant, as in the bot. The Lambda stops at 60, the web server gives up at 55
and the app at 60. The app's other requests keep their 20 seconds.

## The new Lambda

`cmd/chat`, named `kinji-v2-chat`, with the handler in `internal/chat`.

- **Address:** a public Function URL, like ingest and the bot. Every request without the secret gets 401. The secret
  is compared in constant time.
- **Database:** a new role, `chat`, that can only read, and only the columns it needs of `transactions`,
  `categories` and `merchant_aliases`. Migration `00016_chat_role.sql`.
- **AWS:** its own role, which can write its logs and read its three parameters.
- **Limits:** at most 2 at once, 2 database connections each. Logs are kept 14 days.
- **Logs:** the outcome, tool names, number of LLM calls, tokens, number of payments and time taken.
- **Shared code:** the bot's rules for a remembered category and similar payments move into a read-only function
  in `internal/review` that both use.

**New secrets**

| Where | Name | What it is |
|---|---|---|
| SSM | `/kinji-v2/chat/database-url` | Pooled connection string for the `chat` role |
| SSM | `/kinji-v2/chat/llm-api-key` | Its own key, so it can be turned off alone |
| SSM | `/kinji-v2/chat/shared-secret` | `openssl rand -base64 32` |
| Droplet `.env` | `CHAT_URL`, `CHAT_SECRET` | The Lambda's address, and the same secret |

Without the two droplet settings, chat answers 503 and everything else works.

**Cost:** nothing while idle. Each question costs about what it does in Telegram.

**Privacy:** the question, recent turns and the payments found go to the same LLM provider as today. They no
longer pass through Telegram.

## When something goes wrong

| What happens | What the app does |
|---|---|
| No connection, or no answer in time | "Couldn't reach kinji." under your message, with **Try again**. Nothing was saved |
| You leave the app while waiting | iOS may stop the request. Then the same as above |
| Nothing found | A card saying so, with the dates searched |
| It can't help, such as investment advice | It says so, and what it can do |
| Your message looks like a one-time code | It says it wasn't sent to the assistant. A follow-up doesn't include it |
| **Add** fails | The card stays, with **Try again** |
| The category was deleted meanwhile | "Pick a category", and a fresh list |
| The payment you tap was deleted | "This payment was deleted." |
| The login ended | The log in screen, and the chat is cleared |

## The app's code

- `ChatModel` holds the messages, cards and turns. It is tested without a server.
- `ChatView` holds the messages, answer cards and payment cards.
- `MainTabs` gains the tab. It already owns the edit form, and reloads the other tabs when you open them.
- The privacy cover already hides every screen when the app leaves the front.
- **VoiceOver** reads out each answer when it arrives. Each row is one item. Colour is never the only sign.

## Order of work

1. **The Lambda:** the database role, the handler, the cards, Terraform and CI.
2. **The API:** chat, categories and currency.
3. **The app.**

Each step can be deployed without breaking what is live.

## Testing

- **Lambda:** wrong or missing secret, oversized or changed turns, a one-time code, every kind of result, and
  similar payments. On the throwaway Postgres, as the `chat` role: every search works, and every write is refused.
- **API:** no token, a cookie alone, a user ID in the body is ignored, the Lambda failing or being slow, the
  currency rules, and no question text in the logs.
- **App:** unit tests for sending, trying again, follow-ups, corrections, adding twice, and every row of the
  table above.
- **In the simulator:** every mockup and error, a long answer, and the largest text size, with invented answers and
  no LLM.
- **The eval isn't needed,** because the assistant's instructions, tools and model don't change.
- **The owner, on their iPhone:** ask a question and a follow-up, add a payment, correct one, and compare a total
  with the dashboard.
