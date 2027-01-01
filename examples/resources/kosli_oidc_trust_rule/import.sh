# Import an existing trust rule using the "<service_account_name>/<rule_id>" format.
# The API lists the ids of a service account's rules:
#   GET /api/v2/service-accounts/<org>/<service_account_name>/trust-rules
terraform import kosli_oidc_trust_rule.main_branch ci-github-actions/0f5c1e2a7b9d4c3e
