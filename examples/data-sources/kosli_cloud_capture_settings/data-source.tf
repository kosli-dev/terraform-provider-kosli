terraform {
  required_providers {
    kosli = {
      source = "kosli-dev/kosli"
    }
  }
}

# Read the organization's Cloud Capture settings, where Cloud Capture is
# enabled outside this configuration (for example in the Kosli UI).
data "kosli_cloud_capture_settings" "this" {}

# The two values the trust policy of an AWS access role needs.
output "cloud_capture_external_id" {
  description = "The sts:ExternalId the AWS access roles must require"
  value       = data.kosli_cloud_capture_settings.this.external_id
}

output "cloud_capture_trusted_principal_arn" {
  description = "The Kosli principal the AWS access roles must trust"
  value       = data.kosli_cloud_capture_settings.this.trusted_principal_arn
}

output "cloud_capture_status" {
  description = "enabled, disabled or never_enabled"
  value       = data.kosli_cloud_capture_settings.this.status
}
