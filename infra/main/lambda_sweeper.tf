# The sweeper Lambda: once an hour, re-queues capture events stuck in 'pending'.
# Same shape as lambda_enrich.tf, but with an EventBridge Scheduler schedule as the trigger
# instead of an SQS event source mapping. See docs/design.md, Sweeper Lambda.
#
# Build the binary before `terraform plan` (from lambdas/):
#   GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -tags lambda.norpc -o build/sweeper/bootstrap ./cmd/sweeper

data "aws_caller_identity" "current" {}

# --- Code ---

data "archive_file" "sweeper" {
  type        = "zip"
  source_file = "${path.module}/../../lambdas/build/sweeper/bootstrap"
  output_path = "${path.module}/build/sweeper.zip"
}

# --- Logs ---

resource "aws_cloudwatch_log_group" "sweeper" {
  name              = "/aws/lambda/kinji-v2-sweeper"
  retention_in_days = 14
}

# --- The function's IAM role ---

data "aws_iam_policy_document" "sweeper_assume_role_policy" {
  statement {
    actions = ["sts:AssumeRole"]
    effect  = "Allow"

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "sweeper" {
  name                 = "kinji-v2-sweeper"
  assume_role_policy   = data.aws_iam_policy_document.sweeper_assume_role_policy.json
  permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
}

data "aws_iam_policy_document" "sweeper_access_policy" {
  statement {
    effect  = "Allow"
    actions = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = [
      "${aws_cloudwatch_log_group.sweeper.arn}:*",
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["ssm:GetParameter"]
    resources = [
      aws_ssm_parameter.sweeper_db_url.arn,
    ]
  }

  statement {
    effect  = "Allow"
    actions = ["sqs:SendMessage"]
    resources = [
      aws_sqs_queue.enrich.arn
    ]
  }
}

resource "aws_iam_role_policy" "sweeper_permissions" {
  name   = "kinji-v2-sweeper-access"
  role   = aws_iam_role.sweeper.id
  policy = data.aws_iam_policy_document.sweeper_access_policy.json
}

# --- Function ---

resource "aws_lambda_function" "sweeper" {
  function_name                  = "kinji-v2-sweeper"
  role                           = aws_iam_role.sweeper.arn
  runtime                        = "provided.al2023"
  handler                        = "bootstrap"
  architectures                  = ["arm64"]
  filename                       = data.archive_file.sweeper.output_path
  source_code_hash               = data.archive_file.sweeper.output_base64sha256
  timeout                        = 60
  memory_size                    = 128
  reserved_concurrent_executions = 1
  environment {
    variables = {
      DATABASE_URL_PARAM = aws_ssm_parameter.sweeper_db_url.name
      ENRICH_QUEUE_URL   = aws_sqs_queue.enrich.url
    }
  }

  depends_on = [aws_cloudwatch_log_group.sweeper, aws_iam_role_policy.sweeper_permissions]
}

# --- One attempt per scheduled run ---

resource "aws_lambda_function_event_invoke_config" "sweeper" {
  function_name          = aws_lambda_function.sweeper.function_name
  maximum_retry_attempts = 0
}

# --- The scheduler's IAM role ---
# Scheduler doesn't run as the function's role: it needs its own role, which it assumes to
# call lambda:InvokeFunction. Nothing else.

data "aws_iam_policy_document" "sweeper_scheduler_assume_role_policy" {
  statement {
    actions = ["sts:AssumeRole"]
    effect  = "Allow"
    principals {
      identifiers = ["scheduler.amazonaws.com"]
      type        = "Service"
    }
    condition {
      test     = "StringEquals"
      variable = "aws:SourceAccount"
      values   = [data.aws_caller_identity.current.account_id]
    }
  }
}

resource "aws_iam_role" "sweeper_scheduler" {
  name                 = "kinji-v2-sweeper-scheduler"
  assume_role_policy   = data.aws_iam_policy_document.sweeper_scheduler_assume_role_policy.json
  permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
}

data "aws_iam_policy_document" "sweeper_scheduler_policy" {
  statement {
    effect  = "Allow"
    actions = ["lambda:InvokeFunction"]
    resources = [
      aws_lambda_function.sweeper.arn,
    ]
  }
}

resource "aws_iam_role_policy" "sweeper_scheduler" {
  name   = "kinji-v2-sweeper-scheduler-invoke"
  role   = aws_iam_role.sweeper_scheduler.id
  policy = data.aws_iam_policy_document.sweeper_scheduler_policy.json
}

# --- The schedule ---

resource "aws_scheduler_schedule" "sweeper" {
  name = "kinji-v2-sweeper"

  schedule_expression = "rate(1 hours)"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_lambda_function.sweeper.arn
    role_arn = aws_iam_role.sweeper_scheduler.arn
    retry_policy {
      maximum_retry_attempts       = 0
      maximum_event_age_in_seconds = 60
    }
  }

  depends_on = [aws_iam_role_policy.sweeper_scheduler]
}
