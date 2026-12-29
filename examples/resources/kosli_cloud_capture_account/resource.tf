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
