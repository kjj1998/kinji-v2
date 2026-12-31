output "ingest_url" {
  description = "The public URL of the ingest lambda."
  value       = aws_lambda_function_url.ingest.function_url
}

output "enrich_queue_url" {
  description = "The URL of the enrich SQS queue"
  value       = aws_sqs_queue.enrich.url
}

output "enrich_queue_arn" {
  description = "The ARN of the enrich SQS queue"
  value       = aws_sqs_queue.enrich.arn
}

output "bot_url" {
  description = "The public URL of the bot lambda (Telegram's webhook target)."
  value       = aws_lambda_function_url.bot.function_url
}

output "chat_url" {
  description = "The public URL of the chat lambda (CHAT_URL in the droplet's .env)."
  value       = aws_lambda_function_url.chat.function_url
}
