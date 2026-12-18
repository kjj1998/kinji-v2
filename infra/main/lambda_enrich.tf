locals {
  enrich_llm_base_url = "https://api.anthropic.com/v1/"
  enrich_llm_model    = "claude-haiku-5-5"
}

# --- Code ---

data "archive_file" "enrich" {
  type        = "zip"
  source_file = "${path.module}/../../lambdas/build/enrich/bootstrap"
  output_path = "${path.module}/build/enrich.zip"
}

# --- Logs ---

resource "aws_cloudwatch_log_group" "enrich" {
  name              = "/aws/lambda/kinji-v2-enrich"
  retention_in_days = 14
}

# --- IAM ---

data "aws_iam_policy_document" "enrich_assume_role_policy" {
  statement {
    actions = ["sts:AssumeRole"]
    effect  = "Allow"

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "enrich" {
  name                 = "kinji-v2-enrich"
  assume_role_policy   = data.aws_iam_policy_document.enrich_assume_role_policy.json
  permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
}

data "aws_iam_policy_document" "enrich_access_policy" {
  statement {
    effect  = "Allow"
    actions = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = [
      "${aws_cloudwatch_log_group.enrich.arn}:*",
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["ssm:GetParameter"]
    resources = [
      aws_ssm_parameter.enrich_db_url.arn,
      aws_ssm_parameter.enrich_llm_api_key.arn
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes", "sqs:ChangeMessageVisibility"]
    resources = [
      aws_sqs_queue.enrich.arn
    ]
  }

  # Review alerts for the bot (design.md row 22): send only.
  statement {
    effect    = "Allow"
    actions   = ["sqs:SendMessage"]
    resources = [aws_sqs_queue.review_alerts.arn]
  }
}

resource "aws_iam_role_policy" "enrich_permissions" {
  name   = "kinji-v2-enrich-access"
  role   = aws_iam_role.enrich.id
  policy = data.aws_iam_policy_document.enrich_access_policy.json
}

# --- Function ---

resource "aws_lambda_function" "enrich" {
  function_name    = "kinji-v2-enrich"
  role             = aws_iam_role.enrich.arn
  runtime          = "provided.al2023"
  handler          = "bootstrap"
  architectures    = ["arm64"]
  filename         = data.archive_file.enrich.output_path
  source_code_hash = data.archive_file.enrich.output_base64sha256
  timeout          = 60
  memory_size      = 128
  environment {
    variables = {
      LLM_BASE_URL       = local.enrich_llm_base_url
      LLM_MODEL          = local.enrich_llm_model
      LLM_API_KEY_PARAM  = aws_ssm_parameter.enrich_llm_api_key.name
      DATABASE_URL_PARAM = aws_ssm_parameter.enrich_db_url.name
      # cmd/enrich fails init without it.
      REVIEW_ALERTS_QUEUE_URL = aws_sqs_queue.review_alerts.url
    }
  }

  depends_on = [aws_cloudwatch_log_group.enrich, aws_iam_role_policy.enrich_permissions]
}

# --- SQS trigger ---

resource "aws_lambda_event_source_mapping" "enrich" {
  event_source_arn        = aws_sqs_queue.enrich.arn
  function_name           = aws_lambda_function.enrich.arn
  batch_size              = 5
  function_response_types = ["ReportBatchItemFailures"]
  scaling_config {
    maximum_concurrency = 2
  }

  depends_on = [aws_iam_role_policy.enrich_permissions]
}
