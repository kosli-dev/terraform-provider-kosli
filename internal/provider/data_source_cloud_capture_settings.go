package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ datasource.DataSource = &cloudCaptureSettingsDataSource{}

// NewCloudCaptureSettingsDataSource creates a new Cloud Capture settings data source.
func NewCloudCaptureSettingsDataSource() datasource.DataSource {
	return &cloudCaptureSettingsDataSource{}
}

// cloudCaptureSettingsDataSource defines the data source implementation.
type cloudCaptureSettingsDataSource struct {
	client *client.Client
}

// cloudCaptureSettingsDataSourceModel describes the data source data model.
type cloudCaptureSettingsDataSourceModel struct {
	Organization            types.String `tfsdk:"organization"`
	Enabled                 types.Bool   `tfsdk:"enabled"`
	Status                  types.String `tfsdk:"status"`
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

// Metadata returns the data source type name.
func (d *cloudCaptureSettingsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_capture_settings"
}

// Schema defines the schema for the data source.
func (d *cloudCaptureSettingsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Fetches the organization's Cloud Capture settings, with the values the access role in each of your cloud " +
			"accounts needs: `external_id` and `trusted_principal_arn` for the trust policy of an AWS IAM role, `azure_client_id` for " +
			"Azure and `gcp_role_arn` for Google Cloud. Use it where Cloud Capture is enabled outside this configuration; " +
			"the `kosli_cloud_capture_settings` resource exports the same values." + cloudCaptureBetaNote,

		Attributes: map[string]schema.Attribute{
			"organization": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Name of the Kosli organization the settings belong to: the one the provider is configured for.",
			},
			"enabled": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether Cloud Capture scans the organization's registered accounts.",
			},
			"status": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "`enabled`, `disabled`, or `never_enabled` when the organization has never turned Cloud Capture on. " +
					"There is no `external_id` until it has.",
			},
			"default_regions": schema.MapAttribute{
				ElementType:         cloudCaptureRegionsType,
				Computed:            true,
				MarkdownDescription: "The regions Cloud Capture scans for a registered account that lists none, by cloud provider.",
			},
			"scan_interval_minutes": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Minutes between scans of the registered accounts.",
			},
			"skip_tags": schema.MapAttribute{
				ElementType:         cloudCaptureTagsType,
				Computed:            true,
				MarkdownDescription: "Tags that mark a resource Cloud Capture must not capture, by cloud provider.",
			},
			"opt_in_tags": schema.MapAttribute{
				ElementType:         cloudCaptureTagsType,
				Computed:            true,
				MarkdownDescription: "Tags that opt a resource in to the services captured only when asked for (S3 buckets on AWS), by cloud provider.",
			},
			"dry_run": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether every scan of the organization is a dry run, which records no snapshots and creates no environments.",
			},
			"environment_name_template": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "The template Cloud Capture names each environment it reports into from. Null while the organization " +
					"uses the default, `{account_id}-{region}-{service}-{resource}`.",
			},
			"external_id": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "What the organization's AWS roles must require as the `sts:ExternalId` in their trust policy. " +
					"Null until Cloud Capture is first enabled.",
			},
			"trusted_principal_arn": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "What the organization's AWS roles must name as the principal in their trust policy: " +
					"the root of the Kosli AWS account that serves this Kosli instance.",
			},
			"azure_client_id": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "The application (client) ID of the Kosli application an Azure customer consents into their tenant. " +
					"Null where the Kosli instance has none.",
			},
			"gcp_role_arn": schema.StringAttribute{
				Computed: true,
				MarkdownDescription: "The IAM role in Kosli's AWS account that exists for this organization alone, which the Workload " +
					"Identity Pool in each of its Google Cloud projects must admit by name. Null until Kosli mints it.",
			},
		},
	}
}

// Configure adds the provider configured client to the data source.
func (d *cloudCaptureSettingsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.client = c
}

// Read refreshes the Terraform state with the latest data.
func (d *cloudCaptureSettingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	ctx = dataSourceOperation(ctx, d)

	config, err := d.client.GetCloudCaptureConfig(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Cloud Capture Settings",
			fmt.Sprintf("Could not read the Cloud Capture settings of organization %q: %s", d.client.Organization(), err.Error()),
		)
		return
	}

	var data cloudCaptureSettingsDataSourceModel
	resp.Diagnostics.Append(mapCloudCaptureSettingsToDataSourceModel(ctx, d.client.Organization(), &config.Settings, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// mapCloudCaptureSettingsToDataSourceModel writes an API response into the
// data source model. The per-cloud maps are empty rather than null when
// nothing is set, so expressions over them need no null check.
func mapCloudCaptureSettingsToDataSourceModel(ctx context.Context, organization string, settings *client.CloudCaptureSettings, data *cloudCaptureSettingsDataSourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	data.Organization = types.StringValue(organization)
	data.Enabled = types.BoolValue(settings.Enabled)
	data.Status = types.StringValue(settings.Status)
	data.ScanIntervalMinutes = types.Int64Value(int64(settings.ScanIntervalMinutes))
	data.DryRun = types.BoolValue(settings.DryRun)

	data.DefaultRegions, d = cloudCaptureRegionsToMap(ctx, settings.DefaultRegions)
	diags.Append(d...)
	if data.DefaultRegions.IsNull() {
		data.DefaultRegions = types.MapValueMust(cloudCaptureRegionsType, map[string]attr.Value{})
	}
	data.SkipTags, d = cloudCaptureTagsToMap(settings.SkipTags)
	diags.Append(d...)
	if data.SkipTags.IsNull() {
		data.SkipTags = types.MapValueMust(cloudCaptureTagsType, map[string]attr.Value{})
	}
	data.OptInTags, d = cloudCaptureTagsToMap(settings.OptInTags)
	diags.Append(d...)
	if data.OptInTags.IsNull() {
		data.OptInTags = types.MapValueMust(cloudCaptureTagsType, map[string]attr.Value{})
	}

	data.EnvironmentNameTemplate = stringPointerToState(settings.EnvironmentNameTemplate)
	data.ExternalID = stringPointerToState(settings.ExternalID)
	data.TrustedPrincipalARN = stringPointerToState(settings.TrustedPrincipalARN)
	data.AzureClientID = stringPointerToState(settings.AzureClientID)
	data.GCPRoleARN = stringPointerToState(settings.GCPRoleARN)

	return diags
}
