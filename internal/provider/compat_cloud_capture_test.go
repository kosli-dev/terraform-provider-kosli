package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// compatCloudCaptureMinimalConfig is the least a configuration needs: the
// settings with every default, and one AWS account. The account takes its
// place after the settings through the external ID, as a real configuration
// does through the IAM role that requires it.
const compatCloudCaptureMinimalConfig = `
resource "kosli_cloud_capture_settings" "test" {}

resource "terraform_data" "role" {
  input = {
    external_id = kosli_cloud_capture_settings.test.external_id
    principal   = kosli_cloud_capture_settings.test.trusted_principal_arn
    arn         = "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"
  }
}

resource "kosli_cloud_capture_account" "test" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  role_arn         = terraform_data.role.output.arn
  services         = ["ecs", "lambda"]
}
`

const compatCloudCaptureFullConfig = `
resource "kosli_cloud_capture_settings" "test" {
  scan_interval_minutes     = 30
  dry_run                   = true
  environment_name_template = "{account}-{region}-{service}-{resource} "

  default_regions = {
    aws = ["us-east-1", "eu-west-1"]
    gcp = ["europe-west1"]
  }

  skip_tags = {
    aws   = [{ key = "kosli-capture", value = "false" }, { key = "env", value = "sandbox" }]
    azure = [{ key = "kosli-capture", value = "false" }]
  }

  opt_in_tags = {
    aws = [{ key = "kosli-capture-s3", value = "true" }]
  }
}

resource "kosli_cloud_capture_account" "test" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  account_name     = "staging"
  role_arn         = "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"
  regions          = ["eu-west-1"]
  services         = ["s3", "ecs", "lambda"]
  dry_run          = true

  depends_on = [kosli_cloud_capture_settings.test]
}

resource "kosli_cloud_capture_account" "azure" {
  cloud_provider   = "azure"
  cloud_account_id = "1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11"
  tenant_id        = "7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90"
  services         = ["apps"]

  depends_on = [kosli_cloud_capture_settings.test]
}

resource "kosli_cloud_capture_account" "gcp" {
  cloud_provider             = "gcp"
  cloud_account_id           = "acme-prod-1"
  workload_identity_provider = "projects/123456/locations/global/workloadIdentityPools/kosli/providers/kosli-aws"
  service_account            = "kosli-capture@acme-prod-1.iam.gserviceaccount.com"
  services                   = ["cloud-run"]

  depends_on = [kosli_cloud_capture_settings.test]
}

data "kosli_cloud_capture_settings" "test" {
  depends_on = [kosli_cloud_capture_settings.test]
}
`

// TestCompatCloudCapture_lifecycle covers enabling Cloud Capture and
// registering an account from the least configuration, updating both in
// place, importing them by ID, and a destroy that removes the accounts and
// then disables Cloud Capture.
func TestCompatCloudCapture_lifecycle(t *testing.T) {
	fake := startFakeKosli(t)
	settingsName := "kosli_cloud_capture_settings.test"
	accountName := "kosli_cloud_capture_account.test"
	dataSourceName := "data.kosli_cloud_capture_settings.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if fake.cloudCaptureEnabled() {
				return fmt.Errorf("Cloud Capture was not disabled on destroy")
			}
			if count := fake.cloudAccountCount(); count != 0 {
				return fmt.Errorf("%d cloud accounts were left registered on destroy", count)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: compatCloudCaptureMinimalConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(settingsName, "organization", fakeOrg),
					resource.TestCheckResourceAttr(settingsName, "enabled", "true"),
					resource.TestCheckResourceAttr(settingsName, "scan_interval_minutes", "5"),
					resource.TestCheckResourceAttr(settingsName, "dry_run", "false"),
					resource.TestCheckNoResourceAttr(settingsName, "default_regions.%"),
					resource.TestCheckNoResourceAttr(settingsName, "skip_tags.%"),
					resource.TestCheckNoResourceAttr(settingsName, "opt_in_tags.%"),
					resource.TestCheckNoResourceAttr(settingsName, "environment_name_template"),
					resource.TestCheckResourceAttr(settingsName, "external_id", fakeCloudCaptureExternalID),
					resource.TestCheckResourceAttr(settingsName, "trusted_principal_arn", fakeCloudCaptureTrustedPrincipal),
					resource.TestCheckNoResourceAttr(settingsName, "azure_client_id"),
					resource.TestCheckNoResourceAttr(settingsName, "gcp_role_arn"),
					resource.TestCheckResourceAttr(accountName, "role_arn", "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"),
					resource.TestCheckResourceAttr(accountName, "services.#", "2"),
					resource.TestCheckNoResourceAttr(accountName, "regions.#"),
					resource.TestCheckNoResourceAttr(accountName, "account_name"),
					resource.TestCheckResourceAttr(accountName, "dry_run", "false"),
				),
			},
			{
				Config: compatCloudCaptureFullConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(settingsName, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(accountName, plancheck.ResourceActionUpdate),
						// The values Kosli issued do not change, so what
						// depends on them is not planned as unknown.
						plancheck.ExpectKnownValue(settingsName, tfjsonpath.New("external_id"), knownvalue.StringExact(fakeCloudCaptureExternalID)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(settingsName, "scan_interval_minutes", "30"),
					resource.TestCheckResourceAttr(settingsName, "dry_run", "true"),
					// The API strips the trailing space; state keeps the configured spelling.
					resource.TestCheckResourceAttr(settingsName, "environment_name_template", "{account}-{region}-{service}-{resource} "),
					resource.TestCheckResourceAttr(settingsName, "default_regions.%", "2"),
					resource.TestCheckResourceAttr(settingsName, "default_regions.aws.#", "2"),
					resource.TestCheckTypeSetElemAttr(settingsName, "default_regions.aws.*", "us-east-1"),
					resource.TestCheckResourceAttr(settingsName, "default_regions.gcp.#", "1"),
					resource.TestCheckResourceAttr(settingsName, "skip_tags.aws.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(settingsName, "skip_tags.aws.*", map[string]string{"key": "env", "value": "sandbox"}),
					resource.TestCheckResourceAttr(settingsName, "skip_tags.azure.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(settingsName, "opt_in_tags.aws.*", map[string]string{"key": "kosli-capture-s3", "value": "true"}),
					resource.TestCheckResourceAttr(accountName, "account_name", "staging"),
					resource.TestCheckResourceAttr(accountName, "regions.#", "1"),
					resource.TestCheckResourceAttr(accountName, "services.#", "3"),
					resource.TestCheckResourceAttr(accountName, "dry_run", "true"),
					resource.TestCheckResourceAttr("kosli_cloud_capture_account.azure", "tenant_id", "7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90"),
					resource.TestCheckResourceAttr("kosli_cloud_capture_account.gcp", "service_account", "kosli-capture@acme-prod-1.iam.gserviceaccount.com"),
					resource.TestCheckResourceAttr(dataSourceName, "status", "enabled"),
					resource.TestCheckResourceAttr(dataSourceName, "external_id", fakeCloudCaptureExternalID),
					resource.TestCheckResourceAttr(dataSourceName, "scan_interval_minutes", "30"),
					resource.TestCheckResourceAttr(dataSourceName, "environment_name_template", "{account}-{region}-{service}-{resource}"),
					resource.TestCheckResourceAttr(dataSourceName, "skip_tags.aws.#", "2"),
				),
			},
			{
				ResourceName:                         settingsName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        fakeOrg,
				ImportStateVerifyIdentifierAttribute: "organization",
				// Import reads what the API stores, which is the template trimmed.
				ImportStateVerifyIgnore: []string{"environment_name_template"},
			},
			{
				ResourceName:                         accountName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        "aws/123456789012",
				ImportStateVerifyIdentifierAttribute: "cloud_account_id",
			},
		},
	})
}

// TestCompatCloudCapture_identity covers the identity of both resources:
// stored on create and accepted by an identity-based import block.
func TestCompatCloudCapture_identity(t *testing.T) {
	startFakeKosli(t)
	settingsName := "kosli_cloud_capture_settings.test"
	accountName := "kosli_cloud_capture_account.test"

	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Resource identity requires Terraform 1.12+.
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: compatCloudCaptureMinimalConfig,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(settingsName, map[string]knownvalue.Check{
						"organization": knownvalue.StringExact(fakeOrg),
					}),
					statecheck.ExpectIdentity(accountName, map[string]knownvalue.Check{
						"cloud_provider":   knownvalue.StringExact("aws"),
						"cloud_account_id": knownvalue.StringExact("123456789012"),
					}),
				},
			},
			{
				ResourceName:    settingsName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
			{
				ResourceName:    accountName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestCompatCloudCapture_refusals covers what the provider and the API
// refuse: another cloud's credential at plan time, an account registered
// while Cloud Capture is disabled, and the settings of another organization
// on import.
func TestCompatCloudCapture_refusals(t *testing.T) {
	startFakeKosli(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "kosli_cloud_capture_account" "test" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  tenant_id        = "7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90"
  services         = ["ecs"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)needs\s+` + "`role_arn`" + `.*has\s+no\s+` + "`tenant_id`"),
			},
			{
				Config: `
resource "kosli_cloud_capture_settings" "test" {
  enabled = false
}

resource "kosli_cloud_capture_account" "test" {
  cloud_provider   = "aws"
  cloud_account_id = "123456789012"
  role_arn         = "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"
  services         = ["ecs"]

  depends_on = [kosli_cloud_capture_settings.test]
}
`,
				ExpectError: regexp.MustCompile(`(?s)Cloud Capture is not enabled.*kosli_cloud_capture_settings`),
			},
			{
				Config: `
resource "kosli_cloud_capture_settings" "test" {
  enabled = false
}
`,
				ResourceName:  "kosli_cloud_capture_settings.test",
				ImportState:   true,
				ImportStateId: "another-org",
				ExpectError:   regexp.MustCompile(`(?s)another-org.*but\s+the\s+provider\s+is\s+configured\s+for`),
			},
		},
	})
}
