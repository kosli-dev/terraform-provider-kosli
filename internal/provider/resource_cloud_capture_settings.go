package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &cloudCaptureSettingsResource{}
var _ resource.ResourceWithIdentity = &cloudCaptureSettingsResource{}
var _ resource.ResourceWithImportState = &cloudCaptureSettingsResource{}

// NewCloudCaptureSettingsResource creates a new Cloud Capture settings resource.
func NewCloudCaptureSettingsResource() resource.Resource {
	return &cloudCaptureSettingsResource{}
}

// cloudCaptureSettingsResource defines the resource implementation.
type cloudCaptureSettingsResource struct {
	client *client.Client
}

// cloudCaptureSettingsResourceModel describes the resource data model.
type cloudCaptureSettingsResourceModel struct {
	Organization            types.String `tfsdk:"organization"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	DefaultRegions          types.Map    `tfsdk:"default_regions"`
	ScanIntervalMinutes     types.Int64  `tfsdk:"scan_interval_minutes"`
	SkipTags                types.Map    `tfsdk:"skip_tags"`
	OptInTags               types.Map    `tfsdk:"opt_in_tags"`
	DryRun                  types.Bool   `tfsdk:"dry_run"`
	EnvironmentNameTemplate types.String `tfsdk:"environment_name_template"`
	ExternalID              types.String `tfsdk:"external_id"`
	TrustedPrincipalARN     types.String `tfsdk:"trusted_principal_arn"`
	AzureClientID           types.String `tfsdk:"azure_client_id"`
	GCPRoleARN              types.String `tfsdk:"gcp_role_arn"`
}

// Metadata returns the resource type name.
func (r *cloudCaptureSettingsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_capture_settings"
}

// IdentitySchema defines the resource identity: the organization, since it
// has one set of Cloud Capture settings.
func (r *cloudCaptureSettingsResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "organization", Description: "Name of the Kosli organization the settings belong to. Must be the organization the provider is configured for."},
	)
}

// cloudProviderKeys restricts the keys of a per-cloud map to the clouds Cloud
// Capture scans.
func cloudProviderKeys() validator.Map {
	return mapvalidator.KeysAre(stringvalidator.OneOf(cloudProviders...))
}

// Schema defines the schema for the resource.
func (r *cloudCaptureSettingsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Enables Cloud Capture for the organization and manages its settings. Cloud Capture snapshots the " +
			"cloud accounts registered with `kosli_cloud_capture_account` on a schedule, with no reporter to install.\n\n" +
			"The resource also exports the values the access role in each of your cloud accounts needs: " +
			"`external_id` and `trusted_principal_arn` for the trust policy of an AWS IAM role, `azure_client_id` for Azure " +
			"and `gcp_role_arn` for Google Cloud.\n\n" +
			"~> **Note:** An organization has one set of Cloud Capture settings. Creating this resource replaces settings " +
			"made elsewhere (for example in the Kosli UI); use `terraform import` to adopt them instead. Destroying it " +
			"disables Cloud Capture, which stops the scans and keeps the settings, the registered accounts and the " +
			"external ID. Requires a service account with **Admin** permissions." + cloudCaptureBetaNote,

		Attributes: map[string]schema.Attribute{
			"organization": schema.StringAttribute{
				MarkdownDescription: "Name of the Kosli organization the settings belong to: the one the provider is configured for.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether Cloud Capture scans the organization's registered accounts. Defaults to `true`. " +
					"Accounts can only be registered, and the other settings can only change, while this is `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"default_regions": schema.MapAttribute{
				ElementType: cloudCaptureRegionsType,
				MarkdownDescription: "The regions Cloud Capture scans for a registered account that lists none, by cloud provider " +
					"(`aws` or `gcp`; Azure is scanned without regions). For example `{ aws = [\"eu-west-1\"] }`.",
				Optional: true,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					cloudProviderKeys(),
					mapvalidator.ValueSetsAre(setvalidator.SizeAtLeast(1)),
				},
			},
			"scan_interval_minutes": schema.Int64Attribute{
				MarkdownDescription: fmt.Sprintf("Minutes between scans of the registered accounts, up to 1440 (a day). "+
					"Defaults to `%d`. A shorter interval has to be enabled for the organization by Kosli.",
					client.CloudCaptureDefaultScanIntervalMinutes),
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(client.CloudCaptureDefaultScanIntervalMinutes),
				Validators: []validator.Int64{
					int64validator.Between(1, 24*60),
				},
			},
			"skip_tags": schema.MapAttribute{
				ElementType: cloudCaptureTagsType,
				MarkdownDescription: "Tags that mark a resource Cloud Capture must not capture, by cloud provider (`aws`, `azure` or `gcp`). " +
					"A resource carrying any one of its provider's tags, key and value both matching, is skipped. " +
					"For example `{ aws = [{ key = \"kosli-capture\", value = \"false\" }] }`.",
				Optional: true,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					cloudProviderKeys(),
					mapvalidator.ValueSetsAre(setvalidator.SizeAtLeast(1)),
					cloudCaptureTagsValidator{},
				},
			},
			"opt_in_tags": schema.MapAttribute{
				ElementType: cloudCaptureTagsType,
				MarkdownDescription: "Tags that opt a resource in to the services captured only when asked for, by cloud provider. " +
					"Only `aws` is read: an S3 bucket is captured only when it carries one of these tags, key and value both matching, " +
					"and none of the skip tags. While none are set no bucket is captured. " +
					"For example `{ aws = [{ key = \"kosli-capture-s3\", value = \"true\" }] }`.",
				Optional: true,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					cloudProviderKeys(),
					mapvalidator.ValueSetsAre(setvalidator.SizeAtLeast(1)),
					cloudCaptureTagsValidator{},
				},
			},
			"dry_run": schema.BoolAttribute{
				MarkdownDescription: "Whether every scan of the organization is a dry run: it searches the registered accounts and reports " +
					"what it found, but records no snapshots and creates no environments. Defaults to `false`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"environment_name_template": schema.StringAttribute{
				MarkdownDescription: "What Cloud Capture names each environment it reports into: text with `{cloud}`, `{account_id}`, " +
					"`{account_name}`, `{account}`, `{region}`, `{service}` and `{resource}` placeholders, and `{tag:Key}` for the value of " +
					"the resource's tag `Key`. Leave it out for Cloud Capture's default, `{account_id}-{region}-{service}-{resource}`. " +
					"Changing it sends snapshots to newly named environments and leaves the history in the old ones.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"external_id": schema.StringAttribute{
				MarkdownDescription: "What the organization's AWS roles must require as the `sts:ExternalId` in their trust policy. " +
					"Kosli mints it when Cloud Capture is first enabled and never changes it; null until then.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"trusted_principal_arn": schema.StringAttribute{
				MarkdownDescription: "What the organization's AWS roles must name as the principal in their trust policy: " +
					"the root of the Kosli AWS account that serves this Kosli instance.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"azure_client_id": schema.StringAttribute{
				MarkdownDescription: "The application (client) ID of the Kosli application an Azure customer consents into their tenant. " +
					"Null where the Kosli instance has none.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
			"gcp_role_arn": schema.StringAttribute{
				MarkdownDescription: "The IAM role in Kosli's AWS account that exists for this organization alone, which the Workload " +
					"Identity Pool in each of its Google Cloud projects must admit by name. Null until Kosli mints it.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseNonNullStateForUnknown(),
				},
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *cloudCaptureSettingsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *cloudCaptureSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "organization") }()
	var data cloudCaptureSettingsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The settings are a per-organization singleton, so creating them takes
	// over whatever is already set. A failed lookup is not fatal: the PUT
	// below reports any real problem.
	existing, err := r.client.GetCloudCaptureConfig(ctx)
	if err == nil && existing.Settings.Enabled {
		resp.Diagnostics.AddWarning(
			"Existing Cloud Capture Settings Replaced",
			fmt.Sprintf("Cloud Capture was already enabled for organization %q. Its settings have been replaced by this "+
				"resource's. To adopt existing settings without replacing them, use `terraform import` instead.",
				r.client.Organization()),
		)
	}

	resp.Diagnostics.Append(r.set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *cloudCaptureSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "organization") }()
	var data cloudCaptureSettingsResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API reads the settings of the provider's organization whatever the
	// state names, so a state or an import ID for another one is refused
	// rather than answered with the wrong organization's settings.
	if organization := data.Organization.ValueString(); organization != "" && organization != r.client.Organization() {
		resp.Diagnostics.AddAttributeError(
			path.Root("organization"),
			"Cloud Capture Settings Of Another Organization",
			fmt.Sprintf("These Cloud Capture settings are those of organization %q, but the provider is configured for %q. "+
				"Import them by the name of the provider's organization.", organization, r.client.Organization()),
		)
		return
	}

	config, err := r.client.GetCloudCaptureConfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Cloud Capture Settings",
			fmt.Sprintf("Could not read the Cloud Capture settings of organization %q: %s", r.client.Organization(), err.Error()),
		)
		return
	}

	resp.Diagnostics.Append(mapCloudCaptureSettingsToModel(ctx, r.client.Organization(), &config.Settings, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *cloudCaptureSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() { syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "organization") }()
	var data cloudCaptureSettingsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(r.set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete disables Cloud Capture. The API has no way to delete the settings,
// and refuses a disable that changes any of them, so the stored ones are sent
// back with the flag off.
func (r *cloudCaptureSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)

	config, err := r.client.GetCloudCaptureConfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Disabling Cloud Capture",
			fmt.Sprintf("Could not read the Cloud Capture settings of organization %q: %s", r.client.Organization(), err.Error()),
		)
		return
	}
	if !config.Settings.Enabled {
		return
	}

	disable := config.Settings.Request()
	disable.Enabled = false
	if _, err := r.client.SetCloudCaptureSettings(ctx, disable); err != nil {
		resp.Diagnostics.AddError(
			"Error Disabling Cloud Capture",
			fmt.Sprintf("Could not disable Cloud Capture for organization %q: %s", r.client.Organization(), err.Error()),
		)
	}
}

// ImportState takes the organization's name as the import ID or identity. It
// makes no API call: Read refuses a name that is not the provider's organization.
func (r *cloudCaptureSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughWithIdentity(ctx, path.Root("organization"), path.Root("organization"), req, resp)
}

// set PUTs the model's settings and writes the stored ones back into it.
func (r *cloudCaptureSettingsResource) set(ctx context.Context, data *cloudCaptureSettingsResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	settingsReq, d := cloudCaptureSettingsRequestFromModel(ctx, data)
	diags.Append(d...)
	if diags.HasError() {
		return diags
	}

	settings, err := r.client.SetCloudCaptureSettings(ctx, settingsReq)
	if err != nil {
		detail := fmt.Sprintf("Could not set the Cloud Capture settings of organization %q: %s", r.client.Organization(), err.Error())
		if client.IsConflict(err) && !settingsReq.Enabled {
			detail += "\n\nKosli changes the other settings only while Cloud Capture is enabled. " +
				"Apply the other changes first, then set `enabled = false` on its own."
		}
		diags.AddError("Error Setting Cloud Capture Settings", detail)
		return diags
	}

	diags.Append(mapCloudCaptureSettingsToModel(ctx, r.client.Organization(), settings, data)...)
	return diags
}

// cloudCaptureSettingsRequestFromModel builds the API payload. Every setting
// is sent, since the API resets the ones left out.
func cloudCaptureSettingsRequestFromModel(ctx context.Context, data *cloudCaptureSettingsResourceModel) (*client.CloudCaptureSettingsRequest, diag.Diagnostics) {
	defaultRegions, diags := cloudCaptureRegionsFromMap(ctx, data.DefaultRegions)

	settingsReq := &client.CloudCaptureSettingsRequest{
		Enabled:             data.Enabled.ValueBool(),
		DefaultRegions:      defaultRegions,
		ScanIntervalMinutes: int(data.ScanIntervalMinutes.ValueInt64()),
		SkipTags:            cloudCaptureTagsFromMap(data.SkipTags),
		OptInTags:           cloudCaptureTagsFromMap(data.OptInTags),
		DryRun:              data.DryRun.ValueBool(),
	}
	if !data.EnvironmentNameTemplate.IsNull() && !data.EnvironmentNameTemplate.IsUnknown() {
		template := data.EnvironmentNameTemplate.ValueString()
		settingsReq.EnvironmentNameTemplate = &template
	}
	return settingsReq, diags
}

// mapCloudCaptureSettingsToModel writes an API response into the resource
// model. data holds the plan on create and update and the prior state on
// read, so a template the API stored trimmed keeps its configured spelling.
func mapCloudCaptureSettingsToModel(ctx context.Context, organization string, settings *client.CloudCaptureSettings, data *cloudCaptureSettingsResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	data.Organization = types.StringValue(organization)
	data.Enabled = types.BoolValue(settings.Enabled)
	data.ScanIntervalMinutes = types.Int64Value(int64(settings.ScanIntervalMinutes))
	data.DryRun = types.BoolValue(settings.DryRun)

	data.DefaultRegions, d = cloudCaptureRegionsToMap(ctx, settings.DefaultRegions)
	diags.Append(d...)
	data.SkipTags, d = cloudCaptureTagsToMap(settings.SkipTags)
	diags.Append(d...)
	data.OptInTags, d = cloudCaptureTagsToMap(settings.OptInTags)
	diags.Append(d...)

	template := ""
	if settings.EnvironmentNameTemplate != nil {
		template = *settings.EnvironmentNameTemplate
	}
	data.EnvironmentNameTemplate = apiTextToState(data.EnvironmentNameTemplate, template)

	data.ExternalID = stringPointerToState(settings.ExternalID)
	data.TrustedPrincipalARN = stringPointerToState(settings.TrustedPrincipalARN)
	data.AzureClientID = stringPointerToState(settings.AzureClientID)
	data.GCPRoleARN = stringPointerToState(settings.GCPRoleARN)

	return diags
}
