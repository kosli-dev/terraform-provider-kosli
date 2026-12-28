package provider

import (
	"net/http"
	"reflect"
	"sort"
	"strings"
)

const (
	fakeCloudCaptureExternalID       = "kosli-0123456789abcdef0123456789abcdef"
	fakeCloudCaptureTrustedPrincipal = "arn:aws:iam::111122223333:root"
)

type fakeCloudCaptureTag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// fakeCloudCaptureSettings is what a settings PUT carries and what the fake
// stores. The API has the fields a client may leave out default; the provider
// always sends them, so the fake does not.
type fakeCloudCaptureSettings struct {
	Enabled                 bool                             `json:"enabled"`
	DefaultRegions          map[string][]string              `json:"default_regions"`
	ScanIntervalMinutes     int                              `json:"scan_interval_minutes"`
	SkipTags                map[string][]fakeCloudCaptureTag `json:"skip_tags"`
	OptInTags               map[string][]fakeCloudCaptureTag `json:"opt_in_tags"`
	DryRun                  bool                             `json:"dry_run"`
	EnvironmentNameTemplate *string                          `json:"environment_name_template,omitempty"`
}

type fakeCloudCaptureSettingsResponse struct {
	fakeCloudCaptureSettings
	Status              string  `json:"status"`
	ExternalID          *string `json:"external_id,omitempty"`
	TrustedPrincipalARN string  `json:"trusted_principal_arn"`
}

type fakeCloudAccount struct {
	CloudProvider            string   `json:"cloud_provider"`
	CloudAccountID           string   `json:"cloud_account_id"`
	AccountName              string   `json:"account_name,omitempty"`
	RoleARN                  string   `json:"role_arn,omitempty"`
	TenantID                 string   `json:"tenant_id,omitempty"`
	WorkloadIdentityProvider string   `json:"workload_identity_provider,omitempty"`
	ServiceAccount           string   `json:"service_account,omitempty"`
	Regions                  []string `json:"regions"`
	Services                 []string `json:"services"`
	DryRun                   bool     `json:"dry_run"`
}

// fakeNeverEnabledCloudCapture is what an organization that never enabled
// Cloud Capture reads as.
func fakeNeverEnabledCloudCapture() fakeCloudCaptureSettings {
	return fakeCloudCaptureSettings{
		DefaultRegions:      map[string][]string{},
		ScanIntervalMinutes: 5,
		SkipTags:            map[string][]fakeCloudCaptureTag{},
		OptInTags:           map[string][]fakeCloudCaptureTag{},
	}
}

// cloudCaptureSettingsResponse is the stored settings as the API answers
// them. Callers hold f.mu.
func (f *fakeKosli) cloudCaptureSettingsResponse() fakeCloudCaptureSettingsResponse {
	if f.cloudCapture == nil {
		return fakeCloudCaptureSettingsResponse{
			fakeCloudCaptureSettings: fakeNeverEnabledCloudCapture(),
			Status:                   "never_enabled",
			TrustedPrincipalARN:      fakeCloudCaptureTrustedPrincipal,
		}
	}
	status := "disabled"
	if f.cloudCapture.Enabled {
		status = "enabled"
	}
	externalID := fakeCloudCaptureExternalID
	return fakeCloudCaptureSettingsResponse{
		fakeCloudCaptureSettings: *f.cloudCapture,
		Status:                   status,
		ExternalID:               &externalID,
		TrustedPrincipalARN:      fakeCloudCaptureTrustedPrincipal,
	}
}

func (f *fakeKosli) sortedCloudAccounts() []*fakeCloudAccount {
	keys := make([]string, 0, len(f.cloudAccounts))
	for key := range f.cloudAccounts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	accounts := make([]*fakeCloudAccount, 0, len(keys))
	for _, key := range keys {
		accounts = append(accounts, f.cloudAccounts[key])
	}
	return accounts
}

func (f *fakeKosli) getCloudCaptureConfig(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	fakeJSON(w, http.StatusOK, map[string]any{
		"settings":       f.cloudCaptureSettingsResponse(),
		"cloud_accounts": f.sortedCloudAccounts(),
	})
}

// sameCloudCaptureSettings compares everything but the flag, each list as a set.
func sameCloudCaptureSettings(a, b fakeCloudCaptureSettings) bool {
	a.Enabled, b.Enabled = false, false
	for _, settings := range []*fakeCloudCaptureSettings{&a, &b} {
		for _, regions := range settings.DefaultRegions {
			sort.Strings(regions)
		}
		for _, byProvider := range []map[string][]fakeCloudCaptureTag{settings.SkipTags, settings.OptInTags} {
			for _, tags := range byProvider {
				sort.Slice(tags, func(i, j int) bool {
					return tags[i].Key+"\x00"+tags[i].Value < tags[j].Key+"\x00"+tags[j].Value
				})
			}
		}
	}
	return reflect.DeepEqual(a, b)
}

func (f *fakeKosli) putCloudCaptureSettings(w http.ResponseWriter, r *http.Request) {
	var body fakeCloudCaptureSettings
	if !fakeDecode(w, r, &body) {
		return
	}
	if body.DefaultRegions == nil || body.SkipTags == nil || body.OptInTags == nil {
		fakeError(w, http.StatusBadRequest, "default_regions, skip_tags and opt_in_tags must be objects")
		return
	}
	if body.EnvironmentNameTemplate != nil {
		trimmed := strings.TrimSpace(*body.EnvironmentNameTemplate)
		body.EnvironmentNameTemplate = &trimmed
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if !body.Enabled {
		stored := fakeNeverEnabledCloudCapture()
		if f.cloudCapture != nil {
			stored = *f.cloudCapture
		}
		if !sameCloudCaptureSettings(body, stored) {
			fakeError(w, http.StatusConflict, "Cloud Capture settings can only change while Cloud Capture is enabled for organization '"+fakeOrg+"'")
			return
		}
		if f.cloudCapture != nil {
			f.cloudCapture.Enabled = false
		}
		fakeJSON(w, http.StatusOK, f.cloudCaptureSettingsResponse())
		return
	}

	status := http.StatusOK
	if f.cloudCapture == nil {
		status = http.StatusCreated
	}
	f.cloudCapture = &body
	fakeJSON(w, status, f.cloudCaptureSettingsResponse())
}

func fakeCloudAccountKey(r *http.Request) string {
	return r.PathValue("provider") + "/" + r.PathValue("id")
}

func (f *fakeKosli) getCloudAccount(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	account, ok := f.cloudAccounts[fakeCloudAccountKey(r)]
	if !ok {
		fakeError(w, http.StatusNotFound, "Cloud account '"+fakeCloudAccountKey(r)+"' is not registered for organization '"+fakeOrg+"'")
		return
	}
	fakeJSON(w, http.StatusOK, account)
}

func (f *fakeKosli) putCloudAccount(w http.ResponseWriter, r *http.Request) {
	var body fakeCloudAccount
	if !fakeDecode(w, r, &body) {
		return
	}
	if body.Regions == nil || body.Services == nil {
		fakeError(w, http.StatusBadRequest, "regions and services must be lists")
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.cloudCapture == nil || !f.cloudCapture.Enabled {
		fakeError(w, http.StatusConflict, "Cloud Capture is not enabled for organization '"+fakeOrg+"'")
		return
	}

	body.CloudProvider = r.PathValue("provider")
	body.CloudAccountID = r.PathValue("id")
	status := http.StatusOK
	if _, ok := f.cloudAccounts[fakeCloudAccountKey(r)]; !ok {
		status = http.StatusCreated
	}
	f.cloudAccounts[fakeCloudAccountKey(r)] = &body
	fakeJSON(w, status, body)
}

func (f *fakeKosli) deleteCloudAccount(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.cloudAccounts, fakeCloudAccountKey(r))
	w.WriteHeader(http.StatusNoContent)
}

// cloudCaptureEnabled reports whether the fake's Cloud Capture is enabled.
func (f *fakeKosli) cloudCaptureEnabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cloudCapture != nil && f.cloudCapture.Enabled
}

func (f *fakeKosli) cloudAccountCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.cloudAccounts)
}
