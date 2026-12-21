package provider

import (
	"fmt"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccEnvironmentResource_basic tests minimal required configuration
func TestAccEnvironmentResource_basic(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_full tests all attributes including optional fields
func TestAccEnvironmentResource_full(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"
	description := "Test environment for acceptance testing"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentResourceConfigFull(rName, description),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "ECS"),
					resource.TestCheckResourceAttr(resourceName, "description", description),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_update tests resource updates
func TestAccEnvironmentResource_update(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"
	description1 := "Initial description"
	description2 := "Updated description"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with initial configuration
			{
				Config: testAccEnvironmentResourceConfigFull(rName, description1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
				),
			},
			// Step 2: Update description
			{
				Config: testAccEnvironmentResourceConfigUpdate(rName, description2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description2),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_import tests terraform import functionality
func TestAccEnvironmentResource_import(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create resource
			{
				Config: testAccEnvironmentResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
				),
			},
			// Step 2: Import by name and verify state matches
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        rName,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}

// TestAccEnvironmentResource_rename tests that changing name renames the
// environment in place (an Update, not a replace), keeps the other attributes,
// leaves the old name resolving to the renamed environment, and can be
// combined with other changes.
func TestAccEnvironmentResource_rename(t *testing.T) {
	rName1 := acctest.RandomWithPrefix("tf-acc-test")
	rName2 := acctest.RandomWithPrefix("tf-acc-test")
	rName3 := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"
	description1 := "Environment renamed in place"
	description2 := "Environment renamed in place, description updated"
	tags := map[string]string{"managed-by": "terraform", "team": "platform"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with initial name, description and tags
			{
				Config: testAccEnvironmentResourceConfigRename(rName1, description1, tags),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName1),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
				),
			},
			// Step 2: Change only the name. The plan must be an in-place update,
			// the other attributes must survive, and the old name must still
			// resolve to the renamed environment (read via the data source after apply).
			{
				Config: testAccEnvironmentResourceConfigRename(rName2, description1, tags) + testAccEnvironmentDataSourceByOldName(rName1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName2),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.managed-by", "terraform"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckResourceAttr("data.kosli_environment.old_name", "name", rName2),
					resource.TestCheckResourceAttr("data.kosli_environment.old_name", "description", description1),
				),
			},
			// Step 3: Rename again together with a description change, still in place
			{
				Config: testAccEnvironmentResourceConfigRename(rName3, description2, tags),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName3),
					resource.TestCheckResourceAttr(resourceName, "description", description2),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
				),
			},
			// Step 4: Import by the current name and verify state matches
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        rName3,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}

// TestAccEnvironmentResource_forceRecreate tests ForceNew behavior when type changes
func TestAccEnvironmentResource_forceRecreate(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with initial type
			{
				Config: testAccEnvironmentResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
				),
			},
			// Step 2: Change type (ForceNew should trigger recreation)
			{
				Config: testAccEnvironmentResourceConfigType(rName, "docker"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "docker"),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_types tests different environment types
func TestAccEnvironmentResource_types(t *testing.T) {
	types := []string{"K8S", "ECS", "S3", "docker", "server", "lambda", "azure-apps", "cloud-run"}

	for _, envType := range types {
		t.Run(envType, func(t *testing.T) {
			rName := acctest.RandomWithPrefix(fmt.Sprintf("tf-acc-test-%s", envType))
			resourceName := "kosli_environment.test"

			resource.ParallelTest(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccEnvironmentResourceConfigType(rName, envType),
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr(resourceName, "name", rName),
							resource.TestCheckResourceAttr(resourceName, "type", envType),
						),
					},
				},
			})
		})
	}
}

// TestAccEnvironmentResource_clearDescription verifies that the description can
// be removed from an existing environment by deleting the attribute. Regression
// test for issue #122 — relies on the PATCH endpoint accepting an empty
// description, which the legacy PUT endpoint silently ignored.
func TestAccEnvironmentResource_clearDescription(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"
	description := "Initial description"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with a description
			{
				Config: testAccEnvironmentResourceConfigFull(rName, description),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description),
				),
			},
			// Step 2: Remove the description attribute - should clear it
			{
				Config: testAccEnvironmentResourceConfigNoDescription(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_optionalDescription tests creating resource without description
func TestAccEnvironmentResource_optionalDescription(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

// testAccEnvironmentResourceConfig returns basic configuration (name and type only)
func testAccEnvironmentResourceConfig(name string) string {
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name = %[1]q
  type = "K8S"
}
`, name)
}

// testAccEnvironmentResourceConfigFull returns full configuration with all attributes
func testAccEnvironmentResourceConfigFull(name, description string) string {
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name        = %[1]q
  type        = "ECS"
  description = %[2]q
}
`, name, description)
}

// testAccEnvironmentResourceConfigNoDescription returns configuration matching
// testAccEnvironmentResourceConfigFull but without the description attribute.
func testAccEnvironmentResourceConfigNoDescription(name string) string {
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name = %[1]q
  type = "ECS"
}
`, name)
}

// testAccEnvironmentResourceConfigUpdate returns updated configuration
func testAccEnvironmentResourceConfigUpdate(name, description string) string {
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name        = %[1]q
  type        = "ECS"
  description = %[2]q
}
`, name, description)
}

// testAccEnvironmentResourceConfigType returns configuration with specified type
func testAccEnvironmentResourceConfigType(name, envType string) string {
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name = %[1]q
  type = %[2]q
}
`, name, envType)
}

// testAccEnvironmentResourceConfigRename returns a configuration with name, description and tags,
// used to verify that everything but the name survives an in-place rename.
func testAccEnvironmentResourceConfigRename(name, description string, tags map[string]string) string {
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tagLines := ""
	for _, k := range keys {
		tagLines += fmt.Sprintf("    %s = %q\n", k, tags[k])
	}
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name        = %[1]q
  type        = "K8S"
  description = %[2]q
  tags = {
%[3]s  }
}
`, name, description, tagLines)
}

// testAccEnvironmentDataSourceByOldName reads an environment by a name it was
// renamed from. depends_on defers the read until after the rename is applied.
func testAccEnvironmentDataSourceByOldName(oldName string) string {
	return fmt.Sprintf(`
data "kosli_environment" "old_name" {
  name       = %[1]q
  depends_on = [kosli_environment.test]
}
`, oldName)
}

// TestAccEnvironmentResource_tags tests tags CRUD lifecycle
func TestAccEnvironmentResource_tags(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with tags
			{
				Config: testAccEnvironmentResourceConfigWithTags(rName, map[string]string{
					"env":  "test",
					"team": "platform",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
					resource.TestCheckResourceAttr(resourceName, "tags.env", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
				),
			},
			// Step 2: Update tags (modify value and add a key)
			{
				Config: testAccEnvironmentResourceConfigWithTags(rName, map[string]string{
					"env":     "staging",
					"team":    "platform",
					"managed": "terraform",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.env", "staging"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckResourceAttr(resourceName, "tags.managed", "terraform"),
				),
			},
			// Step 3: Remove all tags by setting explicit empty map
			{
				Config: testAccEnvironmentResourceConfigWithTags(rName, map[string]string{}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
				),
			},
		},
	})
}

// TestAccEnvironmentResource_tagsImport tests that tags are preserved through import
func TestAccEnvironmentResource_tagsImport(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with tags
			{
				Config: testAccEnvironmentResourceConfigWithTags(rName, map[string]string{
					"managed-by": "terraform",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.managed-by", "terraform"),
				),
			},
			// Step 2: Import and verify tags are preserved
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        rName,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}

// testAccEnvironmentResourceConfigWithTags returns configuration with specified tags
func testAccEnvironmentResourceConfigWithTags(name string, tags map[string]string) string {
	keys := make([]string, 0, len(tags))
	for k := range tags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	tagsHCL := "  tags = {\n"
	for _, k := range keys {
		tagsHCL += fmt.Sprintf("    %q = %q\n", k, tags[k])
	}
	tagsHCL += "  }\n"

	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name = %[1]q
  type = "K8S"
%[2]s}
`, name, tagsHCL)
}
