# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

This is a Terraform provider for Kosli (https://kosli.com), built using the terraform-plugin-framework. It enables Infrastructure-as-Code management of Kosli resources: flows, environments, policies, controls, actions, custom attestation types and service accounts.

**Provider Status:** Stable. Schema changes follow semantic versioning: a breaking change needs a major version and, where state is affected, a state upgrader.

## Essential Commands

### Build and Install
```bash
make build              # Build the provider binary
make install            # Copy the binary to ~/.terraform.d/plugins/ (for local runs use a dev override, see Local Development)
make clean              # Remove build artifacts
```

### Testing
```bash
# Unit tests
make test               # Run unit tests with coverage (coverage.out)
make test-junit         # Same, plus JUnit XML in test-results/unit (used by CI)
make test-coverage      # Generate HTML coverage report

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

Also update repository README.md including new resources.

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

**Resources:**
- `kosli_action` - Manage actions that notify webhooks, Slack and email on environment compliance events
- `kosli_control` - Manage controls
- `kosli_custom_attestation_type` - Manage custom attestation types (JSON schema + jq rules)
- `kosli_flow` - Manage flows and their templates
- `kosli_policy` - Manage environment policies
- `kosli_policy_attachment` - Attach a policy to an environment
- `kosli_service_account` - Manage service accounts
- `kosli_service_account_api_key` - Manage a service account's API keys; the key value is returned only at creation
- `kosli_environment` - Manage physical environments (K8S, ECS, S3, docker, server, lambda, azure-apps, cloud-run)
- `kosli_logical_environment` - Manage logical environments that aggregate physical environments
- `kosli_notification_config` - Manage where Kosli-raised notifications (e.g. `api_key_expiry`) are sent; one org-wide config per notification type
- `kosli_rego_policy` - Publish versioned Rego policy bundles and wait for Kosli to validate each version. Destroy archives the policy, and creating it again unarchives it
- `kosli_repo_tags` - Manage the tags of a repo, keyed by its internal ID; Kosli records repos from attestations, so the repo itself is not managed

**Data Sources:**
- `kosli_action`, `kosli_control`, `kosli_flow`, `kosli_policy`, `kosli_service_account` - Reference the existing object of that type
- `kosli_service_account_api_keys` - List a service account's active API keys (metadata only)
- `kosli_custom_attestation_type` - Reference existing attestation types
- `kosli_environment` - Reference existing physical environments
- `kosli_logical_environment` - Reference existing logical environments
- `kosli_notification_config` - Read a notification type's targets and delivery status
- `kosli_rego_policy` - Read a rego policy and the files of its current version, or of any version by number
- `kosli_repo` - Reference one repo by internal ID, or by name plus optional VCS provider
- `kosli_repos` - List repos matching filters, returning their internal IDs

**List Resources (`terraform query`, requires Terraform >= 1.14):**
- `kosli_control` - Discover existing controls and generate import/config blocks (`internal/provider/list_resource_control.go`). List resources require the managed resource to implement `resource.ResourceWithIdentity`; `kosli_control` sets the pattern. Files follow `list_resource_<name>.go`, examples live in `examples/list-resources/<full name>/list-resource.tfquery.hcl`, templates in `templates/list-resources/`.

**Note:** Logical environments can ONLY contain physical environments, not other logical environments. See ADR-004 for the validation strategy.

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
- Strings inside maps and lists (`tags`, `jq_rules`) are not trimmed by the API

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
10. Make sure to update README

> **Important:** Any time you add or modify a Terraform resource or data source (schema changes, new attributes, new resource types), you **must** run `make docs` and stage the generated files before committing. The CI pipeline validates examples and generated docs — missing or stale docs will cause the build to fail.

### Testing Requirements

- Unit tests should mock HTTP responses
- Acceptance tests (`TF_ACC=1`) create real resources - use test org
- All acceptance tests require `KOSLI_API_TOKEN` and `KOSLI_ORG` env vars
- Tests timeout after 30 minutes

### Example Validation

Every directory under `examples/` that holds a `.tf` or `.tfquery.hcl` file is validated in CI with `terraform validate -query` against the freshly built provider (a dev override). The build job lists the directories with `make list-examples`, so a new example needs no workflow change. In the PR workflow, the `Validate examples` job reports one result for all of them, for branch rules to require. The PR workflow also runs `terraform fmt -check -recursive examples`. CI skips `terraform init`: with a dev override it only downloads the last released provider, so an example that needs a module or a second provider would need `init` restored.

Ensure examples include:
- `terraform.tfvars.example` for required variables
- Comments explaining configuration
- Must pass `terraform validate`

## CI/CD Pipeline

The main pipeline (`.github/workflows/main.yaml`) implements Kosli CD flows:

**Pipeline Stages:**
1. Setup - Creates Kosli flow and begins trail
2. Attest PR - Records PR approval
3. Test - Runs unit tests, acceptance tests, linting (tests attested to Kosli as JUnit)
4. Security Scan - Trivy filesystem scan (vuln, secret, misconfig; HIGH/CRITICAL), attested to Kosli as `trivy-scan`, and SARIF uploaded to code scanning (category `trivy`, the baseline for PR checks). Runs in parallel with Test. Findings make the attestation non-compliant and then fail the job, so the run goes red, but Build does not depend on it
5. Build - Builds binary, generates SBOM, attests artifacts
6. Validate Examples - Tests all Terraform examples

**Kosli Integration:**
- Artifacts attested: binary, SBOM, JUnit test results (unit + acceptance), Trivy scan, CodeQL scan, PR approval
- JUnit reports come from gotestsum, pinned as a Go `tool` in the separate `tools/go.mod` module (run with `go tool -modfile=tools/go.mod`), so dev tooling stays out of the provider's `go.mod`
- Trivy is installed with `aquasecurity/setup-trivy` pinned by commit SHA plus an explicit `TRIVY_VERSION` (the aquasecurity action tags were hijacked in March 2026, so never reference them by tag)
- The PR workflow (`ci.yaml`) runs the same Trivy scan without attesting and uploads SARIF to GitHub code scanning (category `trivy`)
- **PR gating:** the GitHub "Trivy" and "CodeQL" code scanning check runs fail when a PR introduces new High+ alerts compared with `main`. They block merges only when marked as required in branch protection
- Flow template: `kosli/template.yml`
- All attestations linked to git commit SHA

### PR Quality Checks

Two workflows run automated checks on pull requests:

1. **Title Validation** (`.github/workflows/pr.yaml`) - Enforces conventional commit format on PR titles
   - Runs on: opened, edited, reopened, synchronize
   - Validates format: `type(scope): description` (scope optional)
   - Requires lowercase first letter in description
   - Allowed types: feat, fix, docs, style, refactor, perf, test, build, ci, chore, revert

2. **Claude Code Review** (`.github/workflows/claude-review.yaml`) - Automated AI code review
   - Runs on: opened, synchronize, reopened, ready_for_review; skips draft PRs
   - One job reviews dependency-update PRs from bots (changelogs, upgrade risk), the other reviews every other PR
   - Authenticates to Anthropic via GitHub OIDC / Workload Identity Federation - no long-lived API key
   - Provides inline comments on code quality, bugs, security, performance
   - Posts feedback directly to PR with progress tracking
   - Permissions required: `contents: read`, `pull-requests: write`, `id-token: write` (for OIDC auth)

`.github/workflows/claude-manual.yaml` runs Claude on a PR when a comment mentions `@claude`.

The Claude workflows read `ANTHROPIC_FEDERATION_RULE_ID`, `ANTHROPIC_ORGANIZATION_ID`, and `ANTHROPIC_SERVICE_ACCOUNT_ID` from organization-level Actions variables - no per-repo setup needed. Model IDs come from the org variables `CLAUDE_OPUS_MODEL` and `CLAUDE_SONNET_MODEL`, with defaults in the workflow.

The token exchange enforces a workflow-content guard: any PR that modifies the workflow requesting the token (`.github/workflows/claude-review.yaml`) will fail the federated auth until the change lands on `main`.

### CodeQL Code Scanning

`.github/workflows/codeql.yaml` runs GitHub's CodeQL analysis on the repository:

- **Languages scanned:** `go` (the provider and API client, `build-mode: autobuild`) and `actions` (the workflow files themselves, `build-mode: none`)
- **Query suite:** `security-extended` — broader than the default suite. If it produces a large batch of low-value alerts, add `.github/codeql/codeql-config.yml` with query filters rather than dropping back to the default pack.
- **Triggers:** push to `main` (the baseline that makes PR alerts diff-scoped; each commit gets its own concurrency group so none is skipped), `pull_request` against `main`, and a weekly schedule (Thursdays 18:16 UTC)
- **Where alerts surface:** the repository **Security → Code scanning** tab, and as inline annotations on pull requests
- `fail-fast: false` on the matrix, so a Go extraction failure does not hide the `actions` results
- **Kosli attestation:** on push to `main`, an `attest` job records `codeql-scan` on the commit's trail (SARIF attached). It is compliant when GitHub shows no open high/critical CodeQL alerts on `main` at attestation time (the latest processed analysis on `main`, not strictly that commit's), so dismissing a false positive in the Security tab clears it. After attesting, the job fails if any such alerts are open, so the run goes red. It waits up to 5 minutes for the Main Pipeline to create the trail
- **gosec** (in `.golangci.yml`) complements CodeQL as a fast Go SAST check in the lint step; test files are excluded

This is CodeQL **advanced** setup. Repository *Settings → Code security → Code scanning* must have CodeQL default setup disabled or the workflow errors on every run.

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

`version = "dev"` is not a valid version constraint, so the directory `make install` fills cannot be selected from a configuration.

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
