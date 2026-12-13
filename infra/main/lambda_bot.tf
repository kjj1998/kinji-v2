# The Telegram review bot's webhook Lambda (design.md row 21e). Telegram POSTs updates to its
# Function URL; cmd/bot checks the secret header, so the URL itself is public (auth NONE),
# the same as ingest.
#
# Follow lambda_ingest.tf for the shape. Name everything kinji-v2-bot so the CI deploy role's
# kinji-v2-* permissions cover it.

# TODO R21e-T1: SSM parameters. Three aws_ssm_parameter resources, each a SecureString with
#   value_wo = "placeholder" and value_wo_version = "1", like ssm.tf (keep them here or move
#   them to ssm.tf, your choice):
#     - bot_telegram_token: /kinji-v2/bot/telegram-token (the BotFather token)
#     - bot_webhook_secret: /kinji-v2/bot/webhook-secret (the secret_token given to setWebhook)
#     - bot_db_url:         /kinji-v2/bot/database-url (pooled URL for the review_bot role)
#   Real values are set in the console in 21a; they never reach state.

# TODO R21e-T2: the zip. A data "archive_file" "bot" that zips
#   lambdas/build/bot/bootstrap into build/bot.zip, like ingest's.

# TODO R21e-T3: the log group. aws_cloudwatch_log_group "bot" named /aws/lambda/kinji-v2-bot
#   with 14-day retention.

# TODO R21e-T4: the role.
#   1. A data "aws_iam_policy_document" "bot_assume_role_policy" letting lambda.amazonaws.com
#      assume the role.
#   2. aws_iam_role "bot" named kinji-v2-bot with that trust policy, AND
#      permissions_boundary set to the kinji-v2-lambda-boundary policy ARN (build it from
#      data.aws_caller_identity.current.account_id, already declared in lambda_sweeper.tf).
#      Without the boundary the CI deploy role isn't allowed to create the role.

# TODO R21e-T5: the role's permissions. A data "aws_iam_policy_document" "bot_access_policy"
#   with two statements, then an aws_iam_role_policy "bot_permissions" (name
#   kinji-v2-bot-access) attaching it to the role:
#     - logs:CreateLogStream and logs:PutLogEvents on the bot log group's ARN + ":*".
#     - ssm:GetParameter on the three bot parameters' ARNs only (not a wildcard).
#   Nothing else: no SQS, no other parameters.

# TODO R21e-T6: the function. aws_lambda_function "bot":
#   - function_name kinji-v2-bot, the role from T4, provided.al2023, handler bootstrap, arm64.
#   - filename and source_code_hash from the T2 zip.
#   - timeout 10 and memory_size 128. Stage 1 makes no LLM calls; raise the timeout when
#     stage 2 adds them (design.md says around 30 s).
#   - reserved_concurrent_executions 2: one person taps buttons, and it caps Neon connections
#     at 4 (MaxConns 2 each).
#   - environment variables TELEGRAM_TOKEN_PARAM, WEBHOOK_SECRET_PARAM and
#     DATABASE_URL_PARAM, set to the three parameters' names (not their values).
#   - depends_on the log group and the role policy, like ingest.

# TODO R21e-T7: the public URL, copied from ingest:
#   1. aws_lambda_function_url "bot" with authorization_type NONE.
#   2. The two aws_lambda_permission resources ingest has (InvokeFunctionUrl with
#      function_url_auth_type NONE, and InvokeFunction with invoked_via_function_url true),
#      pointing at the bot function.

# TODO R21e-T8: in outputs.tf, add output "bot_url" with the Function URL. 21f passes it to
#   setWebhook.
