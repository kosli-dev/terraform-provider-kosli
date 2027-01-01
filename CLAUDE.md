# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

This is a Terraform provider for Kosli (https://kosli.com), built using the terraform-plugin-framework. It enables Infrastructure-as-Code management of Kosli resources.

**Provider Status:** Stable. Schema changes follow semantic versioning: a breaking change needs a major version and, where state is affected, a state upgrader.

## Essential Commands

### Build and Install
```bash
make build              # Build the provider binary
make install            # Build, and write dev.tfrc: a dev override for the local build (see Local Development)
make clean              # Remove build artifacts
```

### Testing
```bash
# Unit tests
make test               # Run unit tests with coverage (coverage.out)
make test-junit         # Same, plus JUnit XML in test-results/unit (used by CI)
make test-coverage      # Generate HTML coverage report

# Terraform compatibility tests (real Terraform CLI, faked Kosli API, no credentials)
make test-compat        # Run against the terraform on PATH
TF_ACC_TERRAFORM_VERSION=1.10.5 make test-compat   # Run against another version (downloaded)

# Acceptance tests (requires KOSLI_API_TOKEN and KOSLI_ORG)
make testacc            # Run all acceptance tests
make testacc-junit      # Same, plus JUnit XML in test-results/acceptance (used by CI)
make testacc-custom-attestation-type          # Specific resource tests
make testacc-custom-attestation-type-datasource
make testacc-environment
make testacc-environment-datasource
make testacc-control-list                     # List resource (terraform query), needs Terraform >= 1.14

# Individual test execution
go test -run TestClientGet ./pkg/client/...
go test -v ./...        # Verbose output
```

### Code Quality
```bash
make fmt                # Format code with gofmt
make vet                # Run go vet
make lint               # Run golangci-lint
```

### Documentation
```bash
make docs               # Generate docs using tfplugindocs
```

## Architecture

### Two-Layer Design

The codebase follows a clean separation between API client and Terraform provider:

**1. API Client Layer (`pkg/client/`)**
- Reusable Go client for Kosli API
- Can be imported by other Go projects
- Thin wrapper that transparently reflects API behavior
- Handles authentication, retries, error parsing
- Files:
  - `client.go` - Core HTTP client with retry logic (hashicorp/go-retryablehttp)
  - `custom_attestation_types.go` - Custom attestation type operations
  - `environments.go` - Environment operations
  - `errors.go` - API error handling

**2. Provider Layer (`internal/provider/`)**
- Terraform-specific implementation using terraform-plugin-framework
- Resources and data sources
- Schema definitions for Terraform configurations
- Files follow pattern: `resource_<name>.go`, `data_source_<name>.go`
- Acceptance tests: `*_acc_test.go`
- Unit tests: `*_test.go`

### Client Configuration

The client supports:
- Environment variables: `KOSLI_API_TOKEN`, `KOSLI_ORG`, `KOSLI_API_URL`
- Regional endpoints: EU (https://app.kosli.com), US (https://app.us.kosli.com)
- Configurable timeouts (default 30s)
- Automatic retry with exponential backoff (3 retries by default)
- Custom User-Agent with provider version
- First-party analytics headers (`X-Kosli-Client`, `X-Kosli-Operation`, `X-Kosli-Invocation-Id`, see `pkg/client/analytics.go`). They carry static type names and verbs only, never configuration values

### Resources and Data Sources

The provider's `Resources`, `DataSources` and `ListResources` functions in `internal/provider/provider.go` register every resource, data source and list resource, and `docs/` is generated from them. Read those for the current list. What the code does not make obvious:

- `kosli_oidc_trust_rule`: a trust rule on a service account. Kosli has no endpoint for a single
  rule and none that changes one, so Read finds the rule in the service account's list and every
  argument forces replacement. Kosli refuses to create or delete a rule for a request made with an
  access token, so the provider needs an admin's API key
- `kosli_rego_policy`: destroy archives the policy, and creating it again unarchives it
- `kosli_repo_tags`: keyed by the repo's internal ID. Kosli records repos from attestations, so the repo itself is not managed
- `kosli_service_account_api_key`: the key value is returned only at creation
- Logical environments can ONLY contain physical environments, not other logical environments. See ADR-004 for the validation strategy
- List resources (`terraform query`) need Terraform >= 1.14 and a managed resource that implements `resource.ResourceWithIdentity`; `kosli_control` sets the pattern (`internal/provider/list_resource_control.go`). Files follow `list_resource_<name>.go`, examples live in `examples/list-resources/<full name>/list-resource.tfquery.hcl`, templates in `templates/list-resources/`

## Key Patterns

### Provider Entry Point
- `main.go` - Registers provider with Terraform
- Provider version set via ldflags during build (GoReleaser)
- Debug mode available with `-debug` flag

### API Client Usage
```go
client, err := client.NewClient(apiToken, org,
    client.WithTimeout(60*time.Second),
    client.WithUserAgent("terraform-provider-kosli/v0.1.0"),
)
```

### Resource Implementation
Resources must implement terraform-plugin-framework interfaces:
- `Metadata()` - Resource type name
- `Schema()` - Define Terraform schema
- `Create()`, `Read()`, `Update()`, `Delete()` - CRUD operations
- `ImportState()` - Support terraform import

Every method that calls the API starts by tagging the context so requests carry `X-Kosli-Operation` (see `internal/provider/operation.go`):
- Resources: `ctx = resourceOperation(ctx, r, opCreate)` (`opRead`, `opUpdate`, `opDelete`, `opImport`)
- Data sources: `ctx = dataSourceOperation(ctx, d)`
- List resources: `ctx = listResourceOperation(ctx, l)`

### Values the API normalizes
Kosli strips leading and trailing whitespace from every top-level string of a request body and normalizes it to Unicode NFC, so a `description` ending in a newline is stored without it. State must keep the configured spelling, or the apply fails with "Provider produced inconsistent result after apply".
- Free-text attributes (`description`, a free-text `name`): map the API's value with `apiTextToState(data.X, apiValue)` (`internal/provider/api_text.go`), where `data` holds the plan or prior state. It also maps `""` to null
- Values the API rewrites in ways the provider cannot reproduce (the link URLs of `kosli_control`): keep the planned value on create and update, and record the API's answer in private state so Read can tell the configured spelling from drift (`resource_control.go`)
- Strings inside maps and lists (`tags`, `jq_rules`) are not trimmed by the API. The `claims` of
  `kosli_oidc_trust_rule` are the exception: Kosli trims and normalizes each claim's name and
  value, and `trustRuleClaimsToState` (`resource_oidc_trust_rule.go`) keeps the configured spelling

### Error Handling
- Client returns structured errors with HTTP status codes
- Provider converts API errors to Terraform diagnostics
- Check `pkg/client/errors.go` for error types

## Development Workflow

### Adding a New Resource

1. Define API methods in `pkg/client/<resource>.go`
2. Add tests in `pkg/client/<resource>_test.go`
3. Create `internal/provider/resource_<name>.go` with schema and CRUD
4. Create `internal/provider/resource_<name>_test.go` for unit tests
5. Create `internal/provider/resource_<name>_acc_test.go` for acceptance tests
6. Add examples in `examples/resources/<resource_name>/`
7. **Run `make docs` and commit the generated `docs/` files** — CI validates that docs are up to date; skipping this will break the build
8. Make sure to update testing and update `internal/provider/provider_test.go` with new resources
9. Give the resource an identity (`internal/provider/identity.go`): an `IdentitySchema` built with `stringIdentitySchema`, `defer syncIdentityFromState(...)` in Create, Read and Update, and an `ImportState` that accepts an ID or an identity. Add the resource to `wantResourceIdentities` in `identity_test.go`, which fails for a resource without one, and an `import-by-identity.tf` example. Set `MutableIdentity` when an identifying attribute can change without a replacement: a rename in place, or a Read that takes the attribute from the API's answer (an action is read by number, so a rename in Kosli changes its name on refresh). Without the flag the framework fails that update or refresh with "Unexpected Identity Change"

> **Important:** Any time you add or modify a Terraform resource or data source (schema changes, new attributes, new resource types), you **must** run `make docs` and stage the generated files before committing. The CI pipeline validates examples and generated docs — missing or stale docs will cause the build to fail.

### Testing Requirements

- Unit tests should mock HTTP responses
- Acceptance tests (`TF_ACC=1`) create real resources - use test org
- Acceptance tests run in parallel: use `resource.ParallelTest` and random names (`acctest.RandomWithPrefix`), and assert nothing about the whole organization (a list's exact length). The Makefile targets pass `-parallel $(ACC_PARALLEL)`, 8 by default. Lower it with `ACC_PARALLEL=1 make testacc`
- A resource Kosli holds once per organization (`kosli_notification_config`) cannot have a random name, so two CI runs testing it at once undo each other's steps. Its acceptance tests use `testAccOrgSingletonPreCheck`, which skips unless `KOSLI_ACC_ORG_SINGLETONS` is set. Only `main.yaml` sets it, because the Main Pipeline never runs twice at once, so pull request runs skip these tests. Use the same pre-check for any new singleton, and keep it on `resource.Test`: Go finishes those tests before it starts the parallel ones
- Compatibility tests (`TestCompat...`, `TF_COMPAT=1`) run the real Terraform CLI against the provider with the Kosli API faked by `fakeKosli` (`internal/provider/compat_fake_test.go`). They cover what depends on the Terraform version: plan, apply, import, identity, private state, state upgrade and `terraform query`. Add a case, and the endpoints it needs to the fake, when a change depends on that. `make test` skips them
- All acceptance tests require `KOSLI_API_TOKEN` and `KOSLI_ORG` env vars
- Tests timeout after 30 minutes

### Example Validation

Every directory under `examples/` that holds a `.tf` or `.tfquery.hcl` file is validated in CI with `terraform validate -query` against the freshly built provider (a dev override). The build job lists the directories with `make list-examples`, so a new example needs no workflow change. In the PR workflow, the `Validate examples` job reports one result for all of them, for branch rules to require. The PR workflow also runs `terraform fmt -check -recursive examples`. CI skips `terraform init`: with a dev override it only downloads the last released provider, so an example that needs a module or a second provider would need `init` restored.

Ensure examples include:
- `terraform.tfvars.example` for required variables
- Comments explaining configuration
- Must pass `terraform validate`

## CI/CD Pipeline

The workflows in `.github/workflows/` say what runs and when: `main.yaml` (push to `main`), `ci.yaml` and `pr.yaml` (pull requests), `terraform-compat.yaml`, `codeql.yaml`, `claude-review.yaml`, `claude-manual.yaml`, `release.yaml` and `changelog.yaml`. Read them for stages and triggers. What they do not make obvious:

- **Kosli trail:** `main.yaml` attests the binary, SBOM, JUnit results, Trivy scan, CodeQL scan and PR approval to a trail named by the commit SHA, against the flow template `kosli/template.yml`. The release gate asserts that trail, so a commit on `main` without a Main Pipeline run cannot be released
- **Terraform versions:** `ci.yaml` and `main.yaml` run everything on Terraform 1.17. Only `terraform-compat.yaml` runs a version matrix: the documented minimum (1.10), the minimum for `terraform query` (1.14) and `latest`, which floats. Its weekly schedule is what finds a breaking Terraform release, and a failed scheduled run opens an issue (or comments on the open one). It stays out of the Kosli trail, so it does not affect the release gate
- **Security Scan does not gate Build:** Trivy findings make the `trivy-scan` attestation non-compliant and then fail the job, so the run goes red, but Build does not depend on it
- **Trivy is pinned by commit SHA** (`aquasecurity/setup-trivy`) plus an explicit `TRIVY_VERSION`. The aquasecurity action tags were hijacked in March 2026, so never reference them by tag
- **harden-runner** (`step-security/harden-runner`, pinned by commit SHA) is the first step of every job, with `egress-policy: audit`: outbound traffic is recorded, nothing is blocked. A new job needs the step too
- **gotestsum** produces the JUnit reports. It is pinned as a Go `tool` in the separate `tools/go.mod` module (run with `go tool -modfile=tools/go.mod`), so dev tooling stays out of the provider's `go.mod`
- **Code scanning checks:** the GitHub "Trivy" and "CodeQL" check runs fail when a PR introduces new High+ alerts compared with `main`. They block merges only when marked as required in branch protection
- **PR titles** must be conventional commits, `type(scope): description` with an optional scope and a lowercase first letter in the description. `pr.yaml` lists the allowed types
- **Claude review** skips draft PRs. `claude-manual.yaml` (`@claude` comments) only runs for comments from an `OWNER`, `MEMBER` or `COLLABORATOR`; anyone else gets a skipped run. The Claude workflows authenticate through GitHub OIDC (Workload Identity Federation) and read `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID`, `ANTHROPIC_SERVICE_ACCOUNT_ID`, `CLAUDE_OPUS_MODEL` and `CLAUDE_SONNET_MODEL` from organization-level Actions variables (the model IDs have defaults in the workflow), so no per-repo setup is needed
- **Workflow-content guard:** any PR that modifies a workflow requesting the token will fail the federated auth until the change lands on `main`

### CodeQL Code Scanning

- **Advanced setup:** repository *Settings → Code security → Code scanning* must have CodeQL default setup disabled, or `codeql.yaml` errors on every run
- **Query suite:** `security-extended`. If it produces a large batch of low-value alerts, add `.github/codeql/codeql-config.yml` with query filters rather than dropping back to the default pack
- **Push to `main` is the baseline** that makes PR alerts diff-scoped, so each commit gets its own concurrency group and none is skipped
- **`fail-fast: false`** on the matrix, so a Go extraction failure does not hide the `actions` results
- **Kosli attestation:** on push to `main`, the `attest` job records `codeql-scan` on the commit's trail. It is compliant when GitHub shows no open high/critical CodeQL alerts on `main` at attestation time (the latest processed analysis on `main`, not strictly that commit's), so dismissing a false positive in the Security tab clears it. After attesting, the job fails if any such alerts are open. It waits up to 5 minutes for the Main Pipeline to create the trail
- **gosec** (in `.golangci.yml`) is the fast Go SAST check in the lint step; test files are excluded

## Release Process

Releases use GoReleaser (`.goreleaser.yml`) triggered by git tags:

```bash
git tag -a v1.0.0 -m "Release v1.0.0"
git push origin v1.0.0
```

**Automated steps:**
- Kosli compliance gate (runs first): asserts the binary the Main Pipeline attested on the tagged commit's trail against the flow template (`kosli assert artifact --flow`), so every attestation must be present and compliant. If main's runs for the tagged commit are still going, it waits (up to 15 minutes) until the trail is no longer `INCOMPLETE`; it fails at once if one of those runs failed, was cancelled or timed out. Re-run the workflow after fixing or re-running that run
- Multi-platform builds (macOS, Linux, Windows for amd64/arm64)
- GPG signing of artifacts
- SBOM generation
- GitHub Release with auto-generated release notes
- AI-generated `CHANGELOG.md` entry (see below)
- Binary naming: `terraform-provider-kosli_v{version}`

### GitHub Release notes (GoReleaser)

GoReleaser groups commits into the GitHub Release body using conventional-commit prefixes:
- `feat:` → Features section
- `fix:` → Bug Fixes section
- `docs:` → Documentation section
- Merge commits and `chore:` excluded from release notes

This mapping applies **only** to the GitHub Release body, not to `CHANGELOG.md`.

### `CHANGELOG.md` (Claude Code action)

After the Release workflow completes, the separate `.github/workflows/changelog.yaml` workflow (triggered via `workflow_run`) runs `anthropics/claude-code-action` (authenticated via the same OIDC/WIF federation used by the PR review job) to generate the new `CHANGELOG.md` entry and open a PR against `main`. It can also be dispatched manually with a `version` input (e.g. `v0.7.0`) to backfill an entry for a release whose automatic run failed; entries are dated by the tag's own date (tagger date for annotated tags, commit date for lightweight ones), so backfills carry the correct release date. Pre-release tags (e.g. `v0.8.0-rc1`) get entries too: a pre-release entry covers commits since the previous tag of any kind, while a stable release consolidates everything since the last stable tag (superseding the interim pre-release entries). The changelog generation cannot live in `release.yaml` itself because `claude-code-action` does not support tag-push events.

The single source of truth for scope, format, ordering, and style is the skill at `.claude/skills/changelog-creator/SKILL.md`. Both the workflow and the local helper script load that file as the governing prompt; the wrappers themselves only supply runtime data (commits, previous tag, version, date). To change the changelog rules, edit the skill - do not edit the wrappers.

Key points enforced by the skill (full detail in `SKILL.md`):
- Scope is filtered to user-observable provider changes only. CI, internal tests, repo tooling, formatting, and no-behavior dependency bumps are excluded.
- Format follows HashiCorp's Terraform plugin changelog spec: subsystem prefixes (`resource/<name>:`, `data_source/<name>:`, `provider:`, `client:`, `docs:`), `[GH-####]` references, category order BREAKING CHANGES → NOTES → FEATURES → IMPROVEMENTS → BUG FIXES, `provider:` first within a category then lexicographic by subsystem.
- If no commits in the range are user-facing, the entry collapses to a single `NOTES` line stating no user-facing changes.

`scripts/changelog-ai.sh` is the local-developer counterpart. It calls the Anthropic Messages API directly with a developer's `ANTHROPIC_API_KEY` (no GitHub OIDC token locally) but loads the same skill file as the workflow, so output should match what CI produces.

## Important Context

### Attestation Types
- Define JSON schema for attestation data structure
- Include jq rules that evaluate to `true` for compliance
- Naming: Must start with letter/number, contain only letters, numbers, `.`, `-`, `_`, `~`
- Use cases: Security scans, test coverage, code quality, custom compliance

### Service Account Requirements
Provider requires Kosli Service Account with **Admin permissions** to manage resources.

### Architecture Decision Records
The `adrs/` directory contains important architectural decisions:
- ADR-001: Terraform schema design patterns
- ADR-002: API client architecture and reusability
- ADR-003: Resource schema design and API abstraction
- ADR-004: Logical environment validation strategy
- ADR-005: In-place rename of flows, environments and logical environments (a `name` change is an Update through the API rename endpoints, not a replacement)

Review ADRs when making architectural changes.

## Local Development

### Testing with Local Provider

After `make build`, point Terraform at the binary with a dev override (`~/.terraformrc` or a file named by `TF_CLI_CONFIG_FILE`), leave `version` out of `required_providers`, and skip `terraform init`:

```hcl
provider_installation {
  dev_overrides {
    "kosli-dev/kosli" = "/absolute/path/to/terraform-provider-kosli"
  }
  direct {}
}
```

`make install` builds the binary and writes that file as `dev.tfrc` in the repository root (ignored by git); export `TF_CLI_CONFIG_FILE` to its path.

### Debugging
```bash
export TF_LOG=DEBUG
export TF_LOG_PATH=./terraform.log
terraform apply
```

## Project Structure

```
terraform-provider-kosli/
├── adrs/                   # Architecture Decision Records
├── docs/                   # Generated documentation (don't edit)
├── examples/               # Terraform configuration examples
│   ├── resources/         # Resource examples
│   ├── data-sources/      # Data source examples
│   └── complete/          # End-to-end examples
├── internal/provider/     # Terraform provider implementation
├── pkg/client/            # Reusable Kosli API client
├── templates/             # tfplugindocs templates
├── main.go                # Provider entry point
├── Makefile               # Build automation
└── .github/workflows/     # CI/CD pipelines
```
