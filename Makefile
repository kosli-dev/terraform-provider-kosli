# Makefile for terraform-provider-kosli

# Binary name
BINARY=terraform-provider-kosli

# Kosli testing Org
KOSLI_ORG?=terraform-test
export KOSLI_ORG

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOFMT=$(GOCMD) fmt
GOVET=$(GOCMD) vet
# Pinned in tools/go.mod, outside the provider's dependency graph
GOTESTSUM=$(GOCMD) tool -modfile=tools/go.mod gotestsum

# Terraform CLI config that points kosli-dev/kosli at the binary built here
DEV_TFRC=$(CURDIR)/dev.tfrc

# Coverage output
COVERAGE_OUT=coverage.out

# JUnit XML output for `kosli attest junit`
JUNIT_DIR=test-results
# Acceptance tests that run at once (they wait on the Kosli API, not the CPU)
ACC_PARALLEL?=8

.PHONY: all build clean test test-junit test-coverage test-compat testacc testacc-junit testacc-action testacc-action-datasource testacc-cloud-capture testacc-control testacc-control-datasource testacc-control-list testacc-custom-attestation-type testacc-custom-attestation-type-datasource testacc-environment testacc-environment-datasource testacc-flow testacc-flow-datasource testacc-logical-environment testacc-logical-environment-datasource testacc-notification-config testacc-notification-config-datasource testacc-policy testacc-policy-datasource testacc-rego-policy testacc-rego-policy-datasource testacc-policy-attachment testacc-repo-tags testacc-repos-datasource testacc-repo-datasource check-testacc-env fmt vet lint install dev-override docs list-examples help default

# Default target
default: build

# Build the provider binary
build:
	@echo "Building $(BINARY)..."
	$(GOBUILD) -o $(BINARY) -v

# Build, then point Terraform at the result
install: build dev-override

# Write a Terraform CLI config with a dev override for the binary in this
# directory. The path goes into the file unescaped, so it must hold no
# backslash or double quote.
dev-override:
	@printf 'provider_installation {\n  dev_overrides {\n    "kosli-dev/kosli" = "%s"\n  }\n  direct {}\n}\n' "$(CURDIR)" > $(DEV_TFRC)
	@echo "Wrote $(DEV_TFRC). To use the local build:"
	@echo "  export TF_CLI_CONFIG_FILE=$(DEV_TFRC)"
	@echo "Leave 'version' out of required_providers and skip 'terraform init'."

# Clean build artifacts
clean:
	@echo "Cleaning..."
	$(GOCLEAN)
	@rm -f $(BINARY) $(DEV_TFRC)
	@rm -f $(COVERAGE_OUT)
	@rm -rf $(JUNIT_DIR)
	@echo "Clean complete"

# Run unit tests with coverage
test:
	@echo "Running tests with coverage..."
	$(GOTEST) -cover -coverprofile=$(COVERAGE_OUT) ./...

# Run unit tests with coverage and write a JUnit XML report
test-junit:
	@echo "Running tests with coverage (JUnit report in $(JUNIT_DIR)/unit)..."
	@mkdir -p $(JUNIT_DIR)/unit
	$(GOTESTSUM) --junitfile $(JUNIT_DIR)/unit/junit.xml -- -cover -coverprofile=$(COVERAGE_OUT) ./...

# Generate and display coverage report
test-coverage: test
	@echo "Generating coverage report..."
	$(GOCMD) tool cover -html=$(COVERAGE_OUT)

# Run the Terraform compatibility suite against the terraform on PATH.
# It fakes the Kosli API, so it needs no credentials. -count=1 because the
# test cache does not know which Terraform version a cached result is from.
test-compat:
	@if [ -n "$$TF_ACC_TERRAFORM_VERSION" ]; then \
		echo "Running Terraform compatibility tests with Terraform v$$TF_ACC_TERRAFORM_VERSION (downloaded)..."; \
	elif command -v terraform >/dev/null 2>&1; then \
		echo "Running Terraform compatibility tests with $$(terraform version | head -n 1)..."; \
	else \
		echo "Running Terraform compatibility tests with the latest Terraform (downloaded: none on PATH)..."; \
	fi
	TF_COMPAT=1 $(GOTEST) -v ./internal/provider/... -run='TestCompat' -count=1 -timeout 10m

# Check that required environment variables are set for acceptance tests
check-testacc-env:
	@if [ -z "$$KOSLI_API_TOKEN" ]; then \
		echo "Error: KOSLI_API_TOKEN environment variable is not set"; \
		echo "Export your API token: export KOSLI_API_TOKEN=your-token"; \
		exit 1; \
	fi
	@if [ -z "$$KOSLI_ORG" ]; then \
		echo "Error: KOSLI_ORG environment variable is not set"; \
		echo "Export your org name: export KOSLI_ORG=terraform-test"; \
		exit 1; \
	fi

# Run acceptance tests (requires KOSLI_API_TOKEN and KOSLI_ORG)
testacc: check-testacc-env
	@echo "Running acceptance tests..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAcc' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests and write a JUnit XML report
testacc-junit: check-testacc-env
	@echo "Running acceptance tests (JUnit report in $(JUNIT_DIR)/acceptance)..."
	@mkdir -p $(JUNIT_DIR)/acceptance
	TF_ACC=1 $(GOTESTSUM) --format standard-verbose --junitfile $(JUNIT_DIR)/acceptance/junit.xml -- ./internal/provider/... -run='TestAcc' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for action resource
testacc-action: check-testacc-env
	@echo "Running acceptance tests for action resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccActionResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for action data source
testacc-action-datasource: check-testacc-env
	@echo "Running acceptance tests for action data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccActionDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for control resource
testacc-control: check-testacc-env
	@echo "Running acceptance tests for control resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccControlResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for control data source
testacc-control-datasource: check-testacc-env
	@echo "Running acceptance tests for control data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccControlDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for control list resource (terraform query, requires Terraform >= 1.14)
testacc-control-list: check-testacc-env
	@echo "Running acceptance tests for control list resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccControlListResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for custom attestation type resource
testacc-custom-attestation-type: check-testacc-env
	@echo "Running acceptance tests for custom_attestation_type resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccCustomAttestationType' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for custom attestation type data source
testacc-custom-attestation-type-datasource: check-testacc-env
	@echo "Running acceptance tests for custom_attestation_type data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccCustomAttestationTypeDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for environment resource
testacc-environment: check-testacc-env
	@echo "Running acceptance tests for environment resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccEnvironmentResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for environment data source
testacc-environment-datasource: check-testacc-env
	@echo "Running acceptance tests for environment data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccEnvironmentDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for logical environment resource
testacc-logical-environment: check-testacc-env
	@echo "Running acceptance tests for logical environment resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccLogicalEnvironmentResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for logical environment data source
testacc-logical-environment-datasource: check-testacc-env
	@echo "Running acceptance tests for logical environment data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccLogicalEnvironmentDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for the Cloud Capture resources and data source
testacc-cloud-capture: check-testacc-env
	@echo "Running acceptance tests for the cloud_capture resources and data source..."
	TF_ACC=1 KOSLI_ACC_ORG_SINGLETONS=1 $(GOTEST) -v ./internal/provider/... -run='TestAccCloudCapture' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for notification config resource
testacc-notification-config: check-testacc-env
	@echo "Running acceptance tests for notification_config resource..."
	TF_ACC=1 KOSLI_ACC_ORG_SINGLETONS=1 $(GOTEST) -v ./internal/provider/... -run='TestAccNotificationConfigResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for notification config data source
testacc-notification-config-datasource: check-testacc-env
	@echo "Running acceptance tests for notification_config data source..."
	TF_ACC=1 KOSLI_ACC_ORG_SINGLETONS=1 $(GOTEST) -v ./internal/provider/... -run='TestAccNotificationConfigDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for policy resource
testacc-policy: check-testacc-env
	@echo "Running acceptance tests for policy resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccPolicyResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for rego policy resource
testacc-rego-policy: check-testacc-env
	@echo "Running acceptance tests for rego policy resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccRegoPolicyResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for rego policy data source
testacc-rego-policy-datasource: check-testacc-env
	@echo "Running acceptance tests for rego policy data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccRegoPolicyDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for policy data source
testacc-policy-datasource: check-testacc-env
	@echo "Running acceptance tests for policy data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccPolicyDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for flow resource
testacc-flow: check-testacc-env
	@echo "Running acceptance tests for flow resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccFlowResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for flow data source
testacc-flow-datasource: check-testacc-env
	@echo "Running acceptance tests for flow data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccFlowDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for policy attachment resource
testacc-policy-attachment: check-testacc-env
	@echo "Running acceptance tests for policy_attachment resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccPolicyAttachmentResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for repo tags resource
testacc-repo-tags: check-testacc-env
	@echo "Running acceptance tests for repo_tags resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccRepoTagsResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for repos data source
testacc-repos-datasource: check-testacc-env
	@echo "Running acceptance tests for repos data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccReposDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for repo data source
testacc-repo-datasource: check-testacc-env
	@echo "Running acceptance tests for repo data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccRepoDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for service account resource
testacc-service-account: check-testacc-env
	@echo "Running acceptance tests for service account resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccServiceAccountResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for service account data source
testacc-service-account-datasource: check-testacc-env
	@echo "Running acceptance tests for service account data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccServiceAccountDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for service account API key resource
testacc-service-account-api-key: check-testacc-env
	@echo "Running acceptance tests for service account API key resource..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccServiceAccountAPIKeyResource' -parallel $(ACC_PARALLEL) -timeout 30m

# Run acceptance tests for service account API keys data source
testacc-service-account-api-keys-datasource: check-testacc-env
	@echo "Running acceptance tests for service account API keys data source..."
	TF_ACC=1 $(GOTEST) -v ./internal/provider/... -run='TestAccServiceAccountAPIKeysDataSource' -parallel $(ACC_PARALLEL) -timeout 30m

# Format Go code
fmt:
	@echo "Formatting code..."
	$(GOFMT) ./...

# Run go vet
vet:
	@echo "Running go vet..."
	$(GOVET) ./...

# Run linter (if golangci-lint is available)
lint:
	@echo "Running linter..."
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not installed. Install it from https://golangci-lint.run/usage/install/"; \
		exit 1; \
	fi

# Generate documentation using tfplugindocs
docs:
	@echo "Generating documentation..."
	@if command -v tfplugindocs >/dev/null 2>&1; then \
		tfplugindocs generate; \
		echo "Documentation generated successfully in docs/"; \
	else \
		echo "tfplugindocs not installed. Install it with:"; \
		echo "  go install github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@latest"; \
		exit 1; \
	fi

# Print the example directories CI validates, as a JSON array: every directory
# under examples/ holding a .tf or .tfquery.hcl file.
list-examples:
	@dirs=$$(find examples -type f \( -name '*.tf' -o -name '*.tfquery.hcl' \) -exec dirname {} \; | sort -u); \
	if [ -z "$$dirs" ]; then \
		echo "No example directories found under examples/" >&2; \
		exit 1; \
	fi; \
	printf '%s\n' "$$dirs" | jq -R . | jq -sc .

# Alias for all
all: build

# Display help information
help:
	@echo "Terraform Provider Kosli - Makefile targets:"
	@echo ""
	@echo "Build targets:"
	@echo "  build         Build the provider binary"
	@echo "  install       Build, and write dev.tfrc: a dev override for the local build"
	@echo "  dev-override  Write dev.tfrc for a binary that is already here"
	@echo "  clean         Remove build artifacts"
	@echo ""
	@echo "Test targets:"
	@echo "  test          Run unit tests with coverage enabled"
	@echo "  test-junit    Run unit tests with coverage and a JUnit report in $(JUNIT_DIR)/unit"
	@echo "  test-coverage Generate and display coverage report"
	@echo "  test-compat   Run the Terraform compatibility suite against the terraform on PATH"
	@echo "  testacc       Run acceptance tests (with TF_ACC=1)"
	@echo "  testacc-junit Run acceptance tests with a JUnit report in $(JUNIT_DIR)/acceptance"
	@echo "  testacc-action"
	@echo "                Run acceptance tests for action resource"
	@echo "  testacc-action-datasource"
	@echo "                Run acceptance tests for action data source"
	@echo "  testacc-cloud-capture"
	@echo "                Run acceptance tests for the Cloud Capture resources and data source"
	@echo "  testacc-control"
	@echo "                Run acceptance tests for control resource"
	@echo "  testacc-control-datasource"
	@echo "                Run acceptance tests for control data source"
	@echo "  testacc-control-list"
	@echo "                Run acceptance tests for control list resource (terraform query)"
	@echo "  testacc-custom-attestation-type"
	@echo "                Run acceptance tests for custom_attestation_type resource"
	@echo "  testacc-custom-attestation-type-datasource"
	@echo "                Run acceptance tests for custom_attestation_type data source"
	@echo "  testacc-environment"
	@echo "                Run acceptance tests for environment resource"
	@echo "  testacc-environment-datasource"
	@echo "                Run acceptance tests for environment data source"
	@echo "  testacc-flow"
	@echo "                Run acceptance tests for flow resource"
	@echo "  testacc-flow-datasource"
	@echo "                Run acceptance tests for flow data source"
	@echo "  testacc-logical-environment"
	@echo "                Run acceptance tests for logical environment resource"
	@echo "  testacc-logical-environment-datasource"
	@echo "                Run acceptance tests for logical environment data source"
	@echo "  testacc-notification-config"
	@echo "                Run acceptance tests for notification config resource"
	@echo "  testacc-notification-config-datasource"
	@echo "                Run acceptance tests for notification config data source"
	@echo "  testacc-policy"
	@echo "                Run acceptance tests for policy resource"
	@echo "  testacc-rego-policy"
	@echo "                Run acceptance tests for rego policy resource"
	@echo "  testacc-rego-policy-datasource"
	@echo "                Run acceptance tests for rego policy data source"
	@echo "  testacc-policy-datasource"
	@echo "                Run acceptance tests for policy data source"
	@echo "  testacc-policy-attachment"
	@echo "                Run acceptance tests for policy_attachment resource"
	@echo "  testacc-repo-tags"
	@echo "                Run acceptance tests for repo_tags resource"
	@echo "  testacc-repos-datasource"
	@echo "                Run acceptance tests for repos data source"
	@echo "  testacc-repo-datasource"
	@echo "                Run acceptance tests for repo data source"
	@echo ""
	@echo "Code quality targets:"
	@echo "  fmt           Format Go code"
	@echo "  vet           Run go vet"
	@echo "  lint          Run linter (requires golangci-lint)"
	@echo ""
	@echo "Documentation targets:"
	@echo "  docs          Generate provider documentation (requires tfplugindocs)"
	@echo "  list-examples Print the example directories CI validates, as a JSON array"
	@echo ""
	@echo "Other targets:"
	@echo "  help          Display this help information"
	@echo "  all           Build the provider (same as build)"
	@echo ""
	@echo "Example usage:"
	@echo "  make build    # Build the provider"
	@echo "  make test     # Run tests with coverage"
	@echo "  make install  # Build and write the dev override"
