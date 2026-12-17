# Changelog

## v1.0.0 (December 17, 2026)

BREAKING CHANGES:

* resource/kosli_action: Removed the `webhook_url` attribute in favour of `webhooks`; a configuration that sets `webhook_url` now fails with "Unsupported argument", so replace `webhook_url = "https://..."` with `webhooks = ["https://..."]`. Stored values are moved into `webhooks` by a state upgrade, so a rewritten configuration plans no change [GH-364]

IMPROVEMENTS:

* docs: Updated the README and provider documentation for 1.0, including how to create an API key for a service account and how to test a local build with a development override [GH-363]

BUG FIXES:

* resource/kosli_action: Fixed the state upgrade from `webhook_url` to `webhooks` storing a webhook twice when the URLs differ only in letter case or a trailing slash [GH-366]
* resource/kosli_control: Fixed a change in the letter case of `identifier` replacing the control; it is now an update in place, and a refresh no longer fails with "Unexpected Identity Change" when Kosli returns a different spelling [GH-367]

## v0.15.0 (December 15, 2026)

BREAKING CHANGES:

* data_source/kosli_action: `last_modified_at` is now an RFC3339 string in UTC with whole seconds instead of a unix-seconds number; expressions that use it as a number need updating [GH-350]
* data_source/kosli_environment: `last_modified_at` and `last_reported_at` are now RFC3339 strings in UTC with whole seconds instead of unix-seconds numbers; expressions that use them as numbers need updating [GH-350]
* data_source/kosli_logical_environment: `last_modified_at` is now an RFC3339 string in UTC with whole seconds instead of a unix-seconds number; expressions that use it as a number need updating [GH-350]
* data_source/kosli_policy: `created_at` is now an RFC3339 string in UTC with whole seconds instead of a unix-seconds number; expressions that use it as a number need updating [GH-350]
* resource/kosli_action: `last_modified_at` is now an RFC3339 string in UTC with whole seconds instead of a unix-seconds number; existing state is upgraded automatically without a re-import [GH-350]
* resource/kosli_policy: `created_at` is now an RFC3339 string in UTC with whole seconds instead of a unix-seconds number; existing state is upgraded automatically without a re-import, and a policy whose creation time Kosli reports as null now reads as null instead of `0` [GH-350]

IMPROVEMENTS:

* provider: Added a resource identity to every resource, so import blocks can name a resource by identity on Terraform 1.12 and later; existing string import IDs keep working [GH-352]
* resource/kosli_action: Deprecated `webhook_url` in favour of `webhooks`, to be removed in v1.0.0; Terraform now warns when it is set, and moving a URL to `webhooks` updates the action in place [GH-353]
* resource/kosli_action: Importing an action with exactly one generic webhook now stores the URL in `webhooks` instead of the deprecated `webhook_url` [GH-353]
* resource/kosli_rego_policy: Added a `timeouts` block with `create` and `update` to set how long to wait for Kosli to validate a published version, defaulting to 5 minutes [GH-351]

BUG FIXES:

* provider: Fixed "Provider produced inconsistent result after apply" when a `description` had leading or trailing whitespace that Kosli trims, on environments, logical environments, flows, policies, custom attestation types, service accounts, service account API keys and rego policies; the configured value is kept, the next plan is empty, and a change made in Kosli still shows as drift [GH-362]
* resource/kosli_control: Fixed "Provider produced inconsistent result after apply" when Kosli trims whitespace from `name` or `description` or rewrites a link URL in a canonical form; the configured spelling is kept and a change made in Kosli still shows as drift [GH-360]
* resource/kosli_rego_policy: Fixed "Provider produced inconsistent result after apply" when Kosli trims or normalises the `name` of a policy [GH-362]

## v0.14.2 (December 1, 2026)

NOTES:

* data_source/kosli_action: Looking up an action by name now matches only actions of type `env`, even though the underlying Kosli API lists actions of every type; a flow action sharing a name with an environment action can no longer be returned as the environment action [GH-331]
* resource/kosli_action: Reading or importing an action by name now matches only actions of type `env`, even though the underlying Kosli API lists actions of every type; a flow action sharing a name with an environment action can no longer be read or imported as the environment action [GH-331]

BUG FIXES:

* provider: Rejected a `timeout` below 1 during validation, instead of failing every plan with an unclear "Unable to Create Kosli API Client" error [GH-344]
* provider: Fixed `terraform plan` failing with "timeout must be greater than 0" when `timeout` depends on a value unknown at plan time, by falling back to the default timeout instead [GH-344]
* docs: Documented that destroying a `kosli_custom_attestation_type` archives it, and that an archived type's name can not be reused [GH-345]
* resource/kosli_custom_attestation_type: Removed an archived custom attestation type from state instead of failing every plan, apply and destroy [GH-345]
* resource/kosli_custom_attestation_type: Fixed destroy failing when the type was already archived outside Terraform, and added a clearer error when a create or update is refused because its name belongs to an archived type [GH-345]
* resource/kosli_environment: Removed an archived environment from state instead of failing every plan, apply and destroy [GH-345]
* resource/kosli_logical_environment: Removed an archived logical environment from state instead of failing every plan, apply and destroy [GH-345]

## v0.14.1 (November 26, 2026)

IMPROVEMENTS:

* provider: Removed the "may not be enabled for your organization" hint from `403` errors returned by `kosli_control` and `kosli_rego_policy` resources, data sources and list resources; the underlying API error is still reported [GH-326]
* docs: Removed the beta notice from `kosli_control` and `kosli_rego_policy` documentation now that Controls has been released [GH-326]

## v0.14.0 (November 26, 2026)

FEATURES:

* **New Resource**: `kosli_rego_policy` for publishing versioned Rego policy bundles and waiting for Kosli to validate each version [GH-312]
* **New Data Source**: `kosli_rego_policy` for reading a Rego policy's current or a specific version, including its files and digest [GH-324]

BUG FIXES:

* resource/kosli_control: Fixed apply failing with an inconsistent result error after updating a control's `name`, `description`, `links`, or `tags` [GH-323]

## v0.13.0 (November 13, 2026)

FEATURES:

* **New Resource**: `kosli_repo_tags` for managing the tags of a Kosli repo by its internal ID [GH-315]
* **New Data Source**: `kosli_repo` for querying a single repo by internal ID, or by name and optional VCS provider [GH-315]
* **New Data Source**: `kosli_repos` for listing repos matching filters and returning their internal IDs [GH-315]

## v0.12.1 (November 10, 2026)

NOTES:

* provider: Built with Go 1.27; building the provider from source or importing `pkg/client` now requires Go 1.27.3 or later [GH-308]

## v0.12.0 (November 10, 2026)

BREAKING CHANGES:

* resource/kosli_action: Import now refuses an action created by the Kosli Slack app, since its channel subscription is not modeled by the resource and would be dropped on the next update [GH-305]

IMPROVEMENTS:

* data_source/kosli_action: Added `emails`, `slack_webhooks`, and `webhooks` attributes, returning every notification target configured on an action [GH-305]
* resource/kosli_action: Added `emails`, `slack_webhooks`, and `webhooks` attributes for email, Slack and multiple webhook targets; `webhook_url` is now optional and can be combined with `emails` and `slack_webhooks`, but not with `webhooks` [GH-305]
* resource/kosli_environment: Added support for `azure-apps` and `cloud-run` environment types [GH-304]
* resource/kosli_environment: Added a plan-time warning when `type` is set to `logical`, pointing to `kosli_logical_environment` [GH-304]

BUG FIXES:

* resource/kosli_action: Fixed detection of notification targets added or changed outside Terraform, which were previously ignored unless they were the first target [GH-305]

## v0.11.0 (November 4, 2026)

IMPROVEMENTS:

* resource/kosli_environment: Renaming via `name` now plans as an in-place update instead of destroying and recreating the resource, preserving its identity, snapshots and tags, and keeping the old name resolvable until reused [GH-297]
* resource/kosli_flow: Renaming via `name` now plans as an in-place update instead of destroying and recreating the resource, preserving its identity and trails, and keeping the old name resolvable until reused [GH-297]
* resource/kosli_logical_environment: Renaming via `name` now plans as an in-place update instead of destroying and recreating the resource, preserving its identity, tags and included environments, and keeping the old name resolvable until reused [GH-297]

## v0.10.2 (October 28, 2026)

IMPROVEMENTS:

* client: Added first-party analytics headers to outgoing API requests, carrying only static resource and operation names, never configuration values [GH-293]

## v0.10.1 (October 26, 2026)

IMPROVEMENTS:

* client: Routed HTTP request and retry logging through `tflog` so it honors `TF_LOG` instead of always printing to stderr [GH-286]
* docs: Documented that destroying `kosli_environment` and `kosli_logical_environment` requires a service account with the Admin role, since destroy archives the environment [GH-289]

BUG FIXES:

* provider: Rejected non-`https` `api_url` and `KOSLI_API_URL` values, except loopback addresses used for local testing, instead of sending the API token in cleartext [GH-286]
* client: Percent-encoded resource names, identifiers, and import IDs in API request paths so values containing `/` no longer redirect a request to a different endpoint [GH-286]
* client: Capped API response bodies to prevent unbounded memory use when reading responses [GH-286]
* client: Updated the `golang.org/x/net` dependency to fix CVE-2026-78669, a HIGH severity HTTP/2 denial-of-service vulnerability [GH-281]

## v0.10.0 (October 1, 2026)

FEATURES:

* **New Resource**: `kosli_notification_config` for managing where Kosli sends the notifications it raises itself (currently `api_key_expiry`)
* **New Data Source**: `kosli_notification_config` for querying notification configuration targets and delivery status

IMPROVEMENTS:

* client: Added support for getting, setting, and deleting notification configuration targets (email addresses, Slack webhooks, and webhooks)

BUG FIXES:

* resource/kosli_action: Corrected the `triggers` attribute documentation to describe all six valid values and fixed the incorrect `ON_SCALED_ARTIFACT` description, which fires on artifact compliance or provenance changes rather than scaling [GH-267]

## v0.9.4 (September 11, 2026)

BUG FIXES:

* resource/kosli_service_account_api_key: Fixed `expires_at` producing an inconsistent result after apply by aligning the provider with the server's 365-day cap on API key expiry, including the "never expires" case [GH-258]

NOTES:

* resource/kosli_service_account_api_key: `expires_at` is now capped at 365 days by the server; omitting it yields the maximum 365-day expiry rather than a non-expiring key [GH-258]

## 0.9.3 (August 18, 2026)

FEATURES:

* data_source/kosli_custom_attestation_type: Added `summary` attribute exposing the ordered, labelled jq expressions rendered as rows on the attestation detail page [GH-243]
* resource/kosli_custom_attestation_type: Added optional `summary` attribute for defining ordered, labelled jq expressions rendered as rows on the attestation detail page, with URL values rendered as links [GH-243]

BUG FIXES:

* data_source/kosli_custom_attestation_type: Fixed `schema` being read as an empty string instead of `null` for attestation types defined without a schema, which caused a "not valid JSON" error [GH-243]

## 0.9.2 (July 30, 2026)

BREAKING CHANGES:

* data_source/kosli_environment: Removed the `include_scaling` attribute; the Kosli API no longer honors it and always reports it as `false` [GH-236]
* resource/kosli_environment: Removed the `include_scaling` attribute; the Kosli API no longer honors it, so setting it to `true` caused apply failures [GH-236]

## 0.9.1 (July 28, 2026)

NOTES:

* No user-facing changes in this release.

## 0.9.0 (July 15, 2026)

NOTES:

* No user-facing changes in this release. (internal refactoring and optimisation)

## 0.8.1 (July 10, 2026)

FEATURES:

* **New List Resource**: `kosli_control` for discovering existing Kosli Controls via `terraform query` (requires Terraform >= 1.14)

IMPROVEMENTS:

* list_resource/kosli_control: Added `search` and `archived` filters to the list configuration for scoping query results
* list_resource/kosli_control: Surfaces the Controls beta feature-flag hint on `403` responses, matching the `kosli_control` resource
* docs: Added a `.tfquery.hcl` example and generated documentation for the new `kosli_control` list resource

## 0.8.0 (July 8, 2026)

FEATURES:

* **New Resource**: `kosli_control` for managing Kosli Controls (beta)
* **New Data Source**: `kosli_control` for querying existing Kosli Controls (beta)

IMPROVEMENTS:

* client: Added a `Control` client supporting create/get/list/update/archive of Kosli Controls
* resource/kosli_control: Added `identifier` (immutable), `name`, `description`, and `links` attributes, plus computed `version`, `created_at`, `created_by`, `tags`, and `policies_referencing`; supports import by `identifier`
* resource/kosli_control: Archived controls are treated as deleted for drift detection, with diagnostics hinting at the Controls beta feature flag on `403` responses and at archived identifier conflicts on `409` responses
* data_source/kosli_control: Added lookup of existing controls by `identifier`
* docs: Added examples and generated documentation for the new `kosli_control` resource and data source

## 0.7.0 (July 7, 2026)

FEATURES:

* **New Resource**: `kosli_service_account` for managing Kosli service accounts
* **New Resource**: `kosli_service_account_api_key` for managing service account API keys
* **New Data Source**: `kosli_service_account` for querying existing service accounts

IMPROVEMENTS:

* client: Added `ServiceAccount` and `ServiceAccountAPIKey` clients supporting create/get/list/update/delete of service accounts and create/list/revoke of their API keys
* resource/kosli_service_account: Added `name`, `description`, and `privilege` attributes with import support by `name`
* resource/kosli_service_account_api_key: Added support for minting and revoking API keys; the raw key is a write-once sensitive value preserved across reads, and all arguments force replacement since keys are immutable
* data_source/kosli_service_account: Added lookup of existing service accounts by `name`
* docs: Added examples and generated documentation for the new service account resources and data source

## 0.6.4 (May 11, 2026)

IMPROVEMENTS:

* provider: Bumped Go version to 1.26

## 0.6.3 (April 29, 2026)

BUG FIXES:

* resource/kosli_environment: Fixed race condition where a parallel destroy+create (triggered by a Terraform resource label rename) could cause the post-create read to receive a 404 "has been archived" error. The provider now retries the create PUT and subsequent GET with bounded backoff when a 404 is encountered [GH-121]

NOTES:

* If you are intentionally renaming a Terraform resource label for a Kosli environment (while keeping the same `name`), the recommended approach is `terraform state mv`.

## 0.6.2 (April 29, 2026)

IMPROVEMENTS:

* docs: Updated policy schema URL from `kosli.com/schemas/policy/environment/v1` to `docs.kosli.com/schemas/policy/v1` across all examples and documentation [GH-183]

BUG FIXES:

* resource/kosli_environment: Fixed clearing environment description by switching from PUT to PATCH endpoint - empty string descriptions are now correctly applied [GH-186]
* resource/kosli_logical_environment: Fixed clearing environment description by switching from PUT to PATCH endpoint - empty string descriptions are now correctly applied [GH-186]

## 0.6.1 (April 21, 2026)

IMPROVEMENTS:

* ci: Expanded PR validation to cover all 13 examples, matching the main pipeline and preventing broken examples from slipping through review [GH-177]
* ci: Added Slack notification on release to improve release visibility [GH-181]

BUG FIXES:

* client: Bumped `hc-install` to v0.9.4 to resolve `openpgp: key expired` errors caused by an expired HashiCorp GPG key that was breaking acceptance tests [GH-180]

NOTES:

* Dependency: Updated `kosli-dev/setup-cli-action` from v3 to v4; note that omitting the `version` input now defaults to `latest` [GH-179]

## 0.6.0 (April 15, 2026)

FEATURES:

* resource/kosli_environment: Added `tags` attribute for managing resource tags via dedicated Kosli tags API endpoint
* data_source/kosli_environment: Added `tags` attribute for reading resource tags
* resource/kosli_logical_environment: Added `tags` attribute for managing resource tags
* data_source/kosli_logical_environment: Added `tags` attribute for reading resource tags
* resource/kosli_flow: Added `tags` attribute for managing resource tags
* data_source/kosli_flow: Added `tags` attribute for reading resource tags

IMPROVEMENTS:

* client: Added `Patch()` HTTP method to support tag management via dedicated API endpoint
* client: Added `TagResource()` client method for applying tag diffs (`set_tags`/`remove_tags`) via `PATCH /api/v2/tags/{org}/{resourceType}/{name}`
* resource/kosli_environment: Tags are applied as a diff (only changed tags are sent to the API) to avoid unnecessary updates
* resource/kosli_flow: Generalized `applyTags` helper to accept a `resourceType` parameter, enabling reuse across environment, logical environment, and flow resources
* resource/kosli_logical_environment: Introduced `mapLogicalEnvToState()` to consolidate state mapping and normalize nil tags to an empty map, preventing state drift
* resource/kosli_flow: Nil API tags normalized to empty map in `mapFlowToModel` to prevent drift when `tags = {}` is set in config
* docs: Updated schema documentation and examples for environment, logical environment, and flow resources to include tags usage

## 0.5.0 (April 1, 2026)

FEATURES:

* **New Resource**: `kosli_flow` for managing Kosli flows with full CRUD lifecycle support, including `name`, `description`, and `template` attributes
* **New Data Source**: `kosli_flow` for querying existing Kosli flows by name, exposing `name`, `description`, and `template` attributes

IMPROVEMENTS:

* docs: Added documentation and examples for `kosli_flow` resource and data source

BUG FIXES:

* ci: Fixed CI workflows when adding new Terraform resources to use local provider build instead of released version [GH-166]
* ci: Fixed GitHub Actions bot email to produce verified commits on GHA-created PRs [GH-164]

## 0.4.2 (March 26, 2026)

IMPROVEMENTS:

* client: Simplified `type_schema` handling by changing `TypeSchema` from `string` to `json.RawMessage` to accept proper JSON objects returned by the Kosli API
* client: Removed Python repr normalization workaround (`normalizePythonToJSON()`) after server-side fix

BUG FIXES:

* resource/kosli_custom_attestation_type: Fixed unmarshalling error caused by API returning `type_schema` as a JSON object instead of a Python repr() string [GH-160]
* data_source/kosli_custom_attestation_type: Fixed unmarshalling error caused by API returning `type_schema` as a JSON object instead of a Python repr() string [GH-160]

## 0.4.0

FEATURES:

* **New Resource**: `kosli_action` for managing webhook notification actions triggered by environment compliance events
* **New Data Source**: `kosli_action` for querying existing webhook notification actions
* **New Resource**: `kosli_policy` for managing Kosli policies
* **New Data Source**: `kosli_policy` for querying existing Kosli policies
* **New Resource**: `kosli_policy_attachment` for attaching policies to Kosli resources

IMPROVEMENTS:

* client: Added Actions API client methods for CRUD operations on webhook notification actions
* docs: Updated README with new resources and data sources

BUG FIXES:

* resource/kosli_action: Fixed failing acceptance tests [GH-132]

## 0.3.1

IMPROVEMENTS:

* client: Extracted Python-to-JSON normalization to dedicated `normalizePythonToJSON()` function for better maintainability
* client: Improved regex-based conversion to handle Python literals (`True`/`False`/`None`) in all contexts (object properties, arrays, nested structures)
* client: Optimized performance by moving regex compilation to package-level variables
* docs: Added "Known Issues" section to README documenting Python keyword conversion limitation

BUG FIXES:

* resource/kosli_custom_attestation_type: Fixed handling of Python boolean and null values in schemas returned by the Kosli API [GH-106]
* data_source/kosli_custom_attestation_type: Fixed handling of Python boolean and null values in schemas returned by the Kosli API [GH-106]

NOTES:

* The Kosli API returns `type_schema` in Python `repr()` format instead of valid JSON. The provider automatically normalizes this to JSON format. See README "Known Issues" section for details.

## 0.3.0

FEATURES:

* **New Resource**: `kosli_logical_environment` for managing logical environments that aggregate physical environments
* **New Data Source**: `kosli_logical_environment` for querying existing logical environments

IMPROVEMENTS:

* resource/kosli_logical_environment: Added support for aggregating multiple physical environments
* resource/kosli_logical_environment: Added validation to prevent nesting logical environments within logical environments (per ADR-004)
* resource/kosli_logical_environment: Added nil normalization for `included_environments` to ensure consistent state handling
* resource/kosli_logical_environment: Full drift detection support for `included_environments` field
* data_source/kosli_logical_environment: Added type validation to ensure only logical environments are queried
* data_source/kosli_logical_environment: Returns `name`, `type`, `description`, `included_environments`, and `last_modified_at`
* docs: Added comprehensive examples for logical environment resource and data source
* docs: Added ADR-004 documenting validation strategy for logical environments

BUG FIXES:

* data_source/kosli_logical_environment: Fixed acceptance tests to expect correct `included_environments` count after API fix [GH-103]
* resource/kosli_logical_environment: Fixed `type` attribute to show value during plan instead of "(known after apply)" [GH-105]

NOTES:

* Logical environments can only contain physical environments (K8S, ECS, S3, docker, server, lambda), not other logical environments
* The Kosli API now returns `included_environments` in GET responses, enabling full state management and drift detection

## 0.2.0

FEATURES:

* **New Resource**: `kosli_environment` for managing Kosli environments
* **New Data Source**: `kosli_environment` for querying existing environments
* Support for physical environment types: K8S, ECS, S3, docker, server, lambda

IMPROVEMENTS:

* provider: Added requirement for Service Account with Admin permissions for managing resources
* docs: Added comprehensive examples for environment resource and data source
* docs: Added documentation templates for tfplugindocs generation

BUG FIXES:

* resource/kosli_environment: Fixed import test failure where `type` field was not being mapped from API response to state [GH-71]

NOTES:

* Environment support is currently limited to physical environments only. Logical environment support will be added in a future release.

## 0.1.0

FEATURES:

* **New Resource**: `kosli_custom_attestation_type` for managing custom attestation types with JSON Schema validation and JQ evaluation rules
* **New Data Source**: `kosli_custom_attestation_type` for querying existing custom attestation types

IMPROVEMENTS:

* provider: Initial release of the Kosli Terraform Provider
* provider: Added support for authentication via `api_token` (configurable via `KOSLI_API_TOKEN` environment variable)
* provider: Added support for organization configuration via `org` (configurable via `KOSLI_ORG` environment variable)
* provider: Added support for regional API endpoints via `api_url` with defaults for EU (`https://app.kosli.com`) and US (`https://app.us.kosli.com`) regions (configurable via `KOSLI_API_URL` environment variable)
* provider: Added configurable HTTP client timeout with 30 second default
* resource/kosli_custom_attestation_type: Added support for JSON Schema definitions via `schema` attribute with semantic equality comparison
* resource/kosli_custom_attestation_type: Added support for JQ evaluation rules via `jq_rules` attribute
* resource/kosli_custom_attestation_type: Added optional `description` attribute for documentation
* resource/kosli_custom_attestation_type: Added resource import support by name
* resource/kosli_custom_attestation_type: Updates create new versions of attestation types
* data_source/kosli_custom_attestation_type: Query custom attestation types by `name`
* data_source/kosli_custom_attestation_type: Returns `description`, `schema`, `jq_rules`, and `archived` status

BUG FIXES:

* resource/kosli_custom_attestation_type: Fixed "provider produced invalid plan" error for JSON Schema attribute by implementing semantic equality - schema formatting differences (whitespace, quote style) no longer trigger unnecessary updates [GH-35]
