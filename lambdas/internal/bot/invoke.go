package bot

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-lambda-go/events"
)

// Invoke is the Lambda entry point (design.md row 22). The bot gets two kinds of event: a
// Function URL request (a Telegram webhook update) and an SQS batch (review alerts). It
// looks at the raw JSON to tell them apart, then hands it to Handle or HandleAlerts.
//
// The returned value is marshalled back to Lambda as JSON: a LambdaFunctionURLResponse for
// the webhook, an SQSEventResponse for the queue.
func (h *Handler) Invoke(ctx context.Context, payload json.RawMessage) (any, error) {
	var probe struct {
		Records []struct {
			EventSource string `json:"eventSource"`
		} `json:"Records"`
	}
	if err := json.Unmarshal(payload, &probe); err != nil {
		return nil, fmt.Errorf("decode event: %w", err)
	}

	if len(probe.Records) > 0 && probe.Records[0].EventSource == "aws:sqs" {
		var ev events.SQSEvent
		if err := json.Unmarshal(payload, &ev); err != nil {
			return nil, fmt.Errorf("decode sqs event: %w", err)
		}
		return h.HandleAlerts(ctx, ev), nil
	}

	var req events.LambdaFunctionURLRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, fmt.Errorf("decode function url request: %w", err)
	}

	return h.Handle(ctx, req)
}
