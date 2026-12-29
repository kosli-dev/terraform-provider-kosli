package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Cloud Capture's settings are an org-wide singleton, and an account can only
// be registered while they are enabled, so every test here enables Cloud
// Capture on the test organization and its destroy disables it again. They go
// through testAccOrgSingletonPreCheck, stay on resource.Test and must not run
// in parallel with each other. The accounts are made up: Cloud Capture's scans
// of them fail to assume a role, and record nothing.

var testAccCloudCaptureExternalID = regexp.MustCompile(`^kosli-[0-9a-f]{32}$`)

// testAccCloudCapturePreCheck skips when the target Kosli instance does not
// serve the Cloud Capture API, and when Cloud Capture is already enabled for
// the organization: the tests would replace its settings and leave it disabled.
func testAccCloudCapturePreCheck(t *testing.T) {
	testAccOrgSingletonPreCheck(t)

	c, err := testAccNotificationConfigClient()
	if err != nil {
		t.Fatalf("failed to create client for precheck: %v", err)
	}
	config, err := c.GetCloudCaptureConfig(context.Background())
	if client.IsNotFound(err) {
		t.Skip("The Cloud Capture API is not available on the target Kosli instance")
	}
	if err != nil {
		t.Fatalf("failed to read the Cloud Capture settings for precheck: %v", err)
	}
	if config.Settings.Enabled {
		t.Skip("Cloud Capture is already enabled for the test organization; the tests would replace its settings and disable it")
	}
}

// testAccCheckCloudCaptureDestroy verifies destroy disabled Cloud Capture and
// removed every account the configuration registered.
func testAccCheckCloudCaptureDestroy(s *terraform.State) error {
	c, err := testAccNotificationConfigClient()
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	config, err := c.GetCloudCaptureConfig(context.Background())
	if err != nil {
		return fmt.Errorf("error reading the Cloud Capture settings after destroy: %w", err)
	}
	if config.Settings.Enabled {
		return fmt.Errorf("Cloud Capture is still enabled after destroy")
	}

	for _, rs := range s.RootModule().Resources {
		if rs.Type != "kosli_cloud_capture_account" {
			continue
		}
		provider, accountID := rs.Primary.Attributes["cloud_provider"], rs.Primary.Attributes["cloud_account_id"]
		if _, err := c.GetCloudAccount(context.Background(), provider, accountID); !client.IsNotFound(err) {
			return fmt.Errorf("%s account %q is still registered after destroy (error: %v)", provider, accountID, err)
		}
	}

	return nil
}

func testAccCloudCaptureMinimalConfig(accountID string) string {
	return fmt.Sprintf(`
resource "kosli_cloud_capture_settings" "test" {}

resource "kosli_cloud_capture_account" "test" {
  cloud_provider   = "aws"
  cloud_account_id = %[1]q
  role_arn         = "arn:aws:iam::%[1]s:role/KosliCloudCaptureAccessRole"
  services         = ["ecs", "lambda"]

  depends_on = [kosli_cloud_capture_settings.test]
}
`, accountID)
}

func testAccCloudCaptureFullConfig(accountID string) string {
	return fmt.Sprintf(`
resource "kosli_cloud_capture_settings" "test" {
  scan_interval_minutes     = 30
  dry_run                   = true
  environment_name_template = "{account}-{region}-{service}-{resource}"

  default_regions = {
    aws = ["us-east-1", "eu-west-1"]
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
  cloud_account_id = %[1]q
  account_name     = "tf-acc-test"
  role_arn         = "arn:aws:iam::%[1]s:role/KosliCloudCaptureAccessRole"
  regions          = ["eu-west-1", "eu-north-1"]
  services         = ["s3", "ecs", "lambda"]
  dry_run          = true

  depends_on = [kosli_cloud_capture_settings.test]
}

data "kosli_cloud_capture_settings" "test" {
  depends_on = [kosli_cloud_capture_settings.test]
}
`, accountID)
}

// TestAccCloudCapture_lifecycle enables Cloud Capture and registers an AWS
// account from the least configuration, updates both in place, reads the
// settings back through the data source, imports both, clears every optional
// setting again, and destroys them.
func TestAccCloudCapture_lifecycle(t *testing.T) {
	accountID := acctest.RandStringFromCharSet(12, "0123456789")
	settingsName := "kosli_cloud_capture_settings.test"
	accountName := "kosli_cloud_capture_account.test"
	dataSourceName := "data.kosli_cloud_capture_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccCloudCapturePreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckCloudCaptureDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccCloudCaptureMinimalConfig(accountID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(settingsName, "organization"),
					resource.TestCheckResourceAttr(settingsName, "enabled", "true"),
					resource.TestCheckResourceAttr(settingsName, "scan_interval_minutes", "5"),
					resource.TestCheckResourceAttr(settingsName, "dry_run", "false"),
					resource.TestCheckNoResourceAttr(settingsName, "default_regions.%"),
					resource.TestCheckNoResourceAttr(settingsName, "skip_tags.%"),
					resource.TestCheckNoResourceAttr(settingsName, "opt_in_tags.%"),
					resource.TestCheckNoResourceAttr(settingsName, "environment_name_template"),
					resource.TestMatchResourceAttr(settingsName, "external_id", testAccCloudCaptureExternalID),
					resource.TestCheckResourceAttrSet(settingsName, "trusted_principal_arn"),
					resource.TestCheckResourceAttr(accountName, "cloud_account_id", accountID),
					resource.TestCheckResourceAttr(accountName, "services.#", "2"),
					resource.TestCheckNoResourceAttr(accountName, "regions.#"),
					resource.TestCheckNoResourceAttr(accountName, "account_name"),
					resource.TestCheckResourceAttr(accountName, "dry_run", "false"),
				),
			},
			{
				Config: testAccCloudCaptureFullConfig(accountID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(settingsName, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(accountName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(settingsName, "scan_interval_minutes", "30"),
					resource.TestCheckResourceAttr(settingsName, "dry_run", "true"),
					resource.TestCheckResourceAttr(settingsName, "environment_name_template", "{account}-{region}-{service}-{resource}"),
					resource.TestCheckResourceAttr(settingsName, "default_regions.aws.#", "2"),
					resource.TestCheckResourceAttr(settingsName, "skip_tags.aws.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(settingsName, "skip_tags.aws.*", map[string]string{"key": "env", "value": "sandbox"}),
					resource.TestCheckResourceAttr(settingsName, "skip_tags.azure.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(settingsName, "opt_in_tags.aws.*", map[string]string{"key": "kosli-capture-s3", "value": "true"}),
					resource.TestCheckResourceAttr(accountName, "account_name", "tf-acc-test"),
					resource.TestCheckResourceAttr(accountName, "regions.#", "2"),
					resource.TestCheckResourceAttr(accountName, "services.#", "3"),
					resource.TestCheckResourceAttr(accountName, "dry_run", "true"),
					resource.TestCheckResourceAttr(dataSourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(dataSourceName, "status", "enabled"),
					resource.TestCheckResourceAttrPair(dataSourceName, "external_id", settingsName, "external_id"),
					resource.TestCheckResourceAttrPair(dataSourceName, "trusted_principal_arn", settingsName, "trusted_principal_arn"),
					resource.TestCheckResourceAttr(dataSourceName, "scan_interval_minutes", "30"),
					resource.TestCheckResourceAttr(dataSourceName, "default_regions.aws.#", "2"),
				),
			},
			{
				ResourceName:                         settingsName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateIdFunc:                    testAccCloudCaptureOrganization(settingsName),
				ImportStateVerifyIdentifierAttribute: "organization",
			},
			{
				ResourceName:                         accountName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        "aws/" + accountID,
				ImportStateVerifyIdentifierAttribute: "cloud_account_id",
			},
			{
				// Kosli keeps the settings of a disabled organization, so go
				// back to the defaults before the destroy disables it.
				Config: testAccCloudCaptureMinimalConfig(accountID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(settingsName, "scan_interval_minutes", "5"),
					resource.TestCheckNoResourceAttr(settingsName, "skip_tags.%"),
					resource.TestCheckNoResourceAttr(accountName, "account_name"),
				),
			},
		},
	})
}

// testAccCloudCaptureOrganization reads the import ID of the settings, the
// organization's name, from state.
func testAccCloudCaptureOrganization(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource %q not found in state", resourceName)
		}
		return rs.Primary.Attributes["organization"], nil
	}
}
