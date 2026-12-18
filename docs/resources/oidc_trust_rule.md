---
page_title: "kosli_oidc_trust_rule Resource - terraform-provider-kosli"
subcategory: ""
description: |-
  Manages an OIDC trust rule on a Kosli service account. A trust rule lets a workload, such as a CI/CD pipeline, act as the service account without an API key: the workload presents the OIDC identity token its platform signs for it, and Kosli gives back a short-lived access token when the token comes from the rule's issuer and carries every claim the rule names.
  ~> Note: Trust rules are immutable. Changing any argument deletes the rule and creates a new one.
  ~> Note: Only an organization admin can manage trust rules, and Kosli refuses to create or delete one for a request made with an access token. Configure the provider with an admin's API key, not with an access token obtained through a trust rule or kosli auth login.
---

# Resource: kosli_oidc_trust_rule

Manages an OIDC trust rule on a Kosli service account. A trust rule lets a workload, such as a CI/CD pipeline, act as the service account without an API key: the workload presents the OIDC identity token its platform signs for it, and Kosli gives back a short-lived access token when the token comes from the rule's issuer and carries every claim the rule names.

~> **Note:** Trust rules are immutable. Changing any argument deletes the rule and creates a new one.

~> **Note:** Only an organization admin can manage trust rules, and Kosli refuses to create or delete one for a request made with an access token. Configure the provider with an admin's API key, not with an access token obtained through a trust rule or `kosli auth login`.

A trust rule belongs to one service account, managed with the `kosli_service_account` resource, and
a service account can have several. A workload is given an access token when its identity token
satisfies any one of them. Use a trust rule in place of a `kosli_service_account_api_key` for any
pipeline whose CI system issues OIDC identity tokens: there is then no Kosli secret to store or
rotate.

-> **Note:** OIDC trust rules are in beta. Contact Kosli support to have them enabled for your
organization.

## Example Usage

```terraform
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
```

## Claims

A token satisfies a rule when its issuer is the rule's `issuer` and it carries **every** claim in
`claims` with exactly the value given. Claims the rule does not name are ignored.

- `claims` must name `sub`, the claim that says who the caller is. The provider reports a rule
  without one at plan time.
- A value that ends in `*` is matched by any value that starts with the text before the `*`. A `*`
  anywhere else is matched as itself, and the value of `sub` cannot be `*` alone.
- End a prefix at a separator: `repo:my-org/*` matches only repositories of `my-org`, while
  `repo:my-org*` also matches `my-org-other/any-repo`.
- Write every value as a string, including numbers such as `repository_owner_id = "12345678"`.

### GitHub Actions

GitHub signs identity tokens for every repository it hosts, and the name of a repository or of its
owner can pass to somebody else when it is renamed or deleted. Kosli therefore refuses a rule for
`https://token.actions.githubusercontent.com` unless it names an id that GitHub never reuses:

- the claim `repository_id` or `repository_owner_id`, with its number, or
- a `sub` in the form that carries both ids, `repo:OWNER@OWNER_ID/REPOSITORY@REPOSITORY_ID:...`.

Kosli checks this when the rule is created, so a rule that names no id fails at apply time, not at
plan time. No other issuer is held to it.

## Token Lifetime

An access token given under a rule lasts 300 seconds unless the workload asks for longer. Set
`max_duration_seconds` to let a workload ask for a token of up to that length; one that asks for
more than the rule allows is refused, not given less. An access token cannot be revoked: deleting a
rule stops new tokens, and tokens already given stay valid until they expire.

## Replacing a Rule

Kosli has no way to change a trust rule, so a change to any argument deletes the rule and creates a
new one. By default Terraform deletes first, which leaves a moment at which a pipeline matches no
rule. Add `create_before_destroy` to avoid it:

```terraform
resource "kosli_oidc_trust_rule" "main_branch" {
  # ...

  lifecycle {
    create_before_destroy = true
  }
}
```

Deleting a `kosli_service_account` deletes its trust rules with it.

## Authenticating the Provider

Kosli refuses to create or delete a trust rule for a request made with an access token, whatever
the privilege of the service account the token was given to. A Terraform run that manages trust
rules must therefore authenticate with the API key of an organization admin, and cannot use a trust
rule to obtain its own credentials.

## Import

Trust rules can be imported using the `<service_account_name>/<rule_id>` format:

```shell
# Import an existing trust rule using the "<service_account_name>/<rule_id>" format.
# The API lists the ids of a service account's rules:
#   GET /api/v2/service-accounts/<org>/<service_account_name>/trust-rules
terraform import kosli_oidc_trust_rule.main_branch ci-github-actions/0f5c1e2a7b9d4c3e
```

On Terraform 1.12 and later, an `import` block can name the resource by its identity instead of an
ID:

```terraform
import {
  to = kosli_oidc_trust_rule.main_branch
  identity = {
    service_account_name = "ci-github-actions"
    id                   = "0f5c1e2a7b9d4c3e"
  }
}
```

<!-- schema generated by tfplugindocs -->
### Identity Schema

#### Required

- `id` (String) ID of the trust rule.
- `service_account_name` (String) Name of the service account the trust rule is on.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `claims` (Map of String) Claims a token must carry, as a map of claim name to value. A token matches when it carries every claim with exactly the value given; a value that ends in `*` is matched by any value that starts with what comes before the `*`. The map must name `sub`, the claim that says who the caller is, and the value of `sub` cannot be `*` alone. Write every value as a string, including numbers. A rule for GitHub's issuer, `https://token.actions.githubusercontent.com`, must also name `repository_id` or `repository_owner_id`, unless its `sub` carries both ids. Changing this forces creation of a new rule.
- `issuer` (String) Issuer of the identity tokens the rule trusts: the `iss` claim of a token, for example `https://token.actions.githubusercontent.com` for GitHub Actions. It must be an `https://` URL that names its host by a domain name, with no credentials, query or fragment, and it is compared exactly as written. Changing this forces creation of a new rule.
- `service_account_name` (String) Name of the service account the trust rule is on. Changing this forces creation of a new rule.

### Optional

- `max_duration_seconds` (Number) Longest access token the rule may yield, in seconds. Kosli accepts 60 to 3600. A workload may ask for a token of up to this length, and one that asks for longer is refused. Omit to set no limit of the rule's own, which yields tokens of 300 seconds. Changing this forces creation of a new rule.

### Read-Only

- `created_at` (String) RFC3339 UTC timestamp of when the trust rule was created.
- `created_by` (String) Identifier of the user who created the trust rule. Null for a rule that Kosli created itself.
- `id` (String) Server-assigned identifier of the trust rule.
