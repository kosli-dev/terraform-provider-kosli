package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

func TestControlResource_Metadata(t *testing.T) {
	r := &controlResource{}

	req := resource.MetadataRequest{ProviderTypeName: "kosli"}
	resp := &resource.MetadataResponse{}

	r.Metadata(context.TODO(), req, resp)

	expectedTypeName := "kosli_control"
	if resp.TypeName != expectedTypeName {
		t.Errorf("Expected TypeName %q, got %q", expectedTypeName, resp.TypeName)
	}
}

func TestControlResource_Schema(t *testing.T) {
	r := &controlResource{}

	resp := &resource.SchemaResponse{}
	r.Schema(context.TODO(), resource.SchemaRequest{}, resp)

	if resp.Schema.MarkdownDescription == "" {
		t.Error("Expected non-empty schema description")
	}

	attrs := resp.Schema.Attributes
	for _, attr := range []string{"identifier", "name", "description", "links", "version", "created_at", "created_by", "tags", "policies_referencing"} {
		if _, exists := attrs[attr]; !exists {
			t.Errorf("Expected attribute %q to exist in schema", attr)
		}
	}

	if !attrs["identifier"].IsRequired() {
		t.Error("Expected 'identifier' attribute to be required")
	}
	if !attrs["name"].IsRequired() {
		t.Error("Expected 'name' attribute to be required")
	}
	if !attrs["description"].IsOptional() {
		t.Error("Expected 'description' attribute to be optional")
	}
	if !attrs["links"].IsOptional() {
		t.Error("Expected 'links' attribute to be optional")
	}
	if !attrs["tags"].IsOptional() {
		t.Error("Expected 'tags' attribute to be optional")
	}
	for _, attr := range []string{"version", "created_at", "created_by", "tags", "policies_referencing"} {
		if !attrs[attr].IsComputed() {
			t.Errorf("Expected %q attribute to be computed", attr)
		}
	}
}

func TestControlResource_Configure(t *testing.T) {
	r := &controlResource{}

	resp := &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: nil}, resp)

	if resp.Diagnostics.HasError() {
		t.Error("Expected no errors when provider data is nil")
	}
	if r.client != nil {
		t.Error("Expected client to remain nil when provider data is nil")
	}
}

func TestControlResource_Configure_WrongType(t *testing.T) {
	r := &controlResource{}

	resp := &resource.ConfigureResponse{}
	r.Configure(context.TODO(), resource.ConfigureRequest{ProviderData: "wrong type"}, resp)

	if !resp.Diagnostics.HasError() {
		t.Error("Expected error when provider data is wrong type")
	}
}

func TestControlResource_IdentitySchema(t *testing.T) {
	r := &controlResource{}

	resp := &resource.IdentitySchemaResponse{}
	r.IdentitySchema(context.TODO(), resource.IdentitySchemaRequest{}, resp)

	attr, exists := resp.IdentitySchema.Attributes["identifier"]
	if !exists {
		t.Fatal("Expected 'identifier' attribute to exist in identity schema")
	}
	if !attr.IsRequiredForImport() {
		t.Error("Expected 'identifier' identity attribute to be required for import")
	}
	if attr.GetDescription() == "" {
		t.Error("Expected non-empty description on 'identifier' identity attribute")
	}
}

func TestSetControlIdentity_NilIdentity(t *testing.T) {
	// Terraform < 1.12 does not support resource identity; the response
	// identity is nil and setting it must be a silent no-op.
	var diags diag.Diagnostics
	setControlIdentity(context.TODO(), "SDLC-001", nil, &diags)
	if diags.HasError() {
		t.Errorf("expected no diagnostics for nil identity, got %v", diags)
	}
}

func TestControlResource_Implements(t *testing.T) {
	var _ resource.Resource = &controlResource{}
	var _ resource.ResourceWithImportState = &controlResource{}
	var _ resource.ResourceWithIdentity = &controlResource{}
}

func TestNewControlResource(t *testing.T) {
	r := NewControlResource()
	if r == nil {
		t.Fatal("Expected non-nil resource")
	}
	if _, ok := r.(*controlResource); !ok {
		t.Error("Expected resource to be of type *controlResource")
	}
}

func TestControlIdentifierRegexp(t *testing.T) {
	valid := []string{"SDLC-001", "a", "1control", "sdlc.review_v1~beta"}
	for _, id := range valid {
		if !controlIdentifierRegexp.MatchString(id) {
			t.Errorf("expected identifier %q to be valid", id)
		}
	}

	invalid := []string{"-leading-hyphen", ".leading-dot", "has space", "has/slash", ""}
	for _, id := range invalid {
		if controlIdentifierRegexp.MatchString(id) {
			t.Errorf("expected identifier %q to be invalid", id)
		}
	}
}

func TestMapControlToState(t *testing.T) {
	ctx := context.Background()

	// Empty description and links map to null to avoid drift; nil computed
	// collections normalize to empty.
	data := controlResourceModel{}
	var diags diag.Diagnostics
	mapControlToState(ctx, &client.Control{
		Identifier: "SDLC-001",
		Name:       "Binary provenance",
		Version:    1,
		CreatedAt:  1234567890,
		CreatedBy:  "user-123",
	}, &data, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}

	if data.Identifier.ValueString() != "SDLC-001" {
		t.Errorf("expected identifier 'SDLC-001', got %q", data.Identifier.ValueString())
	}
	if data.Name.ValueString() != "Binary provenance" {
		t.Errorf("expected name 'Binary provenance', got %q", data.Name.ValueString())
	}
	if !data.Description.IsNull() {
		t.Error("expected empty description to map to null")
	}
	if !data.Links.IsNull() {
		t.Error("expected empty links to map to null")
	}
	if data.Version.ValueInt64() != 1 {
		t.Errorf("expected version 1, got %d", data.Version.ValueInt64())
	}
	if data.CreatedAt.ValueString() != "2009-02-13T23:31:30Z" {
		t.Errorf("expected created_at '2009-02-13T23:31:30Z', got %q", data.CreatedAt.ValueString())
	}
	if data.Tags.IsNull() || len(data.Tags.Elements()) != 0 {
		t.Errorf("expected empty tags map, got %v", data.Tags)
	}
	if data.PoliciesReferencing.IsNull() || len(data.PoliciesReferencing.Elements()) != 0 {
		t.Errorf("expected empty policies_referencing list, got %v", data.PoliciesReferencing)
	}

	// Non-empty values should be preserved.
	data2 := controlResourceModel{}
	var diags2 diag.Diagnostics
	mapControlToState(ctx, &client.Control{
		Identifier:          "SDLC-001",
		Name:                "Binary provenance",
		Description:         "desc",
		Links:               map[string]string{"docs": "https://example.com"},
		Version:             2,
		Tags:                map[string]string{"framework": "finos-sdlc"},
		PoliciesReferencing: []string{"prod-policy"},
	}, &data2, &diags2)
	if diags2.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags2)
	}
	if data2.Description.ValueString() != "desc" {
		t.Errorf("expected description 'desc', got %q", data2.Description.ValueString())
	}
	if len(data2.Links.Elements()) != 1 {
		t.Errorf("expected 1 link, got %v", data2.Links)
	}
	if len(data2.Tags.Elements()) != 1 {
		t.Errorf("expected 1 tag, got %v", data2.Tags)
	}
	if len(data2.PoliciesReferencing.Elements()) != 1 {
		t.Errorf("expected 1 referencing policy, got %v", data2.PoliciesReferencing)
	}

	// Explicitly configured empty values must round-trip as-is (not be
	// normalized to null), or Terraform reports an inconsistent result.
	emptyLinks, d := types.MapValueFrom(ctx, types.StringType, map[string]string{})
	if d.HasError() {
		t.Fatalf("unexpected diagnostics: %v", d)
	}
	data3 := controlResourceModel{
		Description: types.StringValue(""),
		Links:       emptyLinks,
	}
	var diags3 diag.Diagnostics
	mapControlToState(ctx, &client.Control{
		Identifier: "SDLC-001",
		Name:       "Binary provenance",
	}, &data3, &diags3)
	if diags3.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags3)
	}
	if data3.Description.IsNull() {
		t.Error("expected explicitly configured empty description to stay \"\", got null")
	}
	if data3.Links.IsNull() {
		t.Error("expected explicitly configured empty links to stay {}, got null")
	}

	// Unknown prior values must normalize to null, not be treated as set.
	data4 := controlResourceModel{
		Description: types.StringUnknown(),
		Links:       types.MapUnknown(types.StringType),
	}
	var diags4 diag.Diagnostics
	mapControlToState(ctx, &client.Control{
		Identifier: "SDLC-001",
		Name:       "Binary provenance",
	}, &data4, &diags4)
	if diags4.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags4)
	}
	if !data4.Description.IsNull() {
		t.Error("expected unknown prior description to normalize to null")
	}
	if !data4.Links.IsNull() {
		t.Error("expected unknown prior links to normalize to null")
	}
}

// Each update of a control stores a new version, and the API returns that
// version's created_at and created_by. A plan modifier that pins the state
// value would make every update fail with an inconsistent result.
func TestControlResource_Schema_VersionFieldsAreNotPinned(t *testing.T) {
	r := &controlResource{}
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)

	for _, name := range []string{"created_at", "created_by"} {
		attr, ok := resp.Schema.Attributes[name].(schema.StringAttribute)
		if !ok {
			t.Fatalf("Expected %q to be a schema.StringAttribute, got %T", name, resp.Schema.Attributes[name])
		}
		if len(attr.PlanModifiers) != 0 {
			t.Errorf("Expected %q to have no plan modifiers, got %d", name, len(attr.PlanModifiers))
		}
	}
}

// fakePrivateState stands in for the framework's private state, which cannot
// be built outside the framework.
type fakePrivateState map[string][]byte

func (p fakePrivateState) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return p[key], nil
}

func (p fakePrivateState) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	p[key] = value
	return nil
}

func controlLinks(t *testing.T, links map[string]string) types.Map {
	t.Helper()
	value, diags := types.MapValueFrom(context.Background(), types.StringType, links)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return value
}

// refreshControl runs the mapping steps of Read: prior is the state before the
// refresh and private the resource's private state, which is updated in place.
func refreshControl(t *testing.T, control *client.Control, prior controlResourceModel, private fakePrivateState) controlResourceModel {
	t.Helper()
	ctx := context.Background()
	var diags diag.Diagnostics

	data := prior
	seen := loadControlAPIValues(ctx, private, &diags)
	mapControlToState(ctx, control, &data, &diags)
	keepConfiguredControlValues(ctx, control, seen, prior, &data, &diags)
	storeControlAPIValues(ctx, private, control, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return data
}

// applyControl runs the mapping steps of Create and Update: planned is the
// plan and control the API's answer to it.
func applyControl(t *testing.T, control *client.Control, planned controlResourceModel, private fakePrivateState) controlResourceModel {
	t.Helper()
	ctx := context.Background()
	var diags diag.Diagnostics

	data := planned
	mapControlToState(ctx, control, &data, &diags)
	keepPlannedControlValues(planned, &data)
	storeControlAPIValues(ctx, private, control, &diags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return data
}

// The configuration of issue #359 and the API's normalized answer to it.
func normalizedControlFixture(t *testing.T) (controlResourceModel, *client.Control) {
	t.Helper()
	planned := controlResourceModel{
		Identifier:  types.StringValue("CTRL-004"),
		Name:        types.StringValue("  Trim Check "),
		Description: types.StringValue("This text ends in a newline.\n"),
		Links: controlLinks(t, map[string]string{
			"docs":    "https://example.com/docs/",
			"runbook": "https://Example.com/runbook",
		}),
	}
	control := &client.Control{
		Identifier:  "CTRL-004",
		Name:        "Trim Check",
		Description: "This text ends in a newline.",
		Links: map[string]string{
			"docs":    "https://example.com/docs",
			"runbook": "https://example.com/runbook",
		},
		Version: 1,
	}
	return planned, control
}

func assertControlValues(t *testing.T, got, want controlResourceModel) {
	t.Helper()
	if !got.Name.Equal(want.Name) {
		t.Errorf("name: got %s, want %s", got.Name, want.Name)
	}
	if !got.Description.Equal(want.Description) {
		t.Errorf("description: got %s, want %s", got.Description, want.Description)
	}
	if !got.Links.Equal(want.Links) {
		t.Errorf("links: got %s, want %s", got.Links, want.Links)
	}
}

// TestControl_ApplyKeepsPlannedValues covers the "Provider produced
// inconsistent result after apply" half of issue #359.
func TestControl_ApplyKeepsPlannedValues(t *testing.T) {
	planned, control := normalizedControlFixture(t)

	state := applyControl(t, control, planned, fakePrivateState{})

	assertControlValues(t, state, planned)
	if state.Version.ValueInt64() != 1 {
		t.Errorf("expected computed attributes from the API, got version %s", state.Version)
	}
}

// TestControl_ApplyKeepsUnsetAndEmptyValues verifies null and empty planned
// values survive an API answer of "" and no links.
func TestControl_ApplyKeepsUnsetAndEmptyValues(t *testing.T) {
	control := &client.Control{Identifier: "CTRL-004", Name: "Trim Check"}

	for name, planned := range map[string]controlResourceModel{
		"unset": {
			Name:        types.StringValue("Trim Check"),
			Description: types.StringNull(),
			Links:       types.MapNull(types.StringType),
		},
		"empty": {
			Name:        types.StringValue("Trim Check"),
			Description: types.StringValue(""),
			Links:       controlLinks(t, map[string]string{}),
		},
	} {
		t.Run(name, func(t *testing.T) {
			private := fakePrivateState{}
			state := applyControl(t, control, planned, private)
			assertControlValues(t, state, planned)

			refreshed := refreshControl(t, control, state, private)
			assertControlValues(t, refreshed, planned)
		})
	}
}

// TestControl_RefreshKeepsConfiguredSpelling covers the "next plan says No
// changes" half of issue #359: a refresh must not replace the configured
// spelling with the API's.
func TestControl_RefreshKeepsConfiguredSpelling(t *testing.T) {
	planned, control := normalizedControlFixture(t)
	private := fakePrivateState{}
	state := applyControl(t, control, planned, private)

	for i := 0; i < 2; i++ {
		state = refreshControl(t, control, state, private)
		assertControlValues(t, state, planned)
	}
}

// TestControl_RefreshDetectsDrift verifies a value changed in Kosli replaces
// the configured one, and only that value.
func TestControl_RefreshDetectsDrift(t *testing.T) {
	planned, control := normalizedControlFixture(t)
	private := fakePrivateState{}
	state := applyControl(t, control, planned, private)

	changed := *control
	changed.Name = "Renamed in Kosli"
	changed.Description = "Rewritten in Kosli"
	// The runbook link is removed in Kosli and another one added.
	changed.Links = map[string]string{
		"docs":  "https://example.com/docs",
		"added": "https://example.com/added",
	}
	state = refreshControl(t, &changed, state, private)

	assertControlValues(t, state, controlResourceModel{
		Name:        types.StringValue("Renamed in Kosli"),
		Description: types.StringValue("Rewritten in Kosli"),
		Links: controlLinks(t, map[string]string{
			// Unchanged in Kosli, so the configured spelling stays.
			"docs":  "https://example.com/docs/",
			"added": "https://example.com/added",
		}),
	})

	// A configured link changed in Kosli.
	changed.Links = map[string]string{"docs": "https://example.com/elsewhere"}
	state = refreshControl(t, &changed, state, private)
	want := controlLinks(t, map[string]string{"docs": "https://example.com/elsewhere"})
	if !state.Links.Equal(want) {
		t.Errorf("links: got %s, want %s", state.Links, want)
	}

	// Cleared in Kosli.
	changed.Description = ""
	changed.Links = nil
	state = refreshControl(t, &changed, state, private)
	if !state.Description.IsNull() {
		t.Errorf("expected a cleared description to read as null, got %s", state.Description)
	}
	if len(state.Links.Elements()) != 0 {
		t.Errorf("expected cleared links to read as empty, got %s", state.Links)
	}
}

// TestControl_RefreshWithoutRecord verifies a refresh with no private record
// (after an import, or of state from an earlier provider version) takes the
// API's values and starts the record.
func TestControl_RefreshWithoutRecord(t *testing.T) {
	_, control := normalizedControlFixture(t)
	private := fakePrivateState{}

	state := refreshControl(t, control, controlResourceModel{Identifier: types.StringValue("CTRL-004")}, private)

	assertControlValues(t, state, controlResourceModel{
		Name:        types.StringValue(control.Name),
		Description: types.StringValue(control.Description),
		Links:       controlLinks(t, control.Links),
	})
	if len(private[controlAPIValuesKey]) == 0 {
		t.Error("expected the API values to be recorded in private state")
	}
}

// TestLoadControlAPIValues_Unreadable verifies a record that does not decode
// counts as no record.
func TestLoadControlAPIValues_Unreadable(t *testing.T) {
	var diags diag.Diagnostics
	values := loadControlAPIValues(context.Background(), fakePrivateState{controlAPIValuesKey: []byte("not json")}, &diags)
	if values != nil || diags.HasError() {
		t.Errorf("expected no record and no diagnostics, got %v, %v", values, diags)
	}
}

func TestMapControlToState_IdentifierSpelling(t *testing.T) {
	tests := []struct {
		name  string
		prior types.String
		api   string
		want  string
	}{
		{"a spelling that differs only in case is kept", types.StringValue("sdlc-001"), "SDLC-001", "sdlc-001"},
		{"the same spelling is kept", types.StringValue("SDLC-001"), "SDLC-001", "SDLC-001"},
		{"no prior value takes the API's spelling", types.StringNull(), "SDLC-001", "SDLC-001"},
		{"an unknown prior value takes the API's spelling", types.StringUnknown(), "SDLC-001", "SDLC-001"},
		{"a different identifier takes the API's value", types.StringValue("sdlc-002"), "SDLC-001", "SDLC-001"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			data := controlResourceModel{Identifier: tt.prior}
			mapControlToState(context.Background(), &client.Control{Identifier: tt.api, Name: "n"}, &data, &diags)
			if diags.HasError() {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
			if got := data.Identifier.ValueString(); got != tt.want {
				t.Errorf("identifier = %q, want %q", got, tt.want)
			}
		})
	}
}

// A change of case addresses the same control in Kosli, so only a different
// identifier may plan a replacement.
func TestControlResource_Identifier_ReplacedOnlyForADifferentControl(t *testing.T) {
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	NewControlResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	attr := schemaResp.Schema.Attributes["identifier"].(schema.StringAttribute)
	if len(attr.PlanModifiers) != 1 {
		t.Fatalf("expected one plan modifier on identifier, got %d", len(attr.PlanModifiers))
	}
	// The modifier acts only on an update, which it tells by a state and a
	// plan that are both present.
	objectType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attrs := map[string]tftypes.Value{}
	for name, attrType := range objectType.AttributeTypes {
		attrs[name] = tftypes.NewValue(attrType, nil)
	}
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, attrs)}

	for _, tt := range []struct {
		name, state, plan string
		wantReplace       bool
	}{
		{"case only", "SDLC-001", "sdlc-001", false},
		{"different control", "SDLC-001", "SDLC-002", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := &planmodifier.StringResponse{PlanValue: types.StringValue(tt.plan)}
			attr.PlanModifiers[0].PlanModifyString(ctx, planmodifier.StringRequest{
				State:       state,
				Plan:        tfsdk.Plan{Schema: schemaResp.Schema, Raw: state.Raw},
				StateValue:  types.StringValue(tt.state),
				PlanValue:   types.StringValue(tt.plan),
				ConfigValue: types.StringValue(tt.plan),
			}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
			}
			if resp.RequiresReplace != tt.wantReplace {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, tt.wantReplace)
			}
		})
	}
}
