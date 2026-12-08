package provider

import (
	"context"
	"math/big"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestTimestampToState(t *testing.T) {
	// Zero means "never" and maps to null.
	if v := timestampToState(0); !v.IsNull() {
		t.Errorf("expected null for 0, got %q", v.ValueString())
	}

	// Whole seconds render as RFC3339 UTC.
	want := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	if v := timestampToState(float64(want.Unix())); v.ValueString() != "2100-01-01T00:00:00Z" {
		t.Errorf("expected '2100-01-01T00:00:00Z', got %q", v.ValueString())
	}

	// Fractional seconds are truncated by the RFC3339 (second-precision) layout.
	if v := timestampToState(1234567890.5); v.ValueString() != "2009-02-13T23:31:30Z" {
		t.Errorf("expected '2009-02-13T23:31:30Z', got %q", v.ValueString())
	}
}

func TestTimestampToRFC3339State(t *testing.T) {
	if v := timestampToRFC3339State(0); !v.IsNull() {
		t.Errorf("expected null for 0, got %q", v.ValueString())
	}

	v := timestampToRFC3339State(4102444800)
	tm, diags := v.ValueRFC3339Time()
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if !tm.Equal(time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("expected 2100-01-01T00:00:00Z, got %v", tm)
	}
}

func TestWholeSecondTimestampValidator(t *testing.T) {
	cases := []struct {
		value   types.String
		wantErr bool
	}{
		{types.StringValue("2100-01-01T00:00:00Z"), false},
		{types.StringValue("2100-01-01T10:00:00+01:00"), false},
		// Sub-second precision can never round-trip (API stores whole seconds)
		// and would force a replacement on every plan.
		{types.StringValue("2100-01-01T00:00:00.5Z"), true},
		{types.StringValue("2100-01-01T00:00:00.000000001Z"), true},
		// Malformed values are left to the timetypes.RFC3339 type to report.
		{types.StringValue("not-a-timestamp"), false},
		{types.StringNull(), false},
		{types.StringUnknown(), false},
	}

	for _, tc := range cases {
		req := validator.StringRequest{
			Path:        path.Root("expires_at"),
			ConfigValue: tc.value,
		}
		resp := &validator.StringResponse{}
		wholeSecondTimestampValidator{}.ValidateString(context.Background(), req, resp)

		if resp.Diagnostics.HasError() != tc.wantErr {
			t.Errorf("value %v: expected error=%t, got error=%t (%v)", tc.value, tc.wantErr, resp.Diagnostics.HasError(), resp.Diagnostics)
		}
	}
}

func TestUpgradeUnixTimestamps(t *testing.T) {
	tests := []struct {
		name    string
		state   string
		attrs   []string
		want    string
		wantErr bool
	}{
		{
			name:  "whole seconds",
			state: `{"last_modified_at":1633123457,"name":"a"}`,
			attrs: []string{"last_modified_at"},
			want:  `{"last_modified_at":"2021-10-01T21:24:17Z","name":"a"}`,
		},
		{
			name:  "fractional seconds are dropped, as timestampToState does",
			state: `{"last_modified_at":1633123457.75,"name":"a"}`,
			attrs: []string{"last_modified_at"},
			want:  `{"last_modified_at":"2021-10-01T21:24:17Z","name":"a"}`,
		},
		{
			name:  "exponent notation",
			state: `{"created_at":1.7e9}`,
			attrs: []string{"created_at"},
			want:  `{"created_at":"2023-11-14T22:13:20Z"}`,
		},
		{
			name:  "zero becomes null",
			state: `{"created_at":0,"name":"a"}`,
			attrs: []string{"created_at"},
			want:  `{"created_at":null,"name":"a"}`,
		},
		{
			name:  "null stays null",
			state: `{"created_at":null,"name":"a"}`,
			attrs: []string{"created_at"},
			want:  `{"created_at":null,"name":"a"}`,
		},
		{
			name:  "already a string is left alone",
			state: `{"created_at":"2021-10-01T21:24:17Z"}`,
			attrs: []string{"created_at"},
			want:  `{"created_at":"2021-10-01T21:24:17Z"}`,
		},
		{
			name:  "absent attribute is not added",
			state: `{"name":"a"}`,
			attrs: []string{"created_at"},
			want:  `{"name":"a"}`,
		},
		{
			name:  "other attributes pass through untouched",
			state: `{"emails":["a@example.com"],"last_modified_at":1,"number":9007199254740993,"webhook_url":null,"webhooks":null}`,
			attrs: []string{"last_modified_at"},
			want:  `{"emails":["a@example.com"],"last_modified_at":"1970-01-01T00:00:01Z","number":9007199254740993,"webhook_url":null,"webhooks":null}`,
		},
		{
			name:    "a boolean is not a timestamp",
			state:   `{"created_at":true}`,
			attrs:   []string{"created_at"},
			wantErr: true,
		},
		{
			name:    "an object is not a timestamp",
			state:   `{"created_at":{"seconds":1}}`,
			attrs:   []string{"created_at"},
			wantErr: true,
		},
		{
			name:    "state that is not an object",
			state:   `[1,2]`,
			attrs:   []string{"created_at"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := upgradeUnixTimestamps([]byte(tt.state), tt.attrs)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %s", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

// upgradeThroughProvider sends a stored state to the provider's
// UpgradeResourceState RPC, the call Terraform makes before it reads a state
// written by an older schema version, and decodes the result with the current
// schema.
func upgradeThroughProvider(t *testing.T, typeName string, version int64, stateJSON string) map[string]tftypes.Value {
	t.Helper()
	ctx := context.Background()

	server, err := testAccProtoV6ProviderFactories["kosli"]()
	if err != nil {
		t.Fatalf("failed to start the provider server: %v", err)
	}

	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema failed: %v", err)
	}
	resourceSchema, ok := schemaResp.ResourceSchemas[typeName]
	if !ok {
		t.Fatalf("the provider has no resource %s", typeName)
	}

	resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: typeName,
		Version:  version,
		RawState: &tfprotov6.RawState{JSON: []byte(stateJSON)},
	})
	if err != nil {
		t.Fatalf("UpgradeResourceState failed: %v", err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("upgrade returned an error: %s: %s", d.Summary, d.Detail)
		}
	}

	upgraded, err := resp.UpgradedState.Unmarshal(resourceSchema.ValueType())
	if err != nil {
		t.Fatalf("the upgraded state does not fit the current schema: %v", err)
	}
	var attrs map[string]tftypes.Value
	if err := upgraded.As(&attrs); err != nil {
		t.Fatalf("failed to read the upgraded state: %v", err)
	}
	return attrs
}

func assertStringAttr(t *testing.T, attrs map[string]tftypes.Value, name, want string) {
	t.Helper()
	var got string
	if err := attrs[name].As(&got); err != nil {
		t.Fatalf("%s is not a string: %v", name, err)
	}
	if got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}

// The state below is what provider v0.14.1 stored for a kosli_action.
func TestActionResource_UpgradeStateFromV0(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 0,
		`{"created_by": "me", "emails": ["a@example.com"], "environments": ["prod"], "last_modified_at": 1633123457.75, "name": "up1", "number": 2, "slack_webhooks": ["https://hooks.slack.com/x"], "triggers": ["ON_NON_COMPLIANT_ENV"], "webhook_url": null, "webhooks": null}`)

	assertStringAttr(t, attrs, "last_modified_at", "2021-10-01T21:24:17Z")
	assertStringAttr(t, attrs, "name", "up1")
	assertStringAttr(t, attrs, "created_by", "me")

	var number big.Float
	if err := attrs["number"].As(&number); err != nil {
		t.Fatalf("number is not a number: %v", err)
	}
	if got, _ := number.Int64(); got != 2 {
		t.Errorf("number = %d, want 2", got)
	}
	if !attrs["webhook_url"].IsNull() || !attrs["webhooks"].IsNull() {
		t.Errorf("expected webhook_url and webhooks to stay null")
	}
	var emails []tftypes.Value
	if err := attrs["emails"].As(&emails); err != nil || len(emails) != 1 {
		t.Errorf("expected one email to survive the upgrade, got %v (%v)", emails, err)
	}
}

func TestPolicyResource_UpgradeStateFromV0(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_policy", 0,
		`{"content": "_schema: https://kosli.com/schemas/policy/environment/v1\n", "created_at": 1700000000.5, "description": "prod rules", "latest_version": 3, "name": "prod-policy"}`)

	assertStringAttr(t, attrs, "created_at", "2023-11-14T22:13:20Z")
	assertStringAttr(t, attrs, "name", "prod-policy")
	assertStringAttr(t, attrs, "description", "prod rules")
	assertStringAttr(t, attrs, "content", "_schema: https://kosli.com/schemas/policy/environment/v1\n")

	var version big.Float
	if err := attrs["latest_version"].As(&version); err != nil {
		t.Fatalf("latest_version is not a number: %v", err)
	}
	if got, _ := version.Int64(); got != 3 {
		t.Errorf("latest_version = %d, want 3", got)
	}
}

// Version 0 stored 0 for a policy whose created_at the API reported as null.
func TestPolicyResource_UpgradeStateFromV0_ZeroCreatedAt(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_policy", 0,
		`{"content": "x", "created_at": 0, "description": null, "latest_version": 1, "name": "prod-policy"}`)

	if !attrs["created_at"].IsNull() {
		t.Errorf("expected created_at to be null, got %v", attrs["created_at"])
	}
	assertStringAttr(t, attrs, "name", "prod-policy")
}

// A current-version state must not go through the version 0 upgrader.
func TestActionResource_CurrentStateIsNotUpgraded(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 1,
		`{"created_by": "me", "emails": null, "environments": ["prod"], "last_modified_at": "2021-10-01T21:24:17Z", "name": "up1", "number": 2, "slack_webhooks": null, "triggers": ["ON_NON_COMPLIANT_ENV"], "webhook_url": "https://example.com/hook", "webhooks": null}`)

	assertStringAttr(t, attrs, "last_modified_at", "2021-10-01T21:24:17Z")
	assertStringAttr(t, attrs, "webhook_url", "https://example.com/hook")
}
