# Security policy

## Supported versions

The provider is pre-1.0, so fixes ship only in the latest release.

If you find a problem in an older release, check the latest one first.

## Reporting a vulnerability

Report it privately, in one of two ways:

- through GitHub: [open a security advisory](https://github.com/kosli-dev/terraform-provider-kosli/security/advisories/new)
- by email to [security@kosli.com](mailto:security@kosli.com), if you don't have a GitHub account. We open the private advisory for you.

Please don't use a public issue, pull request or discussion. This repository is public, and anything posted there is seen by everyone at once. A GitHub security advisory is private between you and the maintainers until we publish it.

Say what the problem is, how to reproduce it, and what you think it lets someone do. Include the provider version and a minimal Terraform configuration. Remove API tokens and webhook URLs first. Terraform state and `TF_LOG` output hold them in plain text. Screenshots, logs or a proof of concept help too.

You are welcome to propose a CVSS v3.1 vector. We set the one we publish, and if ours differs from yours we tell you why.

## What happens next

We reply, tell you what we decided and why, and fix what needs fixing. For a confirmed vulnerability we publish the advisory once a fixed release is available, request a CVE where the issue warrants one, and credit you on the advisory if you want us to.

Please give us reasonable time to ship a fix before you say anything in public.

## Scope

In scope:
* The provider's resources, data sources and list resources (`internal/provider`)
* The Go API client (`pkg/client`)
* Release artifacts and their signatures, and the workflows that build them

Report vulnerabilities in the Kosli platform itself (app.kosli.com and its APIs) through the platform programme described below, not against this provider.

## Verifying Releases

Each release publishes a `terraform-provider-kosli_<version>_SHA256SUMS` file and a detached GPG signature of it. Terraform verifies both when it installs the provider from the registry. To check a downloaded archive by hand:

1. Fetch the Kosli public key from the `signing_keys` field of the registry download API, for example `https://registry.terraform.io/v1/providers/kosli-dev/kosli/<version>/download/linux/amd64`.
2. Verify the signature on the checksum file with that key.
3. Verify the archive's checksum against the checksum file.

## Vulnerabilities in the Kosli platform

This repository is a tool you download and run yourself. If you find a vulnerability in the Kosli platform (app.kosli.com, app.us.kosli.com and their APIs), including one you found while using this tool, email [security@kosli.com](mailto:security@kosli.com) rather than opening an issue or advisory in this repository.

## Bug bounty

There is no bug bounty for this repository, and reports about it don't qualify for a payment.

Kosli does run a paid bug bounty for the platform and for www.kosli.com. The scope, rates and conditions are at <https://www.kosli.com/vulnerability-disclosure>. A platform finding posted in public, here or anywhere else, does not qualify.

Reports about this repository are still welcome, and we would rather hear about a problem than not.
