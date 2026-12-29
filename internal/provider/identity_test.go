package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// wantResourceIdentities lists every managed resource with the attributes of
// its identity, and whether that identity may change during an update.
var wantResourceIdentities = map[string]struct {
	attributes []string
	mutable    bool
}{
	"kosli_action":                  {[]string{"name"}, true},
	"kosli_cloud_capture_account":   {[]string{"cloud_account_id", "cloud_provider"}, false},
	"kosli_cloud_capture_settings":  {[]string{"organization"}, false},
	"kosli_control":                 {[]string{"identifier"}, true},
	"kosli_custom_attestation_type": {[]string{"name"}, false},
	"kosli_environment":             {[]string{"name"}, true},
	"kosli_flow":                    {[]string{"name"}, true},
	"kosli_logical_environment":     {[]string{"name"}, true},
	"kosli_notification_config":     {[]string{"notification_type"}, true},
	"kosli_policy":                  {[]string{"name"}, true},
	"kosli_policy_attachment":       {[]string{"environment_name", "policy_name"}, false},
	"kosli_rego_policy":             {[]string{"identifier"}, true},
	"kosli_repo_tags":               {[]string{"repo_id"}, false},
	"kosli_service_account":         {[]string{"name"}, true},
	"kosli_service_account_api_key": {[]string{"id", "service_account_name"}, true},
}

// Every managed resource has an identity, made of string attributes that
// exist under the same name in its schema. syncIdentityFromState relies on
// that, and a new resource without an identity fails here.
func TestEveryResourceHasAnIdentity(t *testing.T) {
	ctx := context.Background()
	seen := map[string]bool{}

	for _, newResource := range (&KosliProvider{}).Resources(ctx) {
		r := newResource()
		metadata := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "kosli"}, metadata)
		name := metadata.TypeName
		seen[name] = true

		t.Run(name, func(t *testing.T) {
			want, ok := wantResourceIdentities[name]
			if !ok {
				t.Fatalf("%s is not listed in wantResourceIdentities", name)
			}
			withIdentity, ok := r.(resource.ResourceWithIdentity)
			if !ok {
				t.Fatalf("%s does not implement resource.ResourceWithIdentity", name)
			}
			if _, ok := r.(resource.ResourceWithImportState); !ok {
				t.Fatalf("%s has an identity but cannot be imported", name)
			}

			identityResp := &resource.IdentitySchemaResponse{}
			withIdentity.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, identityResp)
			schemaResp := &resource.SchemaResponse{}
			r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

			var got []string
			for attribute, identityAttribute := range identityResp.IdentitySchema.Attributes {
				got = append(got, attribute)
				stringAttribute, ok := identityAttribute.(identityschema.StringAttribute)
				if !ok {
					t.Errorf("identity attribute %s is %T, want a string attribute", attribute, identityAttribute)
					continue
				}
				if !stringAttribute.RequiredForImport {
					t.Errorf("identity attribute %s is not required for import", attribute)
				}
				if stringAttribute.Description == "" {
					t.Errorf("identity attribute %s has no description", attribute)
				}
				if _, ok := schemaResp.Schema.Attributes[attribute].(schema.StringAttribute); !ok {
					t.Errorf("identity attribute %s has no string attribute of that name in the resource schema (got %T)",
						attribute, schemaResp.Schema.Attributes[attribute])
				}
			}
			sort.Strings(got)
			if len(got) != len(want.attributes) {
				t.Fatalf("identity attributes = %v, want %v", got, want.attributes)
			}
			for i := range got {
				if got[i] != want.attributes[i] {
					t.Fatalf("identity attributes = %v, want %v", got, want.attributes)
				}
			}

			if metadata.ResourceBehavior.MutableIdentity != want.mutable {
				t.Errorf("MutableIdentity = %v, want %v", metadata.ResourceBehavior.MutableIdentity, want.mutable)
			}
		})
	}

	for name := range wantResourceIdentities {
		if !seen[name] {
			t.Errorf("%s is listed in wantResourceIdentities but the provider does not register it", name)
		}
	}
}

func policyAttachmentIdentityFixtures(t *testing.T) (schema.Schema, identityschema.Schema) {
	t.Helper()
	ctx := context.Background()
	r := &policyAttachmentResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	identityResp := &resource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, identityResp)
	return schemaResp.Schema, identityResp.IdentitySchema
}

func policyAttachmentState(t *testing.T, s schema.Schema, environment, policy tftypes.Value) tfsdk.State {
	t.Helper()
	objectType := s.Type().TerraformType(context.Background())
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(objectType, map[string]tftypes.Value{
		"environment_name": environment,
		"policy_name":      policy,
	})}
}

func emptyIdentity(identitySchema identityschema.Schema) *tfsdk.ResourceIdentity {
	return &tfsdk.ResourceIdentity{
		Schema: identitySchema,
		Raw:    tftypes.NewValue(identitySchema.Type().TerraformType(context.Background()), nil),
	}
}

func TestSyncIdentityFromState(t *testing.T) {
	ctx := context.Background()
	s, identitySchema := policyAttachmentIdentityFixtures(t)
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	null := tftypes.NewValue(tftypes.String, nil)
	unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)

	t.Run("copies every attribute", func(t *testing.T) {
		identity := emptyIdentity(identitySchema)
		var diags diag.Diagnostics
		syncIdentityFromState(ctx, policyAttachmentState(t, s, str("prod"), str("rules")), identity, &diags, "environment_name", "policy_name")
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
		var environment, policy types.String
		identity.GetAttribute(ctx, path.Root("environment_name"), &environment)
		identity.GetAttribute(ctx, path.Root("policy_name"), &policy)
		if environment.ValueString() != "prod" || policy.ValueString() != "rules" {
			t.Errorf("identity = (%s, %s), want (prod, rules)", environment, policy)
		}
	})

	t.Run("replaces an identity that held other values", func(t *testing.T) {
		identity := emptyIdentity(identitySchema)
		var diags diag.Diagnostics
		syncIdentityFromState(ctx, policyAttachmentState(t, s, str("old"), str("rules")), identity, &diags, "environment_name", "policy_name")
		syncIdentityFromState(ctx, policyAttachmentState(t, s, str("new"), str("rules")), identity, &diags, "environment_name", "policy_name")
		var environment types.String
		identity.GetAttribute(ctx, path.Root("environment_name"), &environment)
		if environment.ValueString() != "new" {
			t.Errorf("environment_name = %s, want new", environment)
		}
	})

	for name, state := range map[string]tfsdk.State{
		"a null attribute":     policyAttachmentState(t, s, str("prod"), null),
		"an unknown attribute": policyAttachmentState(t, s, unknown, str("rules")),
		"a removed resource":   {Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)},
	} {
		t.Run("leaves the identity alone for "+name, func(t *testing.T) {
			identity := emptyIdentity(identitySchema)
			var diags diag.Diagnostics
			syncIdentityFromState(ctx, state, identity, &diags, "environment_name", "policy_name")
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if !identity.Raw.IsFullyNull() {
				t.Errorf("expected the identity to stay unset, got %v", identity.Raw)
			}
		})
	}

	t.Run("does nothing without identity support", func(t *testing.T) {
		var diags diag.Diagnostics
		syncIdentityFromState(ctx, policyAttachmentState(t, s, str("prod"), str("rules")), nil, &diags, "environment_name", "policy_name")
		if len(diags) != 0 {
			t.Errorf("expected no diagnostics on a Terraform without identity, got %v", diags)
		}
	})
}

func TestImportStateFromIDOrIdentity(t *testing.T) {
	ctx := context.Background()
	_, identitySchema := policyAttachmentIdentityFixtures(t)
	parse := func(id string, _ *diag.Diagnostics) (map[string]string, bool) {
		return map[string]string{"parsed": id}, true
	}
	identityOf := func(environment, policy tftypes.Value) *tfsdk.ResourceIdentity {
		objectType := identitySchema.Type().TerraformType(ctx)
		return &tfsdk.ResourceIdentity{Schema: identitySchema, Raw: tftypes.NewValue(objectType, map[string]tftypes.Value{
			"environment_name": environment, "policy_name": policy,
		})}
	}
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

	t.Run("an import ID goes through the parser", func(t *testing.T) {
		var diags diag.Diagnostics
		got, ok := importStateFromIDOrIdentity(ctx, "prod/rules", identityOf(str("x"), str("y")), &diags, parse, "environment_name", "policy_name")
		if !ok || got["parsed"] != "prod/rules" {
			t.Errorf("got %v, %v; want the parsed ID", got, ok)
		}
	})

	t.Run("without an ID the identity is used", func(t *testing.T) {
		var diags diag.Diagnostics
		got, ok := importStateFromIDOrIdentity(ctx, "", identityOf(str("prod"), str("rules")), &diags, parse, "environment_name", "policy_name")
		if !ok || got["environment_name"] != "prod" || got["policy_name"] != "rules" {
			t.Errorf("got %v, %v; want the identity values (%v)", got, ok, diags)
		}
	})

	for name, identity := range map[string]*tfsdk.ResourceIdentity{
		"a null identity attribute":   identityOf(str("prod"), tftypes.NewValue(tftypes.String, nil)),
		"an empty identity attribute": identityOf(str(""), str("rules")),
		"no identity at all":          nil,
	} {
		t.Run("fails for "+name, func(t *testing.T) {
			var diags diag.Diagnostics
			got, ok := importStateFromIDOrIdentity(ctx, "", identity, &diags, parse, "environment_name", "policy_name")
			if ok || got != nil {
				t.Errorf("got %v, %v; want a failure", got, ok)
			}
			if !diags.HasError() {
				t.Error("expected an error diagnostic")
			}
		})
	}
}

// Every resource but kosli_action imports without an API call, so the import
// RPC can run on an unconfigured provider. It is the call Terraform makes for
// an import block with `identity`.
func TestImportResourceState_ByIdentity(t *testing.T) {
	ctx := context.Background()
	server, err := testAccProtoV6ProviderFactories["kosli"]()
	if err != nil {
		t.Fatalf("failed to start the provider server: %v", err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema failed: %v", err)
	}
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatalf("GetResourceIdentitySchemas failed: %v", err)
	}

	for name, want := range wantResourceIdentities {
		if name == "kosli_action" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			identitySchema, ok := identities.IdentitySchemas[name]
			if !ok {
				t.Fatalf("the provider publishes no identity schema for %s", name)
			}
			values := map[string]tftypes.Value{}
			for _, attribute := range want.attributes {
				values[attribute] = tftypes.NewValue(tftypes.String, "value-of-"+attribute)
			}
			identityType := identitySchema.ValueType()
			identityData, err := tfprotov6.NewDynamicValue(identityType, tftypes.NewValue(identityType, values))
			if err != nil {
				t.Fatalf("failed to encode the identity: %v", err)
			}

			resp, err := server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{
				TypeName: name,
				Identity: &tfprotov6.ResourceIdentityData{IdentityData: &identityData},
			})
			if err != nil {
				t.Fatalf("ImportResourceState failed: %v", err)
			}
			for _, d := range resp.Diagnostics {
				if d.Severity == tfprotov6.DiagnosticSeverityError {
					t.Fatalf("import returned an error: %s: %s", d.Summary, d.Detail)
				}
			}
			if len(resp.ImportedResources) != 1 {
				t.Fatalf("expected one imported resource, got %d", len(resp.ImportedResources))
			}

			state, err := resp.ImportedResources[0].State.Unmarshal(schemas.ResourceSchemas[name].ValueType())
			if err != nil {
				t.Fatalf("the imported state does not fit the schema: %v", err)
			}
			var attrs map[string]tftypes.Value
			if err := state.As(&attrs); err != nil {
				t.Fatalf("failed to read the imported state: %v", err)
			}
			for _, attribute := range want.attributes {
				var got string
				if err := attrs[attribute].As(&got); err != nil || got != "value-of-"+attribute {
					t.Errorf("imported %s = %q (%v), want %q", attribute, got, err, "value-of-"+attribute)
				}
			}
		})
	}
}

// kosli_action looks the action up by name during import, so it is tested
// against a fake API instead of the unconfigured provider server.
func TestActionResource_ImportState_ByIdentity(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"name": "compliance-alerts", "type": "env", "number": 7, "environments": ["prod"],
			"triggers": ["ON_NON_COMPLIANT_ENV"], "targets": [{"type": "EMAIL", "emails": ["a@example.com"]}],
			"created_by": "me", "is_created_from_slack_app": false, "last_modified_at": 1633123457.0}]`))
	}))
	defer server.Close()

	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}
	r := &actionResource{client: c}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	identityResp := &resource.IdentitySchemaResponse{}
	r.IdentitySchema(ctx, resource.IdentitySchemaRequest{}, identityResp)

	identity := emptyIdentity(identityResp.IdentitySchema)
	if diags := identity.SetAttribute(ctx, path.Root("name"), "compliance-alerts"); diags.HasError() {
		t.Fatalf("failed to build the identity: %v", diags)
	}
	resp := &resource.ImportStateResponse{
		State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)},
	}

	r.ImportState(ctx, resource.ImportStateRequest{Identity: identity}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("import failed: %v", resp.Diagnostics.Errors())
	}
	var data actionResourceModel
	if diags := resp.State.Get(ctx, &data); diags.HasError() {
		t.Fatalf("failed to read the imported state: %v", diags)
	}
	if data.Name.ValueString() != "compliance-alerts" || data.Number.ValueInt64() != 7 {
		t.Errorf("imported name %s number %s, want compliance-alerts and 7", data.Name, data.Number)
	}
}

// configuredProviderServer starts a provider server whose API client talks to
// apiURL, as Terraform does before it reads a resource.
func configuredProviderServer(t *testing.T, apiURL string) (tfprotov6.ProviderServer, *tfprotov6.GetProviderSchemaResponse) {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatalf("failed to start the provider server: %v", err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema failed: %v", err)
	}

	configType := schemas.Provider.ValueType()
	config, err := tfprotov6.NewDynamicValue(configType, tftypes.NewValue(configType, map[string]tftypes.Value{
		"api_token": tftypes.NewValue(tftypes.String, "test-token"),
		"org":       tftypes.NewValue(tftypes.String, "test-org"),
		"api_url":   tftypes.NewValue(tftypes.String, apiURL),
		"timeout":   tftypes.NewValue(tftypes.Number, nil),
	}))
	if err != nil {
		t.Fatalf("failed to encode the provider configuration: %v", err)
	}
	resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{TerraformVersion: "1.14.0", Config: &config})
	if err != nil {
		t.Fatalf("ConfigureProvider failed: %v", err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("configuring the provider failed: %s: %s", d.Summary, d.Detail)
		}
	}
	return server, schemas
}

// An action is read by its number and takes its name from Kosli, so a rename
// made outside Terraform changes the identity on refresh. The read must
// accept that and report the new name, which then plans as a replacement.
func TestActionResource_Read_RenamedOutsideTerraform(t *testing.T) {
	ctx := context.Background()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v2/actions/test-org/7" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message": "not found"}`))
			return
		}
		w.Write([]byte(`{"name": "renamed-outside", "type": "env", "number": 7, "environments": ["prod"],
			"triggers": ["ON_NON_COMPLIANT_ENV"], "targets": [{"type": "EMAIL", "emails": ["a@example.com"]}],
			"created_by": "me", "is_created_from_slack_app": false, "last_modified_at": 1633123457.0}`))
	}))
	defer api.Close()

	server, schemas := configuredProviderServer(t, api.URL)
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatalf("GetResourceIdentitySchemas failed: %v", err)
	}

	stringSet := tftypes.Set{ElementType: tftypes.String}
	stringList := tftypes.List{ElementType: tftypes.String}
	stateType := schemas.ResourceSchemas["kosli_action"].ValueType()
	state, err := tfprotov6.NewDynamicValue(stateType, tftypes.NewValue(stateType, map[string]tftypes.Value{
		"name":             tftypes.NewValue(tftypes.String, "original-name"),
		"number":           tftypes.NewValue(tftypes.Number, 7),
		"environments":     tftypes.NewValue(stringList, []tftypes.Value{tftypes.NewValue(tftypes.String, "prod")}),
		"triggers":         tftypes.NewValue(stringList, []tftypes.Value{tftypes.NewValue(tftypes.String, "ON_NON_COMPLIANT_ENV")}),
		"emails":           tftypes.NewValue(stringSet, []tftypes.Value{tftypes.NewValue(tftypes.String, "a@example.com")}),
		"slack_webhooks":   tftypes.NewValue(stringSet, nil),
		"webhooks":         tftypes.NewValue(stringSet, nil),
		"created_by":       tftypes.NewValue(tftypes.String, "me"),
		"last_modified_at": tftypes.NewValue(tftypes.String, "2021-10-01T21:24:17Z"),
	}))
	if err != nil {
		t.Fatalf("failed to encode the prior state: %v", err)
	}
	identityType := identities.IdentitySchemas["kosli_action"].ValueType()
	identity, err := tfprotov6.NewDynamicValue(identityType, tftypes.NewValue(identityType, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "original-name"),
	}))
	if err != nil {
		t.Fatalf("failed to encode the prior identity: %v", err)
	}

	resp, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName:        "kosli_action",
		CurrentState:    &state,
		CurrentIdentity: &tfprotov6.ResourceIdentityData{IdentityData: &identity},
	})
	if err != nil {
		t.Fatalf("ReadResource failed: %v", err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("the refresh failed: %s: %s", d.Summary, d.Detail)
		}
	}

	newIdentity, err := resp.NewIdentity.IdentityData.Unmarshal(identityType)
	if err != nil {
		t.Fatalf("failed to decode the new identity: %v", err)
	}
	var identityAttrs map[string]tftypes.Value
	if err := newIdentity.As(&identityAttrs); err != nil {
		t.Fatalf("failed to read the new identity: %v", err)
	}
	var identityName string
	if err := identityAttrs["name"].As(&identityName); err != nil || identityName != "renamed-outside" {
		t.Errorf("identity name = %q (%v), want renamed-outside", identityName, err)
	}

	newState, err := resp.NewState.Unmarshal(stateType)
	if err != nil {
		t.Fatalf("failed to decode the new state: %v", err)
	}
	var stateAttrs map[string]tftypes.Value
	if err := newState.As(&stateAttrs); err != nil {
		t.Fatalf("failed to read the new state: %v", err)
	}
	var stateName string
	if err := stateAttrs["name"].As(&stateName); err != nil || stateName != "renamed-outside" {
		t.Errorf("state name = %q (%v), want renamed-outside", stateName, err)
	}
}

// Kosli finds a control by its identifier in any letter case and answers with
// the spelling it was created with. A refresh keeps the configured spelling in
// state and identity, so the control is neither replaced nor reported as a
// changed identity.
func TestControlResource_Read_KeepsConfiguredIdentifierSpelling(t *testing.T) {
	ctx := context.Background()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v2/controls/test-org/sdlc-001" {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message": "not found"}`))
			return
		}
		w.Write([]byte(`{"identifier": "SDLC-001", "name": "Code review", "description": "", "links": {},
			"version": 1, "created_at": 1633123457.0, "created_by": "me", "tags": {}, "archived": false,
			"policies_referencing": []}`))
	}))
	defer api.Close()

	server, schemas := configuredProviderServer(t, api.URL)
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatalf("GetResourceIdentitySchemas failed: %v", err)
	}

	stringMap := tftypes.Map{ElementType: tftypes.String}
	stateType := schemas.ResourceSchemas["kosli_control"].ValueType()
	state, err := tfprotov6.NewDynamicValue(stateType, tftypes.NewValue(stateType, map[string]tftypes.Value{
		"identifier":           tftypes.NewValue(tftypes.String, "sdlc-001"),
		"name":                 tftypes.NewValue(tftypes.String, "Code review"),
		"description":          tftypes.NewValue(tftypes.String, nil),
		"links":                tftypes.NewValue(stringMap, nil),
		"version":              tftypes.NewValue(tftypes.Number, 1),
		"created_at":           tftypes.NewValue(tftypes.String, "2021-10-01T21:24:17Z"),
		"created_by":           tftypes.NewValue(tftypes.String, "me"),
		"tags":                 tftypes.NewValue(stringMap, map[string]tftypes.Value{}),
		"policies_referencing": tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, []tftypes.Value{}),
	}))
	if err != nil {
		t.Fatalf("failed to encode the prior state: %v", err)
	}
	identityType := identities.IdentitySchemas["kosli_control"].ValueType()
	identity, err := tfprotov6.NewDynamicValue(identityType, tftypes.NewValue(identityType, map[string]tftypes.Value{
		"identifier": tftypes.NewValue(tftypes.String, "sdlc-001"),
	}))
	if err != nil {
		t.Fatalf("failed to encode the prior identity: %v", err)
	}

	resp, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName:        "kosli_control",
		CurrentState:    &state,
		CurrentIdentity: &tfprotov6.ResourceIdentityData{IdentityData: &identity},
	})
	if err != nil {
		t.Fatalf("ReadResource failed: %v", err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("the refresh failed: %s: %s", d.Summary, d.Detail)
		}
	}

	newIdentity, err := resp.NewIdentity.IdentityData.Unmarshal(identityType)
	if err != nil {
		t.Fatalf("failed to decode the new identity: %v", err)
	}
	var identityAttrs map[string]tftypes.Value
	if err := newIdentity.As(&identityAttrs); err != nil {
		t.Fatalf("failed to read the new identity: %v", err)
	}
	var identifier string
	if err := identityAttrs["identifier"].As(&identifier); err != nil || identifier != "sdlc-001" {
		t.Errorf("identity identifier = %q (%v), want sdlc-001", identifier, err)
	}

	newState, err := resp.NewState.Unmarshal(stateType)
	if err != nil {
		t.Fatalf("failed to decode the new state: %v", err)
	}
	var stateAttrs map[string]tftypes.Value
	if err := newState.As(&stateAttrs); err != nil {
		t.Fatalf("failed to read the new state: %v", err)
	}
	var stateIdentifier string
	if err := stateAttrs["identifier"].As(&stateIdentifier); err != nil || stateIdentifier != "sdlc-001" {
		t.Errorf("state identifier = %q (%v), want sdlc-001", stateIdentifier, err)
	}
}
