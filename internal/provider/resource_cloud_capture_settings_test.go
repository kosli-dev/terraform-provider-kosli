package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

func TestCloudCaptureSettingsResource_Metadata(t *testing.T) {
	r := NewCloudCaptureSettingsResource()

	resp := &resource.MetadataResponse{}
	r.Metadata(context.TODO(), resource.MetadataRequest{ProviderTypeName: "kosli"}, resp)

	if resp.TypeName != "kosli_cloud_capture_settings" {
		t.Errorf("Expected TypeName %q, got %q", "kosli_cloud_capture_settings", resp.TypeName)
	}
	if resp.ResourceBehavior.MutableIdentity {
		t.Error("Expected the identity to be immutable: the organization never changes")
	}
}

func cloudCaptureSettingsSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&cloudCaptureSettingsResource{}).Schema(context.TODO(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func TestCloudCaptureSettingsResource_Schema(t *testing.T) {
	s := cloudCaptureSettingsSchema(t)

	if s.MarkdownDescription == "" {
		t.Error("Expected non-empty schema description")
	}

	attrs := s.Attributes
	// Nothing is required: an empty block enables Cloud Capture with defaults.
	for name, attribute := range attrs {
		if attribute.IsRequired() {
			t.Errorf("Expected %q to not be required", name)
		}
	}
	for _, name := range []string{"enabled", "scan_interval_minutes", "dry_run"} {
		if !attrs[name].IsOptional() || !attrs[name].IsComputed() {
			t.Errorf("Expected %q to be optional with a default", name)
		}
	}
	for _, name := range []string{"default_regions", "skip_tags", "opt_in_tags", "environment_name_template"} {
		if !attrs[name].IsOptional() || attrs[name].IsComputed() {
			t.Errorf("Expected %q to be optional and not computed", name)
		}
	}
	for _, name := range []string{"organization", "external_id", "trusted_principal_arn", "azure_client_id", "gcp_role_arn"} {
		if !attrs[name].IsComputed() || attrs[name].IsOptional() {
			t.Errorf("Expected %q to be computed only", name)
		}
	}
}

func TestCloudCaptureSettingsResource_Configure(t *testing.T) {
	r := &cloudCaptureSettingsResource{}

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

// cloudCaptureFakeAPI is a one-organization stand-in for the settings
// endpoints. It records each PUT body and answers with the settings it holds.
type cloudCaptureFakeAPI struct {
	mu       sync.Mutex
	settings string // JSON of the settings object the API answers
	puts     []map[string]any
	// putStatus and putBody replace the answer to a PUT when putStatus is set.
	putStatus int
	putBody   string
}

func (f *cloudCaptureFakeAPI) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/cloud-capture/test-org":
			w.Write([]byte(`{"settings": ` + f.settings + `, "cloud_accounts": []}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/cloud-capture/test-org/settings":
			body, _ := io.ReadAll(r.Body)
			var put map[string]any
			if err := json.Unmarshal(body, &put); err != nil {
				t.Errorf("failed to decode PUT body: %v", err)
			}
			f.puts = append(f.puts, put)
			if f.putStatus != 0 {
				w.WriteHeader(f.putStatus)
				w.Write([]byte(f.putBody))
				return
			}
			w.Write([]byte(f.settings))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotImplemented)
		}
	}
}

func newCloudCaptureSettingsTestResource(t *testing.T, fake *cloudCaptureFakeAPI) *cloudCaptureSettingsResource {
	t.Helper()
	server := httptest.NewServer(fake.handler(t))
	t.Cleanup(server.Close)

	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}
	return &cloudCaptureSettingsResource{client: c}
}

const cloudCaptureNeverEnabledJSON = `{
	"enabled": false, "default_regions": {}, "scan_interval_minutes": 5, "skip_tags": {}, "opt_in_tags": {},
	"dry_run": false, "status": "never_enabled", "trusted_principal_arn": "arn:aws:iam::111122223333:root"
}`

const cloudCaptureEnabledJSON = `{
	"enabled": true,
	"default_regions": {"aws": ["us-east-1", "eu-west-1"]},
	"scan_interval_minutes": 30,
	"skip_tags": {"aws": [{"key": "kosli-capture", "value": "false"}]},
	"opt_in_tags": {"aws": [{"key": "kosli-capture-s3", "value": "true"}]},
	"dry_run": true,
	"environment_name_template": "{account}-{resource}",
	"status": "enabled",
	"external_id": "kosli-0123456789abcdef0123456789abcdef",
	"trusted_principal_arn": "arn:aws:iam::111122223333:root",
	"azure_client_id": "0b0f2a4c-8f0e-4c7b-9a67-3a1f6f1d2c3b",
	"gcp_role_arn": "arn:aws:iam::111122223333:role/cloud-capture-gcp-test-org"
}`

// cloudCaptureDefaultSettingsModel is the plan of an empty resource block.
func cloudCaptureDefaultSettingsModel() cloudCaptureSettingsResourceModel {
	return cloudCaptureSettingsResourceModel{
		Organization:            types.StringUnknown(),
		Enabled:                 types.BoolValue(true),
		DefaultRegions:          types.MapNull(cloudCaptureRegionsType),
		ScanIntervalMinutes:     types.Int64Value(5),
		SkipTags:                types.MapNull(cloudCaptureTagsType),
		OptInTags:               types.MapNull(cloudCaptureTagsType),
		DryRun:                  types.BoolValue(false),
		EnvironmentNameTemplate: types.StringNull(),
		ExternalID:              types.StringUnknown(),
		TrustedPrincipalARN:     types.StringUnknown(),
		AzureClientID:           types.StringUnknown(),
		GCPRoleARN:              types.StringUnknown(),
	}
}

// cloudCaptureSettingsPlan and cloudCaptureSettingsState hold model in the
// resource's schema.
func cloudCaptureSettingsPlan(t *testing.T, model cloudCaptureSettingsResourceModel) tfsdk.Plan {
	t.Helper()
	plan := tfsdk.Plan{Schema: cloudCaptureSettingsSchema(t)}
	if diags := plan.Set(context.TODO(), &model); diags.HasError() {
		t.Fatalf("failed to build plan: %v", diags)
	}
	return plan
}

func cloudCaptureSettingsState(t *testing.T, model *cloudCaptureSettingsResourceModel) tfsdk.State {
	t.Helper()
	s := cloudCaptureSettingsSchema(t)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.TODO()), nil)}
	if model != nil {
		if diags := state.Set(context.TODO(), model); diags.HasError() {
			t.Fatalf("failed to build state: %v", diags)
		}
	}
	return state
}

// An empty block enables Cloud Capture with the defaults, and state takes the
// values Kosli issued from the answer.
func TestCloudCaptureSettingsResource_Create_Defaults(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureNeverEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	// The PUT is answered with the enabled settings, as the first enable is.
	fake.putStatus = http.StatusCreated
	fake.putBody = `{
		"enabled": true, "default_regions": {}, "scan_interval_minutes": 5, "skip_tags": {}, "opt_in_tags": {},
		"dry_run": false, "status": "enabled", "external_id": "kosli-0123456789abcdef0123456789abcdef",
		"trusted_principal_arn": "arn:aws:iam::111122223333:root"
	}`

	resp := &resource.CreateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.Create(ctx, resource.CreateRequest{Plan: cloudCaptureSettingsPlan(t, cloudCaptureDefaultSettingsModel())}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if warnings := resp.Diagnostics.Warnings(); len(warnings) != 0 {
		t.Errorf("expected no warning for an organization that never enabled Cloud Capture, got %v", warnings)
	}

	if len(fake.puts) != 1 {
		t.Fatalf("expected 1 PUT, got %d", len(fake.puts))
	}
	put := fake.puts[0]
	if put["enabled"] != true || put["scan_interval_minutes"] != float64(5) || put["dry_run"] != false {
		t.Errorf("unexpected PUT body: %v", put)
	}
	for _, field := range []string{"default_regions", "skip_tags", "opt_in_tags"} {
		if value, ok := put[field].(map[string]any); !ok || len(value) != 0 {
			t.Errorf("expected %q to be sent as {}, got %v", field, put[field])
		}
	}
	if _, ok := put["environment_name_template"]; ok {
		t.Errorf("expected no template in the PUT body, got %v", put)
	}

	var data cloudCaptureSettingsResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if data.Organization.ValueString() != "test-org" {
		t.Errorf("expected organization 'test-org', got %v", data.Organization)
	}
	if data.ExternalID.ValueString() != "kosli-0123456789abcdef0123456789abcdef" {
		t.Errorf("unexpected external_id: %v", data.ExternalID)
	}
	if data.TrustedPrincipalARN.ValueString() != "arn:aws:iam::111122223333:root" {
		t.Errorf("unexpected trusted_principal_arn: %v", data.TrustedPrincipalARN)
	}
	if !data.AzureClientID.IsNull() || !data.GCPRoleARN.IsNull() {
		t.Errorf("expected null azure_client_id and gcp_role_arn, got %v and %v", data.AzureClientID, data.GCPRoleARN)
	}
	if !data.DefaultRegions.IsNull() || !data.SkipTags.IsNull() || !data.OptInTags.IsNull() || !data.EnvironmentNameTemplate.IsNull() {
		t.Errorf("expected the unset settings to stay null, got %+v", data)
	}
}

// Taking over settings made elsewhere raises a warning that names import.
func TestCloudCaptureSettingsResource_Create_WarnsWhenAlreadyEnabled(t *testing.T) {
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	resp := &resource.CreateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.Create(context.TODO(), resource.CreateRequest{Plan: cloudCaptureSettingsPlan(t, cloudCaptureDefaultSettingsModel())}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0].Detail(), "terraform import") {
		t.Errorf("expected one warning naming terraform import, got %v", warnings)
	}
}

// Every setting reaches the API, and a template the API stored trimmed keeps
// its configured spelling in state.
func TestCloudCaptureSettingsResource_Update_SendsEverySetting(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	plan := cloudCaptureDefaultSettingsModel()
	plan.ScanIntervalMinutes = types.Int64Value(30)
	plan.DryRun = types.BoolValue(true)
	plan.EnvironmentNameTemplate = types.StringValue("{account}-{resource}\n")
	plan.DefaultRegions = testCloudCaptureRegionsMap(t, map[string][]string{"aws": {"us-east-1", "eu-west-1"}})
	plan.SkipTags = testCloudCaptureTagsMap(t, map[string][]client.CloudCaptureTag{"aws": {{Key: "kosli-capture", Value: "false"}}})
	plan.OptInTags = testCloudCaptureTagsMap(t, map[string][]client.CloudCaptureTag{"aws": {{Key: "kosli-capture-s3", Value: "true"}}})

	resp := &resource.UpdateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.Update(ctx, resource.UpdateRequest{Plan: cloudCaptureSettingsPlan(t, plan)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	put := fake.puts[0]
	if put["scan_interval_minutes"] != float64(30) || put["dry_run"] != true || put["environment_name_template"] != "{account}-{resource}\n" {
		t.Errorf("unexpected PUT body: %v", put)
	}
	regions := put["default_regions"].(map[string]any)["aws"].([]any)
	if len(regions) != 2 || regions[0] != "eu-west-1" || regions[1] != "us-east-1" {
		t.Errorf("expected the aws regions sorted, got %v", regions)
	}
	skipTag := put["skip_tags"].(map[string]any)["aws"].([]any)[0].(map[string]any)
	if skipTag["key"] != "kosli-capture" || skipTag["value"] != "false" {
		t.Errorf("unexpected skip tag: %v", skipTag)
	}
	optInTag := put["opt_in_tags"].(map[string]any)["aws"].([]any)[0].(map[string]any)
	if optInTag["key"] != "kosli-capture-s3" || optInTag["value"] != "true" {
		t.Errorf("unexpected opt-in tag: %v", optInTag)
	}

	var data cloudCaptureSettingsResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if data.EnvironmentNameTemplate.ValueString() != "{account}-{resource}\n" {
		t.Errorf("expected the configured template spelling to be kept, got %q", data.EnvironmentNameTemplate.ValueString())
	}
	if !data.DefaultRegions.Equal(plan.DefaultRegions) || !data.SkipTags.Equal(plan.SkipTags) || !data.OptInTags.Equal(plan.OptInTags) {
		t.Errorf("expected the per-cloud settings in state to equal the plan, got %+v", data)
	}
	if data.GCPRoleARN.ValueString() != "arn:aws:iam::111122223333:role/cloud-capture-gcp-test-org" {
		t.Errorf("unexpected gcp_role_arn: %v", data.GCPRoleARN)
	}
}

// Kosli refuses a disable that changes another setting; the error says how to
// get there in two applies.
func TestCloudCaptureSettingsResource_Update_DisableConflictExplains(t *testing.T) {
	fake := &cloudCaptureFakeAPI{
		settings:  cloudCaptureEnabledJSON,
		putStatus: http.StatusConflict,
		putBody:   `{"message": "Cloud Capture settings can only change while Cloud Capture is enabled for organization 'test-org'"}`,
	}
	r := newCloudCaptureSettingsTestResource(t, fake)

	plan := cloudCaptureDefaultSettingsModel()
	plan.Enabled = types.BoolValue(false)

	resp := &resource.UpdateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.Update(context.TODO(), resource.UpdateRequest{Plan: cloudCaptureSettingsPlan(t, plan)}, resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
	}
	detail := resp.Diagnostics.Errors()[0].Detail()
	if !strings.Contains(detail, "can only change while Cloud Capture is enabled") || !strings.Contains(detail, "`enabled = false` on its own") {
		t.Errorf("expected the API's message and the two-step advice, got %q", detail)
	}
}

// A conflict on an enable is not explained as a disable would be.
func TestCloudCaptureSettingsResource_Update_ErrorOnEnable(t *testing.T) {
	fake := &cloudCaptureFakeAPI{
		settings:  cloudCaptureEnabledJSON,
		putStatus: http.StatusConflict,
		putBody:   `{"message": "Another change is in progress"}`,
	}
	r := newCloudCaptureSettingsTestResource(t, fake)

	resp := &resource.UpdateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.Update(context.TODO(), resource.UpdateRequest{Plan: cloudCaptureSettingsPlan(t, cloudCaptureDefaultSettingsModel())}, resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); strings.Contains(detail, "on its own") {
		t.Errorf("expected no disable advice on an enable, got %q", detail)
	}
}

// Read maps what Kosli stores, including settings changed outside Terraform.
func TestCloudCaptureSettingsResource_Read(t *testing.T) {
	ctx := context.TODO()
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	prior := cloudCaptureDefaultSettingsModel()
	prior.Organization = types.StringValue("test-org")
	prior.ExternalID = types.StringNull()
	prior.TrustedPrincipalARN = types.StringNull()
	prior.AzureClientID = types.StringNull()
	prior.GCPRoleARN = types.StringNull()
	state := cloudCaptureSettingsState(t, &prior)

	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var data cloudCaptureSettingsResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("unexpected diagnostics reading state: %v", diags)
	}
	if !data.Enabled.ValueBool() || data.ScanIntervalMinutes.ValueInt64() != 30 || !data.DryRun.ValueBool() {
		t.Errorf("unexpected settings in state: %+v", data)
	}
	if data.EnvironmentNameTemplate.ValueString() != "{account}-{resource}" {
		t.Errorf("unexpected template: %v", data.EnvironmentNameTemplate)
	}
	if got := cloudCaptureTagsFromMap(data.SkipTags)["aws"]; len(got) != 1 || got[0].Key != "kosli-capture" {
		t.Errorf("unexpected skip tags: %v", data.SkipTags)
	}
	if data.AzureClientID.ValueString() != "0b0f2a4c-8f0e-4c7b-9a67-3a1f6f1d2c3b" {
		t.Errorf("unexpected azure_client_id: %v", data.AzureClientID)
	}
}

func TestCloudCaptureSettingsResource_Read_Error(t *testing.T) {
	server := badRequestServer(t)
	c, _ := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	r := &cloudCaptureSettingsResource{client: c}

	prior := cloudCaptureDefaultSettingsModel()
	state := cloudCaptureSettingsState(t, &prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.TODO(), resource.ReadRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("expected an error diagnostic")
	}
}

// Destroy disables Cloud Capture by sending the stored settings back with the
// flag off: Kosli refuses a disable that changes any of them.
func TestCloudCaptureSettingsResource_Delete_DisablesWithStoredSettings(t *testing.T) {
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	// State differs from what Kosli stores, as after a change in the UI.
	prior := cloudCaptureDefaultSettingsModel()
	resp := &resource.DeleteResponse{}
	r.Delete(context.TODO(), resource.DeleteRequest{State: cloudCaptureSettingsState(t, &prior)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if len(fake.puts) != 1 {
		t.Fatalf("expected 1 PUT, got %d", len(fake.puts))
	}
	put := fake.puts[0]
	if put["enabled"] != false {
		t.Errorf("expected enabled false, got %v", put["enabled"])
	}
	if put["scan_interval_minutes"] != float64(30) || put["dry_run"] != true || put["environment_name_template"] != "{account}-{resource}" {
		t.Errorf("expected the stored settings to be carried back, got %v", put)
	}
	if regions := put["default_regions"].(map[string]any)["aws"].([]any); len(regions) != 2 {
		t.Errorf("expected the stored default regions to be carried back, got %v", put["default_regions"])
	}
	if tags := put["skip_tags"].(map[string]any)["aws"].([]any); len(tags) != 1 {
		t.Errorf("expected the stored skip tags to be carried back, got %v", put["skip_tags"])
	}
	if tags := put["opt_in_tags"].(map[string]any)["aws"].([]any); len(tags) != 1 {
		t.Errorf("expected the stored opt-in tags to be carried back, got %v", put["opt_in_tags"])
	}
}

func TestCloudCaptureSettingsResource_Delete_NothingToDoWhenNotEnabled(t *testing.T) {
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureNeverEnabledJSON}
	r := newCloudCaptureSettingsTestResource(t, fake)

	prior := cloudCaptureDefaultSettingsModel()
	resp := &resource.DeleteResponse{}
	r.Delete(context.TODO(), resource.DeleteRequest{State: cloudCaptureSettingsState(t, &prior)}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if len(fake.puts) != 0 {
		t.Errorf("expected no PUT, got %v", fake.puts)
	}
}

func TestCloudCaptureSettingsResource_Delete_Errors(t *testing.T) {
	prior := cloudCaptureDefaultSettingsModel()

	t.Run("the read fails", func(t *testing.T) {
		server := badRequestServer(t)
		c, _ := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
		r := &cloudCaptureSettingsResource{client: c}

		resp := &resource.DeleteResponse{}
		r.Delete(context.TODO(), resource.DeleteRequest{State: cloudCaptureSettingsState(t, &prior)}, resp)
		if !resp.Diagnostics.HasError() {
			t.Error("expected an error diagnostic")
		}
	})

	t.Run("the disable fails", func(t *testing.T) {
		fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON, putStatus: http.StatusForbidden, putBody: `{"message": "forbidden"}`}
		r := newCloudCaptureSettingsTestResource(t, fake)

		resp := &resource.DeleteResponse{}
		r.Delete(context.TODO(), resource.DeleteRequest{State: cloudCaptureSettingsState(t, &prior)}, resp)
		if resp.Diagnostics.ErrorsCount() != 1 || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "Could not disable") {
			t.Errorf("expected one error about the disable, got %v", resp.Diagnostics)
		}
	})
}

func TestCloudCaptureSettingsResource_ImportState(t *testing.T) {
	ctx := context.TODO()
	r := &cloudCaptureSettingsResource{}

	resp := &resource.ImportStateResponse{State: cloudCaptureSettingsState(t, nil)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "test-org"}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var organization types.String
	resp.State.GetAttribute(ctx, path.Root("organization"), &organization)
	if organization.ValueString() != "test-org" {
		t.Errorf("expected organization 'test-org' in state, got %v", organization)
	}
}

// The API answers with the provider's organization whatever the state names,
// so settings imported under another organization's name are refused before
// any request is made.
func TestCloudCaptureSettingsResource_Read_RefusesAnotherOrganization(t *testing.T) {
	fake := &cloudCaptureFakeAPI{settings: cloudCaptureEnabledJSON}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		fake.handler(t)(w, r)
	}))
	t.Cleanup(server.Close)
	c, _ := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	r := &cloudCaptureSettingsResource{client: c}

	prior := cloudCaptureDefaultSettingsModel()
	prior.Organization = types.StringValue("another-org")
	state := cloudCaptureSettingsState(t, &prior)
	resp := &resource.ReadResponse{State: state}
	r.Read(context.TODO(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, `"another-org"`) || !strings.Contains(detail, `"test-org"`) {
		t.Errorf("expected the error to name both organizations, got %q", detail)
	}
}
