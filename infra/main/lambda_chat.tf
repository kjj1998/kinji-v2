# The Lambda that answers the iPhone app's questions (design.md row 39). The web server calls its
# Function URL. internal/chat checks a shared secret, so the URL itself is public (auth NONE), the same
# as ingest and the bot. The model and its address are the bot's (lambda_bot.tf).

# --- Secrets: real values are set in the console and never reach state ---

resource "aws_ssm_parameter" "chat_db_url" {
  name             = "/kinji-v2/chat/database-url"
  description      = "The database connection url for the chat role"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

resource "aws_ssm_parameter" "chat_llm_api_key" {
  name             = "/kinji-v2/chat/llm-api-key"
  description      = "The LLM API key for the app's chat"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

resource "aws_ssm_parameter" "chat_shared_secret" {
  name             = "/kinji-v2/chat/shared-secret"
  description      = "What the web server sends to prove a question is from it"
  type             = "SecureString"
  value_wo         = "placeholder"
  value_wo_version = "1"
}

# --- Function ---

data "archive_file" "chat" {
  type        = "zip"
  source_file = "${path.module}/../../lambdas/build/chat/bootstrap"
  output_path = "${path.module}/build/chat.zip"
}

resource "aws_cloudwatch_log_group" "chat" {
  name              = "/aws/lambda/kinji-v2-chat"
  retention_in_days = 14
}

data "aws_iam_policy_document" "chat_assume_role_policy" {
  statement {
    actions = ["sts:AssumeRole"]
    effect  = "Allow"

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "chat" {
  name                 = "kinji-v2-chat"
  assume_role_policy   = data.aws_iam_policy_document.chat_assume_role_policy.json
  permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
}

# Its logs and its own three parameters. Nothing else.
data "aws_iam_policy_document" "chat_access_policy" {
  statement {
    effect  = "Allow"
    actions = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = [
      "${aws_cloudwatch_log_group.chat.arn}:*",
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["ssm:GetParameter"]
    resources = [
      aws_ssm_parameter.chat_db_url.arn,
      aws_ssm_parameter.chat_llm_api_key.arn,
      aws_ssm_parameter.chat_shared_secret.arn,
    ]
  }
}

resource "aws_iam_role_policy" "chat_permissions" {
  name   = "kinji-v2-chat-access"
  role   = aws_iam_role.chat.id
  policy = data.aws_iam_policy_document.chat_access_policy.json
}

resource "aws_lambda_function" "chat" {
  function_name    = "kinji-v2-chat"
  role             = aws_iam_role.chat.arn
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  architectures    = ["arm64"]
  filename         = data.archive_file.chat.output_path
  source_code_hash = data.archive_file.chat.output_base64sha256
  # A question may take 45 s (internal/chat). The web server gives up after 55 s.
  timeout     = 60
  memory_size = 128
  # One person uses it. Also caps Neon connections at 4 (MaxConns 2 each) and what a leak can cost.
  reserved_concurrent_executions = 2

  environment {
    variables = {
      SHARED_SECRET_PARAM = aws_ssm_parameter.chat_shared_secret.name
      DATABASE_URL_PARAM  = aws_ssm_parameter.chat_db_url.name
      LLM_BASE_URL        = local.bot_llm_base_url
      LLM_MODEL           = local.bot_llm_model
      LLM_API_KEY_PARAM   = aws_ssm_parameter.chat_llm_api_key.name
    }
  }

  depends_on = [aws_cloudwatch_log_group.chat, aws_iam_role_policy.chat_permissions]
}

# --- Public URL (called by the web server) ---

resource "aws_lambda_function_url" "chat" {
  function_name      = aws_lambda_function.chat.function_name
  authorization_type = "NONE"
}

resource "aws_lambda_permission" "chat_url_invoke_url" {
  function_name          = aws_lambda_function.chat.function_name
  statement_id           = "AllowPublicFunctionUrl"
  action                 = "lambda:InvokeFunctionUrl"
  principal              = "*"
  function_url_auth_type = "NONE"
}

resource "aws_lambda_permission" "chat_url_invoke_function" {
  function_name            = aws_lambda_function.chat.function_name
  statement_id             = "AllowInvokeViaFunctionUrl"
  action                   = "lambda:InvokeFunction"
  principal                = "*"
  invoked_via_function_url = true
}
