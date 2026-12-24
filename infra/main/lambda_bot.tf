# The Telegram review bot's Lambda (design.md rows 21e and 22). Telegram POSTs updates to its
# Function URL; cmd/bot checks the secret header, so the URL itself is public (auth NONE),
# the same as ingest. It also consumes the review-alerts queue that enrich sends to.

# --- Secrets: real values are set in the console (21a) and never reach state ---

resource "aws_ssm_parameter" "bot_telegram_token" {
  name             = "/kinji-v2/bot/telegram-token"
  description      = "The Telegram bot token from BotFather"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

resource "aws_ssm_parameter" "bot_webhook_secret" {
  name             = "/kinji-v2/bot/webhook-secret"
  description      = "The secret_token given to setWebhook"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

resource "aws_ssm_parameter" "bot_db_url" {
  name             = "/kinji-v2/bot/database-url"
  description      = "The database connection url for the review_bot role"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

resource "aws_ssm_parameter" "bot_llm_api_key" {
  name             = "/kinji-v2/bot/llm-api-key"
  description      = "The LLM API key for the bot's typed questions"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

# Typed questions (design.md row 26): up to 4 LLM calls per question.
locals {
  bot_llm_base_url = "https://api.anthropic.com/v1/"
  bot_llm_model    = "claude-haiku-5-5"
}

# --- Function ---

data "archive_file" "bot" {
  type        = "zip"
  source_file = "${path.module}/../../lambdas/build/bot/bootstrap"
  output_path = "${path.module}/build/bot.zip"
}

resource "aws_cloudwatch_log_group" "bot" {
  name              = "/aws/lambda/kinji-v2-bot"
  retention_in_days = 14
}

data "aws_iam_policy_document" "bot_assume_role_policy" {
  statement {
    actions = ["sts:AssumeRole"]
    effect  = "Allow"

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "bot" {
  name                 = "kinji-v2-bot"
  assume_role_policy   = data.aws_iam_policy_document.bot_assume_role_policy.json
  permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
}

# Its logs, its own four parameters and reading the review-alerts queue. Nothing else.
data "aws_iam_policy_document" "bot_access_policy" {
  statement {
    effect  = "Allow"
    actions = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = [
      "${aws_cloudwatch_log_group.bot.arn}:*",
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["ssm:GetParameter"]
    resources = [
      aws_ssm_parameter.bot_telegram_token.arn,
      aws_ssm_parameter.bot_webhook_secret.arn,
      aws_ssm_parameter.bot_db_url.arn,
      aws_ssm_parameter.bot_llm_api_key.arn,
    ]
  }

  statement {
    effect    = "Allow"
    actions   = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes"]
    resources = [aws_sqs_queue.review_alerts.arn]
  }
}

resource "aws_iam_role_policy" "bot_permissions" {
  name   = "kinji-v2-bot-access"
  role   = aws_iam_role.bot.id
  policy = data.aws_iam_policy_document.bot_access_policy.json
}

resource "aws_lambda_function" "bot" {
  function_name    = "kinji-v2-bot"
  role             = aws_iam_role.bot.arn
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  architectures    = ["arm64"]
  filename         = data.archive_file.bot.output_path
  source_code_hash = data.archive_file.bot.output_base64sha256
  # A typed question may take 45 s (internal/bot), which leaves time to send the reply. When this
  # changes, change the review-alerts queue's visibility timeout (sqs.tf) too.
  timeout     = 60
  memory_size = 128
  # Alerts use at most 2 (see bot_alerts), so one slot is always left for the webhook. A typed
  # question can hold it for 45 s; a tap then waits for Telegram to resend it. Also caps Neon connections at 6 (MaxConns 2 each).
  reserved_concurrent_executions = 3

  environment {
    variables = {
      TELEGRAM_TOKEN_PARAM = aws_ssm_parameter.bot_telegram_token.name
      WEBHOOK_SECRET_PARAM = aws_ssm_parameter.bot_webhook_secret.name
      DATABASE_URL_PARAM   = aws_ssm_parameter.bot_db_url.name
      LLM_BASE_URL         = local.bot_llm_base_url
      LLM_MODEL            = local.bot_llm_model
      LLM_API_KEY_PARAM    = aws_ssm_parameter.bot_llm_api_key.name
    }
  }

  depends_on = [aws_cloudwatch_log_group.bot, aws_iam_role_policy.bot_permissions]
}

# --- Public URL (Telegram's webhook target) ---

resource "aws_lambda_function_url" "bot" {
  function_name      = aws_lambda_function.bot.function_name
  authorization_type = "NONE"
}

resource "aws_lambda_permission" "bot_url_invoke_url" {
  function_name          = aws_lambda_function.bot.function_name
  statement_id           = "AllowPublicFunctionUrl"
  action                 = "lambda:InvokeFunctionUrl"
  principal              = "*"
  function_url_auth_type = "NONE"
}

resource "aws_lambda_permission" "bot_url_invoke_function" {
  function_name            = aws_lambda_function.bot.function_name
  statement_id             = "AllowInvokeViaFunctionUrl"
  action                   = "lambda:InvokeFunction"
  principal                = "*"
  invoked_via_function_url = true
}

# --- Review alerts trigger (design.md row 22) ---

resource "aws_lambda_event_source_mapping" "bot_alerts" {
  event_source_arn        = aws_sqs_queue.review_alerts.arn
  function_name           = aws_lambda_function.bot.arn
  batch_size              = 5
  function_response_types = ["ReportBatchItemFailures"]
  scaling_config {
    maximum_concurrency = 2 # the lowest SQS allows
  }

  depends_on = [aws_iam_role_policy.bot_permissions]
}
