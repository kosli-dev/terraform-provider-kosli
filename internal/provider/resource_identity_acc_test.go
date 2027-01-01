package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// testAccIdentity creates the resource and expects its identity in state,
// then imports it with an identity-based import block. That import is a plan,
// so it also fails unless importing by identity reads the resource back as
// the configuration describes it.
func testAccIdentity(t *testing.T, preCheck func(), checkDestroy resource.TestCheckFunc, config, resourceName string, identity map[string]knownvalue.Check) {
	t.Helper()
	resource.ParallelTest(t, testAccIdentityCase(preCheck, checkDestroy, config, resourceName, identity))
}

// testAccIdentityCase is the test case of testAccIdentity, for an
// organization singleton, which has to run it with resource.Test.
func testAccIdentityCase(preCheck func(), checkDestroy resource.TestCheckFunc, config, resourceName string, identity map[string]knownvalue.Check) resource.TestCase {
	return resource.TestCase{
		PreCheck: preCheck,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Resource identity requires Terraform 1.12+.
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, identity),
				},
			},
			{
				ResourceName:    resourceName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	}
}

func testAccNameIdentity(name string) map[string]knownvalue.Check {
	return map[string]knownvalue.Check{"name": knownvalue.StringExact(name)}
}

func TestAccActionResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	envName := acctest.RandomWithPrefix("tf-acc-test-env")
	// Email targets only: Kosli does not hand webhook URLs back in full, so
	// an imported action with one would not plan as a no-op.
	config := testAccActionResourceConfigTargets(rName, envName, `
  emails = ["alerts@example.com"]
`)
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil, config, "kosli_action.test", testAccNameIdentity(rName))
}

func TestAccCustomAttestationTypeResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccCustomAttestationTypeResourceConfig(rName), "kosli_custom_attestation_type.test", testAccNameIdentity(rName))
}

func TestAccEnvironmentResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccEnvironmentResourceConfig(rName), "kosli_environment.test", testAccNameIdentity(rName))
}

// TestAccEnvironmentResource_identityFollowsRename renames the environment in
// place and expects the identity to hold the new name.
func TestAccEnvironmentResource_identityFollowsRename(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	rRenamed := acctest.RandomWithPrefix("tf-acc-test-renamed")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentResourceConfig(rName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, testAccNameIdentity(rName)),
				},
			},
			{
				Config: testAccEnvironmentResourceConfig(rRenamed),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, testAccNameIdentity(rRenamed)),
				},
			},
		},
	})
}

func TestAccFlowResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccFlowResourceConfig(rName), "kosli_flow.test", testAccNameIdentity(rName))
}

func TestAccLogicalEnvironmentResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	env1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	env2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccLogicalEnvironmentResourceConfigBasic(rName, env1, env2), "kosli_logical_environment.test", testAccNameIdentity(rName))
}

func TestAccNotificationConfigResource_identity(t *testing.T) {
	// An organization singleton, so not in parallel with the other tests.
	resource.Test(t, testAccIdentityCase(func() { testAccNotificationConfigPreCheck(t) }, testAccCheckNotificationConfigDestroy,
		testAccNotificationConfigResourceConfigEmails(), "kosli_notification_config.test",
		map[string]knownvalue.Check{"notification_type": knownvalue.StringExact("api_key_expiry")}))
}

func TestAccPolicyResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccPolicyResourceConfig(rName), "kosli_policy.test", testAccNameIdentity(rName))
}

func TestAccPolicyAttachmentResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccPolicyAttachmentResourceConfig(rName), "kosli_policy_attachment.test",
		map[string]knownvalue.Check{
			"environment_name": knownvalue.StringExact(rName),
			"policy_name":      knownvalue.StringExact(rName),
		})
}

func TestAccRegoPolicyResource_identity(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	// No comment: Kosli keeps it with the version and the resource does not
	// read it back, so an imported policy with one would not plan as a no-op.
	config := fmt.Sprintf(`
resource "kosli_rego_policy" "test" {
  identifier   = %[1]q
  name         = "Identity test policy"
  input_schema = "trail"

  files = {
    "policy.rego" = %[2]q
  }
}
`, rIdentifier, testAccRegoPolicySource)
	testAccIdentity(t, func() { testAccPreCheck(t) }, testAccCheckRegoPolicyArchived(rIdentifier), config, "kosli_rego_policy.test",
		map[string]knownvalue.Check{"identifier": knownvalue.StringExact(rIdentifier)})
}

func TestAccRepoTagsResource_identity(t *testing.T) {
	repo := testAccReportRepo(t)
	testAccIdentity(t, func() { testAccPreCheck(t) }, testAccCheckRepoHasNoTags(repo.ID),
		testAccRepoTagsResourceConfig(repo.ID, map[string]string{"team": "platform"}), "kosli_repo_tags.test",
		map[string]knownvalue.Check{"repo_id": knownvalue.StringExact(repo.ID)})
}

func TestAccOIDCTrustRuleResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccOIDCTrustRuleResourceConfig(rName, "repo:my-org/my-repo:ref:refs/heads/main", ""), "kosli_oidc_trust_rule.test",
		map[string]knownvalue.Check{
			"service_account_name": knownvalue.StringExact(rName),
			"id":                   knownvalue.NotNull(),
		})
}

func TestAccServiceAccountResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccServiceAccountResourceConfig(rName, "member"), "kosli_service_account.test", testAccNameIdentity(rName))
}

func TestAccServiceAccountAPIKeyResource_identity(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	testAccIdentity(t, func() { testAccPreCheck(t) }, nil,
		testAccServiceAccountAPIKeyResourceConfig(rName, "Identity test key"), "kosli_service_account_api_key.test",
		map[string]knownvalue.Check{
			"service_account_name": knownvalue.StringExact(rName),
			"id":                   knownvalue.NotNull(),
		})
}
