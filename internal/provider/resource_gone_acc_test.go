package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// testAccArchiveOutOfBand archives an object directly through the Kosli API,
// outside Terraform, with the credentials of the provider under test.
func testAccArchiveOutOfBand(archive func(ctx context.Context, c *client.Client) error) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		c, err := testAccClient()
		if err != nil {
			return fmt.Errorf("failed to create out-of-band client: %w", err)
		}
		if err := archive(context.Background(), c); err != nil {
			return fmt.Errorf("failed to archive out-of-band: %w", err)
		}
		return nil
	}
}

// TestAccEnvironmentResource_disappears archives the environment outside
// Terraform and expects the next plan to recreate it, not a refresh error.
func TestAccEnvironmentResource_disappears(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kosli_environment.test", "name", rName),
					testAccArchiveOutOfBand(func(ctx context.Context, c *client.Client) error {
						return c.ArchiveEnvironment(ctx, rName)
					}),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccLogicalEnvironmentResource_disappears archives the logical
// environment outside Terraform and expects the next plan to recreate it.
func TestAccLogicalEnvironmentResource_disappears(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	env1 := acctest.RandomWithPrefix("tf-acc-test-env1")
	env2 := acctest.RandomWithPrefix("tf-acc-test-env2")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccLogicalEnvironmentResourceConfigBasic(rName, env1, env2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kosli_logical_environment.test", "name", rName),
					testAccArchiveOutOfBand(func(ctx context.Context, c *client.Client) error {
						return c.ArchiveEnvironment(ctx, rName)
					}),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccCustomAttestationTypeResource_disappears archives the type outside
// Terraform. Kosli still returns an archived type, so this also proves Read
// treats archived as gone.
func TestAccCustomAttestationTypeResource_disappears(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccCustomAttestationTypeResourceConfig(rName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("kosli_custom_attestation_type.test", "name", rName),
					testAccArchiveOutOfBand(func(ctx context.Context, c *client.Client) error {
						return c.ArchiveCustomAttestationType(ctx, rName)
					}),
				),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
