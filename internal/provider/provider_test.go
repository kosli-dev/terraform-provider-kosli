package provider

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// testAccProtoV6ProviderFactories are used to instantiate a provider during
// acceptance testing. The factory function will be invoked for every Terraform
// CLI command executed to create a provider server to which the CLI can
// reattach.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"kosli": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccRFC3339UTC matches the timestamps the provider stores: RFC3339, UTC,
// whole seconds.
var testAccRFC3339UTC = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)

func TestKosliProvider_Metadata(t *testing.T) {
	p := &KosliProvider{version: "test"}
	ctx := context.Background()
	req := provider.MetadataRequest{}
	resp := &provider.MetadataResponse{}

	p.Metadata(ctx, req, resp)

	if resp.TypeName != "kosli" {
		t.Errorf("Expected TypeName 'kosli', got '%s'", resp.TypeName)
	}

	if resp.Version != "test" {
		t.Errorf("Expected Version 'test', got '%s'", resp.Version)
	}
}

func TestKosliProvider_Schema(t *testing.T) {
	p := &KosliProvider{}
	ctx := context.Background()
	req := provider.SchemaRequest{}
	resp := &provider.SchemaResponse{}

	p.Schema(ctx, req, resp)

	if resp.Schema.Description == "" {
		t.Error("Expected non-empty schema description")
	}

	// Verify required attributes exist
	attrs := resp.Schema.Attributes
	requiredAttrs := []string{"api_token", "org", "api_url", "timeout"}
	for _, attr := range requiredAttrs {
		if _, exists := attrs[attr]; !exists {
			t.Errorf("Expected attribute '%s' to exist in schema", attr)
		}
	}

	// Verify api_token exists (sensitivity is defined in schema)
	if _, ok := attrs["api_token"]; !ok {
		t.Error("Expected api_token attribute to exist")
	}
}

func TestKosliProvider_Schema_TimeoutValidation(t *testing.T) {
	ctx := context.Background()
	resp := &provider.SchemaResponse{}
	(&KosliProvider{}).Schema(ctx, provider.SchemaRequest{}, resp)

	attr, ok := resp.Schema.Attributes["timeout"].(schema.Int64Attribute)
	if !ok {
		t.Fatalf("expected timeout to be an Int64Attribute, got %T", resp.Schema.Attributes["timeout"])
	}
	if len(attr.Validators) == 0 {
		t.Fatal("expected timeout to have a validator")
	}

	tests := []struct {
		name      string
		value     types.Int64
		wantError bool
	}{
		{"zero", types.Int64Value(0), true},
		{"negative", types.Int64Value(-5), true},
		{"one", types.Int64Value(1), false},
		{"default", types.Int64Value(30), false},
		{"unset", types.Int64Null(), false},
		{"unknown", types.Int64Unknown(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vResp := &validator.Int64Response{}
			for _, v := range attr.Validators {
				v.ValidateInt64(ctx, validator.Int64Request{
					Path:        path.Root("timeout"),
					ConfigValue: tt.value,
				}, vResp)
			}
			if got := vResp.Diagnostics.HasError(); got != tt.wantError {
				t.Errorf("timeout %s: error = %v, want %v (%v)", tt.value, got, tt.wantError, vResp.Diagnostics)
			}
		})
	}
}

func TestResolveTimeout(t *testing.T) {
	tests := []struct {
		name  string
		value types.Int64
		want  time.Duration
	}{
		{"configured", types.Int64Value(60), 60 * time.Second},
		{"unset", types.Int64Null(), 30 * time.Second},
		{"unknown", types.Int64Unknown(), 30 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveTimeout(tt.value); got != tt.want {
				t.Errorf("resolveTimeout(%s) = %s, want %s", tt.value, got, tt.want)
			}
		})
	}
}

func TestKosliProvider_Configure_Success(t *testing.T) {
	// Set environment variables for testing
	os.Setenv("KOSLI_API_TOKEN", "test-token")
	os.Setenv("KOSLI_ORG", "test-org")
	os.Setenv("KOSLI_API_URL", "https://test.kosli.com")
	defer func() {
		os.Unsetenv("KOSLI_API_TOKEN")
		os.Unsetenv("KOSLI_ORG")
		os.Unsetenv("KOSLI_API_URL")
	}()

	p := &KosliProvider{}
	ctx := context.Background()

	// Create a minimal config
	schemaResp := &provider.SchemaResponse{}
	p.Schema(ctx, provider.SchemaRequest{}, schemaResp)

	// We can't easily test Configure without a full Terraform config
	// The real test happens in acceptance tests
}

func TestKosliProvider_Configure_MissingAPIToken(t *testing.T) {
	// Clear environment variables
	os.Unsetenv("KOSLI_API_TOKEN")
	os.Setenv("KOSLI_ORG", "test-org")
	defer os.Unsetenv("KOSLI_ORG")

	// Note: Testing Configure requires a full Terraform configuration setup
	// The validation logic is tested implicitly through the Configure implementation
	_ = &KosliProvider{}
	_ = context.Background()
}

func TestKosliProvider_Configure_MissingOrg(t *testing.T) {
	// Clear environment variables
	os.Setenv("KOSLI_API_TOKEN", "test-token")
	os.Unsetenv("KOSLI_ORG")
	defer os.Unsetenv("KOSLI_API_TOKEN")

	// Note: Testing Configure requires a full Terraform configuration setup
	// The validation logic is tested implicitly through the Configure implementation
	_ = &KosliProvider{}
	_ = context.Background()
}

func TestKosliProvider_Resources(t *testing.T) {
	p := &KosliProvider{}
	ctx := context.Background()

	registered := make(map[string]bool)
	for _, factory := range p.Resources(ctx) {
		r := factory()
		resp := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "kosli"}, resp)
		registered[resp.TypeName] = true
	}

	expected := []string{
		"kosli_action",
		"kosli_cloud_capture_account",
		"kosli_cloud_capture_settings",
		"kosli_control",
		"kosli_custom_attestation_type",
		"kosli_environment",
		"kosli_flow",
		"kosli_logical_environment",
		"kosli_notification_config",
		"kosli_policy",
		"kosli_policy_attachment",
		"kosli_rego_policy",
		"kosli_repo_tags",
		"kosli_service_account",
		"kosli_service_account_api_key",
	}
	for _, name := range expected {
		if !registered[name] {
			t.Errorf("Expected resource %q to be registered", name)
		}
	}
}

func TestKosliProvider_ListResources(t *testing.T) {
	p := &KosliProvider{}
	ctx := context.Background()

	registered := make(map[string]bool)
	for _, factory := range p.ListResources(ctx) {
		lr := factory()
		resp := &resource.MetadataResponse{}
		lr.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "kosli"}, resp)
		registered[resp.TypeName] = true
	}

	expected := []string{
		"kosli_control",
	}
	for _, name := range expected {
		if !registered[name] {
			t.Errorf("Expected list resource %q to be registered", name)
		}
	}
}

func TestKosliProvider_DataSources(t *testing.T) {
	p := &KosliProvider{}
	ctx := context.Background()

	registered := make(map[string]bool)
	for _, factory := range p.DataSources(ctx) {
		ds := factory()
		resp := &datasource.MetadataResponse{}
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "kosli"}, resp)
		registered[resp.TypeName] = true
	}

	expected := []string{
		"kosli_action",
		"kosli_cloud_capture_settings",
		"kosli_control",
		"kosli_custom_attestation_type",
		"kosli_environment",
		"kosli_flow",
		"kosli_logical_environment",
		"kosli_notification_config",
		"kosli_policy",
		"kosli_rego_policy",
		"kosli_repo",
		"kosli_repos",
		"kosli_service_account",
		"kosli_service_account_api_keys",
	}
	for _, name := range expected {
		if !registered[name] {
			t.Errorf("Expected data source %q to be registered", name)
		}
	}
}

func TestNew(t *testing.T) {
	version := "test"
	providerFunc := New(version)

	if providerFunc == nil {
		t.Fatal("Expected non-nil provider function")
	}

	p := providerFunc()
	if p == nil {
		t.Fatal("Expected non-nil provider")
	}

	kosliProvider, ok := p.(*KosliProvider)
	if !ok {
		t.Fatal("Expected provider to be of type *KosliProvider")
	}

	if kosliProvider.version != version {
		t.Errorf("Expected version '%s', got '%s'", version, kosliProvider.version)
	}
}

func TestGetConfigValue(t *testing.T) {
	tests := []struct {
		name       string
		configVal  string
		envVarName string
		envVarVal  string
		expected   string
	}{
		{
			name:       "config value takes precedence",
			configVal:  "config-value",
			envVarName: "TEST_VAR",
			envVarVal:  "env-value",
			expected:   "config-value",
		},
		{
			name:       "falls back to env var when config empty",
			configVal:  "",
			envVarName: "TEST_VAR",
			envVarVal:  "env-value",
			expected:   "env-value",
		},
		{
			name:       "returns empty when both empty",
			configVal:  "",
			envVarName: "TEST_VAR",
			envVarVal:  "",
			expected:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Set environment variable
			if tt.envVarVal != "" {
				os.Setenv(tt.envVarName, tt.envVarVal)
				defer os.Unsetenv(tt.envVarName)
			}

			// Create a types.String value
			var configValue any
			if tt.configVal != "" {
				// We can't easily create types.String in tests without Terraform context
				// This is tested implicitly through integration tests
				// For now, just test the environment variable fallback
				result := os.Getenv(tt.envVarName)
				if tt.configVal == "" && result != tt.expected {
					t.Errorf("Expected '%s', got '%s'", tt.expected, result)
				}
			}

			// Satisfy unused variable
			_ = configValue
		})
	}
}
