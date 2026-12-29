---
page_title: "kosli_cloud_capture_settings Resource - terraform-provider-kosli"
subcategory: "Beta"
description: |-
  Enables Cloud Capture for the organization and manages its settings. Cloud Capture snapshots the cloud accounts registered with kosli_cloud_capture_account on a schedule, with no reporter to install.
  The resource also exports the values the access role in each of your cloud accounts needs: external_id and trusted_principal_arn for the trust policy of an AWS IAM role, azure_client_id for Azure and gcp_role_arn for Google Cloud.
  ~> Note: An organization has one set of Cloud Capture settings. Creating this resource replaces settings made elsewhere (for example in the Kosli UI); use terraform import to adopt them instead. Destroying it disables Cloud Capture, which stops the scans and keeps the settings, the registered accounts and the external ID. Requires a service account with Admin permissions.
  ~> Beta: Cloud Capture is in beta. Until Kosli publishes the Cloud Capture API, this may change in a minor release of the provider.
---

# Resource: kosli_cloud_capture_settings

Enables Cloud Capture for the organization and manages its settings. Cloud Capture snapshots the cloud accounts registered with `kosli_cloud_capture_account` on a schedule, with no reporter to install.

The resource also exports the values the access role in each of your cloud accounts needs: `external_id` and `trusted_principal_arn` for the trust policy of an AWS IAM role, `azure_client_id` for Azure and `gcp_role_arn` for Google Cloud.

~> **Note:** An organization has one set of Cloud Capture settings. Creating this resource replaces settings made elsewhere (for example in the Kosli UI); use `terraform import` to adopt them instead. Destroying it disables Cloud Capture, which stops the scans and keeps the settings, the registered accounts and the external ID. Requires a service account with **Admin** permissions.

~> **Beta:** Cloud Capture is in beta. Until Kosli publishes the Cloud Capture API, this may change in a minor release of the provider.

For a complete configuration that also creates the IAM role in an AWS account and registers the account, see the [Cloud Capture on AWS](../guides/cloud_capture_aws) guide.

## Example Usage

```terraform
terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
  }
}

# The least it takes to enable Cloud Capture: every setting has a default.
# The resource exports what the access role in each of your cloud accounts
# needs, such as external_id and trusted_principal_arn for an AWS IAM role.
#
#   resource "kosli_cloud_capture_settings" "this" {}

# Cloud Capture with every setting configured. An organization has one set of
# settings, so declare this resource once.
resource "kosli_cloud_capture_settings" "this" {
  enabled               = true
  scan_interval_minutes = 15

  # Search the accounts and report what was found without recording snapshots
  # or creating environments. Check the environment names, then turn it off.
  dry_run = true

  # Name environments after the account's name where it has one, so
  # "staging-eu-west-1-ecs-payments" rather than "123456789012-...".
  environment_name_template = "{account}-{region}-{service}-{resource}"

  # Scanned for a registered account that lists no regions of its own.
  default_regions = {
    aws = ["eu-west-1", "us-east-1"]
  }

  # Resources carrying one of these tags are not captured.
  skip_tags = {
    aws = [
      { key = "kosli-capture", value = "false" },
    ]
  }

  # An S3 bucket is captured only when it carries one of these tags.
  opt_in_tags = {
    aws = [
      { key = "kosli-capture-s3", value = "true" },
    ]
  }
}

output "cloud_capture_external_id" {
  description = "The sts:ExternalId the AWS access roles must require"
  value       = kosli_cloud_capture_settings.this.external_id
}

output "cloud_capture_trusted_principal_arn" {
  description = "The Kosli principal the AWS access roles must trust"
  value       = kosli_cloud_capture_settings.this.trusted_principal_arn
}
```

## Enabling and Disabling

Kosli stores the settings whole and changes them only while Cloud Capture is enabled. That has three consequences:

- Register accounts (`kosli_cloud_capture_account`) after this resource. A reference to one of its attributes, or `depends_on`, orders them.
- `enabled = false` cannot be combined with a change to another setting. Apply the other changes first, then disable.
- Destroying the resource disables Cloud Capture: the scans stop, and Kosli keeps the settings, the registered accounts and the `external_id`. Enabling it again, with this resource or in the Kosli UI, resumes with the same `external_id`, so the roles in your cloud accounts keep working.

## Per-Cloud Settings

`default_regions`, `skip_tags` and `opt_in_tags` are maps keyed by cloud provider: `aws`, `azure` or `gcp`. Leave a provider out rather than giving it an empty list. Tags are compared exactly, key and value both, and Kosli strips whitespace from the ends of a key and a value, so write them without any.

## Import

The settings can be imported using the name of the organization the provider is configured for:

```shell
#!/bin/bash

# Import the Cloud Capture settings by the name of the organization the
# provider is configured for
terraform import kosli_cloud_capture_settings.this my-organization
```

On Terraform 1.12 and later, an `import` block can name the resource by its identity instead of an ID:

```terraform
import {
  to = kosli_cloud_capture_settings.this
  identity = {
    organization = "my-organization"
  }
}
```

<!-- schema generated by tfplugindocs -->
### Identity Schema

#### Required

- `organization` (String) Name of the Kosli organization the settings belong to. Must be the organization the provider is configured for.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `default_regions` (Map of Set of String) The regions Cloud Capture scans for a registered account that lists none, by cloud provider (`aws` or `gcp`; Azure is scanned without regions). For example `{ aws = ["eu-west-1"] }`.
- `dry_run` (Boolean) Whether every scan of the organization is a dry run: it searches the registered accounts and reports what it found, but records no snapshots and creates no environments. Defaults to `false`.
- `enabled` (Boolean) Whether Cloud Capture scans the organization's registered accounts. Defaults to `true`. Accounts can only be registered, and the other settings can only change, while this is `true`.
- `environment_name_template` (String) What Cloud Capture names each environment it reports into: text with `{cloud}`, `{account_id}`, `{account_name}`, `{account}`, `{region}`, `{service}` and `{resource}` placeholders, and `{tag:Key}` for the value of the resource's tag `Key`. Leave it out for Cloud Capture's default, `{account_id}-{region}-{service}-{resource}`. Changing it sends snapshots to newly named environments and leaves the history in the old ones.
- `opt_in_tags` (Map of Set of Object) Tags that opt a resource in to the services captured only when asked for, by cloud provider. Only `aws` is read: an S3 bucket is captured only when it carries one of these tags, key and value both matching, and none of the skip tags. While none are set no bucket is captured. For example `{ aws = [{ key = "kosli-capture-s3", value = "true" }] }`.
- `scan_interval_minutes` (Number) Minutes between scans of the registered accounts, up to 1440 (a day). Defaults to `5`. A shorter interval has to be enabled for the organization by Kosli.
- `skip_tags` (Map of Set of Object) Tags that mark a resource Cloud Capture must not capture, by cloud provider (`aws`, `azure` or `gcp`). A resource carrying any one of its provider's tags, key and value both matching, is skipped. For example `{ aws = [{ key = "kosli-capture", value = "false" }] }`.

### Read-Only

- `azure_client_id` (String) The application (client) ID of the Kosli application an Azure customer consents into their tenant. Null where the Kosli instance has none.
- `external_id` (String) What the organization's AWS roles must require as the `sts:ExternalId` in their trust policy. Kosli mints it when Cloud Capture is first enabled and never changes it; null until then.
- `gcp_role_arn` (String) The IAM role in Kosli's AWS account that exists for this organization alone, which the Workload Identity Pool in each of its Google Cloud projects must admit by name. Null until Kosli mints it.
- `organization` (String) Name of the Kosli organization the settings belong to: the one the provider is configured for.
- `trusted_principal_arn` (String) What the organization's AWS roles must name as the principal in their trust policy: the root of the Kosli AWS account that serves this Kosli instance.
