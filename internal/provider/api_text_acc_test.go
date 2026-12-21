package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Values with whitespace that Kosli strips before storing them (issue #361).
const (
	testAccTextTrailingNewline   = "Ends in a newline.\n"
	testAccTextLeadingWhitespace = "  Starts with whitespace."
	testAccTextWhitespaceOnly    = " "
)

// testAccTrimmedText applies config once per value, each as an update of the
// one before. Every apply must succeed with state holding the configured
// value of attribute, and the plan the test framework runs after each step,
// which refreshes first, must be empty.
func testAccTrimmedText(t *testing.T, resourceName, attribute string, config func(value string) string, values ...string) {
	t.Helper()

	steps := make([]resource.TestStep, 0, len(values))
	for _, value := range values {
		steps = append(steps, resource.TestStep{
			Config: config(value),
			Check:  resource.TestCheckResourceAttr(resourceName, attribute, value),
		})
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestAccEnvironmentResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_environment.test", "description",
		func(description string) string { return testAccEnvironmentResourceConfigFull(name, description) },
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

func TestAccLogicalEnvironmentResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	env1 := acctest.RandomWithPrefix("tf-acc-test")
	env2 := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_logical_environment.test", "description",
		func(description string) string {
			return testAccLogicalEnvironmentResourceConfigFull(name, env1, env2, description)
		},
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

func TestAccFlowResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_flow.test", "description",
		func(description string) string { return testAccFlowResourceConfigFull(name, description) },
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

func TestAccPolicyResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_policy.test", "description",
		func(description string) string { return testAccPolicyResourceConfigFull(name, description) },
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

func TestAccCustomAttestationTypeResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_custom_attestation_type.test", "description",
		func(description string) string {
			return testAccCustomAttestationTypeResourceConfigFull(name, description)
		},
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

func TestAccServiceAccountResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_service_account.test", "description",
		func(description string) string {
			return testAccServiceAccountResourceConfigFull(name, description, "member")
		},
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

// A description change replaces the key, so each value is a new key. A
// description of only whitespace is left out: the key must have a description.
func TestAccServiceAccountAPIKeyResource_trimmedDescription(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_service_account_api_key.test", "description",
		func(description string) string { return testAccServiceAccountAPIKeyResourceConfig(name, description) },
		testAccTextTrailingNewline, testAccTextLeadingWhitespace)
}

func TestAccRegoPolicyResource_trimmedDescription(t *testing.T) {
	identifier := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_rego_policy.test", "description",
		func(description string) string {
			return testAccRegoPolicyResourceConfig(identifier, "Acceptance test policy", description, testAccRegoPolicySource)
		},
		testAccTextTrailingNewline, testAccTextLeadingWhitespace, testAccTextWhitespaceOnly)
}

// The name of a rego policy is free text, unlike the names of other resources.
func TestAccRegoPolicyResource_trimmedName(t *testing.T) {
	identifier := acctest.RandomWithPrefix("tf-acc-test")
	testAccTrimmedText(t, "kosli_rego_policy.test", "name",
		func(name string) string {
			return testAccRegoPolicyResourceConfig(identifier, name, "", testAccRegoPolicySource)
		},
		" Acceptance test policy ", "Renamed policy\n")
}
