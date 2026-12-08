package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
var _ resource.Resource = &serviceAccountAPIKeyResource{}
var _ resource.ResourceWithIdentity = &serviceAccountAPIKeyResource{}
var _ resource.ResourceWithImportState = &serviceAccountAPIKeyResource{}

// NewServiceAccountAPIKeyResource creates a new service account API key resource.
func NewServiceAccountAPIKeyResource() resource.Resource {
	return &serviceAccountAPIKeyResource{}
}

// serviceAccountAPIKeyResource defines the resource implementation.
type serviceAccountAPIKeyResource struct {
	client *client.Client
}

// serviceAccountAPIKeyResourceModel describes the resource data model.
type serviceAccountAPIKeyResourceModel struct {
	ServiceAccountName types.String      `tfsdk:"service_account_name"`
	Description        types.String      `tfsdk:"description"`
	ExpiresAt          timetypes.RFC3339 `tfsdk:"expires_at"`
	ID                 types.String      `tfsdk:"id"`
	Key                types.String      `tfsdk:"key"`
	CreatedAt          types.String      `tfsdk:"created_at"`
	LastUsedAt         types.String      `tfsdk:"last_used_at"`
}

// Metadata returns the resource type name.
func (r *serviceAccountAPIKeyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_account_api_key"
	// Read takes the identifying value from Kosli's answer, so the identity can
	// change on a refresh.
	resp.ResourceBehavior.MutableIdentity = true
}

// IdentitySchema defines the resource identity: `service_account_name` and `id`, the same
// values the resource is imported by.
func (r *serviceAccountAPIKeyResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "service_account_name", Description: "Name of the service account the key belongs to."},
		identityAttribute{Name: "id", Description: "ID of the API key."},
	)
}

// Schema defines the schema for the resource.
func (r *serviceAccountAPIKeyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an API key for a Kosli service account. The raw key value is returned only once, at creation time, and is stored in Terraform state as a sensitive value — it can never be retrieved from the API again.\n\n" +
			"~> **Note:** API keys are immutable. Changing any argument forces the key to be revoked and a new one created. On `terraform import`, the `key` attribute cannot be populated because the raw value is not retrievable.",

		Attributes: map[string]schema.Attribute{
			"service_account_name": schema.StringAttribute{
				MarkdownDescription: "Name of the service account this API key belongs to. Changing this forces creation of a new key.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the API key (at least one character). Changing this forces creation of a new key.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"expires_at": schema.StringAttribute{
				MarkdownDescription: "RFC3339 timestamp at which the key expires, e.g. `2027-01-01T00:00:00Z` (offsets allowed; whole seconds only). Must not be in the past (validated server-side at apply time) and must be no more than 365 days out: the server caps every key's lifetime and silently shortens a longer expiry, which Terraform then reports as an inconsistent result after apply. Omit to let the server apply the maximum 365-day expiry; keys that never expire can no longer be created. Changing this forces creation of a new key. Removing a previously set value from configuration leaves the existing expiry unchanged.",
				CustomType:          timetypes.RFC3339Type{},
				Optional:            true,
				Computed:            true,
				// Optional+Computed with UseStateForUnknown: unsetting the
				// attribute intentionally retains the last known value rather
				// than diffing — only a configured change forces replacement.
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					wholeSecondTimestampValidator{},
				},
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "Server-assigned identifier of the API key.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key": schema.StringAttribute{
				MarkdownDescription: "The raw API key value. Only available at creation time and stored as a sensitive value. Empty when the resource is imported.",
				Computed:            true,
				Sensitive:           true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC3339 UTC timestamp of when the API key was created.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_used_at": schema.StringAttribute{
				MarkdownDescription: "RFC3339 UTC timestamp of when the API key was last used. Null if the key has never been used.",
				Computed:            true,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *serviceAccountAPIKeyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = c
}

// Create creates the resource and sets the initial Terraform state.
func (r *serviceAccountAPIKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var data serviceAccountAPIKeyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := &client.CreateAPIKeyRequest{
		Description: data.Description.ValueString(),
	}
	// The API takes expiry as unix seconds; omitted (zero) lets the server
	// apply its default, which is the maximum lifetime it allows.
	if !data.ExpiresAt.IsNull() && !data.ExpiresAt.IsUnknown() {
		expiresAt, diags := data.ExpiresAt.ValueRFC3339Time()
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		createReq.ExpiresAt = expiresAt.Unix()
	}

	key, err := r.client.CreateServiceAccountAPIKey(ctx, data.ServiceAccountName.ValueString(), createReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Creating Service Account API Key",
			fmt.Sprintf("Could not create API key for service account %q: %s", data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}

	// The create response is the only time the raw key value is returned.
	data.Key = types.StringValue(key.Key)
	mapAPIKeyToState(key, &data)

	// State is saved before the expiry check below so that a key the server
	// issued is tracked even when that check fails the apply. Returning early
	// without state would leave the key alive but invisible to Terraform.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The server caps API key lifetime and silently shortens a longer expiry
	// instead of rejecting it. Unreported, the mismatch surfaces as
	// Terraform's generic "inconsistent result after apply", which tells the
	// user to report a provider bug for what is really server-side policy.
	// Comparing requested against issued, rather than testing against a
	// hardcoded bound, keeps this correct if the server's cap ever changes.
	if createReq.ExpiresAt != 0 && key.ExpiresAt != float64(createReq.ExpiresAt) {
		resp.Diagnostics.AddAttributeError(
			path.Root("expires_at"),
			"API Key Expiry Not Honoured By Server",
			fmt.Sprintf(
				"Requested an expiry of %s, but Kosli issued the key with %s. Kosli caps the "+
					"lifetime of every API key, currently at 365 days from creation, and shortens a "+
					"longer expiry rather than rejecting it. Set expires_at within that window.\n\n"+
					"The key was created and saved to state rather than orphaned, but Terraform has "+
					"marked it tainted: the next apply revokes and recreates it. Correct expires_at "+
					"before re-applying, or each apply will mint another key that is shortened again.",
				unixToTime(float64(createReq.ExpiresAt)).Format(time.RFC3339),
				unixToTime(key.ExpiresAt).Format(time.RFC3339),
			),
		)
	}
}

// Read refreshes the Terraform state with the latest data.
func (r *serviceAccountAPIKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var data serviceAccountAPIKeyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	key, err := r.client.GetServiceAccountAPIKey(ctx, data.ServiceAccountName.ValueString(), data.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// Key was revoked outside Terraform; remove from state so Terraform
			// can plan a recreation on the next apply.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Service Account API Key",
			fmt.Sprintf("Could not read API key %q for service account %q: %s", data.ID.ValueString(), data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}

	// The raw key is only returned at creation, never by the get endpoint,
	// so data.Key is intentionally left untouched (preserved from prior state).
	mapAPIKeyToState(key, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update is required by the resource interface but is effectively a no-op:
// every configurable attribute forces replacement, so Update is never invoked
// in practice. It carries the plan through to state defensively.
func (r *serviceAccountAPIKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var plan serviceAccountAPIKeyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state serviceAccountAPIKeyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve computed values that are only known from prior state.
	plan.ID = state.ID
	plan.Key = state.Key
	plan.CreatedAt = state.CreatedAt
	plan.LastUsedAt = state.LastUsedAt

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete revokes the API key.
func (r *serviceAccountAPIKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data serviceAccountAPIKeyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.RevokeServiceAccountAPIKey(ctx, data.ServiceAccountName.ValueString(), data.ID.ValueString()); err != nil {
		// Already revoked (e.g. out-of-band); deletion is idempotent.
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error Revoking Service Account API Key",
			fmt.Sprintf("Could not revoke API key %q for service account %q: %s", data.ID.ValueString(), data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}
}

// ImportState imports an existing API key using the composite ID
// "service_account_name/key_id". The raw key value cannot be recovered.
func (r *serviceAccountAPIKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	imported, ok := importStateFromIDOrIdentity(ctx, req.ID, req.Identity, &resp.Diagnostics,
		func(id string, diags *diag.Diagnostics) (map[string]string, bool) {
			parts := strings.SplitN(id, "/", 2)
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				diags.AddError(
					"Invalid Import ID",
					fmt.Sprintf("Expected import ID in the format \"service_account_name/key_id\", got: %q", id),
				)
				return nil, false
			}
			return map[string]string{"service_account_name": parts[0], "id": parts[1]}, true
		}, "service_account_name", "id")
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_account_name"), imported["service_account_name"])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), imported["id"])...)
}

// mapAPIKeyToState maps the non-secret fields of an API response into the model.
// It never sets the Key field, which is only available at creation time.
func mapAPIKeyToState(key *client.ServiceAccountAPIKey, data *serviceAccountAPIKeyResourceModel) {
	data.ID = types.StringValue(key.ID)
	// description is a required argument (min 1 char), so it is always present.
	data.Description = types.StringValue(key.Description)
	// Rendered canonically as RFC3339 UTC; timetypes' semantic equality keeps
	// an offset-formatted configured value (e.g. +01:00) from drifting.
	data.ExpiresAt = timestampToRFC3339State(key.ExpiresAt)
	data.CreatedAt = timestampToState(key.CreatedAt)
	data.LastUsedAt = timestampToState(key.LastUsedAt)
}
