package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

func TestCloudCaptureSettingsDataSource_Metadata(t *testing.T) {
	d := NewCloudCaptureSettingsDataSource()

	resp := &datasource.MetadataResponse{}
	d.Metadata(context.TODO(), datasource.MetadataRequest{ProviderTypeName: "kosli"}, resp)

	if resp.TypeName != "kosli_cloud_capture_settings" {
		t.Errorf("Expected TypeName %q, got %q", "kosli_cloud_capture_settings", resp.TypeName)
	}
}

func TestCloudCaptureSettingsDataSource_Schema(t *testing.T) {
	resp := &datasource.SchemaResponse{}
	(&cloudCaptureSettingsDataSource{}).Schema(context.TODO(), datasource.SchemaRequest{}, resp)

	if resp.Schema.MarkdownDescription == "" {
		t.Error("Expected non-empty schema description")
	}
	// The data source takes no arguments: the organization is the provider's.
	for name, attribute := range resp.Schema.Attributes {
		if !attribute.IsComputed() || attribute.IsRequired() || attribute.IsOptional() {
			t.Errorf("Expected %q to be computed only", name)
		}
	}
	for _, name := range []string{"status", "external_id", "trusted_principal_arn", "azure_client_id", "gcp_role_arn"} {
		if _, ok := resp.Schema.Attributes[name]; !ok {
			t.Errorf("Expected attribute %q to exist in schema", name)
		}
	}
}

func TestCloudCaptureSettingsDataSource_Configure(t *testing.T) {
	d := &cloudCaptureSettingsDataSource{}

	resp := &datasource.ConfigureResponse{}
	d.Configure(context.TODO(), datasource.ConfigureRequest{ProviderData: nil}, resp)
	if resp.Diagnostics.HasError() || d.client != nil {
		t.Error("Expected no error and no client when provider data is nil")
	}

	resp = &datasource.ConfigureResponse{}
	d.Configure(context.TODO(), datasource.ConfigureRequest{ProviderData: "wrong type"}, resp)
	if !resp.Diagnostics.HasError() || d.client != nil {
		t.Error("Expected an error and no client when provider data is the wrong type")
	}

	c, _ := client.NewClient("test-token", "test-org")
	resp = &datasource.ConfigureResponse{}
	d.Configure(context.TODO(), datasource.ConfigureRequest{ProviderData: c}, resp)
	if resp.Diagnostics.HasError() || d.client != c {
		t.Error("Expected the client to be set")
	}
}

func readCloudCaptureSettingsDataSource(t *testing.T, settingsJSON string) (cloudCaptureSettingsDataSourceModel, *datasource.ReadResponse) {
	t.Helper()
	ctx := context.TODO()

	r := newCloudCaptureSettingsTestResource(t, &cloudCaptureFakeAPI{settings: settingsJSON})
	d := &cloudCaptureSettingsDataSource{client: r.client}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	resp := &datasource.ReadResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}

	d.Read(ctx, datasource.ReadRequest{}, resp)

	var data cloudCaptureSettingsDataSourceModel
	if !resp.Diagnostics.HasError() {
		if diags := resp.State.Get(ctx, &data); diags.HasError() {
			t.Fatalf("unexpected diagnostics reading state: %v", diags)
		}
	}
	return data, resp
}

func TestCloudCaptureSettingsDataSource_Read_Enabled(t *testing.T) {
	data, resp := readCloudCaptureSettingsDataSource(t, cloudCaptureEnabledJSON)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	if data.Organization.ValueString() != "test-org" || !data.Enabled.ValueBool() || data.Status.ValueString() != "enabled" {
		t.Errorf("unexpected settings: %+v", data)
	}
	if data.ScanIntervalMinutes.ValueInt64() != 30 || !data.DryRun.ValueBool() {
		t.Errorf("unexpected scan interval and dry run: %+v", data)
	}
	if data.EnvironmentNameTemplate.ValueString() != "{account}-{resource}" {
		t.Errorf("unexpected template: %v", data.EnvironmentNameTemplate)
	}
	regions, _ := cloudCaptureRegionsFromMap(context.TODO(), data.DefaultRegions)
	if len(regions["aws"]) != 2 {
		t.Errorf("unexpected default regions: %v", data.DefaultRegions)
	}
	if got := cloudCaptureTagsFromMap(data.SkipTags)["aws"]; len(got) != 1 || got[0].Value != "false" {
		t.Errorf("unexpected skip tags: %v", data.SkipTags)
	}
	if got := cloudCaptureTagsFromMap(data.OptInTags)["aws"]; len(got) != 1 || got[0].Key != "kosli-capture-s3" {
		t.Errorf("unexpected opt-in tags: %v", data.OptInTags)
	}
	if data.ExternalID.ValueString() != "kosli-0123456789abcdef0123456789abcdef" ||
		data.TrustedPrincipalARN.ValueString() != "arn:aws:iam::111122223333:root" ||
		data.AzureClientID.ValueString() != "0b0f2a4c-8f0e-4c7b-9a67-3a1f6f1d2c3b" ||
		data.GCPRoleARN.ValueString() != "arn:aws:iam::111122223333:role/cloud-capture-gcp-test-org" {
		t.Errorf("unexpected values issued by Kosli: %+v", data)
	}
}

// An organization that never enabled Cloud Capture reads with empty maps,
// which expressions can use without a null check, and no external ID.
func TestCloudCaptureSettingsDataSource_Read_NeverEnabled(t *testing.T) {
	data, resp := readCloudCaptureSettingsDataSource(t, cloudCaptureNeverEnabledJSON)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}

	if data.Enabled.ValueBool() || data.Status.ValueString() != "never_enabled" {
		t.Errorf("unexpected settings: %+v", data)
	}
	if data.DefaultRegions.IsNull() || len(data.DefaultRegions.Elements()) != 0 {
		t.Errorf("expected default_regions to be an empty map, got %v", data.DefaultRegions)
	}
	if data.SkipTags.IsNull() || len(data.SkipTags.Elements()) != 0 {
		t.Errorf("expected skip_tags to be an empty map, got %v", data.SkipTags)
	}
	if data.OptInTags.IsNull() || len(data.OptInTags.Elements()) != 0 {
		t.Errorf("expected opt_in_tags to be an empty map, got %v", data.OptInTags)
	}
	if !data.ExternalID.IsNull() || !data.EnvironmentNameTemplate.IsNull() || !data.AzureClientID.IsNull() || !data.GCPRoleARN.IsNull() {
		t.Errorf("expected the values Kosli has not issued to be null, got %+v", data)
	}
	if data.TrustedPrincipalARN.ValueString() != "arn:aws:iam::111122223333:root" {
		t.Errorf("unexpected trusted_principal_arn: %v", data.TrustedPrincipalARN)
	}
}

func TestCloudCaptureSettingsDataSource_Read_Error(t *testing.T) {
	ctx := context.TODO()
	server := badRequestServer(t)
	c, _ := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	d := &cloudCaptureSettingsDataSource{client: c}

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	resp := &datasource.ReadResponse{State: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}

	d.Read(ctx, datasource.ReadRequest{}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("expected an error diagnostic")
	}
}
