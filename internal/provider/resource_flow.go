package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &flowResource{}
var _ resource.ResourceWithIdentity = &flowResource{}
var _ resource.ResourceWithImportState = &flowResource{}

// NewFlowResource creates a new flow resource.
func NewFlowResource() resource.Resource {
	return &flowResource{}
}

// flowResource defines the resource implementation.
type flowResource struct {
	client *client.Client
}

// flowResourceModel describes the resource data model.
type flowResourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Template    types.String `tfsdk:"template"`
	Tags        types.Map    `tfsdk:"tags"`
}

// Metadata returns the resource type name.
func (r *flowResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_flow"
	// A rename happens in place, so the name the identity holds can change.
	resp.ResourceBehavior.MutableIdentity = true
}

// IdentitySchema defines the resource identity: `name`, the same
// values the resource is imported by.
func (r *flowResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "name", Description: "Name of the flow, unique within the organization."},
	)
}

// Schema defines the schema for the resource.
func (r *flowResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Kosli flow. A Kosli Flow represents a business or software process that requires change tracking. It allows you to monitor changes across all steps within a process or focus specifically on a subset of critical steps.\n\n" +
			"~> **Note:** The `template` attribute accepts a YAML string defining the flow template structure. " +
			"You can load it from a file using the `file()` function: `template = file(\"template.yml\")`. " +
			"Minor YAML formatting differences between what you provide and what the API returns may result in a no-op change being shown in plans.\n\n" +
			"~> **Note:** Changing `name` renames the flow in place (see `kosli rename flow`): it keeps its identity and history, and the old name keeps resolving to the renamed flow until another flow is created with, or renamed to, that name. " +
			"Terraform has no ordering between two flows that are both renamed in one plan, so if one takes the name another is giving up (`a` to `b` together with `b` to `c`, or a swap), apply the renames in separate steps.",

		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the flow. Must be unique within the organization. " +
					"Changing this renames the flow in place, keeping its trails and history; " +
					"the old name keeps resolving to the renamed flow until another flow is created with, or renamed to, that name.",
				Required: true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the flow. Explains the purpose and context of this pipeline.",
				Optional:            true,
			},
			"template": schema.StringAttribute{
				MarkdownDescription: "YAML template defining the flow structure (trails, artifacts, attestations). " +
					"Can be provided as an inline heredoc or loaded from a file using `file()`. " +
					"If omitted, the flow is created without a template.",
				Optional: true,
				Computed: true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key-value pairs to tag the flow.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *flowResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *flowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data flowResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build API request
	createReq := &client.CreateFlowRequest{
		Name:        data.Name.ValueString(),
		Description: data.Description.ValueString(),
		Visibility:  "private", // NOTE: we only support private
		Template:    data.Template.ValueString(),
	}

	// Call API to create the flow
	if err := r.client.CreateFlow(ctx, createReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Creating Flow",
			fmt.Sprintf("Could not create flow %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tags via the dedicated PATCH endpoint (no prior tags on a new flow)
	applyTags(ctx, r.client, data.Name.ValueString(), "flow", types.MapNull(types.StringType), data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Per ADR 002: PUT returns "OK", so we must GET to populate state.
	// On 404, re-assert both the create PUT and the tags PATCH so a parallel
	// destroy of a sibling resource sharing this name (label rename, see
	// issue #121) can be recovered from in-place.
	flow, err := retryReadAfterCreate(ctx,
		func(ctx context.Context) error {
			if err := r.client.CreateFlow(ctx, createReq); err != nil {
				return err
			}
			return applyTagsAsError(ctx, r.client, createReq.Name, "flow", types.MapNull(types.StringType), data.Tags)
		},
		func(ctx context.Context) (*client.Flow, error) {
			return r.client.GetFlow(ctx, createReq.Name)
		},
	)
	if err != nil {
		resp.Diagnostics.AddError(
			afterCreateSummary("Flow", err),
			renameRaceDetail("flow", createReq.Name, err),
		)
		return
	}

	// Map API response to Terraform state
	mapFlowToModel(ctx, flow, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *flowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data flowResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Get current state from API
	flow, err := r.client.GetFlow(ctx, data.Name.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// Flow was deleted outside Terraform; remove from state so Terraform
			// can plan a recreation on the next apply.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Flow",
			fmt.Sprintf("Could not read flow %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapFlowToModel(ctx, flow, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
// A changed name is applied first as an in-place rename (see ADR 005), then
// the remaining attributes are updated against the new name.
func (r *flowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "name") }()
	var data flowResourceModel
	var oldData flowResourceModel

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
	// name, and the PUT below would otherwise create a second flow under the
	// new name instead of updating this one.
	if !renameInPlace(ctx, "Flow", oldData.Name, data.Name, r.client.RenameFlow,
		func(ctx context.Context) diag.Diagnostics {
			oldData.Name = data.Name
			return resp.State.Set(ctx, &oldData)
		}, &resp.Diagnostics) {
		return
	}

	// Build API request (PUT is idempotent)
	updateReq := &client.CreateFlowRequest{
		Name:        data.Name.ValueString(),
		Description: data.Description.ValueString(),
		Visibility:  "private", // NOTE: we only support private
		Template:    data.Template.ValueString(),
	}

	// Call API to update the flow
	if err := r.client.CreateFlow(ctx, updateReq); err != nil {
		resp.Diagnostics.AddError(
			"Error Updating Flow",
			fmt.Sprintf("Could not update flow %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Apply tag diff via the dedicated PATCH endpoint
	applyTags(ctx, r.client, data.Name.ValueString(), "flow", oldData.Tags, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// GET to populate state
	flow, err := r.client.GetFlow(ctx, data.Name.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Flow After Update",
			fmt.Sprintf("Could not read flow %q after update: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// Map API response to Terraform state
	mapFlowToModel(ctx, flow, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
// Per the API behavior, this archives the flow (soft delete).
func (r *flowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data flowResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Archive the flow
	if err := r.client.ArchiveFlow(ctx, data.Name.ValueString()); err != nil {
		resp.Diagnostics.AddError(
			"Error Deleting Flow",
			fmt.Sprintf("Could not archive flow %q: %s", data.Name.ValueString(), err.Error()),
		)
		return
	}

	// State is automatically removed by the framework
}

// ImportState imports an existing resource into Terraform state.
func (r *flowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("name"), path.Root("name"), req, resp)
}

// mapFlowToModel maps a Flow API response to the Terraform resource model.
func mapFlowToModel(ctx context.Context, flow *client.Flow, data *flowResourceModel, diags *diag.Diagnostics) {
	data.Name = types.StringValue(flow.Name)

	// Handle empty description as null to avoid inconsistency when not provided in config
	if flow.Description == "" {
		data.Description = types.StringNull()
	} else {
		data.Description = types.StringValue(flow.Description)
	}

	// Handle empty template as null
	if flow.Template == "" {
		data.Template = types.StringNull()
	} else {
		data.Template = types.StringValue(flow.Template)
	}

	// Normalize nil tags to empty map to prevent drift when tags = {} is set in config.
	tags := flow.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	tagsValue, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	if !diags.HasError() {
		data.Tags = tagsValue
	}
}
