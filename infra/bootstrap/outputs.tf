# The plan role's ARN, for ci.yml's plan job (role-to-assume). Not a secret: it appears in
# every public CI log once used, so ci.yml hardcodes it instead of using a repository secret.
output "ci_plan_role_arn" {
  description = "IAM role the GitHub Actions plan job assumes through OIDC"
  value       = aws_iam_role.ci_plan.arn
}
