package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// readDataSourceByName runs a data source's Read for name "subject" against a
// server that answers every request with body, and returns the state it set.
func readDataSourceByName(t *testing.T, build func(*client.Client) datasource.DataSource, body any) tfsdk.State {
	t.Helper()
	ctx := context.Background()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(server.Close)

	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}
	d := build(c)

	schemaResp := &datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, schemaResp)
	objectType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for attr, attrType := range objectType.AttributeTypes {
		values[attr] = tftypes.NewValue(attrType, nil)
	}
	values["name"] = tftypes.NewValue(tftypes.String, "subject")
	raw := tftypes.NewValue(objectType, values)

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	return resp.State
}

func TestEnvironmentDataSource_Read_Timestamps(t *testing.T) {
	build := func(c *client.Client) datasource.DataSource { return &environmentDataSource{client: c} }
	environment := func(lastReportedAt any) map[string]any {
		return map[string]any{
			"org": "test-org", "name": "subject", "type": "K8S", "description": "",
			"last_modified_at": 1640000000.123456, "last_reported_at": lastReportedAt,
			"state": nil, "tags": map[string]string{}, "policies": []any{},
		}
	}

	t.Run("reported", func(t *testing.T) {
		var data environmentDataSourceModel
		state := readDataSourceByName(t, build, environment(1640000100.654321))
		if d := state.Get(context.Background(), &data); d.HasError() {
			t.Fatalf("failed to read state: %v", d)
		}
		if got := data.LastModifiedAt; !got.Equal(types.StringValue("2021-12-20T11:33:20Z")) {
			t.Errorf("last_modified_at = %s, want 2021-12-20T11:33:20Z", got)
		}
		if got := data.LastReportedAt; !got.Equal(types.StringValue("2021-12-20T11:35:00Z")) {
			t.Errorf("last_reported_at = %s, want 2021-12-20T11:35:00Z", got)
		}
	})

	t.Run("never reported", func(t *testing.T) {
		var data environmentDataSourceModel
		state := readDataSourceByName(t, build, environment(nil))
		if d := state.Get(context.Background(), &data); d.HasError() {
			t.Fatalf("failed to read state: %v", d)
		}
		if !data.LastReportedAt.IsNull() {
			t.Errorf("last_reported_at = %s, want null", data.LastReportedAt)
		}
	})
}

func TestLogicalEnvironmentDataSource_Read_Timestamp(t *testing.T) {
	var data logicalEnvironmentDataSourceModel
	state := readDataSourceByName(t,
		func(c *client.Client) datasource.DataSource { return &logicalEnvironmentDataSource{client: c} },
		map[string]any{
			"org": "test-org", "name": "subject", "type": "logical", "description": "",
			"last_modified_at": 1640000000.123456, "last_reported_at": nil,
			"state": nil, "tags": map[string]string{}, "included_environments": []string{"prod"},
		})
	if d := state.Get(context.Background(), &data); d.HasError() {
		t.Fatalf("failed to read state: %v", d)
	}
	if got := data.LastModifiedAt; !got.Equal(types.StringValue("2021-12-20T11:33:20Z")) {
		t.Errorf("last_modified_at = %s, want 2021-12-20T11:33:20Z", got)
	}
}

func TestPolicyDataSource_Read_Timestamp(t *testing.T) {
	var data policyDataSourceModel
	state := readDataSourceByName(t,
		func(c *client.Client) datasource.DataSource { return &policyDataSource{client: c} },
		map[string]any{
			"name": "subject", "description": "", "created_at": 1700000000.5,
			"versions": []map[string]any{{"version": 1, "timestamp": 1700000000.5, "policy_yaml": "x"}},
		})
	if d := state.Get(context.Background(), &data); d.HasError() {
		t.Fatalf("failed to read state: %v", d)
	}
	if got := data.CreatedAt; !got.Equal(types.StringValue("2023-11-14T22:13:20Z")) {
		t.Errorf("created_at = %s, want 2023-11-14T22:13:20Z", got)
	}
}

func TestActionDataSource_Read_Timestamp(t *testing.T) {
	var data actionDataSourceModel
	state := readDataSourceByName(t,
		func(c *client.Client) datasource.DataSource { return &actionDataSource{client: c} },
		[]map[string]any{{
			"name": "subject", "type": "env", "number": 2, "environments": []string{"prod"},
			"triggers": []string{"ON_NON_COMPLIANT_ENV"}, "targets": []any{},
			"created_by": "me", "is_created_from_slack_app": false, "last_modified_at": 1633123457.75,
		}})
	if d := state.Get(context.Background(), &data); d.HasError() {
		t.Fatalf("failed to read state: %v", d)
	}
	if got := data.LastModifiedAt; !got.Equal(types.StringValue("2021-10-01T21:24:17Z")) {
		t.Errorf("last_modified_at = %s, want 2021-10-01T21:24:17Z", got)
	}
}
