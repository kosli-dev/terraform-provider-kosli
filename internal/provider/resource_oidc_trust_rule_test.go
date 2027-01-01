package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

const testTrustRuleIssuer = "https://token.actions.githubusercontent.com"

func TestOIDCTrustRuleResource_Metadata(t *testing.T) {
	r := &oidcTrustRuleResource{}

	resp := &resource.MetadataResponse{}
	r.Metadata(context.TODO(), resource.MetadataRequest{ProviderTypeName: "kosli"}, resp)

	if resp.TypeName != "kosli_oidc_trust_rule" {
		t.Errorf("Expected TypeName %q, got %q", "kosli_oidc_trust_rule", resp.TypeName)
	}
}

func oidcTrustRuleSchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&oidcTrustRuleResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func TestOIDCTrustRuleResource_Schema(t *testing.T) {
	s := oidcTrustRuleSchema(t)

	if s.MarkdownDescription == "" {
		t.Error("Expected non-empty schema description")
	}

	attrs := s.Attributes
	for _, attr := range []string{"service_account_name", "issuer", "claims", "max_duration_seconds", "id", "created_by", "created_at"} {
		if _, exists := attrs[attr]; !exists {
			t.Errorf("Expected attribute %q to exist in schema", attr)
		}
	}

	for _, attr := range []string{"service_account_name", "issuer", "claims"} {
		if !attrs[attr].IsRequired() {
			t.Errorf("Expected %q attribute to be required", attr)
		}
	}
	if !attrs["max_duration_seconds"].IsOptional() || attrs["max_duration_seconds"].IsComputed() {
		t.Error("Expected 'max_duration_seconds' attribute to be optional and not computed")
	}
	for _, attr := range []string{"id", "created_by", "created_at"} {
		if !attrs[attr].IsComputed() {
			t.Errorf("Expected %q attribute to be computed", attr)
		}
	}
}

// The API has no endpoint that changes a rule, so a change to any argument
// must plan a replacement.
func TestOIDCTrustRuleResource_Schema_EveryArgumentForcesReplacement(t *testing.T) {
	ctx := context.Background()
	attrs := oidcTrustRuleSchema(t).Attributes

	got := map[string][]string{}
	for _, name := range []string{"service_account_name", "issuer"} {
		for _, modifier := range attrs[name].(schema.StringAttribute).PlanModifiers {
			got[name] = append(got[name], modifier.Description(ctx))
		}
	}
	for _, modifier := range attrs["claims"].(schema.MapAttribute).PlanModifiers {
		got["claims"] = append(got["claims"], modifier.Description(ctx))
	}
	for _, modifier := range attrs["max_duration_seconds"].(schema.Int64Attribute).PlanModifiers {
		got["max_duration_seconds"] = append(got["max_duration_seconds"], modifier.Description(ctx))
	}

	want := map[string]string{
		"service_account_name": stringplanmodifier.RequiresReplace().Description(ctx),
		"issuer":               stringplanmodifier.RequiresReplace().Description(ctx),
		"claims":               mapplanmodifier.RequiresReplace().Description(ctx),
		"max_duration_seconds": int64planmodifier.RequiresReplace().Description(ctx),
	}
	for name, description := range want {
		if len(got[name]) != 1 || got[name][0] != description {
			t.Errorf("Expected %q to force replacement and nothing else, got plan modifiers %q", name, got[name])
		}
	}
}

func TestOIDCTrustRuleResource_Configure(t *testing.T) {
	r := &oidcTrustRuleResource{}

	resp := &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: nil}, resp)

	if resp.Diagnostics.HasError() {
		t.Error("Expected no errors when provider data is nil")
	}
	if r.client != nil {
		t.Error("Expected client to remain nil when provider data is nil")
	}
}

func TestOIDCTrustRuleResource_Configure_WrongType(t *testing.T) {
	r := &oidcTrustRuleResource{}

	resp := &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: "wrong type"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("Expected error when provider data is wrong type")
	}
}

func TestNewOIDCTrustRuleResource(t *testing.T) {
	r := NewOIDCTrustRuleResource()
	if r == nil {
		t.Fatal("Expected non-nil resource")
	}
	if _, ok := r.(*oidcTrustRuleResource); !ok {
		t.Error("Expected resource to be of type *oidcTrustRuleResource")
	}
}

func TestOIDCTrustRuleResource_IssuerValidation(t *testing.T) {
	issuerAttr := oidcTrustRuleSchema(t).Attributes["issuer"].(schema.StringAttribute)

	tests := []struct {
		name      string
		value     types.String
		wantError bool
	}{
		{"github", types.StringValue(testTrustRuleIssuer), false},
		{"with a path", types.StringValue("https://gitlab.example.com/oidc"), false},
		{"with a port", types.StringValue("https://issuer.example.com:8443"), false},
		{"http", types.StringValue("http://issuer.example.com"), true},
		{"no scheme", types.StringValue("issuer.example.com"), true},
		{"scheme alone", types.StringValue("https://"), true},
		{"trailing whitespace", types.StringValue("https://issuer.example.com\n"), true},
		{"leading whitespace", types.StringValue(" https://issuer.example.com"), true},
		{"empty", types.StringValue(""), true},
		// Unknown at validate time when set from a variable or another resource.
		{"unknown", types.StringUnknown(), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validator.StringRequest{Path: path.Root("issuer"), ConfigValue: tt.value}
			resp := &validator.StringResponse{}
			for _, v := range issuerAttr.Validators {
				v.ValidateString(context.Background(), req, resp)
			}
			if resp.Diagnostics.HasError() != tt.wantError {
				t.Errorf("issuer %q: error = %v, want %v (%v)", tt.value, resp.Diagnostics.HasError(), tt.wantError, resp.Diagnostics)
			}
		})
	}
}

func testClaims(t *testing.T, claims map[string]string) types.Map {
	t.Helper()
	value, diags := types.MapValueFrom(context.Background(), types.StringType, claims)
	if diags.HasError() {
		t.Fatalf("unexpected error building claims: %v", diags)
	}
	return value
}

func TestOIDCTrustRuleResource_ClaimsValidation(t *testing.T) {
	claimsAttr := oidcTrustRuleSchema(t).Attributes["claims"].(schema.MapAttribute)

	tests := []struct {
		name      string
		value     types.Map
		wantError string
	}{
		{"sub alone", testClaims(t, map[string]string{"sub": "arn:aws:iam::111111111111:role/capture"}), ""},
		{"sub with a wildcard", testClaims(t, map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678"}), ""},
		{"no sub", testClaims(t, map[string]string{"ref": "refs/heads/main"}), "Missing sub Claim"},
		// Claim names are matched exactly, so `Sub` is another claim.
		{"sub in another case", testClaims(t, map[string]string{"Sub": "repo:my-org/*"}), "Missing sub Claim"},
		{"no claims", testClaims(t, map[string]string{}), "Missing sub Claim"},
		{"sub of a wildcard alone", testClaims(t, map[string]string{"sub": "*"}), "sub Claim Matches Every Caller"},
		// Kosli strips the value before it looks at it.
		{"sub of a padded wildcard", testClaims(t, map[string]string{"sub": " * "}), "sub Claim Matches Every Caller"},
		{"empty value", testClaims(t, map[string]string{"sub": "repo:my-org/*", "ref": ""}), "Invalid Attribute Value Length"},
		{"empty name", testClaims(t, map[string]string{"sub": "repo:my-org/*", "": "x"}), "Invalid Attribute Value Length"},
		// Unknown at validate time when set from a variable or another resource.
		{"unknown map", types.MapUnknown(types.StringType), ""},
		{"unknown sub", types.MapValueMust(types.StringType, map[string]attr.Value{"sub": types.StringUnknown()}), ""},
		{"null", types.MapNull(types.StringType), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validator.MapRequest{Path: path.Root("claims"), ConfigValue: tt.value}
			resp := &validator.MapResponse{}
			for _, v := range claimsAttr.Validators {
				v.ValidateMap(context.Background(), req, resp)
			}
			if tt.wantError == "" {
				if resp.Diagnostics.HasError() {
					t.Errorf("unexpected error: %v", resp.Diagnostics)
				}
				return
			}
			if !hasErrorSummary(resp.Diagnostics, tt.wantError) {
				t.Errorf("expected an error with summary %q, got %v", tt.wantError, resp.Diagnostics)
			}
		})
	}
}

func hasErrorSummary(diags diag.Diagnostics, summary string) bool {
	for _, d := range diags.Errors() {
		if d.Summary() == summary {
			return true
		}
	}
	return false
}

func TestParseTrustRuleImportID(t *testing.T) {
	tests := []struct {
		id                 string
		wantServiceAccount string
		wantRuleID         string
		wantOK             bool
	}{
		{"ci-pipeline/0123abcd", "ci-pipeline", "0123abcd", true},
		// A service account made before names were held to letters, digits
		// and hyphens may have a slash in its name; a rule's id never does.
		{"team/ci/0123abcd", "team/ci", "0123abcd", true},
		{"ci-pipeline", "", "", false},
		{"ci-pipeline/", "", "", false},
		{"/0123abcd", "", "", false},
		{"", "", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			var diags diag.Diagnostics
			got, ok := parseTrustRuleImportID(tt.id, &diags)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				if !hasErrorSummary(diags, "Invalid Import ID") {
					t.Errorf("expected an Invalid Import ID error, got %v", diags)
				}
				return
			}
			if got["service_account_name"] != tt.wantServiceAccount || got["id"] != tt.wantRuleID {
				t.Errorf("got %v, want service account %q and id %q", got, tt.wantServiceAccount, tt.wantRuleID)
			}
		})
	}
}

func TestTrustRuleClaimsToState(t *testing.T) {
	ctx := context.Background()
	stored := map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678"}

	tests := []struct {
		name    string
		current types.Map
		want    map[string]string
	}{
		{
			name:    "configured as stored",
			current: testClaims(t, stored),
			want:    stored,
		},
		{
			// Kosli strips a claim's name and value; state keeps what was
			// written, or the apply fails as inconsistent.
			name:    "configured with whitespace Kosli strips",
			current: testClaims(t, map[string]string{" sub": "repo:my-org/*\n", "repository_owner_id": " 12345678 "}),
			want:    map[string]string{" sub": "repo:my-org/*\n", "repository_owner_id": " 12345678 "},
		},
		{
			// "e" followed by a combining acute accent, which Kosli stores as
			// the single code point.
			name:    "configured in another normalization form",
			current: testClaims(t, map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678", "environment": "caf\u0065\u0301"}),
			want:    map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678", "environment": "caf\u0065\u0301"},
		},
		{
			name:    "no prior value, as after an import",
			current: types.MapNull(types.StringType),
			want:    stored,
		},
		{
			name:    "another value in Kosli",
			current: testClaims(t, map[string]string{"sub": "repo:other-org/*", "repository_owner_id": "12345678"}),
			want:    stored,
		},
		{
			name:    "a claim missing in Kosli",
			current: testClaims(t, map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678", "ref": "refs/heads/main"}),
			want:    stored,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := stored
			if tt.name == "configured in another normalization form" {
				api = map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678", "environment": "caf\u00e9"}
			}
			got, diags := trustRuleClaimsToState(ctx, tt.current, api)
			if diags.HasError() {
				t.Fatalf("unexpected error: %v", diags)
			}
			if !got.Equal(testClaims(t, tt.want)) {
				t.Errorf("claims = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestMapTrustRuleToState(t *testing.T) {
	ctx := context.Background()
	maxDuration := int64(900)

	data := oidcTrustRuleResourceModel{ServiceAccountName: types.StringValue("ci-pipeline")}
	diags := mapTrustRuleToState(ctx, &client.TrustRule{
		ID:                 "rule-1",
		Issuer:             testTrustRuleIssuer,
		Claims:             map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678"},
		CreatedBy:          "user-1",
		CreatedAt:          1234567890,
		MaxDurationSeconds: &maxDuration,
	}, &data)
	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}

	if data.ServiceAccountName.ValueString() != "ci-pipeline" {
		t.Errorf("expected the service account name to be kept, got %q", data.ServiceAccountName.ValueString())
	}
	if data.ID.ValueString() != "rule-1" {
		t.Errorf("expected id 'rule-1', got %q", data.ID.ValueString())
	}
	if data.Issuer.ValueString() != testTrustRuleIssuer {
		t.Errorf("unexpected issuer %q", data.Issuer.ValueString())
	}
	if !data.Claims.Equal(testClaims(t, map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678"})) {
		t.Errorf("unexpected claims %v", data.Claims)
	}
	if data.MaxDurationSeconds.ValueInt64() != 900 {
		t.Errorf("expected max_duration_seconds 900, got %v", data.MaxDurationSeconds)
	}
	if data.CreatedBy.ValueString() != "user-1" {
		t.Errorf("expected created_by 'user-1', got %q", data.CreatedBy.ValueString())
	}
	if data.CreatedAt.ValueString() != "2009-02-13T23:31:30Z" {
		t.Errorf("expected created_at '2009-02-13T23:31:30Z', got %q", data.CreatedAt.ValueString())
	}
}

// A rule Kosli made itself has no creator, and a rule that sets no limit has
// no max_duration_seconds: both map to null, not to "" and 0.
func TestMapTrustRuleToState_AbsentValuesAreNull(t *testing.T) {
	data := oidcTrustRuleResourceModel{}
	diags := mapTrustRuleToState(context.Background(), &client.TrustRule{
		ID:        "rule-1",
		Issuer:    "https://sts.amazonaws.com",
		Claims:    map[string]string{"sub": "arn:aws:iam::111111111111:role/capture"},
		CreatedAt: 1234567890,
	}, &data)
	if diags.HasError() {
		t.Fatalf("unexpected error: %v", diags)
	}

	if !data.CreatedBy.IsNull() {
		t.Errorf("expected created_by to be null, got %q", data.CreatedBy.ValueString())
	}
	if !data.MaxDurationSeconds.IsNull() {
		t.Errorf("expected max_duration_seconds to be null, got %v", data.MaxDurationSeconds)
	}
}

// trustRuleValues are the attribute values of a trust rule's plan or state,
// by name; an attribute left out is null.
type trustRuleValues map[string]tftypes.Value

func trustRuleRaw(t *testing.T, s schema.Schema, values trustRuleValues) tftypes.Value {
	t.Helper()
	objectType := s.Type().TerraformType(context.Background()).(tftypes.Object)
	raw := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for attr, attrType := range objectType.AttributeTypes {
		raw[attr] = tftypes.NewValue(attrType, nil)
	}
	for attr, value := range values {
		if _, ok := raw[attr]; !ok {
			t.Fatalf("the schema has no attribute %q", attr)
		}
		raw[attr] = value
	}
	return tftypes.NewValue(objectType, raw)
}

func tfClaims(claims map[string]string) tftypes.Value {
	values := make(map[string]tftypes.Value, len(claims))
	for name, value := range claims {
		values[name] = tftypes.NewValue(tftypes.String, value)
	}
	return tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, values)
}

func trustRuleTestClient(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}
	return c
}

func stateString(t *testing.T, state tfsdk.State, attribute string) *string {
	t.Helper()
	var value *string
	if diags := state.GetAttribute(context.Background(), path.Root(attribute), &value); diags.HasError() {
		t.Fatalf("unexpected error reading %s from state: %v", attribute, diags)
	}
	return value
}

func stateClaims(t *testing.T, state tfsdk.State) map[string]string {
	t.Helper()
	var claims map[string]string
	if diags := state.GetAttribute(context.Background(), path.Root("claims"), &claims); diags.HasError() {
		t.Fatalf("unexpected error reading claims from state: %v", diags)
	}
	return claims
}

func TestOIDCTrustRuleResource_Create(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	var gotPath, gotOperation string
	var gotBody map[string]any
	c := trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.Method + " " + r.URL.Path
		gotOperation = r.Header.Get(client.HeaderOperation)
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("failed to decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": "rule-1", "issuer": "https://token.actions.githubusercontent.com",
			"claims": {"sub": "repo:my-org/*", "repository_owner_id": "12345678"},
			"created_by": "user-1", "created_at": 1234567890.0, "max_duration_seconds": 900}`))
	})

	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"issuer":               tftypes.NewValue(tftypes.String, testTrustRuleIssuer),
		"claims":               tfClaims(map[string]string{"sub": "repo:my-org/*", "repository_owner_id": "12345678"}),
		"max_duration_seconds": tftypes.NewValue(tftypes.Number, 900),
		"id":                   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"created_by":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"created_at":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, nil)}}

	(&oidcTrustRuleResource{client: c}).Create(ctx, req, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if gotPath != "POST /api/v2/service-accounts/test-org/ci-pipeline/trust-rules" {
		t.Errorf("unexpected request: %s", gotPath)
	}
	if gotOperation != "kosli_oidc_trust_rule create" {
		t.Errorf("%s = %q, want %q", client.HeaderOperation, gotOperation, "kosli_oidc_trust_rule create")
	}
	if gotBody["issuer"] != testTrustRuleIssuer {
		t.Errorf("unexpected issuer sent: %v", gotBody["issuer"])
	}
	claims, _ := gotBody["claims"].(map[string]any)
	if len(claims) != 2 || claims["sub"] != "repo:my-org/*" || claims["repository_owner_id"] != "12345678" {
		t.Errorf("unexpected claims sent: %v", gotBody["claims"])
	}
	if gotBody["max_duration_seconds"] != float64(900) {
		t.Errorf("unexpected max_duration_seconds sent: %v", gotBody["max_duration_seconds"])
	}

	if id := stateString(t, resp.State, "id"); id == nil || *id != "rule-1" {
		t.Errorf("expected id 'rule-1' in state, got %v", id)
	}
	if createdBy := stateString(t, resp.State, "created_by"); createdBy == nil || *createdBy != "user-1" {
		t.Errorf("expected created_by 'user-1' in state, got %v", createdBy)
	}
	if createdAt := stateString(t, resp.State, "created_at"); createdAt == nil || *createdAt != "2009-02-13T23:31:30Z" {
		t.Errorf("expected created_at '2009-02-13T23:31:30Z' in state, got %v", createdAt)
	}
}

// Kosli strips whitespace from the ends of a claim's name and value. State
// must keep the planned spelling, or the apply fails with "Provider produced
// inconsistent result after apply". An unset max_duration_seconds is left out
// of the request and stays null.
func TestOIDCTrustRuleResource_Create_KeepsThePlannedSpelling(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	var gotBody map[string]any
	c := trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("failed to decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": "rule-1", "issuer": "https://sts.amazonaws.com",
			"claims": {"sub": "arn:aws:iam::111111111111:role/capture"}, "created_at": 1234567890.0}`))
	})

	planned := map[string]string{"sub": "arn:aws:iam::111111111111:role/capture\n"}
	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"issuer":               tftypes.NewValue(tftypes.String, "https://sts.amazonaws.com"),
		"claims":               tfClaims(planned),
		"id":                   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"created_by":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"created_at":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, nil)}}

	(&oidcTrustRuleResource{client: c}).Create(ctx, req, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if _, sent := gotBody["max_duration_seconds"]; sent {
		t.Errorf("expected max_duration_seconds to be left out, got %v", gotBody["max_duration_seconds"])
	}
	if got := stateClaims(t, resp.State); len(got) != 1 || got["sub"] != planned["sub"] {
		t.Errorf("claims in state = %q, want the planned %q", got, planned)
	}

	var maxDuration *int64
	if diags := resp.State.GetAttribute(ctx, path.Root("max_duration_seconds"), &maxDuration); diags.HasError() {
		t.Fatalf("unexpected error reading max_duration_seconds: %v", diags)
	}
	if maxDuration != nil {
		t.Errorf("expected max_duration_seconds to be null, got %d", *maxDuration)
	}
	if createdBy := stateString(t, resp.State, "created_by"); createdBy != nil {
		t.Errorf("expected created_by to be null, got %q", *createdBy)
	}
}

// A rule Kosli refuses, such as one for GitHub's issuer that names no id, is
// reported with Kosli's own explanation and leaves nothing in state.
func TestOIDCTrustRuleResource_Create_Refused(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	const message = "a trust rule for the issuer 'https://token.actions.githubusercontent.com' must name an id that is never reused"
	c := trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"message": message})
	})

	req := resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"issuer":               tftypes.NewValue(tftypes.String, testTrustRuleIssuer),
		"claims":               tfClaims(map[string]string{"sub": "repo:my-org/*"}),
	})}}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, nil)}}
	emptyState := resp.State.Raw

	(&oidcTrustRuleResource{client: c}).Create(ctx, req, resp)

	if !hasErrorSummary(resp.Diagnostics, "Error Creating OIDC Trust Rule") {
		t.Fatalf("expected a create error, got %v", resp.Diagnostics)
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, message) {
		t.Errorf("expected the detail to carry Kosli's message, got %q", detail)
	}
	if !resp.State.Raw.Equal(emptyState) {
		t.Errorf("expected state to be left as it was, got %v", resp.State.Raw)
	}
}

const trustRuleListBody = `[
	{"id": "rule-0", "issuer": "https://sts.amazonaws.com",
	 "claims": {"sub": "arn:aws:iam::111111111111:role/capture"}, "created_at": 1234567000.0},
	{"id": "rule-1", "issuer": "https://token.actions.githubusercontent.com",
	 "claims": {"sub": "repo:my-org/*", "repository_owner_id": "12345678"},
	 "created_by": "user-1", "created_at": 1234567890.0, "max_duration_seconds": 900}
]`

func trustRuleListClient(t *testing.T, gotPath, gotOperation *string) *client.Client {
	t.Helper()
	return trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if gotPath != nil {
			*gotPath = r.Method + " " + r.URL.Path
		}
		if gotOperation != nil {
			*gotOperation = r.Header.Get(client.HeaderOperation)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(trustRuleListBody))
	})
}

func TestOIDCTrustRuleResource_Read(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	var gotPath, gotOperation string
	c := trustRuleListClient(t, &gotPath, &gotOperation)

	// The state an import leaves: the two identifying attributes alone.
	state := tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"id":                   tftypes.NewValue(tftypes.String, "rule-1"),
	})}
	resp := &resource.ReadResponse{State: state}

	(&oidcTrustRuleResource{client: c}).Read(ctx, resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if gotPath != "GET /api/v2/service-accounts/test-org/ci-pipeline/trust-rules" {
		t.Errorf("unexpected request: %s", gotPath)
	}
	if gotOperation != "kosli_oidc_trust_rule read" {
		t.Errorf("%s = %q, want %q", client.HeaderOperation, gotOperation, "kosli_oidc_trust_rule read")
	}

	if name := stateString(t, resp.State, "service_account_name"); name == nil || *name != "ci-pipeline" {
		t.Errorf("expected the service account name to be kept, got %v", name)
	}
	if issuer := stateString(t, resp.State, "issuer"); issuer == nil || *issuer != testTrustRuleIssuer {
		t.Errorf("expected the issuer of rule-1, got %v", issuer)
	}
	claims := stateClaims(t, resp.State)
	if len(claims) != 2 || claims["sub"] != "repo:my-org/*" || claims["repository_owner_id"] != "12345678" {
		t.Errorf("expected the claims of rule-1, got %v", claims)
	}
	var maxDuration *int64
	if diags := resp.State.GetAttribute(ctx, path.Root("max_duration_seconds"), &maxDuration); diags.HasError() {
		t.Fatalf("unexpected error reading max_duration_seconds: %v", diags)
	}
	if maxDuration == nil || *maxDuration != 900 {
		t.Errorf("expected max_duration_seconds 900, got %v", maxDuration)
	}
}

// A refresh keeps a spelling Kosli normalized, so the next plan is empty and
// does not replace the rule.
func TestOIDCTrustRuleResource_Read_KeepsTheConfiguredSpelling(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)
	c := trustRuleListClient(t, nil, nil)

	configured := map[string]string{"sub": " repo:my-org/*", "repository_owner_id": "12345678\n"}
	state := tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"id":                   tftypes.NewValue(tftypes.String, "rule-1"),
		"issuer":               tftypes.NewValue(tftypes.String, testTrustRuleIssuer),
		"claims":               tfClaims(configured),
		"max_duration_seconds": tftypes.NewValue(tftypes.Number, 900),
	})}
	resp := &resource.ReadResponse{State: state}

	(&oidcTrustRuleResource{client: c}).Read(ctx, resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	claims := stateClaims(t, resp.State)
	if len(claims) != 2 || claims["sub"] != configured["sub"] || claims["repository_owner_id"] != configured["repository_owner_id"] {
		t.Errorf("claims in state = %q, want the configured %q", claims, configured)
	}
}

// A rule deleted outside Terraform is no longer listed, and a deleted service
// account answers 404: both leave the state for Terraform to plan a new rule.
func TestOIDCTrustRuleResource_Read_GoneRemovesFromState(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	handlers := map[string]http.HandlerFunc{
		"rule no longer listed": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(trustRuleListBody))
		},
		"service account has no rules": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		},
		"service account not found": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message": "Service account not found"}`))
		},
	}

	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			c := trustRuleTestClient(t, handler)
			state := tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
				"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
				"id":                   tftypes.NewValue(tftypes.String, "rule-gone"),
			})}
			resp := &resource.ReadResponse{State: state}

			(&oidcTrustRuleResource{client: c}).Read(ctx, resource.ReadRequest{State: state}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
			}
			if !resp.State.Raw.IsNull() {
				t.Errorf("expected the resource to be removed from state, got %v", resp.State.Raw)
			}
		})
	}
}

// Any other failure, such as the 403 a caller who is not an admin gets, must
// not be taken for a deleted rule.
func TestOIDCTrustRuleResource_Read_OtherErrorKeepsState(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)
	c := trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message": "Only an admin of the organization may manage trust rules"}`))
	})

	state := tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
		"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
		"id":                   tftypes.NewValue(tftypes.String, "rule-1"),
	})}
	resp := &resource.ReadResponse{State: state}

	(&oidcTrustRuleResource{client: c}).Read(ctx, resource.ReadRequest{State: state}, resp)

	if !hasErrorSummary(resp.Diagnostics, "Error Reading OIDC Trust Rule") {
		t.Fatalf("expected a read error, got %v", resp.Diagnostics)
	}
	if resp.State.Raw.IsNull() {
		t.Error("expected the resource to stay in state")
	}
}

func TestOIDCTrustRuleResource_Delete(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{"deleted", http.StatusOK, `"OK"`, false},
		// Already deleted, or its service account was.
		{"not found", http.StatusNotFound, `{"message": "Trust rule with id 'rule-1' not found"}`, false},
		{"managed by Kosli", http.StatusConflict, `{"message": "its trust rules are managed by Kosli"}`, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotPath, gotOperation string
			c := trustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.Method + " " + r.URL.Path
				gotOperation = r.Header.Get(client.HeaderOperation)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			})

			state := tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, trustRuleValues{
				"service_account_name": tftypes.NewValue(tftypes.String, "ci-pipeline"),
				"id":                   tftypes.NewValue(tftypes.String, "rule-1"),
			})}
			resp := &resource.DeleteResponse{State: state}

			(&oidcTrustRuleResource{client: c}).Delete(ctx, resource.DeleteRequest{State: state}, resp)

			if gotPath != "DELETE /api/v2/service-accounts/test-org/ci-pipeline/trust-rules/rule-1" {
				t.Errorf("unexpected request: %s", gotPath)
			}
			if gotOperation != "kosli_oidc_trust_rule delete" {
				t.Errorf("%s = %q, want %q", client.HeaderOperation, gotOperation, "kosli_oidc_trust_rule delete")
			}
			if resp.Diagnostics.HasError() != tt.wantError {
				t.Errorf("error = %v, want %v (%v)", resp.Diagnostics.HasError(), tt.wantError, resp.Diagnostics)
			}
		})
	}
}

func TestOIDCTrustRuleResource_ImportState(t *testing.T) {
	ctx := context.Background()
	s := oidcTrustRuleSchema(t)

	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: trustRuleRaw(t, s, nil)}}
	(&oidcTrustRuleResource{}).ImportState(ctx, resource.ImportStateRequest{ID: "ci-pipeline/rule-1"}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if name := stateString(t, resp.State, "service_account_name"); name == nil || *name != "ci-pipeline" {
		t.Errorf("expected service_account_name 'ci-pipeline', got %v", name)
	}
	if id := stateString(t, resp.State, "id"); id == nil || *id != "rule-1" {
		t.Errorf("expected id 'rule-1', got %v", id)
	}
}
