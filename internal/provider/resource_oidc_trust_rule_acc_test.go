package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccTrustRuleIssuer is GitHub's issuer, for which Kosli asks a rule to
// name an id; the configurations below name repository_owner_id.
const testAccTrustRuleIssuer = "https://token.actions.githubusercontent.com"

// TestAccOIDCTrustRuleResource_basic creates a service account and a trust
// rule on it, then imports the rule by its composite ID.
func TestAccOIDCTrustRuleResource_basic(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_oidc_trust_rule.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/main", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "service_account_name", rName),
					resource.TestCheckResourceAttr(resourceName, "issuer", testAccTrustRuleIssuer),
					resource.TestCheckResourceAttr(resourceName, "claims.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "claims.sub", "repo:my-org/my-repo:ref:refs/heads/main"),
					resource.TestCheckResourceAttr(resourceName, "claims.repository_owner_id", "12345678"),
					// A rule that sets no limit of its own has none in state.
					resource.TestCheckNoResourceAttr(resourceName, "max_duration_seconds"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttrSet(resourceName, "created_by"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccOIDCTrustRuleImportID(resourceName),
			},
		},
	})
}

// TestAccOIDCTrustRuleResource_maxDuration creates a rule that allows longer
// access tokens, with a wildcard at the end of its `sub`.
func TestAccOIDCTrustRuleResource_maxDuration(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_oidc_trust_rule.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/*", "max_duration_seconds = 900"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "claims.sub", "repo:my-org/*"),
					resource.TestCheckResourceAttr(resourceName, "max_duration_seconds", "900"),
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: testAccOIDCTrustRuleImportID(resourceName),
			},
		},
	})
}

// TestAccOIDCTrustRuleResource_forceRecreate verifies that a change to a claim
// replaces the rule: Kosli has no way to change one.
func TestAccOIDCTrustRuleResource_forceRecreate(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_oidc_trust_rule.test"
	var firstID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/main", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "claims.sub", "repo:my-org/my-repo:ref:refs/heads/main"),
					testAccOIDCTrustRuleRememberID(resourceName, &firstID),
				),
			},
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/release", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "claims.sub", "repo:my-org/my-repo:ref:refs/heads/release"),
					func(s *terraform.State) error {
						if id := s.RootModule().Resources[resourceName].Primary.Attributes["id"]; id == firstID {
							return fmt.Errorf("expected a new rule, but the id is still %s", id)
						}
						return nil
					},
				),
			},
		},
	})
}

// TestAccOIDCTrustRuleResource_keepsConfiguredSpelling configures a claim with
// whitespace Kosli strips. The apply must not fail as inconsistent, and the
// plan that follows it must be empty, which resource.Test checks.
func TestAccOIDCTrustRuleResource_keepsConfiguredSpelling(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_oidc_trust_rule.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/main\n", ""),
				Check:  resource.TestCheckResourceAttr(resourceName, "claims.sub", "repo:my-org/my-repo:ref:refs/heads/main\n"),
			},
		},
	})
}

// TestAccOIDCTrustRuleResource_disappears deletes the rule outside Terraform
// and expects the next plan to recreate it, not a refresh error.
func TestAccOIDCTrustRuleResource_disappears(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_oidc_trust_rule.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/main", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					testAccCheckOIDCTrustRuleDisappears(resourceName),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// testAccCheckOIDCTrustRuleDisappears deletes the trust rule directly through
// the Kosli API, with the credentials of the provider under test.
func testAccCheckOIDCTrustRuleDisappears(resourceName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found in state: %s", resourceName)
		}

		c, err := testAccClient()
		if err != nil {
			return fmt.Errorf("failed to create out-of-band client: %w", err)
		}
		if err := c.DeleteServiceAccountTrustRule(context.Background(), rs.Primary.Attributes["service_account_name"], rs.Primary.Attributes["id"]); err != nil {
			return fmt.Errorf("failed to delete trust rule out-of-band: %w", err)
		}
		return nil
	}
}

func testAccOIDCTrustRuleRememberID(resourceName string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found in state: %s", resourceName)
		}
		*id = rs.Primary.Attributes["id"]
		return nil
	}
}

// testAccOIDCTrustRuleImportID builds the composite import ID,
// "<service_account_name>/<rule_id>".
func testAccOIDCTrustRuleImportID(resourceName string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource not found: %s", resourceName)
		}
		return fmt.Sprintf("%s/%s", rs.Primary.Attributes["service_account_name"], rs.Primary.Attributes["id"]), nil
	}
}

// testAccOIDCTrustRuleResourceConfig is a service account with one trust rule
// for GitHub's issuer. extra is any further argument of the rule.
func testAccOIDCTrustRuleResourceConfig(name, sub, extra string) string {
	return fmt.Sprintf(`
resource "kosli_service_account" "test" {
  name      = %[1]q
  privilege = "reader"
}

resource "kosli_oidc_trust_rule" "test" {
  service_account_name = kosli_service_account.test.name
  issuer               = %[2]q
  claims = {
    sub                 = %[3]q
    repository_owner_id = "12345678"
  }
  %[4]s
}
`, name, testAccTrustRuleIssuer, sub, extra)
}
