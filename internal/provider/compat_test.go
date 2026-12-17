package provider

import (
	"fmt"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

// The TestCompat tests are the Terraform compatibility suite. Each one runs
// the real Terraform CLI against the provider, with the Kosli API replaced by
// fakeKosli, so what they cover is how a Terraform version and the provider
// talk to each other: plan, apply, refresh, import, resource identity, state
// upgrade and `terraform query`. How the provider behaves against Kosli is
// covered by the TestAcc acceptance tests.
//
// CI runs the suite once per supported Terraform version
// (.github/workflows/terraform-compat.yaml). Locally, `make test-compat` runs
// it against the terraform on PATH.

func compatEnvironmentConfig(name, description string, tags map[string]string) string {
	keys := make([]string, 0, len(tags))
	for key := range tags {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	tagLines := ""
	for _, key := range keys {
		tagLines += fmt.Sprintf("    %s = %q\n", key, tags[key])
	}
	return fmt.Sprintf(`
resource "kosli_environment" "test" {
  name        = %[1]q
  type        = "K8S"
  description = %[2]q

  tags = {
%[3]s  }
}

data "kosli_environment" "test" {
  name = kosli_environment.test.name
}
`, name, description, tagLines)
}

// TestCompatEnvironment_lifecycle covers create, update in place, rename in
// place, import by ID, a data source read and destroy.
func TestCompatEnvironment_lifecycle(t *testing.T) {
	fake := startFakeKosli(t)
	resourceName := "kosli_environment.test"
	dataSourceName := "data.kosli_environment.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if fake.hasEnvironment("compat-env-renamed") {
				return fmt.Errorf("the environment was not archived on destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: compatEnvironmentConfig("compat-env", "First description", map[string]string{"team": "platform"}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "compat-env"),
					resource.TestCheckResourceAttr(resourceName, "type", "K8S"),
					resource.TestCheckResourceAttr(resourceName, "description", "First description"),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "1"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckResourceAttr(dataSourceName, "type", "K8S"),
					resource.TestCheckResourceAttr(dataSourceName, "description", "First description"),
					resource.TestMatchResourceAttr(dataSourceName, "last_modified_at", testAccRFC3339UTC),
				),
			},
			{
				Config: compatEnvironmentConfig("compat-env", "Second description", map[string]string{"team": "security", "tier": "one"}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Second description"),
					resource.TestCheckResourceAttr(resourceName, "tags.%", "2"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "security"),
					resource.TestCheckResourceAttr(resourceName, "tags.tier", "one"),
				),
			},
			{
				Config: compatEnvironmentConfig("compat-env-renamed", "Second description", map[string]string{"team": "security", "tier": "one"}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						// A rename is an update, not a replacement.
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "compat-env-renamed"),
					resource.TestCheckResourceAttr(dataSourceName, "name", "compat-env-renamed"),
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        "compat-env-renamed",
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}

// TestCompatEnvironment_identity covers resource identity: stored on create,
// following a rename in place, and accepted by an identity-based import block.
func TestCompatEnvironment_identity(t *testing.T) {
	startFakeKosli(t)
	resourceName := "kosli_environment.test"

	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Resource identity requires Terraform 1.12+.
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: compatEnvironmentConfig("compat-env", "An environment", nil),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, testAccNameIdentity("compat-env")),
				},
			},
			{
				Config: compatEnvironmentConfig("compat-env-renamed", "An environment", nil),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, testAccNameIdentity("compat-env-renamed")),
				},
			},
			{
				ResourceName:    resourceName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func compatControlConfig(identifier, name, description, runbook string) string {
	return fmt.Sprintf(`
resource "kosli_control" "test" {
  identifier  = %[1]q
  name        = %[2]q
  description = %[3]q

  links = {
    runbook = %[4]q
  }

  tags = {
    team = "platform"
  }
}
`, identifier, name, description, runbook)
}

// TestCompatControl_lifecycle covers create, update in place and import by ID
// for a resource that keeps a record in private state. The link URL ends in a
// slash, which the API strips. The provider tells that spelling from drift by
// the API's answer it recorded in private state, so the configured URL stays
// in state, and the plan after each step stays empty, only if Terraform hands
// the private state back on refresh.
func TestCompatControl_lifecycle(t *testing.T) {
	startFakeKosli(t)
	resourceName := "kosli_control.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: compatControlConfig("COMPAT-001", "Binary provenance", "Every artifact has provenance.\n", "https://example.com/runbook/"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "identifier", "COMPAT-001"),
					resource.TestCheckResourceAttr(resourceName, "name", "Binary provenance"),
					resource.TestCheckResourceAttr(resourceName, "description", "Every artifact has provenance.\n"),
					resource.TestCheckResourceAttr(resourceName, "links.runbook", "https://example.com/runbook/"),
					resource.TestCheckResourceAttr(resourceName, "tags.team", "platform"),
					resource.TestCheckResourceAttr(resourceName, "version", "1"),
					resource.TestCheckResourceAttr(resourceName, "created_by", fakeUser),
					resource.TestMatchResourceAttr(resourceName, "created_at", testAccRFC3339UTC),
					resource.TestCheckResourceAttr(resourceName, "policies_referencing.#", "0"),
				),
			},
			{
				// A refresh on its own, which reads the control with the
				// private state written by the create.
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "description", "Every artifact has provenance.\n"),
					resource.TestCheckResourceAttr(resourceName, "links.runbook", "https://example.com/runbook/"),
				),
			},
			{
				Config: compatControlConfig("COMPAT-001", "Artifact provenance", "Every artifact has provenance.\n", "https://example.com/runbook-v2/"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "Artifact provenance"),
					resource.TestCheckResourceAttr(resourceName, "links.runbook", "https://example.com/runbook-v2/"),
					resource.TestCheckResourceAttr(resourceName, "version", "2"),
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        "COMPAT-001",
				ImportStateVerifyIdentifierAttribute: "identifier",
				// An import has no configuration to take the spelling from,
				// so it holds these values as the API stores them.
				ImportStateVerifyIgnore: []string{"description", "links"},
			},
		},
	})
}

// TestCompatControl_identity covers resource identity for a resource that
// sets it directly, and an identity-based import block.
func TestCompatControl_identity(t *testing.T) {
	startFakeKosli(t)
	resourceName := "kosli_control.test"

	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// Resource identity requires Terraform 1.12+.
			tfversion.SkipBelow(tfversion.Version1_12_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: compatControlConfig("COMPAT-001", "Binary provenance", "Every artifact has provenance.", "https://example.com/runbook"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(resourceName, map[string]knownvalue.Check{
						"identifier": knownvalue.StringExact("COMPAT-001"),
					}),
				},
			},
			{
				ResourceName:    resourceName,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestCompatControl_query covers the list resource: `terraform query` with a
// filter, with resource data included, and without a filter.
func TestCompatControl_query(t *testing.T) {
	startFakeKosli(t)

	resource.UnitTest(t, resource.TestCase{
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			// terraform query / list resources require Terraform 1.14+.
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "kosli_control" "a" {
  identifier  = "COMPAT-QUERY-A"
  name        = "Control A"
  description = "Control A description"
}

resource "kosli_control" "b" {
  identifier = "COMPAT-QUERY-B"
  name       = "Control B"
}

resource "kosli_control" "other" {
  identifier = "COMPAT-OTHER"
  name       = "Another control"
}
`,
			},
			{
				Query: true,
				Config: `
provider "kosli" {}

list "kosli_control" "filtered" {
  provider         = kosli
  include_resource = true

  config {
    search = "compat-query"
  }
}

list "kosli_control" "all" {
  provider = kosli
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength("kosli_control.filtered", 2),
					querycheck.ExpectIdentity("kosli_control.filtered", map[string]knownvalue.Check{
						"identifier": knownvalue.StringExact("COMPAT-QUERY-A"),
					}),
					querycheck.ExpectIdentity("kosli_control.filtered", map[string]knownvalue.Check{
						"identifier": knownvalue.StringExact("COMPAT-QUERY-B"),
					}),
					querycheck.ExpectResourceKnownValues("kosli_control.filtered",
						queryfilter.ByResourceIdentity(map[string]knownvalue.Check{
							"identifier": knownvalue.StringExact("COMPAT-QUERY-A"),
						}),
						[]querycheck.KnownValueCheck{
							{Path: tfjsonpath.New("name"), KnownValue: knownvalue.StringExact("Control A")},
							{Path: tfjsonpath.New("description"), KnownValue: knownvalue.StringExact("Control A description")},
						},
					),
					querycheck.ExpectLength("kosli_control.all", 3),
				},
			},
		},
	})
}

func compatActionConfig(name, targets string) string {
	return fmt.Sprintf(`
resource "kosli_action" "test" {
  name         = %[1]q
  environments = ["production"]
  triggers     = ["ON_NON_COMPLIANT_ENV"]
%[2]s
}
`, name, targets)
}

// TestCompatAction_lifecycle covers a resource with set attributes, sensitive
// values and a server-assigned number: create, update in place and import by
// ID, which looks the action up by name.
func TestCompatAction_lifecycle(t *testing.T) {
	startFakeKosli(t)
	resourceName := "kosli_action.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: compatActionConfig("compat-action", `
  emails   = ["alerts@example.com", "oncall@example.com"]
  webhooks = ["https://hooks.example.com/kosli"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "compat-action"),
					resource.TestCheckResourceAttr(resourceName, "number", "1"),
					resource.TestCheckResourceAttr(resourceName, "emails.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "webhooks.#", "1"),
					resource.TestCheckNoResourceAttr(resourceName, "slack_webhooks.#"),
					resource.TestCheckResourceAttr(resourceName, "created_by", fakeUser),
					resource.TestMatchResourceAttr(resourceName, "last_modified_at", testAccRFC3339UTC),
				),
			},
			{
				Config: compatActionConfig("compat-action", `
  emails         = ["alerts@example.com"]
  slack_webhooks = ["https://hooks.slack.com/services/T000/B000/XXXX"]
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "number", "1"),
					resource.TestCheckResourceAttr(resourceName, "emails.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "slack_webhooks.#", "1"),
					resource.TestCheckNoResourceAttr(resourceName, "webhooks.#"),
				),
			},
			{
				ResourceName:                         resourceName,
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateId:                        "compat-action",
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}

// TestCompatAction_stateUpgrade covers a state upgrade across provider
// releases: an earlier release writes a state with webhook_url, and the
// provider under test must take that state over without planning a change.
// Terraform downloads the earlier release from the registry.
func TestCompatAction_stateUpgrade(t *testing.T) {
	startFakeKosli(t)
	resourceName := "kosli_action.test"

	resource.UnitTest(t, resource.TestCase{
		Steps: []resource.TestStep{
			{
				// 0.15.0 is the last release whose kosli_action schema had
				// webhook_url. It is fixed on purpose: do not bump it when
				// the provider is released. A later schema change needs its
				// own test, starting from the last release before it.
				ExternalProviders: map[string]resource.ExternalProvider{
					"kosli": {Source: "kosli-dev/kosli", VersionConstraint: "0.15.0"},
				},
				Config: compatActionConfig("compat-action", `
  webhook_url = "https://hooks.example.com/kosli"
`),
				Check: resource.TestCheckResourceAttr(resourceName, "webhook_url", "https://hooks.example.com/kosli"),
			},
			{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Config: compatActionConfig("compat-action", `
  webhooks = ["https://hooks.example.com/kosli"]
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(resourceName, "webhook_url"),
					resource.TestCheckResourceAttr(resourceName, "webhooks.#", "1"),
					resource.TestCheckResourceAttr(resourceName, "number", "1"),
				),
			},
		},
	})
}
