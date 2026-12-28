---
page_title: "Cloud Capture on AWS"
subcategory: "Beta"
description: |-
  Enable Kosli Cloud Capture, create the IAM role it assumes in an AWS account, and register the account, in one Terraform configuration.
---

# Cloud Capture on AWS

[Cloud Capture](https://docs.kosli.com/administration/cloud_capture/overview) snapshots the ECS clusters, Lambda functions and S3 buckets in your AWS accounts on a schedule, with no reporter to install. Setting it up takes three things, and this guide does all three in one configuration:

1. Enable Cloud Capture for your Kosli organization. Kosli issues an external ID for the organization.
2. Create an IAM role in each AWS account that trusts Kosli's AWS account and requires that external ID.
3. Register each AWS account with Kosli, with the ARN of its role.

~> **Beta:** Cloud Capture is in beta, and onboarding is done together with Kosli's Customer Success team. The Cloud Capture resources and data source of this provider are in beta with it: their attributes may change in a minor release until Kosli publishes the Cloud Capture API. The Kosli API token needs the **Admin** role.

## One AWS account

The role is read-only. Its permissions below are those of the CloudFormation template Kosli publishes for the same purpose, version `v0.2.0`, written as Terraform. [Permissions and security](https://docs.kosli.com/administration/cloud_capture/aws#permissions-and-security) explains each of them and lists the current set; when Kosli adds a permission there, add it here.

```terraform
terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
    aws = {
      source = "hashicorp/aws"
    }
  }
}

data "aws_caller_identity" "current" {}

# 1. Enable Cloud Capture. Every setting has a default.
resource "kosli_cloud_capture_settings" "this" {}

# 2. Create the role Cloud Capture assumes. Only Kosli's AWS account may
#    assume it, and only when it presents your organization's external ID.
data "aws_iam_policy_document" "kosli_cloud_capture_trust" {
  statement {
    sid     = "AllowKosliToAssumeWithExternalId"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = [kosli_cloud_capture_settings.this.trusted_principal_arn]
    }

    condition {
      test     = "StringEquals"
      variable = "sts:ExternalId"
      values   = [kosli_cloud_capture_settings.this.external_id]
    }
  }
}

data "aws_iam_policy_document" "kosli_cloud_capture" {
  statement {
    sid = "EcsInventory"
    actions = [
      "ecs:DescribeCapacityProviders",
      "ecs:DescribeClusters",
      "ecs:DescribeContainerInstances",
      "ecs:DescribeServices",
      "ecs:DescribeTaskDefinition",
      "ecs:DescribeTasks",
      "ecs:ListClusters",
      "ecs:ListContainerInstances",
      "ecs:ListServices",
      "ecs:ListTagsForResource",
      "ecs:ListTaskDefinitionFamilies",
      "ecs:ListTaskDefinitions",
      "ecs:ListTasks",
    ]
    resources = ["*"]
  }

  statement {
    sid = "LambdaInventory"
    actions = [
      "lambda:GetFunctionConfiguration",
      "lambda:GetPolicy",
      "lambda:ListAliases",
      "lambda:ListFunctions",
      "lambda:ListTags",
      "lambda:ListVersionsByFunction",
    ]
    resources = ["*"]
  }

  statement {
    sid = "S3BucketMetadataOnly"
    actions = [
      "s3:GetBucketLocation",
      "s3:GetBucketLogging",
      "s3:GetBucketPolicyStatus",
      "s3:GetBucketPublicAccessBlock",
      "s3:GetBucketTagging",
      "s3:GetBucketVersioning",
      "s3:GetEncryptionConfiguration",
      "s3:ListAllMyBuckets",
    ]
    resources = ["*"]
  }

  # The denies repeat what the allows above already leave out, so that the
  # boundary can be read off the policy: no object data, and no function code.
  statement {
    sid       = "NeverReadObjectData"
    effect    = "Deny"
    actions   = ["s3:GetObject"]
    resources = ["*"]
  }

  statement {
    sid    = "NeverReadObjectVersionsAclsOrTags"
    effect = "Deny"
    actions = [
      "s3:GetObjectAcl",
      "s3:GetObjectAttributes",
      "s3:GetObjectTagging",
      "s3:GetObjectTorrent",
      "s3:GetObjectVersion",
      "s3:GetObjectVersionAcl",
      "s3:GetObjectVersionAttributes",
      "s3:GetObjectVersionTagging",
      "s3:ListMultipartUploadParts",
    ]
    resources = ["*"]
  }

  statement {
    sid    = "NeverDownloadFunctionCode"
    effect = "Deny"
    actions = [
      "lambda:GetFunction",
      "lambda:GetLayerVersion",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role" "kosli_cloud_capture" {
  name               = "KosliCloudCaptureAccessRole"
  description        = "Read-only access for Kosli Cloud Capture evidence collection."
  assume_role_policy = data.aws_iam_policy_document.kosli_cloud_capture_trust.json
}

resource "aws_iam_role_policy" "kosli_cloud_capture" {
  name   = "KosliReadOnlyInventory"
  role   = aws_iam_role.kosli_cloud_capture.id
  policy = data.aws_iam_policy_document.kosli_cloud_capture.json
}

# 3. Register the account with the role's ARN.
resource "kosli_cloud_capture_account" "this" {
  cloud_provider   = "aws"
  cloud_account_id = data.aws_caller_identity.current.account_id
  role_arn         = aws_iam_role.kosli_cloud_capture.arn
  regions          = ["eu-west-1"]
  services         = ["ecs", "lambda"]

  # The role can do nothing until its policy is attached.
  depends_on = [aws_iam_role_policy.kosli_cloud_capture]
}
```

The account takes its place after the settings through the role, which needs the external ID. That order matters: Kosli registers accounts only while Cloud Capture is enabled.

Cloud Capture scans every five minutes and picks the account up on its next scan. Each ECS cluster, and each region's Lambda functions, reports into a Kosli environment that Cloud Capture creates, named `{account_id}-{region}-{service}-{resource}` unless you set `environment_name_template`.

## Checking before anything is recorded

Changing the environment name template later sends snapshots to new environments and leaves the history in the old ones. To check the names first, turn on `dry_run`: scans then search the account and report what they found, but record no snapshots and create no environments.

```terraform
resource "kosli_cloud_capture_settings" "this" {
  dry_run                   = true
  environment_name_template = "{account}-{region}-{service}-{resource}"
}
```

Look at the account's latest results in the Kosli UI (**Settings** → **Cloud Capture**), then remove `dry_run` and apply again.

## Several AWS accounts

The settings and the external ID belong to the Kosli organization, so every account's role requires the same external ID. Move the role, that is the two policy documents, the `aws_iam_role` and the `aws_iam_role_policy` above, into a module of your own that takes the external ID and the trusted principal as variables and outputs the role's ARN. Then declare the settings once, and the module and an account for each AWS account, each module through an `aws` provider configured for that account:

```terraform
resource "kosli_cloud_capture_settings" "this" {
  default_regions = {
    aws = ["eu-west-1", "us-east-1"]
  }
}

module "kosli_cloud_capture_role_staging" {
  source = "./modules/kosli-cloud-capture-role"

  providers = {
    aws = aws.staging
  }

  external_id           = kosli_cloud_capture_settings.this.external_id
  trusted_principal_arn = kosli_cloud_capture_settings.this.trusted_principal_arn
}

resource "kosli_cloud_capture_account" "staging" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  account_name     = "staging"
  role_arn         = module.kosli_cloud_capture_role_staging.role_arn
  services         = ["ecs", "lambda"]
}
```

An account that lists no `regions` is scanned in the organization's `default_regions`.

## Capturing S3 buckets

S3 is opt-in, bucket by bucket. A bucket is captured when the role may read it, it carries an opt-in tag, and the account lists the `s3` service. Set the opt-in tag, and add `s3` to the account's `services`:

```terraform
resource "kosli_cloud_capture_settings" "this" {
  opt_in_tags = {
    aws = [{ key = "kosli-capture-s3", value = "true" }]
  }
}
```

Then let the role read the buckets you name. Remove the `NeverReadObjectData` statement from the policy document above, since a deny overrides every allow, and attach a second policy to the role. Its last statement takes the place of the one removed: it goes on denying object reads in every other bucket. A bucket name may use `*` and `?` as wildcards.

```terraform
locals {
  kosli_cloud_capture_s3_buckets = ["acme-releases", "acme-artifacts-*"]
}

data "aws_iam_policy_document" "kosli_cloud_capture_s3" {
  # How the buckets carrying the opt-in tag are found. AWS cannot scope this
  # permission: it reads the tags of every taggable resource in the account.
  statement {
    sid       = "S3FindBucketsByTag"
    actions   = ["tag:GetResources"]
    resources = ["*"]
  }

  statement {
    sid       = "S3ListObjectKeysInNamedBuckets"
    actions   = ["s3:ListBucket"]
    resources = [for bucket in local.kosli_cloud_capture_s3_buckets : "arn:aws:s3:::${bucket}"]
  }

  # Kosli reads the SHA256 checksum S3 stores for each object. AWS authorizes
  # that read with s3:GetObject, which also authorizes reading the content.
  statement {
    sid       = "S3ReadObjectChecksumsInNamedBuckets"
    actions   = ["s3:GetObject"]
    resources = [for bucket in local.kosli_cloud_capture_s3_buckets : "arn:aws:s3:::${bucket}/*"]
  }

  # In place of NeverReadObjectData.
  statement {
    sid           = "NeverReadObjectDataOutsideNamedBuckets"
    effect        = "Deny"
    actions       = ["s3:GetObject"]
    not_resources = [for bucket in local.kosli_cloud_capture_s3_buckets : "arn:aws:s3:::${bucket}/*"]
  }
}

resource "aws_iam_role_policy" "kosli_cloud_capture_s3" {
  name   = "KosliS3Snapshots"
  role   = aws_iam_role.kosli_cloud_capture.id
  policy = data.aws_iam_policy_document.kosli_cloud_capture_s3.json
}
```

Naming a bucket lets the role read the objects in it. Read [Capturing S3 buckets](https://docs.kosli.com/administration/cloud_capture/aws#capturing-s3-buckets) before you do.

## Cloud Capture enabled outside Terraform

Where Cloud Capture is enabled in the Kosli UI, or by another configuration, read the external ID and the trusted principal from the data source instead of the resource, and use them in the role's trust policy in the same way:

```terraform
data "kosli_cloud_capture_settings" "this" {}

locals {
  kosli_external_id           = data.kosli_cloud_capture_settings.this.external_id
  kosli_trusted_principal_arn = data.kosli_cloud_capture_settings.this.trusted_principal_arn
}
```

## Removing it

Destroying a `kosli_cloud_capture_account` stops Cloud Capture scanning that account. Destroying `kosli_cloud_capture_settings` disables Cloud Capture for the organization. Neither deletes the environments Cloud Capture created or the snapshots in them.
