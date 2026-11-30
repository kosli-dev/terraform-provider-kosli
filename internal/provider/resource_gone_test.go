package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// goneTestState builds a state for r holding only a name, and the client r
// needs to call server.
func goneTestState(t *testing.T, r resource.Resource, server *httptest.Server) (*client.Client, tfsdk.State) {
	t.Helper()
	ctx := context.Background()

	c, err := client.NewClient("test-token", "test-org", client.WithBaseURL(server.URL))
	if err != nil {
		t.Fatalf("unexpected error creating client: %v", err)
	}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	return c, tfsdk.State{Schema: schemaResp.Schema, Raw: rawWithOnlyName(ctx, schemaResp.Schema, "gone")}
}

func rawWithOnlyName(ctx context.Context, s schema.Schema, name string) tftypes.Value {
	objectType := s.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for attr, attrType := range objectType.AttributeTypes {
		values[attr] = tftypes.NewValue(attrType, nil)
	}
	values["name"] = tftypes.NewValue(tftypes.String, name)
	return tftypes.NewValue(objectType, values)
}

func notFoundServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"message": "Environment named 'gone' has been archived for organization 'test-org'"}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func serverErrorServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message": "bad request"}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// goneResources are the resources whose object Kosli stops returning once it
// is archived, each built around a client.
var goneResources = map[string]func(*client.Client) resource.Resource{
	"environment":             func(c *client.Client) resource.Resource { return &environmentResource{client: c} },
	"logical_environment":     func(c *client.Client) resource.Resource { return &logicalEnvironmentResource{client: c} },
	"custom_attestation_type": func(c *client.Client) resource.Resource { return &customAttestationTypeResource{client: c} },
}

func TestResourceRead_NotFoundRemovesFromState(t *testing.T) {
	for name, build := range goneResources {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, state := goneTestState(t, build(nil), notFoundServer(t))
			resp := &resource.ReadResponse{State: state}

			build(c).Read(ctx, resource.ReadRequest{State: state}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
			}
			if !resp.State.Raw.IsNull() {
				t.Errorf("expected the resource to be removed from state, got %v", resp.State.Raw)
			}
		})
	}
}

func TestResourceRead_OtherErrorKeepsState(t *testing.T) {
	for name, build := range goneResources {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, state := goneTestState(t, build(nil), serverErrorServer(t))
			resp := &resource.ReadResponse{State: state}

			build(c).Read(ctx, resource.ReadRequest{State: state}, resp)

			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error diagnostic")
			}
			if resp.State.Raw.IsNull() {
				t.Error("expected the resource to stay in state")
			}
		})
	}
}

func TestResourceDelete_NotFoundSucceeds(t *testing.T) {
	for name, build := range goneResources {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, state := goneTestState(t, build(nil), notFoundServer(t))
			resp := &resource.DeleteResponse{State: state}

			build(c).Delete(ctx, resource.DeleteRequest{State: state}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
			}
		})
	}
}

func TestCustomAttestationTypeResource_Read_ArchivedRemovesFromState(t *testing.T) {
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"name": "gone", "description": "", "archived": true, "org": "test-org",
			"versions": []map[string]any{{"version": 1, "timestamp": 1.0, "type_schema": "", "jq_rules": []string{}, "created_by": "me"}},
		})
	}))
	defer server.Close()

	c, state := goneTestState(t, &customAttestationTypeResource{}, server)
	resp := &resource.ReadResponse{State: state}

	(&customAttestationTypeResource{client: c}).Read(ctx, resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
	if !resp.State.Raw.IsNull() {
		t.Errorf("expected the archived type to be removed from state, got %v", resp.State.Raw)
	}
}
