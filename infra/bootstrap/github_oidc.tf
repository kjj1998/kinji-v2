# GitHub Actions -> AWS without long-lived keys (GitHub OIDC). See docs/design.md, section 3 (CI/CD).
#
# How it works: a job with `permissions: id-token: write` asks GitHub for a short-lived signed
# token (a JWT) describing who is running: repo, branch, environment, workflow. The
# aws-actions/configure-aws-credentials action sends it to STS (AssumeRoleWithWebIdentity). STS
# checks the signature against the OIDC provider below, then checks the token's claims against
# the role's trust policy. If both pass, the job gets credentials for 1 hour.
#
# This file lives in bootstrap, not infra/main, so the pipeline can never change its own
# permissions: bootstrap is applied by hand, with admin, from the laptop.
#
# Stage 2 (this file): the provider and the read-only plan role.
# Stage 3 adds the deploy role here, trusted only from the `production` environment.

locals {
  # The repo as it appears in the token's sub claim. This repo uses GitHub's immutable subject
  # format, "<owner>@<owner id>/<repo>@<repo id>", not just "<owner>/<repo>". The IDs never change,
  # so if the repo were renamed or deleted and someone created a new one with the same name, its
  # tokens still wouldn't match. Check the current form with:
  #   curl -s https://api.github.com/repos/kjj1998/kinji-v2/actions/oidc/customization/sub
  github_repo = "kjj1998@51501425/kinji-v2@1435721189"

  # The issuer host, without https://. Condition keys are "<host>:aud" and "<host>:sub".
  github_oidc_host = "token.actions.githubusercontent.com"
}

# TODO 1: The account ID, for ARNs below.
#   data "aws_caller_identity" "current" {}
#   (Bootstrap doesn't declare it yet; infra/main's copy is in another stack and not visible here.)
data "aws_caller_identity" "current" {}

# --- The OIDC provider (one per account, shared by every role GitHub assumes) ---

resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://${local.github_oidc_host}"
  client_id_list = ["sts.amazonaws.com"]
}

# --- The plan role: read-only, assumed by the `plan` job on pushes to main ---

data "aws_iam_policy_document" "ci_plan_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition { # the token was issued for AWS STS, not some other audience
      test     = "StringEquals"
      variable = "${local.github_oidc_host}:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition { # and only for workflows on THIS repo's main branch
      test     = "StringEquals"
      variable = "${local.github_oidc_host}:sub"
      values   = ["repo:${local.github_repo}:ref:refs/heads/main"]
    }
  }
}

resource "aws_iam_role" "ci_plan" {
  name               = "kinji-v2-ci-plan"
  assume_role_policy = data.aws_iam_policy_document.ci_plan_trust.json
  description        = "GitHub Actions: terraform plan for infra/main (read-only)"
}

locals {
  # ARN prefixes for the plan role's statements. Region and account are fixed for this project.
  account_id = data.aws_caller_identity.current.account_id
  arn_lambda = "arn:aws:lambda:ap-southeast-1:${local.account_id}"
}

data "aws_iam_policy_document" "ci_plan_access" {
  # Only what `terraform plan` on infra/main needs: read the state, take the lock, and refresh
  # (read) every resource infra/main manages. Nothing here can create, change or delete a
  # resource. Scoped to kinji-v2 names wherever the action supports resource-level ARNs.
  #
  # Finding gaps: the exact read calls a provider makes aren't documented per resource. If the
  # CI plan fails with "AccessDenied ... is not authorized to perform: <service>:<Action> on
  # resource: <arn>", add that action to the matching statement (it's always a Get/List/
  # Describe). Never fix it with a wildcard like "lambda:*".

  # --- Terraform state (S3 backend, use_lockfile) ---

  # Listing the bucket shows object KEYS only (main/terraform.tfstate, bootstrap/...), never
  # contents. No s3:prefix condition: init also lists the workspace prefix ("env:/"), which a
  # main/* condition would refuse.
  statement {
    sid       = "StateList"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.kinji_v2_tfstate.arn]
  }

  # Read main's state. Not bootstrap's: this role has no business there.
  statement {
    sid       = "StateRead"
    actions   = ["s3:GetObject"]
    resources = ["${aws_s3_bucket.kinji_v2_tfstate.arn}/main/terraform.tfstate"]
  }

  # The lock: plan creates main/terraform.tfstate.tflock and deletes it when done, so it may
  # write that ONE object. Get reads who holds the lock when it's already taken.
  statement {
    sid       = "StateLock"
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
    resources = ["${aws_s3_bucket.kinji_v2_tfstate.arn}/main/terraform.tfstate.tflock"]
  }

  # --- Refresh: read every resource infra/main manages ---

  # The three Lambda roles, the scheduler role, and their inline policies. The
  # aws_iam_policy_document data sources are computed locally and need no permission.
  statement {
    sid = "IamRead"
    actions = [
      "iam:GetRole",
      "iam:GetRolePolicy",
      "iam:ListRolePolicies",
      "iam:ListAttachedRolePolicies",
    ]
    resources = ["arn:aws:iam::${local.account_id}:role/kinji-v2-*"]
  }

  # The functions, ingest's Function URL and its two permissions (GetPolicy), concurrency and
  # the sweeper's invoke config. No lambda:InvokeFunction: plan never runs code.
  statement {
    sid = "LambdaRead"
    actions = [
      "lambda:GetFunction",
      "lambda:GetFunctionCodeSigningConfig",
      "lambda:GetRuntimeManagementConfig",
      "lambda:ListVersionsByFunction",
      "lambda:GetPolicy",
      "lambda:GetFunctionUrlConfig",
      "lambda:GetFunctionConcurrency",
      "lambda:GetFunctionEventInvokeConfig",
      "lambda:ListTags",
    ]
    resources = ["${local.arn_lambda}:function:kinji-v2-*"]
  }

  # The enrich event source mapping. Its ARN ends in a random UUID, so it can't be matched by
  # name; it's limited to mappings in this account and region.
  statement {
    sid       = "LambdaEventSourceMappingRead"
    actions   = ["lambda:GetEventSourceMapping", "lambda:ListTags"]
    resources = ["${local.arn_lambda}:event-source-mapping:*"]
  }

  # DescribeLogGroups has no resource-level permissions, so it needs "*". It returns group
  # names and settings, never log contents.
  statement {
    sid       = "LogsDescribe"
    actions   = ["logs:DescribeLogGroups"]
    resources = ["*"]
  }

  # Tags on the three log groups. No GetLogEvents/FilterLogEvents: plan never reads logs.
  statement {
    sid       = "LogsTags"
    actions   = ["logs:ListTagsForResource", "logs:ListTagsLogGroup"]
    resources = ["arn:aws:logs:ap-southeast-1:${local.account_id}:log-group:/aws/lambda/kinji-v2-*"]
  }

  # The enrich queue and DLQ (the DLQ's redrive-allow policy is read through
  # GetQueueAttributes too). No ReceiveMessage: plan must never see message bodies.
  statement {
    sid       = "SqsRead"
    actions   = ["sqs:GetQueueAttributes", "sqs:GetQueueUrl", "sqs:ListQueueTags"]
    resources = ["arn:aws:sqs:ap-southeast-1:${local.account_id}:kinji-v2-*"]
  }

  # The accepted tradeoff (docs/design.md, CI/CD): refresh calls GetParameter WITH decryption,
  # so this role can read the five secrets. Limited to /kinji-v2/*, never parameter/*.
  # No KMS statement: the parameters use the AWS-managed aws/ssm key, whose key policy already
  # allows decryption through SSM for principals in this account.
  statement {
    sid       = "SsmRead"
    actions   = ["ssm:GetParameter", "ssm:ListTagsForResource"]
    resources = ["arn:aws:ssm:ap-southeast-1:${local.account_id}:parameter/kinji-v2/*"]
  }

  # DescribeParameters has no resource-level permissions. It returns names and metadata
  # (description, tier, version), never values.
  statement {
    sid       = "SsmDescribe"
    actions   = ["ssm:DescribeParameters"]
    resources = ["*"]
  }

  # The sweeper's schedule ("default" is the schedule group aws_scheduler_schedule uses).
  statement {
    sid       = "SchedulerRead"
    actions   = ["scheduler:GetSchedule"]
    resources = ["arn:aws:scheduler:ap-southeast-1:${local.account_id}:schedule/default/kinji-v2-*"]
  }
}

resource "aws_iam_role_policy" "ci_plan" {
  name   = "kinji-v2-ci-plan-access"
  role   = aws_iam_role.ci_plan.id
  policy = data.aws_iam_policy_document.ci_plan_access.json
}
