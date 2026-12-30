# Enrich queue and sweeper

**Job:** get every stored event to enrich, even when something fails on the way.

## The queue

The enrich queue holds events until enrich processes them. It is AWS SQS.
Code: [`sqs.tf`](../../infra/main/sqs.tf).

**A message holds only the event's ID.** Enrich loads the bank message from `capture_events`, so there is
no second copy of it on the queue.

1. Ingest puts the ID on the queue.
2. SQS hands it to enrich and hides it for 6 minutes.
3. If enrich succeeds, the message is deleted.
4. If enrich fails, the message reappears after the 6 minutes and is tried again.
5. After 5 failed tries, it moves to the dead-letter queue, which keeps it for 14 days.

**A short outage only makes a payment late.** If the LLM is down for 10 minutes, the third try works.

**A long outage needs you.** The 5 tries are used up in about 24 minutes. After that, send the messages
back from the dead-letter queue in the AWS console.

**Nothing alerts you** when a message lands in the dead-letter queue. The payment is just missing from the
bot and the web app.

**SQS can deliver a message twice.** Enrich checks the event's status first and skips one that is already
`done` or `discarded`.

## The sweeper

The sweeper rescues events that were stored but never queued.
Code: [`sweeper/handler.go`](../../lambdas/internal/sweeper/handler.go), `Handle`;
[`sweeper.sql`](../../lambdas/internal/db/queries/sweeper.sql).

**Triggered by:** a schedule, every hour.

1. Find events that are still `pending` after 5 minutes, oldest first, up to 100.
2. Put each one's ID on the enrich queue.
3. Leave anything it had no time for to the next run.

**It waits 5 minutes** because a new event is `pending` for a few seconds anyway. Without the wait, it
would queue healthy events twice.

**It doesn't rescue failed events.** They are `failed`, not `pending`: they reached the queue, and
something else went wrong. They end up in the dead-letter queue.

**Queueing an event twice does no harm.** Enrich skips it once it is `done`. If both messages are handled
at the same moment, a database lock makes one wait and check the status again.

## An event's status

| Status | Meaning | Who rescues it |
|---|---|---|
| `pending` | Stored, not picked up yet | The sweeper |
| `processing` | Enrich is working on it | The queue, by trying again |
| `failed` | The last try didn't work | The queue, up to 5 tries, then you |
| `done` | Saved as a transaction | |
| `discarded` | Not a payment | |

## Check yourself

1. The LLM is down for 2 hours. What do you have to do afterwards?
2. Why does the sweeper ignore `failed` events?
3. Why is it safe to queue the same event twice?
