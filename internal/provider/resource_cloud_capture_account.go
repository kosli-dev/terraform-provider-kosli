package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &cloudCaptureAccountResource{}
var _ resource.ResourceWithIdentity = &cloudCaptureAccountResource{}
var _ resource.ResourceWithImportState = &cloudCaptureAccountResource{}
var _ resource.ResourceWithValidateConfig = &cloudCaptureAccountResource{}

// cloudCaptureCredentials names, for each cloud provider, the attributes that
// get Cloud Capture into its accounts. The API requires each on that cloud's
// accounts and refuses it on the others'.
var cloudCaptureCredentials = map[string][]string{
	client.CloudProviderAWS:   {"role_arn"},
	client.CloudProviderAzure: {"tenant_id"},
	client.CloudProviderGCP:   {"workload_identity_provider", "service_account"},
}

// NewCloudCaptureAccountResource creates a new Cloud Capture account resource.
func NewCloudCaptureAccountResource() resource.Resource {
	return &cloudCaptureAccountResource{}
}

// cloudCaptureAccountResource defines the resource implementation.
type cloudCaptureAccountResource struct {
	client *client.Client
}

// cloudCaptureAccountResourceModel describes the resource data model.
type cloudCaptureAccountResourceModel struct {
	CloudProvider            types.String `tfsdk:"cloud_provider"`
	CloudAccountID           types.String `tfsdk:"cloud_account_id"`
	AccountName              types.String `tfsdk:"account_name"`
	RoleARN                  types.String `tfsdk:"role_arn"`
	TenantID                 types.String `tfsdk:"tenant_id"`
	WorkloadIdentityProvider types.String `tfsdk:"workload_identity_provider"`
	ServiceAccount           types.String `tfsdk:"service_account"`
	Regions                  types.Set    `tfsdk:"regions"`
	Services                 types.Set    `tfsdk:"services"`
	DryRun                   types.Bool   `tfsdk:"dry_run"`
}

// credential returns the value of the named credential attribute.
func (m *cloudCaptureAccountResourceModel) credential(name string) types.String {
	switch name {
	case "role_arn":
		return m.RoleARN
	case "tenant_id":
		return m.TenantID
	case "workload_identity_provider":
		return m.WorkloadIdentityProvider
	default:
		return m.ServiceAccount
	}
}

// Metadata returns the resource type name.
func (r *cloudCaptureAccountResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloud_capture_account"
}

// IdentitySchema defines the resource identity: the cloud provider and the
// account's ID with it, the same values the resource is imported by.
func (r *cloudCaptureAccountResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "cloud_provider", Description: "The cloud the account is in: `aws`, `azure` or `gcp`."},
		identityAttribute{Name: "cloud_account_id", Description: "The account's ID with its cloud provider: the AWS account ID, the Azure subscription ID or the Google Cloud project ID."},
	)
}

// Schema defines the schema for the resource.
func (r *cloudCaptureAccountResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Registers a cloud account for Cloud Capture to scan: an AWS account, an Azure subscription or a Google Cloud project. " +
			"Cloud Capture picks the account up on its next scan and snapshots the services listed.\n\n" +
			"~> **Note:** Accounts can only be registered while Cloud Capture is enabled, so create this resource after " +
			"`kosli_cloud_capture_settings`. Referencing that resource's `external_id` in the account's access role orders them; " +
			"otherwise add `depends_on`. Requires a service account with **Admin** permissions." + cloudCaptureBetaNote,

		Attributes: map[string]schema.Attribute{
			"cloud_provider": schema.StringAttribute{
				MarkdownDescription: "The cloud the account is in: `aws`, `azure` or `gcp`. Changing this will force recreation of the resource.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(cloudProviders...),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"cloud_account_id": schema.StringAttribute{
				MarkdownDescription: "The account's ID with its cloud provider: the 12-digit AWS account ID, the Azure subscription ID " +
					"(a lowercase GUID) or the Google Cloud project ID. Changing this will force recreation of the resource.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"account_name": schema.StringAttribute{
				MarkdownDescription: "What you call the account, such as `staging` or `prod-us`, for the `{account_name}` and `{account}` " +
					"placeholders of the environment name template. Starts with a letter or digit and holds only letters, digits, `.`, `_` and `-`.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"role_arn": schema.StringAttribute{
				MarkdownDescription: "The ARN of the IAM role Cloud Capture assumes to scan an AWS account. It must be a role in the account " +
					"`cloud_account_id` names. Required for `aws`, and not allowed for the other providers.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "The Entra tenant Cloud Capture gets a token from to scan an Azure subscription, as a lowercase GUID. " +
					"Required for `azure`, and not allowed for the other providers.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"workload_identity_provider": schema.StringAttribute{
				MarkdownDescription: "The Workload Identity Pool provider Cloud Capture exchanges its AWS identity through to scan a Google Cloud " +
					"project, as its full resource name: `projects/<number>/locations/global/workloadIdentityPools/<pool>/providers/<provider>`. " +
					"Required for `gcp`, and not allowed for the other providers.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"service_account": schema.StringAttribute{
				MarkdownDescription: "The email of the service account Cloud Capture impersonates to scan a Google Cloud project. It must be a " +
					"service account in the project `cloud_account_id` names. Required for `gcp`, and not allowed for the other providers.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"regions": schema.SetAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The regions Cloud Capture scans in the account. Leave it out to scan the organization's default regions " +
					"(`default_regions` of `kosli_cloud_capture_settings`). Not allowed for `azure`, which is scanned without regions.",
				Optional: true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
			},
			"services": schema.SetAttribute{
				ElementType: types.StringType,
				MarkdownDescription: "The services Cloud Capture snapshots in the account: `ecs`, `lambda` and `s3` on AWS, `apps` on Azure, " +
					"`cloud-run` and `gke` on Google Cloud.",
				Required: true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
			},
			"dry_run": schema.BoolAttribute{
				MarkdownDescription: "Whether scans of this account are dry runs: searched and counted, nothing recorded. An account is a " +
					"dry run while this or the organization's `dry_run` is on. Defaults to `false`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
		},
	}
}

// ValidateConfig checks that the account carries its own cloud's credentials
// and none of another's, which the API would otherwise refuse on apply.
func (r *cloudCaptureAccountResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data cloudCaptureAccountResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	provider := data.CloudProvider.ValueString()
	own, known := cloudCaptureCredentials[provider]
	if data.CloudProvider.IsUnknown() || !known {
		return
	}

	required := make(map[string]bool, len(own))
	for _, name := range own {
		required[name] = true
		if data.credential(name).IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing Cloud Account Credential",
				fmt.Sprintf("An account with cloud_provider %q needs `%s`.", provider, name))
		}
	}

	others := []string{}
	for _, names := range cloudCaptureCredentials {
		for _, name := range names {
			if !required[name] {
				others = append(others, name)
			}
		}
	}
	sort.Strings(others)
	for _, name := range others {
		if !data.credential(name).IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unexpected Cloud Account Credential",
				fmt.Sprintf("An account with cloud_provider %q has no `%s`; it takes `%s`.", provider, name, strings.Join(own, "` and `")))
		}
	}

	if provider == client.CloudProviderAzure && !data.Regions.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("regions"), "Unexpected Regions",
			"Cloud Capture scans an Azure subscription without regions; leave `regions` out.")
	}
}

// Configure adds the provider configured client to the resource.
func (r *cloudCaptureAccountResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *cloudCaptureAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "cloud_provider", "cloud_account_id")
	}()
	var data cloudCaptureAccountResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API registers and replaces with the same PUT, so creating an
	// account takes over a registration made elsewhere. A failed lookup is
	// not fatal: the PUT below reports any real problem.
	if _, err := r.client.GetCloudAccount(ctx, data.CloudProvider.ValueString(), data.CloudAccountID.ValueString()); err == nil {
		resp.Diagnostics.AddWarning(
			"Existing Cloud Account Registration Replaced",
			fmt.Sprintf("The %s account %q was already registered for Cloud Capture. Its registration has been replaced by this "+
				"resource's. To adopt an existing registration without replacing it, use `terraform import` instead.",
				data.CloudProvider.ValueString(), data.CloudAccountID.ValueString()),
		)
	}

	resp.Diagnostics.Append(r.set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *cloudCaptureAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "cloud_provider", "cloud_account_id")
	}()
	var data cloudCaptureAccountResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	account, err := r.client.GetCloudAccount(ctx, data.CloudProvider.ValueString(), data.CloudAccountID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Cloud Capture Account",
			fmt.Sprintf("Could not read %s account %q: %s", data.CloudProvider.ValueString(), data.CloudAccountID.ValueString(), err.Error()),
		)
		return
	}

	resp.Diagnostics.Append(mapCloudAccountToModel(ctx, account, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *cloudCaptureAccountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx = resourceOperation(ctx, r, opUpdate)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "cloud_provider", "cloud_account_id")
	}()
	var data cloudCaptureAccountResourceModel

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

// Delete deletes the resource and removes the Terraform state on success.
func (r *cloudCaptureAccountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data cloudCaptureAccountResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteCloudAccount(ctx, data.CloudProvider.ValueString(), data.CloudAccountID.ValueString()); err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error Removing Cloud Capture Account",
			fmt.Sprintf("Could not remove %s account %q: %s", data.CloudProvider.ValueString(), data.CloudAccountID.ValueString(), err.Error()),
		)
	}
}

// ImportState imports a registered account by `cloud_provider/cloud_account_id`,
// or by its identity.
func (r *cloudCaptureAccountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	imported, ok := importStateFromIDOrIdentity(ctx, req.ID, req.Identity, &resp.Diagnostics,
		func(id string, diags *diag.Diagnostics) (map[string]string, bool) {
			parts := strings.SplitN(id, "/", 2)
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				diags.AddError(
					"Invalid Import ID",
					fmt.Sprintf("Expected import ID in format 'cloud_provider/cloud_account_id', for example 'aws/123456789012', got: %q", id),
				)
				return nil, false
			}
			return map[string]string{"cloud_provider": parts[0], "cloud_account_id": parts[1]}, true
		}, "cloud_provider", "cloud_account_id")
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cloud_provider"), imported["cloud_provider"])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cloud_account_id"), imported["cloud_account_id"])...)
}

// set PUTs the model's registration and writes the stored one back into it.
func (r *cloudCaptureAccountResource) set(ctx context.Context, data *cloudCaptureAccountResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	accountReq := &client.CloudAccountRequest{
		AccountName:              data.AccountName.ValueString(),
		RoleARN:                  data.RoleARN.ValueString(),
		TenantID:                 data.TenantID.ValueString(),
		WorkloadIdentityProvider: data.WorkloadIdentityProvider.ValueString(),
		ServiceAccount:           data.ServiceAccount.ValueString(),
		Regions:                  []string{},
		Services:                 []string{},
		DryRun:                   data.DryRun.ValueBool(),
	}
	diags.Append(stringSetElements(ctx, data.Regions, &accountReq.Regions)...)
	diags.Append(stringSetElements(ctx, data.Services, &accountReq.Services)...)
	if diags.HasError() {
		return diags
	}
	sort.Strings(accountReq.Regions)
	sort.Strings(accountReq.Services)

	provider, accountID := data.CloudProvider.ValueString(), data.CloudAccountID.ValueString()
	account, err := r.client.SetCloudAccount(ctx, provider, accountID, accountReq)
	if err != nil {
		detail := fmt.Sprintf("Could not register %s account %q: %s", provider, accountID, err.Error())
		if client.IsConflict(err) {
			detail += "\n\nAccounts can only be registered while Cloud Capture is enabled. Enable it with a " +
				"`kosli_cloud_capture_settings` resource, and make this resource depend on it."
		}
		diags.AddError("Error Registering Cloud Capture Account", detail)
		return diags
	}

	diags.Append(mapCloudAccountToModel(ctx, account, data)...)
	return diags
}

// mapCloudAccountToModel writes an API response into the resource model. data
// holds the plan on create and update and the prior state on read, so a value
// the API stored trimmed keeps its configured spelling. The provider and
// account ID are what the account was looked up by, and are left as they are.
func mapCloudAccountToModel(ctx context.Context, account *client.CloudAccount, data *cloudCaptureAccountResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	data.AccountName = apiTextToState(data.AccountName, account.AccountName)
	data.RoleARN = apiTextToState(data.RoleARN, account.RoleARN)
	data.TenantID = apiTextToState(data.TenantID, account.TenantID)
	data.WorkloadIdentityProvider = apiTextToState(data.WorkloadIdentityProvider, account.WorkloadIdentityProvider)
	data.ServiceAccount = apiTextToState(data.ServiceAccount, account.ServiceAccount)

	data.Regions, d = stringSetOrNull(ctx, account.Regions)
	diags.Append(d...)
	data.Services, d = stringSetOrEmpty(ctx, account.Services)
	diags.Append(d...)
	data.DryRun = types.BoolValue(account.DryRun)

	return diags
}
