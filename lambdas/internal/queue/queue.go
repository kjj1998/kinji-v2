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
	body, err := json.Marshal(EventMessage{EventID: id})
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
