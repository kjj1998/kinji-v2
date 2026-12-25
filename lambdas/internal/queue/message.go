package queue

import "github.com/google/uuid"

// the SQS message body sent by ingest and sweeper and read by enrich
type EventMessage struct {
	EventID uuid.UUID `json:"event_id"`
}

// ReviewAlert is the body enrich sends to the review-alerts queue and the bot reads
// (design.md row 22). IDs only: never amounts, merchants or message text.
type ReviewAlert struct {
	UserID        uuid.UUID `json:"user_id"`
	TransactionID uuid.UUID `json:"transaction_id"`
	// MatchedEvent is set when a bank message was matched to a payment the user typed: the message is
	// then about the match, not a review.
	MatchedEvent *uuid.UUID `json:"matched_event,omitempty"`
}
