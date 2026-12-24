# Bot stage 3, part 1: a read-only assistant (row 26)

Status: Proposed 2026-12-24. Implements the first part of design.md section 3 "Review bot",
stage 3. Changes with a Confirm button are part 2, with their own design.

"My call" marks a choice the user hasn't discussed.

## Intent

Turn the bot from a question reader into a finance assistant. Today one LLM call fills in one
form and Go runs one search, so anything that doesn't fit the form fails, and every message is
read on its own. The failure that started this:

> **How much did i spend on entertainment this month** → $22.00 across 4 transactions
> **What are the 4 transactions** → the latest 4 transactions of any category

The second reply should have listed the 4 entertainment transactions.

It is also the agent part of the portfolio: a tool-use loop, memory, guardrails and an eval.

## Goals

- Follow-ups: "what are the 4 transactions", "and last month?", "what about food?".
- Questions that take several searches: "did I spend more than last month, and why?".
- Breakdowns by category or merchant, and income.
- Everything stage 2 answers today still works.
- An eval that shows the model picks the right searches, run before the switch.

## Not in this part

- Any change to data. Every tool only reads.
- Adding payments by message, budgets, weekly summaries (design.md gets a row for each).
- An MCP server. The tools are kept separate from Telegram so one can wrap them later.
- Memory of `/spend`, `/review` or review cards: only typed questions and their answers.

## Must never happen

- The model writes SQL, picks the user, or does the sums.
- An amount in a reply that didn't come from the database.
- A reply that hides which category, merchant and dates were used.
- Question text, answers, tool arguments or merchants in the logs.

## Approaches

- **A. Remember the last search only.** Stage 2 plus one saved search. Fixes the screenshot, one
  LLM call. Can't compare periods or explain a change.
- **B. A "Show transactions" button under totals.** Smallest. A typed follow-up still fails.
- **C. Tool-use loop with memory (chosen).** The model calls read tools, sees the results, and
  calls more or answers. Covers all the goals, and changes and MCP can build on it. Costs more
  per question and is slower: at least 2 LLM calls instead of 1.

The user picked C because the goal is an assistant, not only the follow-up fix.

## What it looks like

```
You:  How much did i spend on entertainment this month
Bot:  Entertainment · 1–24 Dec 2026
      $22.00 across 4 transactions

You:  What are the 4 transactions
Bot:  Transactions · Entertainment · 1–24 Dec 2026
      22 Dec  Cinema  $42.00
      22 Dec  Friend A  +$13.00
      22 Dec  Friend B  +$13.00
      3 Dec  Arcade  $6.00
      4 transactions · $22.00

You:  did i spend more on food than last month? why
Bot:  Yes, $84.20 more than the same days last month. Most of it is Restaurant X.

      Food · 1–24 Dec 2026 vs 1–24 Nov 2026
      $412.30 vs $328.10 · $84.20 more (26%)
      Restaurant X  $96.00 more
      Hawker Y  $20.50 less
```

(Invented data.) The model writes the short sentence. **Go writes every block with a bold
header**, from database rows. A simple question gets the block alone.

## One question, step by step

1. **Claim it.** Insert a `bot_turns` row keyed by Telegram's `update_id`. If it is already
   there, this is a redelivery: return 200 and stop. Telegram resends an update when the reply is
   slow, and it doesn't publish how long it waits, so a slow question could otherwise be answered
   twice.
2. **Show "typing…"** (`sendChatAction`), again before each LLM call.
3. **Load memory:** the last 5 answered questions from the past 30 minutes.
4. **Loop:** send the instructions, memory, question and tools to the model. It returns tool
   calls; Go validates and runs them and sends back the results. Repeat until it calls `reply`.
5. **Check the reply** (below), format it and send it.
6. **Save** the searches and the sentence on the `bot_turns` row.

`/review`, `/spend`, `/start` and button taps don't change and never call the LLM.

## The tools

| Tool | Arguments | Returns |
|---|---|---|
| `spending_total` | dates, category?, merchant? | Total and count per currency |
| `list_transactions` | dates, category?, merchant?, order (newest, highest, lowest), limit? | Rows, plus the count and total |
| `spending_breakdown` | dates, by (category, merchant), category?, merchant? | Total and count per group |
| `compare_spending` | two date ranges, category?, merchant?, by? (category, merchant) | Both totals, the difference, the % change, and the biggest changes if `by` is set |
| `income_total` | dates | Income, and separately cashback and interest |
| `reply` | text, show (result numbers) | Ends the loop |

- **Same rules as today** for spending: expense categories only, refunds net off, one total per
  currency, merchant is a case-insensitive "contains". `highest` and `lowest` keep stage 2's
  rules (payments only, 1 by default, 5 at most).
- **Income follows the dashboard:** Income categories are income; Credit categories are shown
  separately; Transfer never counts.
- **Postgres works out differences and percentages**, not the model or Go. No % when the earlier
  total is zero or negative.
- **"This month vs last month" compares the same days** (1–24 Dec with 1–24 Nov), as the
  dashboard does. The rule is in the instructions, and the header shows both ranges.
- **Go validates every argument.** The endpoint we use ignores strict checking for tool
  arguments, so the schema is only a hint. Unknown fields, bad dates and unknown categories are
  rejected. The model gets back which check failed and may try again.
- **The user ID is never an argument.** Go adds it from `telegram_links`.
- **What the model sees:** at most 20 rows per result (date, merchant, category, amount), with a
  note of how many there are in all. No notes, card digits or IDs. *(My call. design.md says the
  model gets only "shown 4 rows"; it needs the rows to say why spending changed. The same
  provider already sees each payment's text in enrich.)*

## Checking the reply

The same split as enrich: the LLM writes, Go verifies.

- Every number in the sentence must appear in a result from this question or in the user's own
  questions, and amounts and percentages must match exactly. If one doesn't, Go drops the sentence
  and sends the blocks alone. A sentence with a link is dropped too, unless the link is a
  merchant's name or came from the user.
- This catches invented numbers, not a real number described wrongly ("Food" for a Transport
  total). That is why any reply that uses a result **always shows at least one block**. If the
  model names none, Go shows the last result.
- The sentence is escaped as plain text and capped at 600 characters. The whole message keeps the
  4000-unit limit.
- If the model answers in plain text without calling `reply`, Go treats it as the sentence.
- If the bot can't answer (budgets, investment advice, anything not about recorded money), it
  says so in a sentence with no block, and says what it can do.

## Memory

New table, migration `00013_bot_turns.sql`:

| Column | Notes |
|---|---|
| `update_id` | bigint, primary key; the claim in step 1 |
| `user_id` | references `users`, deleted with the user |
| `question` | text |
| `searches` | jsonb: tool names and arguments; null until answered |
| `reply` | text: the model's sentence, if any |
| `created_at` | timestamptz |

- `review_bot` gets SELECT, INSERT, DELETE, and UPDATE on `searches` and `reply` only.
- **Results aren't stored.** A follow-up runs the search again, so its numbers are current.
- **Expiry:** rows older than 30 minutes are never used, and are deleted when the next question
  arrives. So your last few questions stay in the database until you ask another. *(My call: a
  scheduled delete would mean giving the read-only sweeper write access.)*
- **Codes:** a message that looks like a one-time password is refused before it is stored or sent
  to the model, with the check ingest uses (moved to a shared package).
- Questions are capped at 500 characters.

## Limits

| Limit | Value | Today |
|---|---|---|
| LLM calls per question | 4; on the last, only `reply` is offered | 1 |
| Searches per question | 6 | 1 |
| Time per question | 45 s, then "Something went wrong. Try again in a bit." | none |
| Each LLM call | 15 s, one retry if the 45 s allows | 15 s, one retry |
| Lambda timeout | 60 s | 30 s |
| Alert queue visibility | 360 s (6x the Lambda timeout, as AWS advises) | 60 s |

Reserved concurrency stays at 3. Nothing here costs money at rest.

**Safety:** merchant names come from bank messages, so results are untrusted text. The
instructions say to treat them as data. If that fails, the damage is a misleading sentence: every
tool only reads, only this user's rows, and the blocks still come from Go.

**Logs:** `update_id`, tool names, number of calls, time, tokens and outcome (answered, sentence
dropped, limit reached, failed). Nothing the user or the model wrote.

## The eval

`lambdas/cmd/eval-bot`, run by hand with the API key typed in, not in CI (it makes real, paid
calls). It runs the real model and loop against invented transactions and a fixed "today".

- **Cases** (about 30) in a JSON file: the messages so far, the new question, and the searches
  that count as right (some have more than one right answer). No real names or amounts, because
  the repo is public.
- **Sources:** the screenshot and the 5 questions in the stage 2 spec are real. I write the
  rest: lists, comparisons, "why", breakdowns, income, a follow-up that changes one thing, a new
  question that must ignore memory, things it can't answer, and a merchant name containing an
  instruction. Add your own when the bot gets one wrong.
- **Scored on the searches and their arguments, not the wording.** It also reports dropped
  sentences, LLM calls, time and tokens per question.
- **Each case runs 3 times**, because the model can answer differently each time.
- **To switch over** *(my call)*: every real question passes 3 out of 3, and at least 90% of all
  runs pass. Fix the instructions first; if Haiku still falls short, run the same cases on Sonnet
  and decide with the cost in hand.

## Where the code goes

- **`internal/llm`:** a small provider-neutral chat interface with tools, beside `Extractor`.
- **`internal/llm/openaicompat`:** implements it. *(My call: keep this endpoint. It supports tools
  and keeps the provider swappable. Anthropic says it isn't meant as a long-term production
  solution, and it has no prompt caching, so a native adapter behind the same interface is the
  next step if cost or reliability needs it.)*
- **`internal/assistant`** (new): the loop, tools, instructions and reply check. Knows nothing
  about Telegram, so the eval runs it directly.
- **`internal/review`:** the new queries (breakdown by merchant, comparison, income) and their
  methods.
- **`internal/bot`:** claiming, memory, "typing…" and block formatting.
- **Removed once the eval passes:** `QueryParser`, `QuerySpec`, their prompt and schema, and
  `answerQuestion`'s single-call path.
- **`docs/design.md`:** row 26 split into part 1 and part 2; new rows for adding payments and for
  summaries and budgets; section 3 stage 3 and section 7 updated.

## Rollout

1. The migration goes first: the new bot needs the table.
2. The eval passes, then the bot switches over in one deploy. Going back is reverting that commit;
   the table can stay.
3. Check in Telegram, starting with the two messages in the screenshot.

## Left to the builder

Instruction wording, Go names, SQL shape, how past questions are laid out for the model, reply
copy, and the invented eval data.
