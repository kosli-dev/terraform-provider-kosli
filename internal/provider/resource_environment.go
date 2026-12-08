package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &environmentResource{}
var _ resource.ResourceWithIdentity = &environmentResource{}
var _ resource.ResourceWithImportState = &environmentResource{}

// NewEnvironmentResource creates a new environment resource.
func NewEnvironmentResource() resource.Resource {
	return &environmentResource{}
}

// environmentResource defines the resource implementation.
type environmentResource struct {
	client *client.Client
}

// environmentResourceModel describes the resource data model.
type environmentResourceModel struct {
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Tags        types.Map    `tfsdk:"tags"`
}

// Metadata returns the resource type name.
func (r *environmentResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_environment"
	// A rename happens in place, so the name the identity holds can change.
	resp.ResourceBehavior.MutableIdentity = true
}

// IdentitySchema defines the resource identity: `name`, the same
// values the resource is imported by.
func (r *environmentResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "name", Description: "Name of the environment, unique within the organization."},
	)
}

// Schema defines the schema for the resource.
func (r *environmentResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Kosli environment. Environments represent deployment targets where artifacts are deployed. Supports physical environment types: K8S, ECS, S3, docker, server, lambda, azure-apps, and cloud-run.\n\n" +
			"~> **Note:** Environment policies will be available in a future release. " +
			"For querying environment metadata such as `last_modified_at`, `last_reported_at`, and `archived` status, use the `kosli_environment` data source.\n\n" +
			"~> **Note:** Destroying this resource archives the environment in Kosli. Archiving requires an API token with the **Admin** role; a Member token can create and update environments but `terraform destroy` fails with `403 Forbidden`.\n\n" +
			"~> **Note:** Changing `name` renames the environment in place (see `kosli rename environment`): it keeps its identity and history, and the old name keeps resolving to the renamed environment until another environment is created with, or renamed to, that name.",

		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the environment. Must be unique within the organization. " +
					"Changing this renames the environment in place, keeping its snapshot history; " +
					"the old name keeps resolving to the renamed environment until another environment is created with, or renamed to, that name.",
				Required: true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the environment. Known values: `K8S`, `ECS`, `S3`, `docker`, `server`, `lambda`, `azure-apps`, `cloud-run`. The Kosli API validates the value. For `logical`, use the `kosli_logical_environment` resource. Changing this will force recreation of the resource.",
				Required:            true,
				Validators: []validator.String{
					logicalTypeWarning{},
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the environment. Explains the purpose and characteristics of this deployment target.",
				Optional:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key-value pairs to tag the environment.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *environmentResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = client
}

// Create creates the resource and sets the initial Terraform state.
func (r *environmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data environmentResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create API request
	createReq := &client.CreateEnvironmentRequest{
		Name:        data.Name.ValueString(),
		Type:        data.Type.ValueString(),
		Description: data.Description.ValueString(),
	}

	// Call API to create the environment
	if err := r.client.CreateEnvironment(ctx, createReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Creating Environment",
			fmt.Sprintf("Could not create environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tags via the dedicated PATCH endpoint (no prior tags on a new environment)
	applyTags(ctx, r.client, data.Name.ValueString(), "environment", types.MapNull(types.StringType), data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Per ADR 002: PUT returns "OK", so we must GET to populate state.
	// On 404, re-assert both the create PUT and the tags PATCH so a parallel
	// destroy of a sibling resource sharing this name (label rename, see
	// issue #121) can be recovered from in-place.
	env, err := retryReadAfterCreate(ctx,
		func(ctx context.Context) error {
			if err := r.client.CreateEnvironment(ctx, createReq); err != nil {
				return err
			}
			return applyTagsAsError(ctx, r.client, createReq.Name, "environment", types.MapNull(types.StringType), data.Tags)
		},
		func(ctx context.Context) (*client.Environment, error) {
			return r.client.GetEnvironment(ctx, createReq.Name)
		},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			afterCreateSummary("Environment", err),
			renameRaceDetail("environment", createReq.Name, err),
		)
		return
	}

	// Map API response to Terraform state
	mapEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *environmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data environmentResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Get current state from API
	env, err := r.client.GetEnvironment(ctx, data.Name.ValueString())
	if err != nil {
		// Kosli answers 404 for an archived environment as well as a missing one.
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Environment",
			fmt.Sprintf("Could not read environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
// A changed name is applied first as an in-place rename (see ADR 005), then
// the remaining attributes are updated against the new name.
// Uses PATCH /environments/{org}/{env_name} so that fields like description
// can be cleared by sending empty values (see issue #122).
func (r *environmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data environmentResourceModel
	var oldData environmentResourceModel

	// Read Terraform plan data (desired state) into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read prior state to compute tag diff
	resp.Diagnostics.Append(req.State.Get(ctx, &oldData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Rename first, using the prior-state name: the API requires the current
	// name for a rename, and the remaining calls then target the new name.
	if !renameInPlace(ctx, "Environment", oldData.Name, data.Name, r.client.RenameEnvironment,
		func(ctx context.Context) diag.Diagnostics {
			oldData.Name = data.Name
			return resp.State.Set(ctx, &oldData)
		}, &resp.Diagnostics) {
		return
	}

	description := data.Description.ValueString()
	updateReq := &client.UpdateEnvironmentRequest{
		Description: &description,
	}

	// Call API to update the environment
	if err := r.client.UpdateEnvironment(ctx, data.Name.ValueString(), updateReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Updating Environment",
			fmt.Sprintf("Could not update environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tag diff via the dedicated PATCH endpoint
	applyTags(ctx, r.client, data.Name.ValueString(), "environment", oldData.Tags, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// GET to populate state
	env, err := r.client.GetEnvironment(ctx, data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Environment After Update",
			fmt.Sprintf("Could not read environment %q after update: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapEnvToState(ctx, env, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
// Per the API behavior, this archives the environment (soft delete).
func (r *environmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data environmentResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Archive the environment
	if err := r.client.ArchiveEnvironment(ctx, data.Name.ValueString()); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error Deleting Environment",
			fmt.Sprintf("Could not archive environment %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// State is automatically removed by the framework
}

// ImportState imports an existing resource into Terraform state.
func (r *environmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("name"), path.Root("name"), req, resp)
}

// mapEnvToState maps an API Environment response to the Terraform resource model.
func mapEnvToState(ctx context.Context, env *client.Environment, data *environmentResourceModel, diags *diag.Diagnostics) {
	// Map API response to data source model
	data.Name = types.StringValue(env.Name)
	data.Type = types.StringValue(env.Type)
	// Handle empty description as null to avoid inconsistency when not provided in config
	if env.Description == "" {
		data.Description = types.StringNull()
	} else {
		data.Description = types.StringValue(env.Description)
	}

	// Normalize nil tags to empty map to prevent drift when tags = {} is set in config.
	tags := env.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	tagsValue, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	if !diags.HasError() {
		data.Tags = tagsValue
	}
}
