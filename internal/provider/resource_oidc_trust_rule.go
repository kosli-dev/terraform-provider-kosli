package provider

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// trustRuleSubjectClaim is the claim every trust rule must name: the one that
// says who the caller is.
const trustRuleSubjectClaim = "sub"

// trustRuleIssuerRegexp catches an issuer Kosli is sure to refuse. The rest of
// what Kosli asks of an issuer (a host named by a domain name, no credentials,
// query or fragment) is left to the API, so a change there needs no provider
// release.
var trustRuleIssuerRegexp = regexp.MustCompile(`^https://\S+$`)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &oidcTrustRuleResource{}
var _ resource.ResourceWithIdentity = &oidcTrustRuleResource{}
var _ resource.ResourceWithImportState = &oidcTrustRuleResource{}

// NewOIDCTrustRuleResource creates a new OIDC trust rule resource.
func NewOIDCTrustRuleResource() resource.Resource {
	return &oidcTrustRuleResource{}
}

// oidcTrustRuleResource defines the resource implementation.
type oidcTrustRuleResource struct {
	client *client.Client
}

// oidcTrustRuleResourceModel describes the resource data model.
type oidcTrustRuleResourceModel struct {
	ServiceAccountName types.String `tfsdk:"service_account_name"`
	Issuer             types.String `tfsdk:"issuer"`
	Claims             types.Map    `tfsdk:"claims"`
	MaxDurationSeconds types.Int64  `tfsdk:"max_duration_seconds"`
	ID                 types.String `tfsdk:"id"`
	CreatedBy          types.String `tfsdk:"created_by"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

// Metadata returns the resource type name.
func (r *oidcTrustRuleResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oidc_trust_rule"
}

// IdentitySchema defines the resource identity: `service_account_name` and
// `id`, the same values the resource is imported by. Read keeps both as they
// are in state, so the identity never changes.
func (r *oidcTrustRuleResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = stringIdentitySchema(
		identityAttribute{Name: "service_account_name", Description: "Name of the service account the trust rule is on."},
		identityAttribute{Name: "id", Description: "ID of the trust rule."},
	)
}

// Schema defines the schema for the resource.
func (r *oidcTrustRuleResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an OIDC trust rule on a Kosli service account. A trust rule lets a workload, such as a CI/CD pipeline, act as the service account without an API key: the workload presents the OIDC identity token its platform signs for it, and Kosli gives back a short-lived access token when the token comes from the rule's issuer and carries every claim the rule names.\n\n" +
			"~> **Note:** Trust rules are immutable. Changing any argument deletes the rule and creates a new one.\n\n" +
			"~> **Note:** Only an organization admin can manage trust rules, and Kosli refuses to create or delete one for a request made with an access token. Configure the provider with an admin's API key, not with an access token obtained through a trust rule or `kosli auth login`.",

		Attributes: map[string]schema.Attribute{
			"service_account_name": schema.StringAttribute{
				MarkdownDescription: "Name of the service account the trust rule is on. Changing this forces creation of a new rule.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"issuer": schema.StringAttribute{
				MarkdownDescription: "Issuer of the identity tokens the rule trusts: the `iss` claim of a token, for example `https://token.actions.githubusercontent.com` for GitHub Actions. It must be an `https://` URL that names its host by a domain name, with no credentials, query or fragment, and it is compared exactly as written. Changing this forces creation of a new rule.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(trustRuleIssuerRegexp, "must be an https:// URL with no whitespace in or around it"),
				},
			},
			"claims": schema.MapAttribute{
				MarkdownDescription: "Claims a token must carry, as a map of claim name to value. A token matches when it carries every claim with exactly the value given; a value that ends in `*` is matched by any value that starts with what comes before the `*`. The map must name `sub`, the claim that says who the caller is, and the value of `sub` cannot be `*` alone. Write every value as a string, including numbers. A rule for GitHub's issuer, `https://token.actions.githubusercontent.com`, must also name `repository_id` or `repository_owner_id`, unless its `sub` carries both ids. Changing this forces creation of a new rule.",
				ElementType:         types.StringType,
				Required:            true,
				PlanModifiers: []planmodifier.Map{
					mapplanmodifier.RequiresReplace(),
				},
				Validators: []validator.Map{
					mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1)),
					mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
					trustRuleSubjectValidator{},
				},
			},
			"max_duration_seconds": schema.Int64Attribute{
				MarkdownDescription: "Longest access token the rule may yield, in seconds. Kosli accepts 60 to 3600. A workload may ask for a token of up to this length, and one that asks for longer is refused. Omit to set no limit of the rule's own, which yields tokens of 300 seconds. Changing this forces creation of a new rule.",
				Optional:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "Server-assigned identifier of the trust rule.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_by": schema.StringAttribute{
				MarkdownDescription: "Identifier of the user who created the trust rule. Null for a rule that Kosli created itself.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "RFC3339 UTC timestamp of when the trust rule was created.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// Configure adds the provider configured client to the resource.
func (r *oidcTrustRuleResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *oidcTrustRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx = resourceOperation(ctx, r, opCreate)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var data oidcTrustRuleResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := &client.CreateTrustRuleRequest{
		Issuer: data.Issuer.ValueString(),
		Claims: map[string]string{},
	}
	resp.Diagnostics.Append(data.Claims.ElementsAs(ctx, &createReq.Claims, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.MaxDurationSeconds.IsNull() && !data.MaxDurationSeconds.IsUnknown() {
		createReq.MaxDurationSeconds = data.MaxDurationSeconds.ValueInt64Pointer()
	}

	rule, err := r.client.CreateServiceAccountTrustRule(ctx, data.ServiceAccountName.ValueString(), createReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Creating OIDC Trust Rule",
			fmt.Sprintf("Could not create trust rule on service account %q: %s", data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}

	resp.Diagnostics.Append(mapTrustRuleToState(ctx, rule, &data)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data. The API has no
// endpoint for a single rule, so the rule is found among the service
// account's.
func (r *oidcTrustRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx = resourceOperation(ctx, r, opRead)
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var data oidcTrustRuleResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rules, err := r.client.ListServiceAccountTrustRules(ctx, data.ServiceAccountName.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// The service account was deleted outside Terraform, and its
			// rules with it; remove from state so Terraform can plan a
			// recreation on the next apply.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading OIDC Trust Rule",
			fmt.Sprintf("Could not list the trust rules of service account %q: %s", data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}

	rule := findTrustRule(rules, data.ID.ValueString())
	if rule == nil {
		// The rule was deleted outside Terraform.
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(mapTrustRuleToState(ctx, rule, &data)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update is required by the resource interface but is never invoked in
// practice: every configurable attribute forces replacement, and the API has
// no endpoint that changes a rule. It carries the plan through to state
// defensively.
func (r *oidcTrustRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	defer func() {
		syncIdentityFromState(ctx, resp.State, resp.Identity, &resp.Diagnostics, "service_account_name", "id")
	}()
	var plan oidcTrustRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state oidcTrustRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve computed values that are only known from prior state.
	plan.ID = state.ID
	plan.CreatedBy = state.CreatedBy
	plan.CreatedAt = state.CreatedAt

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the trust rule. Access tokens Kosli already issued because of
// it stay valid until they expire.
func (r *oidcTrustRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ctx = resourceOperation(ctx, r, opDelete)
	var data oidcTrustRuleResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteServiceAccountTrustRule(ctx, data.ServiceAccountName.ValueString(), data.ID.ValueString()); err != nil {
		// Already deleted, or its service account was (which deletes its
		// rules); deletion is idempotent.
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError(
			"Error Deleting OIDC Trust Rule",
			fmt.Sprintf("Could not delete trust rule %q on service account %q: %s", data.ID.ValueString(), data.ServiceAccountName.ValueString(), err.Error()),
		)
		return
	}
}

// ImportState imports an existing trust rule using the composite ID
// "service_account_name/rule_id", or its identity.
func (r *oidcTrustRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	imported, ok := importStateFromIDOrIdentity(ctx, req.ID, req.Identity, &resp.Diagnostics,
		parseTrustRuleImportID, "service_account_name", "id")
	if !ok {
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_account_name"), imported["service_account_name"])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), imported["id"])...)
}

// parseTrustRuleImportID splits "service_account_name/rule_id" at its last
// slash: a rule's id holds none, while a service account made before names
// were held to letters, digits and hyphens may.
func parseTrustRuleImportID(id string, diags *diag.Diagnostics) (map[string]string, bool) {
	split := strings.LastIndex(id, "/")
	if split <= 0 || split == len(id)-1 {
		diags.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected import ID in the format \"service_account_name/rule_id\", got: %q", id),
		)
		return nil, false
	}
	return map[string]string{"service_account_name": id[:split], "id": id[split+1:]}, true
}

// findTrustRule returns the rule with the given id, or nil when there is none.
func findTrustRule(rules []client.TrustRule, id string) *client.TrustRule {
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}

// mapTrustRuleToState maps an API response into the resource model. data holds
// the plan on create and the prior state on read; its service_account_name is
// kept, as the API's answer does not name the service account.
func mapTrustRuleToState(ctx context.Context, rule *client.TrustRule, data *oidcTrustRuleResourceModel) diag.Diagnostics {
	data.ID = types.StringValue(rule.ID)
	data.Issuer = apiTextToState(data.Issuer, rule.Issuer)
	claims, diags := trustRuleClaimsToState(ctx, data.Claims, rule.Claims)
	data.Claims = claims
	data.MaxDurationSeconds = types.Int64PointerValue(rule.MaxDurationSeconds)
	if rule.CreatedBy == "" {
		data.CreatedBy = types.StringNull()
	} else {
		data.CreatedBy = types.StringValue(rule.CreatedBy)
	}
	data.CreatedAt = timestampToState(rule.CreatedAt)
	return diags
}

// trustRuleClaimsToState returns the state value for the claims the API
// returned as api. current is the claims of the model being mapped: the plan
// on create, the prior state on read.
//
// Kosli strips whitespace from the ends of a claim's name and value and
// normalizes both to Unicode NFC, as it does a top-level string (see
// apiTextToState). When api is what Kosli stores for current, current is
// kept, so that state matches the plan after apply and the configuration on
// the next plan. Otherwise there is no configured value (after an import) and
// the API's claims are used.
func trustRuleClaimsToState(ctx context.Context, current types.Map, api map[string]string) (types.Map, diag.Diagnostics) {
	if !current.IsNull() && !current.IsUnknown() {
		var configured map[string]string
		if diags := current.ElementsAs(ctx, &configured, false); diags.HasError() {
			return current, diags
		}
		if maps.Equal(normalizeTrustRuleClaims(configured), normalizeTrustRuleClaims(api)) {
			return current, nil
		}
	}
	return types.MapValueFrom(ctx, types.StringType, api)
}

// normalizeTrustRuleClaims applies to each claim's name and value the
// normalization Kosli applies before storing them.
func normalizeTrustRuleClaims(claims map[string]string) map[string]string {
	normalized := make(map[string]string, len(claims))
	for name, value := range claims {
		normalized[normalizeAPIText(name)] = normalizeAPIText(value)
	}
	return normalized
}

// trustRuleSubjectValidator requires the claims of a trust rule to say who the
// caller is: to name `sub`, with a value other than `*` alone. Kosli refuses a
// rule without one, because an issuer such as GitHub signs tokens for
// everyone, and a rule on some other claim alone would match far more callers
// than its author meant. Checking here reports it at plan time.
type trustRuleSubjectValidator struct{}

func (trustRuleSubjectValidator) Description(context.Context) string {
	return "must name the claim \"sub\", with a value other than \"*\" alone"
}

func (v trustRuleSubjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (trustRuleSubjectValidator) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	subject, ok := req.ConfigValue.Elements()[trustRuleSubjectClaim]
	if !ok {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Missing sub Claim",
			"A trust rule must name the claim \"sub\", which says who the caller is. It may name other claims as well.",
		)
		return
	}

	// Unknown at validate time when set from a variable or another resource.
	value, ok := subject.(types.String)
	if !ok || value.IsNull() || value.IsUnknown() {
		return
	}
	if strings.TrimFunc(value.ValueString(), isAPIWhitespace) == "*" {
		resp.Diagnostics.AddAttributeError(
			req.Path.AtMapKey(trustRuleSubjectClaim),
			"sub Claim Matches Every Caller",
			"The \"sub\" of a trust rule cannot be \"*\" alone, which every caller of the issuer would match. Give the start of it before the \"*\".",
		)
	}
}
