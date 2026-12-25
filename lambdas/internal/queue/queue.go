package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/google/uuid"
)

// SqsQueue sends event IDs to an SQS queue as EventMessage bodies. Ingest and the sweeper
// both use it to send to the enrich queue; each checks it satisfies its own Queue interface.
type SqsQueue struct {
	Client *sqs.Client
	Url    string
}

// SendEvent sends one event ID, giving up after 2 s so a slow SQS call can't eat the
// caller's time budget.
func (q *SqsQueue) SendEvent(ctx context.Context, id uuid.UUID) error {

	return q.send(ctx, EventMessage{EventID: id})
}

// SendReviewAlert sends one ReviewAlert to the review-alerts queue, with the same 2 s limit
// as SendEvent.
func (q *SqsQueue) SendReviewAlert(ctx context.Context, userID, txnID uuid.UUID) error {

	return q.send(ctx, ReviewAlert{UserID: userID, TransactionID: txnID})
}

// SendMatchAlert tells the bot that the bank message eventID was matched to txnID.
func (q *SqsQueue) SendMatchAlert(ctx context.Context, userID, txnID, eventID uuid.UUID) error {

	return q.send(ctx, ReviewAlert{UserID: userID, TransactionID: txnID, MatchedEvent: &eventID})
}

func (q *SqsQueue) send(ctx context.Context, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	_, err = q.Client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(q.Url),
		MessageBody: aws.String(string(body)),
	})
	if err != nil {
		return fmt.Errorf("send message: %w", err)
	}

	return nil
}
