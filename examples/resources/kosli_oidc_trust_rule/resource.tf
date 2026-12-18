terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
  }
}

# Service account that the pipelines act as. A trust rule grants what the
# service account's privilege grants, so give it the least that fits.
resource "kosli_service_account" "ci" {
  name        = "ci-github-actions"
  description = "GitHub Actions pipelines"
  privilege   = "member"
}

# Jobs on the main branch of one GitHub repository. A rule for GitHub's issuer
# must also name an id that GitHub never reuses: repository_id or
# repository_owner_id. Print both with:
#   gh api repos/my-org/my-repo --jq '.id, .owner.id'
resource "kosli_oidc_trust_rule" "main_branch" {
  service_account_name = kosli_service_account.ci.name
  issuer               = "https://token.actions.githubusercontent.com"

  claims = {
    sub           = "repo:my-org/my-repo:ref:refs/heads/main"
    repository_id = "987654321"
  }
}

# Every repository of one owner. A value that ends in "*" is matched by any
# value that starts with what comes before it, and a second claim narrows the
# rule to the main branch. Jobs may ask for access tokens of up to 15 minutes.
resource "kosli_oidc_trust_rule" "all_repositories" {
  service_account_name = kosli_service_account.ci.name
  issuer               = "https://token.actions.githubusercontent.com"

  claims = {
    sub                 = "repo:my-org/*"
    ref                 = "refs/heads/main"
    repository_owner_id = "12345678"
  }

  max_duration_seconds = 900

  # A change to a rule replaces it. Creating the new rule first leaves no
  # moment at which the pipelines match no rule.
  lifecycle {
    create_before_destroy = true
  }
}

# Any other issuer of OIDC identity tokens that Kosli can reach, here GitLab.
resource "kosli_oidc_trust_rule" "gitlab" {
  service_account_name = kosli_service_account.ci.name
  issuer               = "https://gitlab.com"

  claims = {
    sub = "project_path:my-group/my-project:ref_type:branch:ref:main"
  }
}
