package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// controlIdentifierRegexp mirrors the standard Kosli naming rule: must start
// with a letter or number and contain only letters, numbers, periods,
// hyphens, underscores, and tildes.
var controlIdentifierRegexp = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._~-]*$`)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &controlResource{}
var _ resource.ResourceWithImportState = &controlResource{}
var _ resource.ResourceWithIdentity = &controlResource{}

// NewControlResource creates a new control resource.
func NewControlResource() resource.Resource {
	return &controlResource{}
}

// controlResource defines the resource implementation.
type controlResource struct {
	client *client.Client
}

// controlResourceModel describes the resource data model.
type controlResourceModel struct {
	Identifier          types.String `tfsdk:"identifier"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	Links               types.Map    `tfsdk:"links"`
	Version             types.Int64  `tfsdk:"version"`
	CreatedAt           types.String `tfsdk:"created_at"`
	CreatedBy           types.String `tfsdk:"created_by"`
	Tags                types.Map    `tfsdk:"tags"`
	PoliciesReferencing types.List   `tfsdk:"policies_referencing"`
}

// controlResourceIdentityModel describes the resource identity data model.
type controlResourceIdentityModel struct {
	Identifier types.String `tfsdk:"identifier"`
}

// Metadata returns the resource type name.
func (r *controlResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_control"
	// A change of letter case in identifier is an update in place, so the identity can change.
	resp.ResourceBehavior.MutableIdentity = true
}

// IdentitySchema defines the resource identity: controls are uniquely
// identified within an organization by their identifier.
func (r *controlResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"identifier": identityschema.StringAttribute{
				RequiredForImport: true,
				Description:       "Unique identifier of the control within the organization (e.g. SDLC-001).",
			},
		},
	}
}

// Schema defines the schema for the resource.
func (r *controlResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Kosli control. Controls are org-level definitions of SDLC requirements (for example `SDLC-001` \"Binary provenance\") whose compliance is evaluated from attestations and enforced through environment policies.\n\n" +
			"-> Deleting this resource **archives** the control in Kosli rather than hard-deleting it. Creating a new control with the identifier of an archived control fails with a conflict; unarchive the control in Kosli and import it instead.",

		Attributes: map[string]schema.Attribute{
			"identifier": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the control within the organization (e.g. `SDLC-001`). Must start with a letter or number and contain only letters, numbers, periods (`.`), hyphens (`-`), underscores (`_`), and tildes (`~`). Kosli compares identifiers without regard to case. Changing this to a different control will force recreation of the resource.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
						},
						"A change of case only addresses the same control.",
						"A change of case only addresses the same control.",
					),
				},
				Validators: []validator.String{
					// The regexp requires a leading character, so it also
					// rejects the empty string — no separate length validator.
					stringvalidator.RegexMatches(controlIdentifierRegexp, "must start with a letter or number and contain only letters, numbers, periods, hyphens, underscores, and tildes"),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Human-readable display name of the control (e.g. `Binary provenance`). Can be changed without recreating the control.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description of the control.",
				Optional:            true,
			},
			"links": schema.MapAttribute{
				MarkdownDescription: "Named links related to the control (e.g. documentation or runbook URLs), as a map of link name to URL.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"version": schema.Int64Attribute{
				MarkdownDescription: "Version number of the control, assigned by the server and incremented on every update.",
				Computed:            true,
			},
			// created_at and created_by deliberately omit UseStateForUnknown():
			// every update stores a new version and the API returns that
			// version's values, so pinning the state value in the plan fails
			// the apply with "Provider produced inconsistent result".
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC3339 UTC timestamp of when the current version of the control was created. Changes on every update.",
				Computed:            true,
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Identifier of the user who created the current version of the control. Set again on every update, so it is the author of the latest change, not of the control.",
				Computed:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key-value pairs to tag the control.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
			},
			// policies_referencing deliberately omits UseStateForUnknown():
			// it can change out-of-band (a policy attaching to the control),
			// and pinning the stale state value in the plan would fail the
			// apply with "Provider produced inconsistent result".
			"policies_referencing": schema.ListAttribute{
				MarkdownDescription: "Names of the environment policies that reference this control.",
				Computed:            true,
				ElementType:         types.StringType,
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *controlResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *controlResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	var data controlResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	links := linksFromState(ctx, data.Links, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := &client.CreateControlRequest{
		Identifier:  data.Identifier.ValueString(),
		Name:        data.Name.ValueString(),
		Description: data.Description.ValueString(),
		Links:       links,
	}

	// The POST endpoint returns the full created control.
	control, err := r.client.CreateControl(ctx, createReq)
	if err != nil {
		detail := fmt.Sprintf("Could not create control %q: %s", data.Identifier.ValueString(), err.Error())
		if client.IsConflict(err) {
			detail += " A control with this identifier already exists — possibly archived. Unarchive it in Kosli and use `terraform import` instead."
		}
		resp.Diagnostics.AddError("Error Creating Control", detail)
		return
	}

	// Apply tags via the dedicated PATCH endpoint (no prior tags on a new
	// control), then re-read so state reflects them.
	applyTags(ctx, r.client, data.Identifier.ValueString(), "control", types.MapNull(types.StringType), data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.Tags.IsNull() && !data.Tags.IsUnknown() && len(data.Tags.Elements()) > 0 {
		control, err = r.client.GetControl(ctx, data.Identifier.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Reading Control After Create",
				fmt.Sprintf("Could not read control %q after create: %s", data.Identifier.ValueString(), err.Error()),
			)
			return
		}
	}

	planned := data
	mapControlToState(ctx, control, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	keepPlannedControlValues(planned, &data)
	storeControlAPIValues(ctx, resp.Private, control, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	setControlIdentity(ctx, data.Identifier.ValueString(), resp.Identity, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *controlResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	var data controlResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	control, err := r.client.GetControl(ctx, data.Identifier.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// Control was deleted outside Terraform; remove from state so
			// Terraform can plan a recreation on the next apply.
			resp.State.RemoveResource(ctx)
			return
		}
		detail := fmt.Sprintf("Could not read control %q: %s", data.Identifier.ValueString(), err.Error())
		resp.Diagnostics.AddError("Error Reading Control", detail)
		return
	}

	// Archiving is this resource's delete mechanism, but archived controls are
	// still returned by the API with 200. Treat an out-of-band archive as a
	// deletion so drift is detected and a recreation is planned.
	if control.Archived {
		resp.State.RemoveResource(ctx)
		return
	}

	prior := data
	seen := loadControlAPIValues(ctx, req.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	mapControlToState(ctx, control, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	keepConfiguredControlValues(ctx, control, seen, prior, &data, &resp.Diagnostics)
	storeControlAPIValues(ctx, resp.Private, control, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	setControlIdentity(ctx, data.Identifier.ValueString(), resp.Identity, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *controlResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	var data controlResourceModel
	var oldData controlResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read prior state to compute the tag diff
	resp.Diagnostics.Append(req.State.Get(ctx, &oldData)...)
	if resp.Diagnostics.HasError() {
		return
	}

	links := linksFromState(ctx, data.Links, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// PUT replaces the mutable fields wholesale: an unset description or links
	// is sent as its empty value, which clears the field server-side. The
	// empty links map must be non-nil — a nil map marshals to JSON null
	// instead of {}.
	if links == nil {
		links = map[string]string{}
	}

	updateReq := &client.UpdateControlRequest{
		Name:        data.Name.ValueString(),
		Description: data.Description.ValueString(),
		Links:       links,
	}

	control, err := r.client.UpdateControl(ctx, data.Identifier.ValueString(), updateReq)
	if err != nil {
		detail := fmt.Sprintf("Could not update control %q: %s", data.Identifier.ValueString(), err.Error())
		resp.Diagnostics.AddError("Error Updating Control", detail)
		return
	}

	// Apply the tag diff via the dedicated PATCH endpoint, then re-read so
	// state reflects it (the PUT response predates the tag change).
	applyTags(ctx, r.client, data.Identifier.ValueString(), "control", oldData.Tags, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.Tags.IsUnknown() && !data.Tags.Equal(oldData.Tags) {
		control, err = r.client.GetControl(ctx, data.Identifier.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Reading Control After Update",
				fmt.Sprintf("Could not read control %q after update: %s", data.Identifier.ValueString(), err.Error()),
			)
			return
		}
	}

	planned := data
	mapControlToState(ctx, control, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	keepPlannedControlValues(planned, &data)
	storeControlAPIValues(ctx, resp.Private, control, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	setControlIdentity(ctx, data.Identifier.ValueString(), resp.Identity, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete archives the control and removes the Terraform state on success.
// The API has no hard delete; archiving is the delete mechanism.
func (r *controlResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data controlResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.ArchiveControl(ctx, data.Identifier.ValueString()); err != nil {
		// Already gone (e.g. out-of-band); deletion is idempotent.
		if client.IsNotFound(err) {
			return
		}
		detail := fmt.Sprintf("Could not archive control %q: %s", data.Identifier.ValueString(), err.Error())
		resp.Diagnostics.AddError("Error Deleting Control", detail)
		return
	}
}

// ImportState imports an existing resource into Terraform state by identifier,
// either from the import ID (`terraform import` / `import { id = ... }`) or
// from the resource identity (`import { identity = { identifier = ... } }`,
// as generated by `terraform query -generate-config-out`).
func (r *controlResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("identifier"), path.Root("identifier"), req, resp)
}

// setControlIdentity writes the control resource identity. identity is nil
// when the running Terraform version does not support resource identity
// (< 1.12); in that case there is nothing to set.
func setControlIdentity(ctx context.Context, identifier string, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics) {
	if identity == nil {
		return
	}
	diags.Append(identity.Set(ctx, controlResourceIdentityModel{
		Identifier: types.StringValue(identifier),
	})...)
}

// linksFromState converts the links map attribute to the API representation.
// A null or unknown attribute yields a nil map.
func linksFromState(ctx context.Context, links types.Map, diags *diag.Diagnostics) map[string]string {
	if links.IsNull() || links.IsUnknown() {
		return nil
	}
	var result map[string]string
	diags.Append(links.ElementsAs(ctx, &result, false)...)
	return result
}

// controlAPIValuesKey is the private state key under which the resource keeps
// the name, description and links exactly as Kosli last returned them.
const controlAPIValuesKey = "api_values"

// controlAPIValues are the attributes Kosli normalizes before storing them: it
// trims whitespace from name and description and normalizes them to Unicode
// NFC, and it parses every link URL and writes it back in a canonical form
// (lowercase host, no trailing slash, and more). State keeps the configured
// spelling, so the post-apply consistency check passes and the next plan is
// empty. This record of what Kosli answered is what lets Read tell that
// spelling apart from a change made outside Terraform, without the provider
// having to reproduce the API's normalization.
type controlAPIValues struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Links       map[string]string `json:"links"`
}

// privateStateReader and privateStateWriter are the parts of the framework's
// private state that the control resource uses.
type privateStateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateStateWriter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// loadControlAPIValues returns the values recorded by storeControlAPIValues.
// It returns nil when there is no record: after an import, or for state
// written by a provider version that did not keep one. An unreadable record
// counts as none, and Read then takes the API's values.
func loadControlAPIValues(ctx context.Context, private privateStateReader, diags *diag.Diagnostics) *controlAPIValues {
	raw, d := private.GetKey(ctx, controlAPIValuesKey)
	diags.Append(d...)
	if diags.HasError() || len(raw) == 0 {
		return nil
	}
	var values controlAPIValues
	if err := json.Unmarshal(raw, &values); err != nil {
		tflog.Warn(ctx, "Ignoring unreadable kosli_control private state record", map[string]any{"error": err.Error()})
		return nil
	}
	return &values
}

// storeControlAPIValues records the name, description and links of an API
// response in private state.
func storeControlAPIValues(ctx context.Context, private privateStateWriter, control *client.Control, diags *diag.Diagnostics) {
	raw, err := json.Marshal(controlAPIValues{
		Name:        control.Name,
		Description: control.Description,
		Links:       control.Links,
	})
	if err != nil {
		diags.AddError("Error Recording Control Values", fmt.Sprintf("Could not encode the values of control %q: %s", control.Identifier, err.Error()))
		return
	}
	diags.Append(private.SetKey(ctx, controlAPIValuesKey, raw)...)
}

// keepPlannedControlValues restores the planned name, description and links
// after a create or update. The API answers with its normalized form of what
// was just sent, and Terraform fails the apply with "Provider produced
// inconsistent result after apply" unless state holds the planned value.
func keepPlannedControlValues(planned controlResourceModel, data *controlResourceModel) {
	data.Name = planned.Name
	data.Description = planned.Description
	data.Links = planned.Links
}

// keepConfiguredControlValues keeps the prior state's spelling of every value
// the API returns unchanged since seen was recorded. A value that differs from
// seen was changed outside Terraform, and data keeps the API's value so the
// plan shows the difference. Links are compared one by one, so a link changed
// in Kosli shows up on its own. With no record (seen is nil), data is left as
// mapped from the API.
func keepConfiguredControlValues(ctx context.Context, control *client.Control, seen *controlAPIValues, prior controlResourceModel, data *controlResourceModel, diags *diag.Diagnostics) {
	if seen == nil {
		return
	}
	if control.Name == seen.Name && !prior.Name.IsNull() && !prior.Name.IsUnknown() {
		data.Name = prior.Name
	}
	if control.Description == seen.Description && !prior.Description.IsUnknown() {
		data.Description = prior.Description
	}

	priorLinks := linksFromState(ctx, prior.Links, diags)
	if diags.HasError() || len(priorLinks) == 0 || len(control.Links) == 0 {
		return
	}
	links := make(map[string]string, len(control.Links))
	for name, url := range control.Links {
		links[name] = url
		priorURL, configured := priorLinks[name]
		if seenURL, recorded := seen.Links[name]; configured && recorded && seenURL == url {
			links[name] = priorURL
		}
	}
	linksValue, d := types.MapValueFrom(ctx, types.StringType, links)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	data.Links = linksValue
}

// mapControlToState maps an API response into the resource model.
func mapControlToState(ctx context.Context, control *client.Control, data *controlResourceModel, diags *diag.Diagnostics) {
	// The API returns the identifier as first created and compares it
	// without regard to case, so a configured spelling that differs only in
	// case is kept.
	if data.Identifier.IsNull() || data.Identifier.IsUnknown() || !strings.EqualFold(data.Identifier.ValueString(), control.Identifier) {
		data.Identifier = types.StringValue(control.Identifier)
	}
	data.Name = apiTextToState(data.Name, control.Name)
	data.Description = apiTextToState(data.Description, control.Description)

	// Same normalization for links: empty from the API maps to null unless an
	// empty map was explicitly configured.
	switch {
	case len(control.Links) > 0:
		linksValue, d := types.MapValueFrom(ctx, types.StringType, control.Links)
		diags.Append(d...)
		if diags.HasError() {
			return
		}
		data.Links = linksValue
	case !data.Links.IsNull() && !data.Links.IsUnknown():
		emptyLinks, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
		diags.Append(d...)
		if diags.HasError() {
			return
		}
		data.Links = emptyLinks
	default:
		data.Links = types.MapNull(types.StringType)
	}

	data.Version = types.Int64Value(control.Version)
	data.CreatedAt = timestampToState(control.CreatedAt)
	data.CreatedBy = types.StringValue(control.CreatedBy)

	// Computed collections: normalize nil to empty so values are always known.
	tags := control.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	tagsValue, d := types.MapValueFrom(ctx, types.StringType, tags)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	data.Tags = tagsValue

	policies := control.PoliciesReferencing
	if policies == nil {
		policies = []string{}
	}
	policiesValue, d := types.ListValueFrom(ctx, types.StringType, policies)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	data.PoliciesReferencing = policiesValue
}
