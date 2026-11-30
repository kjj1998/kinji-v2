# The plan role's ARN, for ci.yml's plan job (role-to-assume). Not a secret: it appears in
# every public CI log once used, so ci.yml hardcodes it instead of using a repository secret.
output "ci_plan_role_arn" {
  description = "IAM role the GitHub Actions plan job assumes through OIDC"
  value       = aws_iam_role.ci_plan.arn
}

# The deploy role's ARN, for ci.yml's apply job. Not a secret, for the same reason as above.
output "ci_deploy_role_arn" {
  description = "IAM role the GitHub Actions apply job assumes through OIDC (production environment only)"
  value       = aws_iam_role.ci_deploy.arn
}
