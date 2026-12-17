# Terraform Provider for Kosli

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Main Pipeline](https://github.com/kosli-dev/terraform-provider-kosli/actions/workflows/main.yaml/badge.svg)](https://github.com/kosli-dev/terraform-provider-kosli/actions/workflows/main.yaml)
[![Terraform Compatibility](https://github.com/kosli-dev/terraform-provider-kosli/actions/workflows/terraform-compat.yaml/badge.svg?branch=main)](https://github.com/kosli-dev/terraform-provider-kosli/actions/workflows/terraform-compat.yaml)

Manage [Kosli](https://kosli.com) resources using Terraform. This provider allows you to define and manage Kosli resources as Infrastructure-as-Code. [Resources and Data Sources](#resources-and-data-sources) points to the full list.

The Terraform provider enables you to automate the management of Kosli resources alongside your infrastructure.

## Requirements

- [Terraform](https://www.terraform.io/downloads.html) >= 1.10 (>= 1.14 for `terraform query` list resources)
- [Go](https://golang.org/doc/install) 1.27 or later (for development)
- [Kosli](https://app.kosli.com/) account and API credentials

## Quick Start

### Installation

The provider is available on the [Terraform Registry](https://registry.terraform.io/providers/kosli-dev/kosli/latest). Add it to your Terraform configuration:

```hcl
terraform {
  required_providers {
    kosli = {
      source  = "kosli-dev/kosli"
      version = "~> 1.0"
    }
  }
}

provider "kosli" {
  api_token = var.kosli_api_token
  org       = var.kosli_org_name
  api_url   = "https://app.kosli.com"  # Optional, defaults to EU region
}
```

### Basic Configuration

For complete examples with variables and multiple use cases, see the [examples](examples/) directory:

- [Resource examples](examples/resources/) - Creating and managing resources
- [Data source examples](examples/data-sources/) - Referencing existing resources
- [List resource examples](examples/list-resources/) - Discovering existing resources with `terraform query`
- [Complete examples](examples/complete/) - End-to-end scenarios

## Documentation

### Attestation Types

Attestation types are custom data structures that define how Kosli validates and evaluates evidence. They act as templates specifying:

- **JSON Schema**: Defines the structure and data types for attestation data
- **Evaluation Rules**: jq-formatted rules that must evaluate to `true` for compliance
- **Naming Convention**: Names must start with a letter/number and contain only letters, numbers, periods, hyphens, underscores, and tildes

Common use cases include:
- Security scan validation (e.g., no critical vulnerabilities)
- Test coverage requirements (e.g., minimum 80% coverage)
- Code quality checks (e.g., no failing tests)
- Custom compliance criteria specific to your organization

For more details on attestation types, see the [Kosli documentation](https://docs.kosli.com/client_reference/kosli_create_attestation-type/).

## Resources and Data Sources

The [Terraform Registry documentation](https://registry.terraform.io/providers/kosli-dev/kosli/latest/docs) lists every resource, data source and list resource, with its arguments and an example. The same pages are in [docs/](docs/), and [examples/](examples/) holds a configuration for each, plus end-to-end setups in [examples/complete/](examples/complete/).

### List Resources (`terraform query`, Terraform >= 1.14)

`kosli_control` is also a list resource: it discovers existing (unmanaged) controls and generates `import` and config blocks for them.

Place `list` blocks in a `.tfquery.hcl` file and run `terraform query`:

```hcl
list "kosli_control" "all" {
  provider = kosli
}

list "kosli_control" "sdlc" {
  provider         = kosli
  include_resource = true

  config {
    search = "SDLC"
  }
}
```

Use `terraform query -generate-config-out=generated.tf` to bring the discovered controls under Terraform management.

## Configuration

The Kosli provider requires authentication via API token and organization name.

### Using Environment Variables (Recommended)

The recommended approach is to use environment variables, especially for sensitive credentials:

```bash
export KOSLI_API_TOKEN="your-api-token"
export KOSLI_ORG="your-org-name"
export KOSLI_API_URL="https://app.kosli.com"  # Optional, defaults to EU region
```

Then configure the provider without hardcoded credentials:

```hcl
provider "kosli" {
  # Credentials are read from environment variables:
  # KOSLI_API_TOKEN, KOSLI_ORG, KOSLI_API_URL
}
```

### Using Terraform Variables

Alternatively, use Terraform variables (ensure you manage secrets securely):

```hcl
provider "kosli" {
  api_token = var.kosli_api_token  # Use secure variable management
  org       = var.kosli_org_name
  api_url   = "https://app.kosli.com"  # Optional, defaults to EU region
  timeout   = 30                        # Optional, defaults to 30s
}
```

### Regional Endpoints

Kosli operates in two regions:

- **EU Region** (default): `https://app.kosli.com`
- **US Region**: `https://app.us.kosli.com`

Configure the appropriate endpoint based on where your Kosli organization is hosted.

### Getting API Credentials

**Recommended: Use Service Accounts**

Service accounts provide secure, programmatic access to Kosli without tying credentials to individual users:

1. Log in to your [Kosli account](https://app.kosli.com)
2. Navigate to **Settings → Service Accounts**
3. Click **Add New Service Account**
4. Give it a descriptive name (e.g., "Terraform Automation")
5. **Assign Admin permissions** to the service account (required for managing Kosli resources, including archiving environments on `terraform destroy`; see below)
6. Click the **"..."** menu on the service account
7. Select **Add API Key**
8. Copy the API key and store it securely

> [!IMPORTANT]
> The Terraform provider requires a Service Account with **Admin permissions** to manage Kosli resources.
> Destroying a `kosli_environment` or `kosli_logical_environment` archives the environment in Kosli, and archiving is restricted to the Admin role. With a Member token, `terraform apply` can create and update environments, but `terraform destroy` fails with `403 Forbidden` and the resource stays in state.

**Store credentials securely:**
- Use environment variables (see Configuration above)
- For CI/CD: Use your platform's secrets management (GitHub Secrets, GitLab CI/CD variables, etc.)
- For local development: Use a `.envrc` file (with direnv) or similar - **never commit credentials to version control**

## Contributing

We welcome contributions! Whether you're fixing a bug, adding a feature, or improving documentation, your help is appreciated.

### Quick Start for Contributors

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/your-feature`)
3. Make your changes and add tests
4. Run `make fmt && make vet && make test`
5. Submit a pull request

### Development Guide

For comprehensive development information, see **[CONTRIBUTING.md](CONTRIBUTING.md)**:

- **Development environment setup** - Prerequisites and dependencies
- **Building and testing** - Make commands and workflows
- **Code quality standards** - Formatting, linting, and best practices
- **Pull request process** - Detailed submission guidelines and review timeline
- **Project structure** - Directory organization and architecture
- **Release process** - How releases are created and published

### Common Development Commands

```bash
make help         # View all available commands
make build        # Build the provider; run it with a dev override (see CONTRIBUTING.md)
make test         # Run unit tests with coverage
make testacc      # Run acceptance tests
```

### Getting Help

- **Questions and bug reports**: [GitHub Issues](https://github.com/kosli-dev/terraform-provider-kosli/issues)
- **Community**: [Kosli Community](https://www.kosli.com/community/)

## Roadmap

See [GitHub Issues](https://github.com/kosli-dev/terraform-provider-kosli/issues) for detailed feature tracking.

## Troubleshooting

### Authentication Errors

Verify your API token and organization are valid:

```bash
# For EU region (default)
curl -H "Authorization: Bearer $KOSLI_API_TOKEN" https://app.kosli.com/api/v2/environments/$KOSLI_ORG

# For US region
curl -H "Authorization: Bearer $KOSLI_API_TOKEN" https://app.us.kosli.com/api/v2/environments/$KOSLI_ORG
```

### API Timeouts

Increase the timeout if you're experiencing timeout errors:

```hcl
provider "kosli" {
  api_token = var.kosli_api_token
  timeout   = 60  # seconds
}
```

### Resource State Issues

If Terraform state becomes out of sync with Kosli:

```bash
terraform apply -refresh-only
```

## Support

- **Documentation**: https://docs.kosli.com
- **Issues**: [GitHub Issues](https://github.com/kosli-dev/terraform-provider-kosli/issues)
- **Community**: [Kosli Slack Community](https://koslicommunity.slack.com)
- **Email**: support@kosli.com

## License

This provider is released under the [MIT License](LICENSE).

## About Kosli

[Kosli](https://kosli.com) is a software intelligence platform that helps teams maintain visibility and governance over their Software Delivery Lifecycle (SDLC).
