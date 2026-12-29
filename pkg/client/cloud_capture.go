package client

import (
	"context"
)

// Cloud providers Cloud Capture can scan.
const (
	CloudProviderAWS   = "aws"
	CloudProviderAzure = "azure"
	CloudProviderGCP   = "gcp"
)

// Values of CloudCaptureSettings.Status.
const (
	CloudCaptureStatusNeverEnabled = "never_enabled"
	CloudCaptureStatusEnabled      = "enabled"
	CloudCaptureStatusDisabled     = "disabled"
)

// CloudCaptureDefaultScanIntervalMinutes is the interval the API uses when a
// settings request leaves scan_interval_minutes out.
const CloudCaptureDefaultScanIntervalMinutes = 5

// CloudCaptureTag is a tag, or a label on the clouds that call it that. Key
// and value must both match a resource's tag for the tag to apply.
type CloudCaptureTag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// CloudCaptureSettingsRequest is the payload for replacing an organization's
// Cloud Capture settings.
//
// The API replaces the settings whole: a field left out is reset to its
// default. Every field but Enabled can change only while Cloud Capture is
// enabled, so a request that disables it must carry the stored values back.
type CloudCaptureSettingsRequest struct {
	Enabled bool `json:"enabled"`
	// DefaultRegions, SkipTags and OptInTags are keyed by cloud provider. The
	// API refuses a provider with an empty list; leave the provider out instead.
	DefaultRegions      map[string][]string          `json:"default_regions"`
	ScanIntervalMinutes int                          `json:"scan_interval_minutes"`
	SkipTags            map[string][]CloudCaptureTag `json:"skip_tags"`
	OptInTags           map[string][]CloudCaptureTag `json:"opt_in_tags"`
	DryRun              bool                         `json:"dry_run"`
	// EnvironmentNameTemplate is nil for Cloud Capture's default template.
	EnvironmentNameTemplate *string `json:"environment_name_template,omitempty"`
}

// CloudCaptureSettings is an organization's Cloud Capture settings as returned
// by the API.
type CloudCaptureSettings struct {
	Enabled             bool                         `json:"enabled"`
	DefaultRegions      map[string][]string          `json:"default_regions"`
	ScanIntervalMinutes int                          `json:"scan_interval_minutes"`
	SkipTags            map[string][]CloudCaptureTag `json:"skip_tags"`
	OptInTags           map[string][]CloudCaptureTag `json:"opt_in_tags"`
	DryRun              bool                         `json:"dry_run"`
	// EnvironmentNameTemplate is nil while the organization uses Cloud
	// Capture's default template.
	EnvironmentNameTemplate *string `json:"environment_name_template"`
	Status                  string  `json:"status"`
	// ExternalID is what the organization's AWS roles must require as the
	// sts:ExternalId of their trust policy. It is minted on the first enable
	// and never changes; nil until then.
	ExternalID *string `json:"external_id"`
	// TrustedPrincipalARN is the principal the organization's AWS roles must
	// trust. Nil where the Kosli deployment has none.
	TrustedPrincipalARN *string `json:"trusted_principal_arn"`
	// AzureClientID is the client id of the Kosli application an Azure
	// customer consents into their tenant. Nil where the deployment has none.
	AzureClientID *string `json:"azure_client_id"`
	// GCPRoleARN is the organization's own IAM role in Kosli's AWS account,
	// which its Google Cloud Workload Identity Pools must admit. Nil until minted.
	GCPRoleARN *string `json:"gcp_role_arn"`
}

// Request returns the payload that stores s again unchanged, for a caller that
// wants to change one field of settings the API only replaces whole.
func (s *CloudCaptureSettings) Request() *CloudCaptureSettingsRequest {
	req := &CloudCaptureSettingsRequest{
		Enabled:                 s.Enabled,
		DefaultRegions:          s.DefaultRegions,
		ScanIntervalMinutes:     s.ScanIntervalMinutes,
		SkipTags:                s.SkipTags,
		OptInTags:               s.OptInTags,
		DryRun:                  s.DryRun,
		EnvironmentNameTemplate: s.EnvironmentNameTemplate,
	}
	// The API refuses null for these, and a nil map marshals as null.
	if req.DefaultRegions == nil {
		req.DefaultRegions = map[string][]string{}
	}
	if req.SkipTags == nil {
		req.SkipTags = map[string][]CloudCaptureTag{}
	}
	if req.OptInTags == nil {
		req.OptInTags = map[string][]CloudCaptureTag{}
	}
	return req
}

// CloudAccountRequest is the payload for registering a cloud account, or
// replacing its registration. The API replaces the registration whole.
//
// Which credential fields apply depends on the cloud provider: AWS takes
// RoleARN, Azure takes TenantID, and Google Cloud takes
// WorkloadIdentityProvider and ServiceAccount. The API refuses the others.
type CloudAccountRequest struct {
	AccountName              string   `json:"account_name,omitempty"`
	RoleARN                  string   `json:"role_arn,omitempty"`
	TenantID                 string   `json:"tenant_id,omitempty"`
	WorkloadIdentityProvider string   `json:"workload_identity_provider,omitempty"`
	ServiceAccount           string   `json:"service_account,omitempty"`
	Regions                  []string `json:"regions"`
	Services                 []string `json:"services"`
	DryRun                   bool     `json:"dry_run"`
}

// CloudAccount is a cloud account registered for Cloud Capture to scan, as
// returned by the API. Fields that do not apply to the account are empty.
type CloudAccount struct {
	CloudProvider            string   `json:"cloud_provider"`
	CloudAccountID           string   `json:"cloud_account_id"`
	AccountName              string   `json:"account_name"`
	RoleARN                  string   `json:"role_arn"`
	TenantID                 string   `json:"tenant_id"`
	WorkloadIdentityProvider string   `json:"workload_identity_provider"`
	ServiceAccount           string   `json:"service_account"`
	Regions                  []string `json:"regions"`
	Services                 []string `json:"services"`
	DryRun                   bool     `json:"dry_run"`
}

// CloudCaptureConfig is an organization's Cloud Capture settings with every
// cloud account it has registered.
type CloudCaptureConfig struct {
	Settings      CloudCaptureSettings `json:"settings"`
	CloudAccounts []CloudAccount       `json:"cloud_accounts"`
}

// GetCloudCaptureConfig retrieves the organization's Cloud Capture settings
// and registered accounts.
//
// The API answers 200 for an organization that never enabled Cloud Capture:
// its settings come back with Status CloudCaptureStatusNeverEnabled.
func (c *Client) GetCloudCaptureConfig(ctx context.Context) (*CloudCaptureConfig, error) {
	path := apiPath("cloud-capture", c.Organization())

	resp, err := c.Get(ctx, path)
	if err != nil {
		return nil, err
	}

	var result CloudCaptureConfig
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// SetCloudCaptureSettings replaces the organization's Cloud Capture settings
// and returns them as stored. Requires admin permissions.
func (c *Client) SetCloudCaptureSettings(ctx context.Context, req *CloudCaptureSettingsRequest) (*CloudCaptureSettings, error) {
	path := apiPath("cloud-capture", c.Organization(), "settings")

	resp, err := c.Put(ctx, path, req)
	if err != nil {
		return nil, err
	}

	var result CloudCaptureSettings
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// GetCloudAccount retrieves one cloud account registered for Cloud Capture.
func (c *Client) GetCloudAccount(ctx context.Context, cloudProvider, cloudAccountID string) (*CloudAccount, error) {
	path := apiPath("cloud-capture", c.Organization(), "accounts", cloudProvider, cloudAccountID)

	resp, err := c.Get(ctx, path)
	if err != nil {
		return nil, err
	}

	var result CloudAccount
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// SetCloudAccount registers a cloud account for Cloud Capture to scan, or
// replaces its registration, and returns it as stored. The API answers 409
// while Cloud Capture is not enabled. Requires admin permissions.
func (c *Client) SetCloudAccount(ctx context.Context, cloudProvider, cloudAccountID string, req *CloudAccountRequest) (*CloudAccount, error) {
	path := apiPath("cloud-capture", c.Organization(), "accounts", cloudProvider, cloudAccountID)

	resp, err := c.Put(ctx, path, req)
	if err != nil {
		return nil, err
	}

	var result CloudAccount
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// DeleteCloudAccount stops Cloud Capture scanning a cloud account. Removing an
// account that is not registered succeeds too. Requires admin permissions.
func (c *Client) DeleteCloudAccount(ctx context.Context, cloudProvider, cloudAccountID string) error {
	path := apiPath("cloud-capture", c.Organization(), "accounts", cloudProvider, cloudAccountID)

	resp, err := c.Delete(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}
