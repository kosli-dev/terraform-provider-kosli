---
page_title: "kosli_cloud_capture_account Resource - terraform-provider-kosli"
subcategory: "Beta"
description: |-
  Registers a cloud account for Cloud Capture to scan: an AWS account, an Azure subscription or a Google Cloud project. Cloud Capture picks the account up on its next scan and snapshots the services listed.
  ~> Note: Accounts can only be registered while Cloud Capture is enabled, so create this resource after kosli_cloud_capture_settings. Referencing that resource's external_id in the account's access role orders them; otherwise add depends_on. Requires a service account with Admin permissions.
  ~> Beta: Cloud Capture is in beta. Until Kosli publishes the Cloud Capture API, this may change in a minor release of the provider.
---

# Resource: kosli_cloud_capture_account

Registers a cloud account for Cloud Capture to scan: an AWS account, an Azure subscription or a Google Cloud project. Cloud Capture picks the account up on its next scan and snapshots the services listed.

~> **Note:** Accounts can only be registered while Cloud Capture is enabled, so create this resource after `kosli_cloud_capture_settings`. Referencing that resource's `external_id` in the account's access role orders them; otherwise add `depends_on`. Requires a service account with **Admin** permissions.

~> **Beta:** Cloud Capture is in beta. Until Kosli publishes the Cloud Capture API, this may change in a minor release of the provider.

For a complete configuration that also creates the IAM role in an AWS account, see the [Cloud Capture on AWS](../guides/cloud_capture_aws) guide.

## Example Usage

```terraform
terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
  }
}

# Accounts can only be registered while Cloud Capture is enabled.
resource "kosli_cloud_capture_settings" "this" {
  default_regions = {
    aws = ["eu-west-1"]
  }
}

# An AWS account, scanned in the organization's default regions through the
# IAM role Cloud Capture assumes. See the "Cloud Capture on AWS" guide for
# creating the role in the same configuration.
resource "kosli_cloud_capture_account" "staging" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  account_name     = "staging"
  role_arn         = "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"
  services         = ["ecs", "lambda"]

  depends_on = [kosli_cloud_capture_settings.this]
}

# An AWS account with its own regions, as a dry run: searched and counted,
# with nothing recorded.
resource "kosli_cloud_capture_account" "production" {
  cloud_provider   = "aws"
  cloud_account_id = "210987654321"
  account_name     = "production"
  role_arn         = "arn:aws:iam::210987654321:role/KosliCloudCaptureAccessRole"
  regions          = ["eu-west-1", "us-east-1"]
  services         = ["ecs", "lambda", "s3"]
  dry_run          = true

  depends_on = [kosli_cloud_capture_settings.this]
}

# An Azure subscription. Azure is scanned without regions.
resource "kosli_cloud_capture_account" "azure" {
  cloud_provider   = "azure"
  cloud_account_id = "1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11"
  tenant_id        = "7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90"
  services         = ["apps"]

  depends_on = [kosli_cloud_capture_settings.this]
}

# A Google Cloud project.
resource "kosli_cloud_capture_account" "gcp" {
  cloud_provider             = "gcp"
  cloud_account_id           = "acme-prod-1"
  workload_identity_provider = "projects/123456789/locations/global/workloadIdentityPools/kosli-cloud-capture/providers/kosli-aws"
  service_account            = "kosli-cloud-capture@acme-prod-1.iam.gserviceaccount.com"
  regions                    = ["europe-west1"]
  services                   = ["cloud-run", "gke"]

  depends_on = [kosli_cloud_capture_settings.this]
}
```

## Credentials by Cloud Provider

Each cloud has its own way in. Set the attributes of the account's cloud provider and leave the others out:

| `cloud_provider` | `cloud_account_id` | Required | `services` | `regions` |
|---|---|---|---|---|
| `aws` | 12-digit AWS account ID | `role_arn` | `ecs`, `lambda`, `s3` | Optional |
| `azure` | Subscription ID (lowercase GUID) | `tenant_id` | `apps` | Not allowed |
| `gcp` | Project ID | `workload_identity_provider`, `service_account` | `cloud-run`, `gke` | Optional |

An account that lists no `regions` is scanned in the organization's `default_regions`, set on `kosli_cloud_capture_settings`.

Kosli does not check that the role, tenant or service account exists when the account is registered. A scan of an account Cloud Capture cannot get into fails, and shows as failed in the account's latest results in the Kosli UI.

## Import

Registered accounts can be imported using `cloud_provider/cloud_account_id`:

```shell
#!/bin/bash

# Import a registered account by cloud provider and account ID
terraform import kosli_cloud_capture_account.staging aws/123456789012

# An Azure subscription and a Google Cloud project
terraform import kosli_cloud_capture_account.azure azure/1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11
terraform import kosli_cloud_capture_account.gcp gcp/acme-prod-1
```

On Terraform 1.12 and later, an `import` block can name the resource by its identity instead of an ID:

```terraform
import {
  to = kosli_cloud_capture_account.staging
  identity = {
    cloud_provider   = "aws"
    cloud_account_id = "123456789012"
  }
}
```

<!-- schema generated by tfplugindocs -->
### Identity Schema

#### Required

- `cloud_account_id` (String) The account's ID with its cloud provider: the AWS account ID, the Azure subscription ID or the Google Cloud project ID.
- `cloud_provider` (String) The cloud the account is in: `aws`, `azure` or `gcp`.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `cloud_account_id` (String) The account's ID with its cloud provider: the 12-digit AWS account ID, the Azure subscription ID (a lowercase GUID) or the Google Cloud project ID. Changing this will force recreation of the resource.
- `cloud_provider` (String) The cloud the account is in: `aws`, `azure` or `gcp`. Changing this will force recreation of the resource.
- `services` (Set of String) The services Cloud Capture snapshots in the account: `ecs`, `lambda` and `s3` on AWS, `apps` on Azure, `cloud-run` and `gke` on Google Cloud.

### Optional

- `account_name` (String) What you call the account, such as `staging` or `prod-us`, for the `{account_name}` and `{account}` placeholders of the environment name template. Starts with a letter or digit and holds only letters, digits, `.`, `_` and `-`.
- `dry_run` (Boolean) Whether scans of this account are dry runs: searched and counted, nothing recorded. An account is a dry run while this or the organization's `dry_run` is on. Defaults to `false`.
- `regions` (Set of String) The regions Cloud Capture scans in the account. Leave it out to scan the organization's default regions (`default_regions` of `kosli_cloud_capture_settings`). Not allowed for `azure`, which is scanned without regions.
- `role_arn` (String) The ARN of the IAM role Cloud Capture assumes to scan an AWS account. It must be a role in the account `cloud_account_id` names. Required for `aws`, and not allowed for the other providers.
- `service_account` (String) The email of the service account Cloud Capture impersonates to scan a Google Cloud project. It must be a service account in the project `cloud_account_id` names. Required for `gcp`, and not allowed for the other providers.
- `tenant_id` (String) The Entra tenant Cloud Capture gets a token from to scan an Azure subscription, as a lowercase GUID. Required for `azure`, and not allowed for the other providers.
- `workload_identity_provider` (String) The Workload Identity Pool provider Cloud Capture exchanges its AWS identity through to scan a Google Cloud project, as its full resource name: `projects/<number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>`. Required for `gcp`, and not allowed for the other providers.
