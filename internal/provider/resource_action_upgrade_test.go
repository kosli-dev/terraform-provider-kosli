package provider

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestMoveWebhookURLToWebhooks(t *testing.T) {
	tests := []struct {
		name    string
		state   string
		want    string
		wantErr bool
	}{
		{
			name:  "a URL moves into an empty webhooks",
			state: `{"name":"a","webhook_url":"https://example.com/hook","webhooks":null}`,
			want:  `{"name":"a","webhooks":["https://example.com/hook"]}`,
		},
		{
			name:  "a URL joins the webhooks already stored",
			state: `{"webhook_url":"https://example.com/b","webhooks":["https://example.com/a"]}`,
			want:  `{"webhooks":["https://example.com/a","https://example.com/b"]}`,
		},
		{
			name:  "a URL already in webhooks is not stored twice",
			state: `{"webhook_url":"https://example.com/a","webhooks":["https://example.com/a"]}`,
			want:  `{"webhooks":["https://example.com/a"]}`,
		},
		{
			name:  "a URL that differs from a stored webhook only in spelling is not stored twice",
			state: `{"webhook_url":"https://Example.com/a/","webhooks":["https://example.com/a"]}`,
			want:  `{"webhooks":["https://example.com/a"]}`,
		},
		{
			name:  "a URL moves when the state has no webhooks attribute",
			state: `{"webhook_url":"https://example.com/hook"}`,
			want:  `{"webhooks":["https://example.com/hook"]}`,
		},
		{
			name:  "a null webhook_url is dropped and webhooks stays as stored",
			state: `{"webhook_url":null,"webhooks":["https://example.com/a"]}`,
			want:  `{"webhooks":["https://example.com/a"]}`,
		},
		{
			name:  "a null webhook_url leaves a null webhooks null",
			state: `{"emails":["a@example.com"],"webhook_url":null,"webhooks":null}`,
			want:  `{"emails":["a@example.com"],"webhooks":null}`,
		},
		{
			name:  "a state without webhook_url passes through",
			state: `{"number":9007199254740993,"webhooks":null}`,
			want:  `{"number":9007199254740993,"webhooks":null}`,
		},
		{
			name:    "a webhook_url that is not a string is an error",
			state:   `{"webhook_url":7,"webhooks":null}`,
			wantErr: true,
		},
		{
			name:    "a webhooks that is not a list is an error",
			state:   `{"webhook_url":"https://example.com/a","webhooks":"x"}`,
			wantErr: true,
		},
		{
			name:    "a state that is not an object is an error",
			state:   `[]`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := moveWebhookURLToWebhooks([]byte(tt.state))
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %s", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var gotValue, wantValue map[string]json.RawMessage
			if err := json.Unmarshal(got, &gotValue); err != nil {
				t.Fatalf("result is not a JSON object: %v", err)
			}
			if err := json.Unmarshal([]byte(tt.want), &wantValue); err != nil {
				t.Fatalf("bad test case: %v", err)
			}
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func upgradedWebhooks(t *testing.T, attrs map[string]tftypes.Value) []string {
	t.Helper()
	if _, ok := attrs["webhook_url"]; ok {
		t.Errorf("expected webhook_url to be gone from the upgraded state")
	}
	if attrs["webhooks"].IsNull() {
		return nil
	}
	var values []tftypes.Value
	if err := attrs["webhooks"].As(&values); err != nil {
		t.Fatalf("webhooks is not a set: %v", err)
	}
	urls := make([]string, 0, len(values))
	for _, value := range values {
		var url string
		if err := value.As(&url); err != nil {
			t.Fatalf("a webhook is not a string: %v", err)
		}
		urls = append(urls, url)
	}
	sort.Strings(urls)
	return urls
}

func TestActionResource_UpgradeStateFromV0_MovesWebhookURL(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 0,
		`{"created_by": "me", "emails": null, "environments": ["prod"], "last_modified_at": 1633123457.75, "name": "up1", "number": 2, "slack_webhooks": null, "triggers": ["ON_NON_COMPLIANT_ENV"], "webhook_url": "https://example.com/hook", "webhooks": null}`)

	assertStringAttr(t, attrs, "last_modified_at", "2021-10-01T21:24:17Z")
	if got, want := upgradedWebhooks(t, attrs), []string{"https://example.com/hook"}; !reflect.DeepEqual(got, want) {
		t.Errorf("webhooks = %v, want %v", got, want)
	}
}

func TestActionResource_UpgradeStateFromV1_MovesWebhookURL(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 1,
		`{"created_by": "me", "emails": ["a@example.com"], "environments": ["prod"], "last_modified_at": "2021-10-01T21:24:17Z", "name": "up1", "number": 2, "slack_webhooks": null, "triggers": ["ON_NON_COMPLIANT_ENV"], "webhook_url": "https://example.com/hook", "webhooks": null}`)

	assertStringAttr(t, attrs, "last_modified_at", "2021-10-01T21:24:17Z")
	assertStringAttr(t, attrs, "name", "up1")
	if got, want := upgradedWebhooks(t, attrs), []string{"https://example.com/hook"}; !reflect.DeepEqual(got, want) {
		t.Errorf("webhooks = %v, want %v", got, want)
	}
	var emails []tftypes.Value
	if err := attrs["emails"].As(&emails); err != nil || len(emails) != 1 {
		t.Errorf("expected one email to survive the upgrade, got %v (%v)", emails, err)
	}
}

func TestActionResource_UpgradeStateFromV1_WithoutWebhookURL(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 1,
		`{"created_by": "me", "emails": null, "environments": ["prod"], "last_modified_at": "2021-10-01T21:24:17Z", "name": "up1", "number": 2, "slack_webhooks": null, "triggers": ["ON_NON_COMPLIANT_ENV"], "webhook_url": null, "webhooks": ["https://example.com/a", "https://example.com/b"]}`)

	if got, want := upgradedWebhooks(t, attrs), []string{"https://example.com/a", "https://example.com/b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("webhooks = %v, want %v", got, want)
	}
}

// A current-version state must not go through an upgrader.
func TestActionResource_CurrentStateIsNotUpgraded(t *testing.T) {
	attrs := upgradeThroughProvider(t, "kosli_action", 2,
		`{"created_by": "me", "emails": null, "environments": ["prod"], "last_modified_at": "2021-10-01T21:24:17Z", "name": "up1", "number": 2, "slack_webhooks": null, "triggers": ["ON_NON_COMPLIANT_ENV"], "webhooks": ["https://example.com/hook"]}`)

	assertStringAttr(t, attrs, "last_modified_at", "2021-10-01T21:24:17Z")
	if got, want := upgradedWebhooks(t, attrs), []string{"https://example.com/hook"}; !reflect.DeepEqual(got, want) {
		t.Errorf("webhooks = %v, want %v", got, want)
	}
}
