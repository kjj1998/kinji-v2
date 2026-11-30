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
# Stage 2: the provider and the read-only plan role.
# Stage 3: the deploy role (bottom of this file), trusted only from the `production` environment.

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

# ===========================================================================================
# The deploy role: assumed by the `apply` job, only after you approve it in the `production`
# environment. It applies the saved plan from the `plan` job.
# ===========================================================================================
#
# This is the most powerful thing in CI, so read this before filling it in.
#
# The escalation problem: infra/main creates IAM roles (one per Lambda, plus the scheduler's).
# A role that can freely CreateRole + PutRolePolicy on "kinji-v2-*" is effectively an
# administrator: it could create "kinji-v2-x" with an Allow "*" policy, trust itself in that
# role's trust policy, and assume it. Name scoping alone doesn't stop that.
#
# The fix is a PERMISSIONS BOUNDARY: a managed policy that caps what a role can ever do,
# whatever its own policies say (effective permissions = role policy AND boundary). The deploy
# role may only create or change kinji-v2 roles that carry this boundary, so the most any role
# it creates can do is what the boundary allows: Lambda-level things, never IAM.
#
# Explicit Denies (CiDeny* below) also stop it editing itself, the plan role, the boundary, and the
# OIDC provider. An explicit Deny beats any Allow, so these hold even if an Allow is too broad.


# --- The boundary for every role infra/main creates ---

# The ceiling for the Lambda and scheduler roles: the union of what those four roles need today,
# with a little room, and NOTHING from IAM, STS or KMS. Their own inline policies stay as narrow
# as they are; this is only the cap.
#
# When a future Lambda needs a new kind of permission (e.g. S3), add it here first and apply
# bootstrap by hand. That's deliberate: widening what CI-made roles can do is an admin
# decision, not something a push can do.
data "aws_iam_policy_document" "lambda_boundary" {
  statement {
    sid       = "Logs"
    actions   = ["logs:CreateLogStream", "logs:PutLogEvents"]
    resources = ["arn:aws:logs:ap-southeast-1:${local.account_id}:log-group:/aws/lambda/kinji-v2-*:*"]
  }

  statement {
    sid       = "Ssm"
    actions   = ["ssm:GetParameter"]
    resources = ["arn:aws:ssm:ap-southeast-1:${local.account_id}:parameter/kinji-v2/*"]
  }

  statement {
    sid = "Sqs"
    actions = [
      "sqs:SendMessage",
      "sqs:ReceiveMessage",
      "sqs:DeleteMessage",
      "sqs:GetQueueAttributes",
      "sqs:ChangeMessageVisibility",
    ]
    resources = ["arn:aws:sqs:ap-southeast-1:${local.account_id}:kinji-v2-*"]
  }

  # The scheduler role invokes the sweeper.
  statement {
    sid       = "Invoke"
    actions   = ["lambda:InvokeFunction"]
    resources = ["${local.arn_lambda}:function:kinji-v2-*"]
  }
}

# A managed policy (not inline), because a boundary must be one.
resource "aws_iam_policy" "lambda_boundary" {
  name        = "kinji-v2-lambda-boundary"
  description = "Permissions boundary: the most any infra/main role can do"
  policy      = data.aws_iam_policy_document.lambda_boundary.json
}

# NEXT (D3), in infra/main: add to each of the four aws_iam_role resources (ingest, enrich,
# sweeper, sweeper-scheduler):
#   permissions_boundary = "arn:aws:iam::${data.aws_caller_identity.current.account_id}:policy/kinji-v2-lambda-boundary"
# Apply that from the laptop BEFORE the first CI apply: the deploy role can't change a role that
# has no boundary. Then check enrich and the sweeper still work.

# --- Trust: only the approved apply job ---

# A job gets the environment sub only when it declares `environment: production`, and GitHub
# only starts such a job after a required reviewer (you) approves it. So this role can only be
# assumed by a run you approved. The plan job (no environment) gets the ref form and is refused
# here; the apply job is refused by the plan role. Neither can use the other's role.
data "aws_iam_policy_document" "ci_deploy_trust" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition {
      test     = "StringEquals"
      variable = "${local.github_oidc_host}:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition { # only jobs in THIS repo's `production` environment
      test     = "StringEquals"
      variable = "${local.github_oidc_host}:sub"
      values   = ["repo:${local.github_repo}:environment:production"]
    }
  }
}

resource "aws_iam_role" "ci_deploy" {
  name               = "kinji-v2-ci-deploy"
  assume_role_policy = data.aws_iam_policy_document.ci_deploy_trust.json
  description        = "GitHub Actions: terraform apply for infra/main (approved runs only)"
}

# --- Reads: the same as the plan role ---

# Apply needs every read plan does: after each create or update the provider reads the resource
# back, and init/apply read the state and take the lock. ONE read list means an AccessDenied
# fixed for plan is fixed for apply too.
resource "aws_iam_role_policy" "ci_deploy_read" {
  name   = "kinji-v2-ci-deploy-read"
  role   = aws_iam_role.ci_deploy.id
  policy = data.aws_iam_policy_document.ci_plan_access.json
}

# --- Writes: what applying infra/main can change ---

# Scoped to kinji-v2 names, like the reads. Same rule for gaps: an AccessDenied names the exact
# action; add that one, never a wildcard like "lambda:*". Tag actions are needed throughout
# because infra/main's provider sets default_tags, so every create sends tags.
data "aws_iam_policy_document" "ci_deploy_write" {
  # Apply saves the new state. (The lock file's Put/Delete is in the read policy.)
  statement {
    sid       = "StateWrite"
    actions   = ["s3:PutObject"]
    resources = ["${aws_s3_bucket.kinji_v2_tfstate.arn}/main/terraform.tfstate"]
  }

  # Creating roles and changing what they may do: ONLY with the boundary. CreateRole fails
  # unless the new role carries exactly kinji-v2-lambda-boundary; PutRolePolicy and
  # DeleteRolePolicy fail unless the role already has it; PutRolePermissionsBoundary can only
  # set this one. These are the actions that support the iam:PermissionsBoundary key: on any
  # other action the key is absent and the condition would always fail.
  statement {
    sid = "IamRoleWithBoundary"
    actions = [
      "iam:CreateRole",
      "iam:PutRolePolicy",
      "iam:DeleteRolePolicy",
      "iam:PutRolePermissionsBoundary",
    ]
    resources = ["arn:aws:iam::${local.account_id}:role/kinji-v2-*"]
    condition {
      test     = "StringEquals"
      variable = "iam:PermissionsBoundary"
      values   = [aws_iam_policy.lambda_boundary.arn]
    }
  }

  # The rest of a role's lifecycle. These don't support the boundary key, so they can't be
  # conditioned on it. None of them grants permissions. The worst case is UpdateAssumeRolePolicy:
  # pointing a Lambda role's trust at the deploy role would let it act with that role's
  # (boundary-capped) permissions, which is Lambda-level access, not IAM. The CI roles are
  # covered by the Deny below. DeleteRole and ListInstanceProfilesForRole are for deletes;
  # Terraform checks instance profiles before deleting a role.
  statement {
    sid = "IamRoleLifecycle"
    actions = [
      "iam:UpdateAssumeRolePolicy",
      "iam:UpdateRole",
      "iam:UpdateRoleDescription",
      "iam:TagRole",
      "iam:UntagRole",
      "iam:DeleteRole",
      "iam:ListInstanceProfilesForRole",
    ]
    resources = ["arn:aws:iam::${local.account_id}:role/kinji-v2-*"]
  }

  # Handing a role to a service: Lambda to set a function's role, Scheduler to set the
  # schedule's role. Nothing else.
  statement {
    sid       = "IamPassRole"
    actions   = ["iam:PassRole"]
    resources = ["arn:aws:iam::${local.account_id}:role/kinji-v2-*"]
    condition {
      test     = "StringEquals"
      variable = "iam:PassedToService"
      values   = ["lambda.amazonaws.com", "scheduler.amazonaws.com"]
    }
  }

  # Functions, the Function URL, permissions, concurrency and invoke config.
  # No lambda:InvokeFunction: deploying never needs to run the code.
  statement {
    sid = "LambdaWrite"
    actions = [
      "lambda:CreateFunction",
      "lambda:DeleteFunction",
      "lambda:UpdateFunctionCode",
      "lambda:UpdateFunctionConfiguration",
      "lambda:PutFunctionConcurrency",
      "lambda:DeleteFunctionConcurrency",
      "lambda:AddPermission",
      "lambda:RemovePermission",
      "lambda:CreateFunctionUrlConfig",
      "lambda:UpdateFunctionUrlConfig",
      "lambda:DeleteFunctionUrlConfig",
      "lambda:PutFunctionEventInvokeConfig",
      "lambda:UpdateFunctionEventInvokeConfig",
      "lambda:DeleteFunctionEventInvokeConfig",
      "lambda:TagResource",
      "lambda:UntagResource",
    ]
    resources = ["${local.arn_lambda}:function:kinji-v2-*"]
  }

  # Event source mappings. Create has no mapping ARN yet, so it can't be scoped by resource;
  # the lambda:FunctionArn condition limits all three to kinji-v2 functions.
  statement {
    sid = "LambdaEventSourceMappingWrite"
    actions = [
      "lambda:CreateEventSourceMapping",
      "lambda:UpdateEventSourceMapping",
      "lambda:DeleteEventSourceMapping",
    ]
    resources = ["*"]
    condition {
      test     = "ArnLike"
      variable = "lambda:FunctionArn"
      values   = ["${local.arn_lambda}:function:kinji-v2-*"]
    }
  }

  # Tags on the mapping (default_tags). Tagging doesn't carry the FunctionArn key, so this is
  # scoped to mappings in this account and region, like the read.
  statement {
    sid       = "LambdaEventSourceMappingTags"
    actions   = ["lambda:TagResource", "lambda:UntagResource"]
    resources = ["${local.arn_lambda}:event-source-mapping:*"]
  }

  # Log groups. Some log actions are checked against the group ARN with ":*" appended, so both
  # forms are listed.
  statement {
    sid = "LogsWrite"
    actions = [
      "logs:CreateLogGroup",
      "logs:DeleteLogGroup",
      "logs:PutRetentionPolicy",
      "logs:DeleteRetentionPolicy",
      "logs:TagResource",
      "logs:UntagResource",
      "logs:TagLogGroup",
      "logs:UntagLogGroup",
    ]
    resources = [
      "arn:aws:logs:ap-southeast-1:${local.account_id}:log-group:/aws/lambda/kinji-v2-*",
      "arn:aws:logs:ap-southeast-1:${local.account_id}:log-group:/aws/lambda/kinji-v2-*:*",
    ]
  }

  # Queues (attributes include the redrive and redrive-allow policies).
  # No SendMessage/ReceiveMessage/PurgeQueue: deploying never touches messages.
  statement {
    sid = "SqsWrite"
    actions = [
      "sqs:CreateQueue",
      "sqs:DeleteQueue",
      "sqs:SetQueueAttributes",
      "sqs:TagQueue",
      "sqs:UntagQueue",
    ]
    resources = ["arn:aws:sqs:ap-southeast-1:${local.account_id}:kinji-v2-*"]
  }

  # Parameters: creating new secret slots. With value_wo, an existing value is only written
  # when value_wo_version changes, which CLAUDE.md forbids.
  statement {
    sid = "SsmWrite"
    actions = [
      "ssm:PutParameter",
      "ssm:DeleteParameter",
      "ssm:AddTagsToResource",
      "ssm:RemoveTagsFromResource",
    ]
    resources = ["arn:aws:ssm:ap-southeast-1:${local.account_id}:parameter/kinji-v2/*"]
  }

  # The sweeper's schedule.
  statement {
    sid = "SchedulerWrite"
    actions = [
      "scheduler:CreateSchedule",
      "scheduler:UpdateSchedule",
      "scheduler:DeleteSchedule",
    ]
    resources = ["arn:aws:scheduler:ap-southeast-1:${local.account_id}:schedule/default/kinji-v2-*"]
  }

  # Explicit Denies. "kinji-v2-ci-*" also matches "kinji-v2-*", so without this the deploy role
  # could rewrite its own policies or trust. Denying iam:* on the CI roles also blocks GetRole
  # on them, which infra/main never needs: they live in bootstrap.
  statement {
    sid     = "CiDenyProtected"
    effect  = "Deny"
    actions = ["iam:*"]
    resources = [
      "arn:aws:iam::${local.account_id}:role/kinji-v2-ci-*", # both CI roles
      aws_iam_policy.lambda_boundary.arn,                    # the boundary itself
      aws_iam_openid_connect_provider.github.arn,            # who GitHub tokens trust
    ]
  }

  # No role may have its boundary removed.
  statement {
    sid       = "CiDenyBoundaryRemoval"
    effect    = "Deny"
    actions   = ["iam:DeleteRolePermissionsBoundary"]
    resources = ["*"]
  }
}

resource "aws_iam_role_policy" "ci_deploy_write" {
  name   = "kinji-v2-ci-deploy-write"
  role   = aws_iam_role.ci_deploy.id
  policy = data.aws_iam_policy_document.ci_deploy_write.json
}

# Expected bootstrap plan: 4 to add (lambda_boundary, ci_deploy, ci_deploy_read,
# ci_deploy_write; data sources don't count), 0 to change, 0 to destroy.
