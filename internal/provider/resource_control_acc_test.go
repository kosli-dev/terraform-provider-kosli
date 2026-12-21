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

// TestAccControlResource_basic tests minimal required configuration.
func TestAccControlResource_basic(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccControlResourceConfig(rIdentifier, "Binary provenance"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier),
					resource.TestCheckResourceAttr(resourceName, "name", "Binary provenance"),
					resource.TestCheckResourceAttrSet(resourceName, "version"),
					resource.TestCheckResourceAttrSet(resourceName, "created_at"),
					resource.TestCheckResourceAttrSet(resourceName, "created_by"),
				),
			},
		},
	})
}

// TestAccControlResource_full tests all configurable attributes.
func TestAccControlResource_full(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"
	description := "Control for acceptance testing"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccControlResourceConfigFull(rIdentifier, "Binary provenance", description, "https://example.com/docs"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier),
					resource.TestCheckResourceAttr(resourceName, "name", "Binary provenance"),
					resource.TestCheckResourceAttr(resourceName, "description", description),
					resource.TestCheckResourceAttr(resourceName, "links.docs", "https://example.com/docs"),
				),
			},
		},
	})
}

// TestAccControlResource_update tests updating name, description, and links
// in place without recreating the control.
func TestAccControlResource_update(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create
			{
				Config: testAccControlResourceConfigFull(rIdentifier, "Binary provenance", "Initial description", "https://example.com/v1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "Binary provenance"),
					resource.TestCheckResourceAttr(resourceName, "description", "Initial description"),
					resource.TestCheckResourceAttr(resourceName, "version", "1"),
				),
			},
			// Step 2: Update all mutable attributes; the identifier is
			// unchanged so the control must be updated in place.
			{
				Config: testAccControlResourceConfigFull(rIdentifier, "Binary provenance v2", "Updated description", "https://example.com/v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier),
					resource.TestCheckResourceAttr(resourceName, "name", "Binary provenance v2"),
					resource.TestCheckResourceAttr(resourceName, "description", "Updated description"),
					resource.TestCheckResourceAttr(resourceName, "links.docs", "https://example.com/v2"),
					resource.TestCheckResourceAttr(resourceName, "version", "2"),
				),
			},
		},
	})
}

// TestAccControlResource_clearDescription verifies the description can be
// removed from an existing control by deleting the attribute (PUT replaces
// the mutable fields wholesale).
func TestAccControlResource_clearDescription(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with a description
			{
				Config: testAccControlResourceConfigFull(rIdentifier, "Binary provenance", "Initial description", "https://example.com/docs"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Initial description"),
				),
			},
			// Step 2: Remove the description and links attributes - should clear them
			{
				Config: testAccControlResourceConfig(rIdentifier, "Binary provenance"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier),
					resource.TestCheckNoResourceAttr(resourceName, "description"),
					resource.TestCheckNoResourceAttr(resourceName, "links"),
				),
			},
		},
	})
}

// TestAccControlResource_tags tests setting, changing, and clearing tags,
// which are managed via the dedicated tags PATCH endpoint.
func TestAccControlResource_tags(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Step 1: Create with a tag
			{
				Config: testAccControlResourceConfigTags(rIdentifier, `{ team = "platform" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
				),
			},
			// Step 2: Change and add tags
			{
				Config: testAccControlResourceConfigTags(rIdentifier, `{ team = "security", framework = "finos-sdlc" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "security"),
					resource.TestCheckResourceAttr(resourceName, "tags.framework", "finos-sdlc"),
				),
			},
			// Step 3: Clear tags with an explicit empty map
			{
				Config: testAccControlResourceConfigTags(rIdentifier, `{}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "tags.%", "0"),
				),
			},
		},
	})
}

// TestAccControlResource_import tests terraform import functionality.
func TestAccControlResource_import(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccControlResourceConfigFull(rIdentifier, "Binary provenance", "Imported control", "https://example.com/docs"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier),
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        rIdentifier,
				ImportStateVerifyIdentifierAttribute: "identifier",
			},
		},
	})
}

// TestAccControlResource_identity verifies the resource identity is stored in
// state and that a control can be imported via an identity-based import block.
func TestAccControlResource_identity(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Resource identity requires Terraform 1.12+.
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccControlResourceConfig(rIdentifier, "Binary provenance"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, map[string]knownvalue.Check{
						"identifier": knownvalue.StringExact(rIdentifier),
					}),
				},
			},
			{
				ResourceName: resourceName,
				ImportState:  true,
				// A plannable import fails the step unless the plan is a
				// no-op, and terraform-plugin-testing rejects
				// ImportStateVerify for it.
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccControlResource_forceRecreate verifies that changing the identifier
// forces recreation.
func TestAccControlResource_forceRecreate(t *testing.T) {
	rIdentifier1 := acctest.RandomWithPrefix("tf-acc-test")
	rIdentifier2 := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccControlResourceConfig(rIdentifier1, "Binary provenance"),
				Check:  resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier1),
			},
			{
				Config: testAccControlResourceConfig(rIdentifier2, "Binary provenance"),
				Check:  resource.TestCheckResourceAttr(resourceName, "identifier", rIdentifier2),
			},
		},
	})
}

// TestAccControlResource_normalizedValues covers values Kosli normalizes before
// storing them (issue #359): it trims name and description, and rewrites link
// URLs in a canonical form. Each apply must succeed with state holding the
// configured spelling, and the plan the test framework runs after each step
// must be empty.
func TestAccControlResource_normalizedValues(t *testing.T) {
	rIdentifier := acctest.RandomWithPrefix("tf-acc-test")
	resourceName := "kosli_control.test"

	config := func(name, description, docsLink, runbookLink string) string {
		return fmt.Sprintf(`
resource "kosli_control" "test" {
  identifier  = %[1]q
  name        = %[2]q
  description = %[3]q
  links = {
    docs    = %[4]q
    runbook = %[5]q
  }
}
`, rIdentifier, name, description, docsLink, runbookLink)
	}
	check := func(name, description, docsLink, runbookLink string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(resourceName, "name", name),
			resource.TestCheckResourceAttr(resourceName, "description", description),
			resource.TestCheckResourceAttr(resourceName, "links.docs", docsLink),
			resource.TestCheckResourceAttr(resourceName, "links.runbook", runbookLink),
		)
	}

	created := []string{" Trim check ", "Ends in a newline.\n", "https://example.com/docs/", "https://Example.COM/runbook"}
	updated := []string{"Trim check\t", "  Starts with whitespace.", "https://example.com", "https://example.com:443/a/../runbook//"}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(created[0], created[1], created[2], created[3]),
				Check:  check(created[0], created[1], created[2], created[3]),
			},
			{
				Config: config(updated[0], updated[1], updated[2], updated[3]),
				Check:  check(updated[0], updated[1], updated[2], updated[3]),
			},
			// A refresh of unchanged values, then values already in the
			// API's form.
			{
				RefreshState: true,
				Check:        check(updated[0], updated[1], updated[2], updated[3]),
			},
			{
				Config: config("Trim check", "Starts with whitespace.", "https://example.com", "https://example.com/runbook"),
				Check:  check("Trim check", "Starts with whitespace.", "https://example.com", "https://example.com/runbook"),
			},
		},
	})
}

func testAccControlResourceConfig(identifier, name string) string {
	return fmt.Sprintf(`
resource "kosli_control" "test" {
  identifier = %[1]q
  name       = %[2]q
}
`, identifier, name)
}

func testAccControlResourceConfigTags(identifier, tags string) string {
	return fmt.Sprintf(`
resource "kosli_control" "test" {
  identifier = %[1]q
  name       = "Binary provenance"
  tags       = %[2]s
}
`, identifier, tags)
}

func testAccControlResourceConfigFull(identifier, name, description, docsLink string) string {
	return fmt.Sprintf(`
resource "kosli_control" "test" {
  identifier  = %[1]q
  name        = %[2]q
  description = %[3]q
  links = {
    docs = %[4]q
  }
}
`, identifier, name, description, docsLink)
}
