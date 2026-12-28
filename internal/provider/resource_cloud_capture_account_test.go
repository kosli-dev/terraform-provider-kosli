package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

func TestCloudCaptureAccountResource_Metadata(t *testing.T) {
	r := NewCloudCaptureAccountResource()

	resp := &resource.MetadataResponse{}
	r.Metadata(context.TODO(), resource.MetadataRequest{ProviderTypeName: "kosli"}, resp)

	if resp.TypeName != "kosli_cloud_capture_account" {
		t.Errorf("Expected TypeName %q, got %q", "kosli_cloud_capture_account", resp.TypeName)
	}
	if resp.ResourceBehavior.MutableIdentity {
		t.Error("Expected the identity to be immutable: both of its attributes force replacement")
	}
}

func cloudCaptureAccountSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&cloudCaptureAccountResource{}).Schema(context.TODO(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func TestCloudCaptureAccountResource_Schema(t *testing.T) {
	s := cloudCaptureAccountSchema(t)

	if s.MarkdownDescription == "" {
		t.Error("Expected non-empty schema description")
	}

	attrs := s.Attributes
	for _, name := range []string{"cloud_provider", "cloud_account_id", "services"} {
		if !attrs[name].IsRequired() {
			t.Errorf("Expected %q to be required", name)
		}
	}
	for _, name := range []string{"account_name", "role_arn", "tenant_id", "workload_identity_provider", "service_account", "regions"} {
		if !attrs[name].IsOptional() || attrs[name].IsComputed() {
			t.Errorf("Expected %q to be optional and not computed", name)
		}
	}
	if !attrs["dry_run"].IsOptional() || !attrs["dry_run"].IsComputed() {
		t.Error("Expected 'dry_run' to be optional with a default")
	}
}

func TestCloudCaptureAccountResource_Configure(t *testing.T) {
	r := &cloudCaptureAccountResource{}

	resp := &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: nil}, resp)
	if resp.Diagnostics.HasError() || r.client != nil {
		t.Error("Expected no error and no client when provider data is nil")
	}

	resp = &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: "wrong type"}, resp)
	if !resp.Diagnostics.HasError() || r.client != nil {
		t.Error("Expected an error and no client when provider data is the wrong type")
	}

	c, _ := client.NewClient("test-token", "test-org")
	resp = &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: c}, resp)
	if resp.Diagnostics.HasError() || r.client != c {
		t.Error("Expected the client to be set")
	}
}

func testStringSet(t *testing.T, values ...string) types.Set {
	t.Helper()
	set, diags := types.SetValueFrom(context.TODO(), types.StringType, values)
	if diags.HasError() {
		t.Fatalf("failed to build set: %v", diags)
	}
	return set
}

// cloudCaptureAWSAccountModel is the least an AWS account needs.
func cloudCaptureAWSAccountModel(t *testing.T) cloudCaptureAccountResourceModel {
	t.Helper()
	return cloudCaptureAccountResourceModel{
		CloudProvider:            types.StringValue("aws"),
		CloudAccountID:           types.StringValue("123456789012"),
		AccountName:              types.StringNull(),
		RoleARN:                  types.StringValue("arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole"),
		TenantID:                 types.StringNull(),
		WorkloadIdentityProvider: types.StringNull(),
		ServiceAccount:           types.StringNull(),
		Regions:                  types.SetNull(types.StringType),
		Services:                 testStringSet(t, "lambda", "ecs"),
		DryRun:                   types.BoolValue(false),
	}
}

func cloudCaptureAccountValidate(t *testing.T, model cloudCaptureAccountResourceModel) *resource.ValidateConfigResponse {
	t.Helper()
	config := tfsdk.Config{Schema: cloudCaptureAccountSchema(t)}
	state := tfsdk.State{Schema: config.Schema}
	if diags := state.Set(context.TODO(), &model); diags.HasError() {
		t.Fatalf("failed to build config: %v", diags)
	}
	config.Raw = state.Raw

	resp := &resource.ValidateConfigResponse{}
	(&cloudCaptureAccountResource{}).ValidateConfig(context.TODO(), resource.ValidateConfigRequest{Config: config}, resp)
	return resp
}

func TestCloudCaptureAccountResource_ValidateConfig(t *testing.T) {
	cases := map[string]struct {
		change     func(*cloudCaptureAccountResourceModel)
		wantErrors []string
	}{
		"an AWS account with its role": {
			change: func(*cloudCaptureAccountResourceModel) {},
		},
		"an AWS account with a role that is not known yet": {
			change: func(m *cloudCaptureAccountResourceModel) { m.RoleARN = types.StringUnknown() },
		},
		"a provider that is not known yet": {
			change: func(m *cloudCaptureAccountResourceModel) {
				m.CloudProvider = types.StringUnknown()
				m.RoleARN = types.StringNull()
			},
		},
		// Left to the attribute's own validator, which names the choices.
		"a provider Cloud Capture does not scan": {
			change: func(m *cloudCaptureAccountResourceModel) { m.CloudProvider = types.StringValue("oracle") },
		},
		"an AWS account without a role": {
			change:     func(m *cloudCaptureAccountResourceModel) { m.RoleARN = types.StringNull() },
			wantErrors: []string{"needs `role_arn`"},
		},
		"an AWS account with another cloud's credentials": {
			change: func(m *cloudCaptureAccountResourceModel) {
				m.TenantID = types.StringValue("7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90")
				m.ServiceAccount = types.StringValue("kosli@acme-prod-1.iam.gserviceaccount.com")
			},
			wantErrors: []string{"has no `service_account`; it takes `role_arn`", "has no `tenant_id`; it takes `role_arn`"},
		},
		"an Azure subscription with its tenant": {
			change: func(m *cloudCaptureAccountResourceModel) {
				m.CloudProvider = types.StringValue("azure")
				m.RoleARN = types.StringNull()
				m.TenantID = types.StringValue("7f3c1a52-0d4e-4b7a-9c11-2e5d8f6a4b90")
			},
		},
		"an Azure subscription with regions and a role": {
			change: func(m *cloudCaptureAccountResourceModel) {
				m.CloudProvider = types.StringValue("azure")
				m.Regions = testStringSet(t, "westeurope")
			},
			wantErrors: []string{"needs `tenant_id`", "has no `role_arn`; it takes `tenant_id`", "without regions"},
		},
		"a Google Cloud project with both of its credentials": {
			change: func(m *cloudCaptureAccountResourceModel) {
				m.CloudProvider = types.StringValue("gcp")
				m.RoleARN = types.StringNull()
				m.WorkloadIdentityProvider = types.StringValue("projects/1/locations/global/workloadIdentityPools/kosli/providers/kosli-aws")
				m.ServiceAccount = types.StringValue("kosli@acme-prod-1.iam.gserviceaccount.com")
			},
		},
		"a Google Cloud project with only a role": {
			change:     func(m *cloudCaptureAccountResourceModel) { m.CloudProvider = types.StringValue("gcp") },
			wantErrors: []string{"needs `workload_identity_provider`", "needs `service_account`", "has no `role_arn`; it takes `workload_identity_provider` and `service_account`"},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			model := cloudCaptureAWSAccountModel(t)
			tc.change(&model)

			resp := cloudCaptureAccountValidate(t, model)

			if resp.Diagnostics.ErrorsCount() != len(tc.wantErrors) {
				t.Fatalf("expected %d errors, got %v", len(tc.wantErrors), resp.Diagnostics)
			}
			for i, want := range tc.wantErrors {
				if detail := resp.Diagnostics.Errors()[i].Detail(); !strings.Contains(detail, want) {
					t.Errorf("expected error %d to mention %q, got %q", i, want, detail)
				}
			}
		})
	}
}

// cloudAccountFakeAPI is a stand-in for the endpoints of one account. It
// records each PUT body.
type cloudAccountFakeAPI struct {
	// getStatus and getBody answer a GET; putStatus and putBody answer a PUT.
	getStatus, putStatus, deleteStatus int
	getBody, putBody                   string
	puts                               []map[string]any
	deletes                            int
}

func (f *cloudAccountFakeAPI) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/cloud-capture/test-org/accounts/aws/123456789012" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			w.WriteHeader(f.getStatus)
			w.Write([]byte(f.getBody))
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			var put map[string]any
			if err := json.Unmarshal(body, &put); err != nil {
				t.Errorf("failed to decode PUT body: %v", err)
			}
			f.puts = append(f.puts, put)
			w.WriteHeader(f.putStatus)
			w.Write([]byte(f.putBody))
		case http.MethodDelete:
			f.deletes++
			w.WriteHeader(f.deleteStatus)
			if f.deleteStatus != http.StatusNoContent {
				w.Write([]byte(`{"message": "refused"}`))
			}
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}
}

func newCloudCaptureAccountTestResource(t *testing.T, fake *cloudAccountFakeAPI) *cloudCaptureAccountResource {
	t.Helper()
	server := httptest.NewServer(fake.handler(t))
	t.Cleanup(server.Close)

	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}
	return &cloudCaptureAccountResource{client: c}
}

func cloudCaptureAccountPlan(t *testing.T, model cloudCaptureAccountResourceModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: cloudCaptureAccountSchema(t)}
	if diags := plan.Set(context.TODO(), &model); diags.HasError() {
		t.Fatalf("failed to build plan: %v", diags)
	}
	return plan
}

func cloudCaptureAccountState(t *testing.T, model *cloudCaptureAccountResourceModel) tfsdk.State {
	t.Helper()
	s := cloudCaptureAccountSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.TODO()), nil)}
	if model != nil {
		if diags := state.Set(context.TODO(), model); diags.HasError() {
			t.Fatalf("failed to build state: %v", diags)
		}
	}
	return state
}

const cloudCaptureNotRegisteredJSON = `{"message": "Cloud account 'aws/123456789012' is not registered for organization 'test-org'"}`

const cloudCaptureMinimalAccountJSON = `{
	"cloud_provider": "aws", "cloud_account_id": "123456789012",
	"role_arn": "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole",
	"regions": [], "services": ["ecs", "lambda"], "dry_run": false
}`

const cloudCaptureFullAccountJSON = `{
	"cloud_provider": "aws", "cloud_account_id": "123456789012", "account_name": "staging",
	"role_arn": "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole",
	"regions": ["eu-west-1", "us-east-1"], "services": ["ecs", "lambda", "s3"], "dry_run": true
}`

// The least an AWS account needs: no name, no regions, and no other cloud's
// credential in the request.
func TestCloudCaptureAccountResource_Create_Minimal(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudAccountFakeAPI{
		getStatus: http.StatusNotFound, getBody: cloudCaptureNotRegisteredJSON,
		putStatus: http.StatusCreated, putBody: cloudCaptureMinimalAccountJSON,
	}
	r := newCloudCaptureAccountTestResource(t, fake)

	plan := cloudCaptureAWSAccountModel(t)
	resp := &resource.CreateResponse{State: cloudCaptureAccountState(t, nil)}
	r.Create(ctx, resource.CreateRequest{Plan: cloudCaptureAccountPlan(t, plan)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if warnings := resp.Diagnostics.Warnings(); len(warnings) != 0 {
		t.Errorf("expected no warning for an account that was not registered, got %v", warnings)
	}

	put := fake.puts[0]
	if put["role_arn"] != "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole" || put["dry_run"] != false {
		t.Errorf("unexpected PUT body: %v", put)
	}
	for _, field := range []string{"account_name", "tenant_id", "workload_identity_provider", "service_account"} {
		if _, ok := put[field]; ok {
			t.Errorf("expected %q to be left out of the PUT body, got %v", field, put)
		}
	}
	if regions, ok := put["regions"].([]any); !ok || len(regions) != 0 {
		t.Errorf("expected regions to be sent as [], got %v", put["regions"])
	}
	if services := put["services"].([]any); len(services) != 2 || services[0] != "ecs" || services[1] != "lambda" {
		t.Errorf("expected the services sorted, got %v", services)
	}

	var data cloudCaptureAccountResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if !data.Regions.IsNull() || !data.AccountName.IsNull() || !data.TenantID.IsNull() {
		t.Errorf("expected the unset attributes to stay null, got %+v", data)
	}
	if !data.Services.Equal(plan.Services) || !data.RoleARN.Equal(plan.RoleARN) {
		t.Errorf("expected services and role_arn in state to equal the plan, got %+v", data)
	}
}

// Taking over a registration made elsewhere raises a warning that names import.
func TestCloudCaptureAccountResource_Create_WarnsWhenAlreadyRegistered(t *testing.T) {
	fake := &cloudAccountFakeAPI{
		getStatus: http.StatusOK, getBody: cloudCaptureFullAccountJSON,
		putStatus: http.StatusOK, putBody: cloudCaptureMinimalAccountJSON,
	}
	r := newCloudCaptureAccountTestResource(t, fake)

	resp := &resource.CreateResponse{State: cloudCaptureAccountState(t, nil)}
	r.Create(context.TODO(), resource.CreateRequest{Plan: cloudCaptureAccountPlan(t, cloudCaptureAWSAccountModel(t))}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0].Detail(), "terraform import") {
		t.Errorf("expected one warning naming terraform import, got %v", warnings)
	}
}

// Kosli refuses a registration while Cloud Capture is disabled; the error
// names the resource that enables it.
func TestCloudCaptureAccountResource_Create_NotEnabledExplains(t *testing.T) {
	fake := &cloudAccountFakeAPI{
		getStatus: http.StatusNotFound, getBody: cloudCaptureNotRegisteredJSON,
		putStatus: http.StatusConflict, putBody: `{"message": "Cloud Capture is not enabled for organization 'test-org'"}`,
	}
	r := newCloudCaptureAccountTestResource(t, fake)

	resp := &resource.CreateResponse{State: cloudCaptureAccountState(t, nil)}
	r.Create(context.TODO(), resource.CreateRequest{Plan: cloudCaptureAccountPlan(t, cloudCaptureAWSAccountModel(t))}, resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, "Cloud Capture is not enabled") || !strings.Contains(detail, "`kosli_cloud_capture_settings`") {
		t.Errorf("expected the API's message and the settings resource, got %q", detail)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("expected no state after a refused registration")
	}
}

// A refusal that is not about Cloud Capture being disabled is passed on as it is.
func TestCloudCaptureAccountResource_Update_BadRequest(t *testing.T) {
	fake := &cloudAccountFakeAPI{putStatus: http.StatusBadRequest, putBody: `{"message": "role_arn is a role in another account"}`}
	r := newCloudCaptureAccountTestResource(t, fake)

	resp := &resource.UpdateResponse{State: cloudCaptureAccountState(t, nil)}
	r.Update(context.TODO(), resource.UpdateRequest{Plan: cloudCaptureAccountPlan(t, cloudCaptureAWSAccountModel(t))}, resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, "role in another account") || strings.Contains(detail, "kosli_cloud_capture_settings") {
		t.Errorf("expected only the API's message, got %q", detail)
	}
}

// Every attribute reaches the API, and a name the API stored trimmed keeps
// its configured spelling in state.
func TestCloudCaptureAccountResource_Update_Full(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudAccountFakeAPI{putStatus: http.StatusOK, putBody: cloudCaptureFullAccountJSON}
	r := newCloudCaptureAccountTestResource(t, fake)

	plan := cloudCaptureAWSAccountModel(t)
	plan.AccountName = types.StringValue("staging ")
	plan.Regions = testStringSet(t, "us-east-1", "eu-west-1")
	plan.Services = testStringSet(t, "s3", "ecs", "lambda")
	plan.DryRun = types.BoolValue(true)

	resp := &resource.UpdateResponse{State: cloudCaptureAccountState(t, nil)}
	r.Update(ctx, resource.UpdateRequest{Plan: cloudCaptureAccountPlan(t, plan)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	put := fake.puts[0]
	if put["account_name"] != "staging " || put["dry_run"] != true {
		t.Errorf("unexpected PUT body: %v", put)
	}
	if regions := put["regions"].([]any); len(regions) != 2 || regions[0] != "eu-west-1" {
		t.Errorf("expected the regions sorted, got %v", regions)
	}

	var data cloudCaptureAccountResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if data.AccountName.ValueString() != "staging " {
		t.Errorf("expected the configured name spelling to be kept, got %q", data.AccountName.ValueString())
	}
	if !data.Regions.Equal(plan.Regions) || !data.Services.Equal(plan.Services) || !data.DryRun.ValueBool() {
		t.Errorf("expected regions, services and dry_run in state to equal the plan, got %+v", data)
	}
}

// Read maps what Kosli stores, including a registration changed outside Terraform.
func TestCloudCaptureAccountResource_Read(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudAccountFakeAPI{getStatus: http.StatusOK, getBody: cloudCaptureFullAccountJSON}
	r := newCloudCaptureAccountTestResource(t, fake)

	prior := cloudCaptureAWSAccountModel(t)
	state := cloudCaptureAccountState(t, &prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var data cloudCaptureAccountResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if data.AccountName.ValueString() != "staging" || !data.DryRun.ValueBool() {
		t.Errorf("unexpected account in state: %+v", data)
	}
	if len(data.Regions.Elements()) != 2 || len(data.Services.Elements()) != 3 {
		t.Errorf("unexpected regions and services in state: %v, %v", data.Regions, data.Services)
	}
	if data.CloudProvider.ValueString() != "aws" || data.CloudAccountID.ValueString() != "123456789012" {
		t.Errorf("expected the provider and account ID to be kept, got %+v", data)
	}
}

// An account removed outside Terraform drops out of state, so the next plan
// registers it again.
func TestCloudCaptureAccountResource_Read_RemovesWhenNotRegistered(t *testing.T) {
	fake := &cloudAccountFakeAPI{getStatus: http.StatusNotFound, getBody: cloudCaptureNotRegisteredJSON}
	r := newCloudCaptureAccountTestResource(t, fake)

	prior := cloudCaptureAWSAccountModel(t)
	state := cloudCaptureAccountState(t, &prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.TODO(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("expected the resource to be removed from state")
	}
}

func TestCloudCaptureAccountResource_Read_Error(t *testing.T) {
	fake := &cloudAccountFakeAPI{getStatus: http.StatusBadRequest, getBody: `{"message": "bad request"}`}
	r := newCloudCaptureAccountTestResource(t, fake)

	prior := cloudCaptureAWSAccountModel(t)
	state := cloudCaptureAccountState(t, &prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.TODO(), resource.ReadRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("expected an error diagnostic")
	}
	if resp.State.Raw.IsNull() {
		t.Error("expected the resource to stay in state when the read fails")
	}
}

func TestCloudCaptureAccountResource_Delete(t *testing.T) {
	cases := map[string]struct {
		status    int
		wantError bool
	}{
		"removed":                {http.StatusNoContent, false},
		"already gone":           {http.StatusNotFound, false},
		"refused for the caller": {http.StatusForbidden, true},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &cloudAccountFakeAPI{deleteStatus: tc.status}
			r := newCloudCaptureAccountTestResource(t, fake)

			prior := cloudCaptureAWSAccountModel(t)
			resp := &resource.DeleteResponse{}
			r.Delete(context.TODO(), resource.DeleteRequest{State: cloudCaptureAccountState(t, &prior)}, resp)

			if fake.deletes != 1 {
				t.Errorf("expected 1 DELETE, got %d", fake.deletes)
			}
			if resp.Diagnostics.HasError() != tc.wantError {
				t.Errorf("expected error %v, got %v", tc.wantError, resp.Diagnostics)
			}
		})
	}
}

func TestCloudCaptureAccountResource_ImportState(t *testing.T) {
	ctx := context.TODO()
	r := &cloudCaptureAccountResource{}

	t.Run("provider and account ID", func(t *testing.T) {
		resp := &resource.ImportStateResponse{State: cloudCaptureAccountState(t, nil)}
		r.ImportState(ctx, resource.ImportStateRequest{ID: "gcp/acme-prod-1"}, resp)

		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
		}
		var provider, accountID types.String
		resp.State.GetAttribute(ctx, path.Root("cloud_provider"), &provider)
		resp.State.GetAttribute(ctx, path.Root("cloud_account_id"), &accountID)
		if provider.ValueString() != "gcp" || accountID.ValueString() != "acme-prod-1" {
			t.Errorf("expected gcp and acme-prod-1 in state, got %v and %v", provider, accountID)
		}
	})

	for _, id := range []string{"123456789012", "aws/", "/123456789012"} {
		t.Run("malformed ID "+id, func(t *testing.T) {
			resp := &resource.ImportStateResponse{State: cloudCaptureAccountState(t, nil)}
			r.ImportState(ctx, resource.ImportStateRequest{ID: id}, resp)

			if resp.Diagnostics.ErrorsCount() != 1 || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "cloud_provider/cloud_account_id") {
				t.Errorf("expected one error naming the ID format, got %v", resp.Diagnostics)
			}
		})
	}
}
