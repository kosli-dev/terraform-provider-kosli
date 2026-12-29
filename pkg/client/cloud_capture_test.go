package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newCloudCaptureTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client, err := NewClient("test-token", "test-org",
		WithBaseURL(server.URL),
		WithAPIPath(""),
	)
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	return client
}

const cloudCaptureEnabledSettingsJSON = `{
	"enabled": true,
	"default_regions": {"aws": ["eu-west-1", "us-east-1"]},
	"scan_interval_minutes": 15,
	"skip_tags": {"aws": [{"key": "kosli-capture", "value": "false"}]},
	"opt_in_tags": {"aws": [{"key": "kosli-capture-s3", "value": "true"}]},
	"dry_run": true,
	"environment_name_template": "{account}-{region}-{service}-{resource}",
	"status": "enabled",
	"external_id": "kosli-0123456789abcdef0123456789abcdef",
	"trusted_principal_arn": "arn:aws:iam::111122223333:root",
	"azure_client_id": "0b0f2a4c-8f0e-4c7b-9a67-3a1f6f1d2c3b",
	"gcp_role_arn": "arn:aws:iam::111122223333:role/cloud-capture-gcp-test-org"
}`

func TestGetCloudCaptureConfig_Enabled(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/cloud-capture/test-org" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"settings": ` + cloudCaptureEnabledSettingsJSON + `,
			"cloud_accounts": [
				{
					"cloud_provider": "aws",
					"cloud_account_id": "123456789012",
					"account_name": "staging",
					"role_arn": "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole",
					"regions": ["eu-west-1"],
					"services": ["ecs", "lambda"],
					"dry_run": false
				}
			]
		}`))
	})

	config, err := client.GetCloudCaptureConfig(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	settings := config.Settings
	if !settings.Enabled || settings.Status != CloudCaptureStatusEnabled {
		t.Errorf("expected enabled settings, got enabled=%v status=%q", settings.Enabled, settings.Status)
	}
	if got := settings.DefaultRegions[CloudProviderAWS]; len(got) != 2 || got[0] != "eu-west-1" || got[1] != "us-east-1" {
		t.Errorf("unexpected default regions: %v", settings.DefaultRegions)
	}
	if settings.ScanIntervalMinutes != 15 {
		t.Errorf("expected scan interval 15, got %d", settings.ScanIntervalMinutes)
	}
	if got := settings.SkipTags[CloudProviderAWS]; len(got) != 1 || got[0] != (CloudCaptureTag{Key: "kosli-capture", Value: "false"}) {
		t.Errorf("unexpected skip tags: %v", settings.SkipTags)
	}
	if got := settings.OptInTags[CloudProviderAWS]; len(got) != 1 || got[0] != (CloudCaptureTag{Key: "kosli-capture-s3", Value: "true"}) {
		t.Errorf("unexpected opt-in tags: %v", settings.OptInTags)
	}
	if !settings.DryRun {
		t.Error("expected dry_run true")
	}
	if settings.EnvironmentNameTemplate == nil || *settings.EnvironmentNameTemplate != "{account}-{region}-{service}-{resource}" {
		t.Errorf("unexpected environment name template: %v", settings.EnvironmentNameTemplate)
	}
	if settings.ExternalID == nil || *settings.ExternalID != "kosli-0123456789abcdef0123456789abcdef" {
		t.Errorf("unexpected external id: %v", settings.ExternalID)
	}
	if settings.TrustedPrincipalARN == nil || *settings.TrustedPrincipalARN != "arn:aws:iam::111122223333:root" {
		t.Errorf("unexpected trusted principal: %v", settings.TrustedPrincipalARN)
	}
	if settings.AzureClientID == nil || settings.GCPRoleARN == nil {
		t.Errorf("expected azure client id and gcp role arn, got %v and %v", settings.AzureClientID, settings.GCPRoleARN)
	}

	if len(config.CloudAccounts) != 1 {
		t.Fatalf("expected 1 cloud account, got %d", len(config.CloudAccounts))
	}
	account := config.CloudAccounts[0]
	if account.CloudProvider != CloudProviderAWS || account.CloudAccountID != "123456789012" || account.AccountName != "staging" {
		t.Errorf("unexpected account: %+v", account)
	}
	if account.TenantID != "" || account.WorkloadIdentityProvider != "" || account.ServiceAccount != "" {
		t.Errorf("expected the other clouds' credentials to be empty, got %+v", account)
	}
}

// An organization that never enabled Cloud Capture answers 200 with defaults
// and no external ID.
func TestGetCloudCaptureConfig_NeverEnabled(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"settings": {
				"enabled": false,
				"default_regions": {},
				"scan_interval_minutes": 5,
				"skip_tags": {},
				"opt_in_tags": {},
				"dry_run": false,
				"status": "never_enabled",
				"trusted_principal_arn": "arn:aws:iam::111122223333:root"
			},
			"cloud_accounts": []
		}`))
	})

	config, err := client.GetCloudCaptureConfig(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if config.Settings.Enabled || config.Settings.Status != CloudCaptureStatusNeverEnabled {
		t.Errorf("expected never-enabled settings, got %+v", config.Settings)
	}
	if config.Settings.ExternalID != nil {
		t.Errorf("expected nil external id, got %q", *config.Settings.ExternalID)
	}
	if config.Settings.EnvironmentNameTemplate != nil {
		t.Errorf("expected nil environment name template, got %q", *config.Settings.EnvironmentNameTemplate)
	}
	if len(config.CloudAccounts) != 0 {
		t.Errorf("expected no cloud accounts, got %d", len(config.CloudAccounts))
	}
}

func TestSetCloudCaptureSettings_Success(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		if r.URL.Path != "/cloud-capture/test-org/settings" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		// The API replaces the settings whole, so every field but the
		// template is always sent.
		for _, field := range []string{"enabled", "default_regions", "scan_interval_minutes", "skip_tags", "opt_in_tags", "dry_run"} {
			if _, ok := raw[field]; !ok {
				t.Errorf("expected %q in the request body, got %s", field, body)
			}
		}
		if _, ok := raw["environment_name_template"]; ok {
			t.Errorf("expected a nil template to be left out, got %s", body)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(cloudCaptureEnabledSettingsJSON))
	})

	settings, err := client.SetCloudCaptureSettings(context.Background(), &CloudCaptureSettingsRequest{
		Enabled:             true,
		DefaultRegions:      map[string][]string{CloudProviderAWS: {"eu-west-1", "us-east-1"}},
		ScanIntervalMinutes: 15,
		SkipTags:            map[string][]CloudCaptureTag{CloudProviderAWS: {{Key: "kosli-capture", Value: "false"}}},
		OptInTags:           map[string][]CloudCaptureTag{},
		DryRun:              true,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !settings.Enabled || settings.ExternalID == nil {
		t.Errorf("unexpected settings: %+v", settings)
	}
}

func TestSetCloudCaptureSettings_Conflict(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"message": "Cloud Capture settings can only change while Cloud Capture is enabled for organization 'test-org'"}`))
	})

	_, err := client.SetCloudCaptureSettings(context.Background(), &CloudCaptureSettingsRequest{ScanIntervalMinutes: 30})
	if !IsConflict(err) {
		t.Errorf("expected a conflict error, got %v", err)
	}
}

// Request carries stored settings back, so one field can change without
// resetting the others.
func TestCloudCaptureSettings_Request(t *testing.T) {
	template := "{account}-{resource}"
	stored := &CloudCaptureSettings{
		Enabled:                 true,
		DefaultRegions:          map[string][]string{CloudProviderAWS: {"eu-west-1"}},
		ScanIntervalMinutes:     30,
		SkipTags:                map[string][]CloudCaptureTag{CloudProviderAWS: {{Key: "k", Value: "v"}}},
		OptInTags:               map[string][]CloudCaptureTag{CloudProviderAWS: {{Key: "s3", Value: "yes"}}},
		DryRun:                  true,
		EnvironmentNameTemplate: &template,
		Status:                  CloudCaptureStatusEnabled,
	}

	req := stored.Request()

	if !req.Enabled || req.ScanIntervalMinutes != 30 || !req.DryRun {
		t.Errorf("unexpected request: %+v", req)
	}
	if len(req.DefaultRegions[CloudProviderAWS]) != 1 || len(req.SkipTags[CloudProviderAWS]) != 1 || len(req.OptInTags[CloudProviderAWS]) != 1 {
		t.Errorf("expected the per-provider settings to be carried, got %+v", req)
	}
	if req.EnvironmentNameTemplate == nil || *req.EnvironmentNameTemplate != template {
		t.Errorf("expected the template to be carried, got %v", req.EnvironmentNameTemplate)
	}
}

func TestCloudCaptureSettings_Request_SendsNoNullMaps(t *testing.T) {
	body, err := json.Marshal((&CloudCaptureSettings{ScanIntervalMinutes: 5}).Request())
	if err != nil {
		t.Fatalf("failed to marshal request: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatalf("failed to decode request: %v", err)
	}
	for _, field := range []string{"default_regions", "skip_tags", "opt_in_tags"} {
		if _, ok := raw[field].(map[string]any); !ok {
			t.Errorf("expected %q to be an object, got %s", field, body)
		}
	}
}

func TestGetCloudAccount_Success(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/cloud-capture/test-org/accounts/gcp/acme-prod-1" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"cloud_provider": "gcp",
			"cloud_account_id": "acme-prod-1",
			"workload_identity_provider": "projects/123456/locations/global/workloadIdentityPools/kosli/providers/kosli-aws",
			"service_account": "kosli-capture@acme-prod-1.iam.gserviceaccount.com",
			"regions": [],
			"services": ["cloud-run"],
			"dry_run": true
		}`))
	})

	account, err := client.GetCloudAccount(context.Background(), CloudProviderGCP, "acme-prod-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if account.CloudProvider != CloudProviderGCP || account.CloudAccountID != "acme-prod-1" {
		t.Errorf("unexpected account: %+v", account)
	}
	if account.ServiceAccount != "kosli-capture@acme-prod-1.iam.gserviceaccount.com" || account.RoleARN != "" || account.AccountName != "" {
		t.Errorf("unexpected account fields: %+v", account)
	}
	if len(account.Regions) != 0 || len(account.Services) != 1 || !account.DryRun {
		t.Errorf("unexpected account lists: %+v", account)
	}
}

func TestGetCloudAccount_NotFound(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"message": "Cloud account 'aws/123456789012' is not registered for organization 'test-org'"}`))
	})

	_, err := client.GetCloudAccount(context.Background(), CloudProviderAWS, "123456789012")
	if !IsNotFound(err) {
		t.Errorf("expected a not found error, got %v", err)
	}
}

func TestSetCloudAccount_Success(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		if r.URL.Path != "/cloud-capture/test-org/accounts/aws/123456789012" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		body, _ := io.ReadAll(r.Body)
		var raw map[string]any
		if err := json.Unmarshal(body, &raw); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		// The API refuses another cloud's credential fields, and a null
		// list: unset ones are left out, and an empty list is sent as [].
		for _, field := range []string{"account_name", "tenant_id", "workload_identity_provider", "service_account"} {
			if _, ok := raw[field]; ok {
				t.Errorf("expected %q to be left out, got %s", field, body)
			}
		}
		if regions, ok := raw["regions"].([]any); !ok || len(regions) != 0 {
			t.Errorf("expected regions to be sent as [], got %s", body)
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{
			"cloud_provider": "aws",
			"cloud_account_id": "123456789012",
			"role_arn": "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole",
			"regions": [],
			"services": ["ecs", "lambda"],
			"dry_run": false
		}`))
	})

	account, err := client.SetCloudAccount(context.Background(), CloudProviderAWS, "123456789012", &CloudAccountRequest{
		RoleARN:  "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole",
		Regions:  []string{},
		Services: []string{"ecs", "lambda"},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if account.RoleARN != "arn:aws:iam::123456789012:role/KosliCloudCaptureAccessRole" || len(account.Services) != 2 {
		t.Errorf("unexpected account: %+v", account)
	}
}

func TestSetCloudAccount_NotEnabled(t *testing.T) {
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		w.Write([]byte(`{"message": "Cloud Capture is not enabled for organization 'test-org'"}`))
	})

	_, err := client.SetCloudAccount(context.Background(), CloudProviderAWS, "123456789012", &CloudAccountRequest{})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusConflict {
		t.Errorf("expected 409 APIError, got %v", err)
	}
}

func TestDeleteCloudAccount_Success(t *testing.T) {
	called := false
	client := newCloudCaptureTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE, got %s", r.Method)
		}
		if r.URL.Path != "/cloud-capture/test-org/accounts/azure/1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})

	if err := client.DeleteCloudAccount(context.Background(), CloudProviderAzure, "1b9c2f1e-52a3-4d0c-8a53-0c6f6f3a9d11"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !called {
		t.Error("expected DELETE request to be sent")
	}
}
