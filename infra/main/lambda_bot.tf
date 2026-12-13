# The Telegram review bot's webhook Lambda (design.md row 21e). Telegram POSTs updates to its
# Function URL; cmd/bot checks the secret header, so the URL itself is public (auth NONE),
# the same as ingest.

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

# Its logs and its own three parameters. Nothing else: no queues, no other parameters.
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
    ]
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
  # Stage 1 makes no LLM calls. Raise to ~30 s when stage 2 adds them (design.md).
  timeout     = 10
  memory_size = 128
  # One person taps buttons. Also caps Neon connections at 4 (MaxConns 2 each).
  reserved_concurrent_executions = 2

  environment {
    variables = {
      TELEGRAM_TOKEN_PARAM = aws_ssm_parameter.bot_telegram_token.name
      WEBHOOK_SECRET_PARAM = aws_ssm_parameter.bot_webhook_secret.name
      DATABASE_URL_PARAM   = aws_ssm_parameter.bot_db_url.name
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
