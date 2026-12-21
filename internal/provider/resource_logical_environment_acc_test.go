package provider

import (
	"fmt"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// TestAccLogicalEnvironmentResource_basic tests minimal required configuration
func TestAccLogicalEnvironmentResource_basic(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccLogicalEnvironmentResourceConfigBasic(rName, envName1, envName2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.0", envName1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.1", envName2),
				),
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_full tests all attributes including optional fields
func TestAccLogicalEnvironmentResource_full(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"
	description := "Test logical environment for acceptance testing"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccLogicalEnvironmentResourceConfigFull(rName, envName1, envName2, description),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "description", description),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.0", envName1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.1", envName2),
				),
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_update tests updating included_environments list
func TestAccLogicalEnvironmentResource_update(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	envName3 := acctest.RandomWithPrefix("tf-acc-test-env3")
	resourceName := "kosli_logical_environment.test"
	description1 := "Initial description"
	description2 := "Updated description"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with two environments
			{
				Config: testAccLogicalEnvironmentResourceConfigFull(rName, envName1, envName2, description1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.0", envName1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.1", envName2),
				),
			},
			// Step 2: Update description and add third environment
			{
				Config: testAccLogicalEnvironmentResourceConfigUpdate(rName, envName1, envName2, envName3, description2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description2),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "3"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.0", envName1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.1", envName2),
					resource.TestCheckResourceAttr(resourceName, "included_environments.2", envName3),
				),
			},
			// Step 3: Remove third environment
			{
				Config: testAccLogicalEnvironmentResourceConfigFull(rName, envName1, envName2, description2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.0", envName1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.1", envName2),
				),
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_import tests terraform import functionality
func TestAccLogicalEnvironmentResource_import(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create resource
			{
				Config: testAccLogicalEnvironmentResourceConfigBasic(rName, envName1, envName2),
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

// TestAccLogicalEnvironmentResource_rename tests that changing name renames
// the logical environment in place (an Update, not a replace), keeps the other
// attributes, leaves the old name resolving to the renamed environment, and
// can be combined with other changes.
func TestAccLogicalEnvironmentResource_rename(t *testing.T) {
	rName1 := acctest.RandomWithPrefix("tf-acc-test-logical1")
	rName2 := acctest.RandomWithPrefix("tf-acc-test-logical2")
	rName3 := acctest.RandomWithPrefix("tf-acc-test-logical3")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"
	description1 := "Logical environment renamed in place"
	description2 := "Logical environment renamed in place, description updated"
	tags := map[string]string{"managed-by": "terraform", "team": "platform"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with initial name, description and tags
			{
				Config: testAccLogicalEnvironmentResourceConfigRename(rName1, envName1, envName2, description1, tags),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName1),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
				),
			},
			// Step 2: Change only the name. The plan must be an in-place update,
			// the other attributes must survive, and the old name must still
			// resolve to the renamed environment (read via the data source after apply).
			{
				Config: testAccLogicalEnvironmentResourceConfigRename(rName2, envName1, envName2, description1, tags) + testAccLogicalEnvironmentDataSourceByOldName(rName1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName2),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "description", description1),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.managed-by", "terraform"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckResourceAttr("data.kosli_logical_environment.old_name", "name", rName2),
					resource.TestCheckResourceAttr("data.kosli_logical_environment.old_name", "description", description1),
				),
			},
			// Step 3: Rename again together with a description change, still in place
			{
				Config: testAccLogicalEnvironmentResourceConfigRename(rName3, envName1, envName2, description2, tags),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName3),
					resource.TestCheckResourceAttr(resourceName, "description", description2),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "2"),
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

// TestAccLogicalEnvironmentResource_emptyList tests creating logical environment with empty list
func TestAccLogicalEnvironmentResource_emptyList(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccLogicalEnvironmentResourceConfigEmpty(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "included_environments.#", "0"),
				),
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_optionalDescription tests creating resource without description
// TestAccLogicalEnvironmentResource_clearDescription is the regression test
// for issue #122 against the logical-environment resource: once a description
// is set, removing the attribute should clear it (relies on the PATCH endpoint).
func TestAccLogicalEnvironmentResource_clearDescription(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"
	description := "Initial description"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with a description
			{
				Config: testAccLogicalEnvironmentResourceConfigFull(rName, envName1, envName2, description),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "description", description),
				),
			},
			// Step 2: Remove the description attribute - should clear it
			{
				Config: testAccLogicalEnvironmentResourceConfigBasic(rName, envName1, envName2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

func TestAccLogicalEnvironmentResource_optionalDescription(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccLogicalEnvironmentResourceConfigBasic(rName, envName1, envName2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckNoResourceAttr(resourceName, "description"),
				),
			},
		},
	})
}

// testAccLogicalEnvironmentResourceConfigBasic returns basic configuration
func testAccLogicalEnvironmentResourceConfigBasic(name, env1, env2 string) string {
	return fmt.Sprintf(`
# Create prerequisite physical environments
resource "kosli_environment" "env1" {
  name = %[2]q
  type = "K8S"
}

resource "kosli_environment" "env2" {
  name = %[3]q
  type = "ECS"
}

# Create logical environment aggregating the physical ones
resource "kosli_logical_environment" "test" {
  name = %[1]q
  included_environments = [
    kosli_environment.env1.name,
    kosli_environment.env2.name,
  ]
}
`, name, env1, env2)
}

// testAccLogicalEnvironmentResourceConfigFull returns full configuration with all attributes
func testAccLogicalEnvironmentResourceConfigFull(name, env1, env2, description string) string {
	return fmt.Sprintf(`
# Create prerequisite physical environments
resource "kosli_environment" "env1" {
  name = %[2]q
  type = "K8S"
}

resource "kosli_environment" "env2" {
  name = %[3]q
  type = "ECS"
}

# Create logical environment with description
resource "kosli_logical_environment" "test" {
  name        = %[1]q
  description = %[4]q
  included_environments = [
    kosli_environment.env1.name,
    kosli_environment.env2.name,
  ]
}
`, name, env1, env2, description)
}

// testAccLogicalEnvironmentResourceConfigUpdate returns configuration with three environments
func testAccLogicalEnvironmentResourceConfigUpdate(name, env1, env2, env3, description string) string {
	return fmt.Sprintf(`
# Create prerequisite physical environments
resource "kosli_environment" "env1" {
  name = %[2]q
  type = "K8S"
}

resource "kosli_environment" "env2" {
  name = %[3]q
  type = "ECS"
}

resource "kosli_environment" "env3" {
  name = %[4]q
  type = "docker"
}

# Create logical environment with three included environments
resource "kosli_logical_environment" "test" {
  name        = %[1]q
  description = %[5]q
  included_environments = [
    kosli_environment.env1.name,
    kosli_environment.env2.name,
    kosli_environment.env3.name,
  ]
}
`, name, env1, env2, env3, description)
}

// testAccLogicalEnvironmentResourceConfigEmpty returns configuration with empty included_environments
func testAccLogicalEnvironmentResourceConfigEmpty(name string) string {
	return fmt.Sprintf(`
resource "kosli_logical_environment" "test" {
  name                  = %[1]q
  included_environments = []
}
`, name)
}

// TestAccLogicalEnvironmentResource_tags tests tags CRUD lifecycle
func TestAccLogicalEnvironmentResource_tags(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with tags
			{
				Config: testAccLogicalEnvironmentResourceConfigWithTags(rName, envName1, envName2, &map[string]string{
					"env":        "test",
					"managed-by": "terraform",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "type", "logical"),
					resource.TestCheckResourceAttr(resourceName, "tags.env", "test"),
					resource.TestCheckResourceAttr(resourceName, "tags.managed-by", "terraform"),
				),
			},
			// Step 2: Update tags (modify value, add key, remove key)
			{
				Config: testAccLogicalEnvironmentResourceConfigWithTags(rName, envName1, envName2, &map[string]string{
					"env":  "staging",
					"team": "platform",
				}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.env", "staging"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckNoResourceAttr(resourceName, "tags.managed-by"),
				),
			},
			// Step 3: Remove all tags by setting explicit empty map
			{
				Config: testAccLogicalEnvironmentResourceConfigWithTags(rName, envName1, envName2, &map[string]string{}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
				),
			},
			// Step 4: Omit tags block entirely — Computed keeps previous value (empty map)
			{
				Config: testAccLogicalEnvironmentResourceConfigWithTags(rName, envName1, envName2, nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", rName),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
				),
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_tagsImport tests that tags are preserved through import
func TestAccLogicalEnvironmentResource_tagsImport(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test-logical")
	envName1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	envName2 := acctest.RandomWithPrefix("tf-acc-test-env2")
	resourceName := "kosli_logical_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with tags
			{
				Config: testAccLogicalEnvironmentResourceConfigWithTags(rName, envName1, envName2, &map[string]string{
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

// testAccLogicalEnvironmentResourceConfigWithTags returns configuration with specified tags.
// Pass nil to omit the tags attribute entirely (exercises the Optional+Computed path);
// pass a non-nil empty map to emit tags = {} (exercises explicit removal).
func testAccLogicalEnvironmentResourceConfigWithTags(name, env1, env2 string, tags *map[string]string) string {
	tagsHCL := ""
	if tags != nil {
		keys := make([]string, 0, len(*tags))
		for k := range *tags {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		tagsHCL = "  tags = {\n"
		for _, k := range keys {
			tagsHCL += fmt.Sprintf("    %q = %q\n", k, (*tags)[k])
		}
		tagsHCL += "  }\n"
	}

	return fmt.Sprintf(`
resource "kosli_environment" "env1" {
  name = %[2]q
  type = "K8S"
}

resource "kosli_environment" "env2" {
  name = %[3]q
  type = "ECS"
}

resource "kosli_logical_environment" "test" {
  name = %[1]q
  included_environments = [
    kosli_environment.env1.name,
    kosli_environment.env2.name,
  ]
%[4]s}
`, name, env1, env2, tagsHCL)
}

// testAccLogicalEnvironmentResourceConfigRename returns a configuration with name,
// description and tags, used to verify that everything but the name survives an
// in-place rename.
func testAccLogicalEnvironmentResourceConfigRename(name, env1, env2, description string, tags map[string]string) string {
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
resource "kosli_environment" "env1" {
  name = %[2]q
  type = "K8S"
}

resource "kosli_environment" "env2" {
  name = %[3]q
  type = "ECS"
}

resource "kosli_logical_environment" "test" {
  name        = %[1]q
  description = %[4]q
  included_environments = [
    kosli_environment.env1.name,
    kosli_environment.env2.name,
  ]
  tags = {
%[5]s  }
}
`, name, env1, env2, description, tagLines)
}

// testAccLogicalEnvironmentDataSourceByOldName reads a logical environment by a
// name it was renamed from. depends_on defers the read until after the rename
// is applied.
func testAccLogicalEnvironmentDataSourceByOldName(oldName string) string {
	return fmt.Sprintf(`
data "kosli_logical_environment" "old_name" {
  name       = %[1]q
  depends_on = [kosli_logical_environment.test]
}
`, oldName)
}
