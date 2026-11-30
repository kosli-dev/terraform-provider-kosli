package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

// badRequestServer answers 400 and not 5xx, which the client would retry.
func badRequestServer(t *testing.T) *httptest.Server {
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
			c, state := goneTestState(t, build(nil), badRequestServer(t))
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

func TestIsArchivedTypeError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"create over archived", &client.APIError{StatusCode: 403, Message: "Cannot update archived custom attestation-type 'gone'"}, true},
		{"archive twice", &client.APIError{StatusCode: 403, Message: "Custom attestation type 'gone is already archived"}, true},
		{"no permission", &client.APIError{StatusCode: 403, Message: "User 'bot' doesn't have permission to archive custom attestation type 'gone'"}, false},
		{"not found", &client.APIError{StatusCode: 404, Message: "Custom attestation type 'gone' does not exist for org 'test-org'"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isArchivedTypeError(tt.err); got != tt.want {
				t.Errorf("isArchivedTypeError(%q) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func forbiddenServer(t *testing.T, message string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]string{"message": message})
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCustomAttestationTypeResource_Delete_AlreadyArchivedSucceeds(t *testing.T) {
	ctx := context.Background()
	c, state := goneTestState(t, &customAttestationTypeResource{}, forbiddenServer(t, "Custom attestation type 'gone is already archived"))
	resp := &resource.DeleteResponse{State: state}

	(&customAttestationTypeResource{client: c}).Delete(ctx, resource.DeleteRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics.Errors())
	}
}

func TestCustomAttestationTypeResource_Delete_NoPermissionFails(t *testing.T) {
	ctx := context.Background()
	c, state := goneTestState(t, &customAttestationTypeResource{}, forbiddenServer(t, "User 'bot' doesn't have permission to archive custom attestation type 'gone'"))
	resp := &resource.DeleteResponse{State: state}

	(&customAttestationTypeResource{client: c}).Delete(ctx, resource.DeleteRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic for a permission failure")
	}
}

func TestCustomAttestationTypeResource_Create_ArchivedNameAddsHint(t *testing.T) {
	ctx := context.Background()
	r := &customAttestationTypeResource{}
	c, state := goneTestState(t, r, forbiddenServer(t, "Cannot update archived custom attestation-type 'gone'"))
	resp := &resource.CreateResponse{State: state}

	(&customAttestationTypeResource{client: c}).Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "use a different `name`") {
		t.Errorf("expected the archived-name hint, got: %s", detail)
	}
}
