resource "aws_sqs_queue" "enrich_dlq" {
  name                      = "kinji-v2-enrich-dlq"
  message_retention_seconds = 1209600
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue_redrive_allow_policy" "enrich_dlq" {
  queue_url = aws_sqs_queue.enrich_dlq.id

  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [aws_sqs_queue.enrich.arn]
  })
}

resource "aws_sqs_queue" "enrich" {
  name                       = "kinji-v2-enrich"
  visibility_timeout_seconds = 360
  receive_wait_time_seconds  = 20
  sqs_managed_sse_enabled    = true

  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.enrich_dlq.arn
    maxReceiveCount     = 5
  })
}

# --- Review alerts (design.md row 22): enrich sends, the bot consumes ---

resource "aws_sqs_queue" "review_alerts_dlq" {
  name                      = "kinji-v2-review-alerts-dlq"
  message_retention_seconds = 345600 # 4 days
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue_redrive_allow_policy" "review_alerts_dlq" {
  queue_url = aws_sqs_queue.review_alerts_dlq.id

  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [aws_sqs_queue.review_alerts.arn]
  })
}

resource "aws_sqs_queue" "review_alerts" {
  name = "kinji-v2-review-alerts"
  # An old alert is worth less than /review, where the transaction still shows.
  message_retention_seconds = 86400 # 1 day
  # AWS asks for at least 6x the consumer's timeout (the bot's is 60 s).
  visibility_timeout_seconds = 360
  receive_wait_time_seconds  = 20
  sqs_managed_sse_enabled    = true

  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.review_alerts_dlq.arn
    maxReceiveCount     = 3
  })
}
