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
