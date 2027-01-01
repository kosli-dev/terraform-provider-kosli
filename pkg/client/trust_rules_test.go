package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTrustRuleTestClient(t *testing.T, handler http.HandlerFunc) *Client {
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

func TestListServiceAccountTrustRules_Success(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/service-accounts/test-org/ci-pipeline/trust-rules" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		w.Header().Set("Content-Type", "application/json")
		// The API leaves out created_by for a rule Kosli made itself, and
		// max_duration_seconds for a rule that sets no limit.
		_, _ = w.Write([]byte(`[
			{"id": "rule-1", "issuer": "https://token.actions.githubusercontent.com",
			 "claims": {"sub": "repo:my-org/*", "repository_owner_id": "12345678"},
			 "created_by": "user-1", "created_at": 1234567890.5, "max_duration_seconds": 900},
			{"id": "rule-2", "issuer": "https://sts.amazonaws.com",
			 "claims": {"sub": "arn:aws:iam::111111111111:role/capture"},
			 "created_at": 1234567891.0}
		]`))
	})

	rules, err := client.ListServiceAccountTrustRules(context.Background(), "ci-pipeline")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}

	if rules[0].ID != "rule-1" {
		t.Errorf("expected id 'rule-1', got %s", rules[0].ID)
	}
	if rules[0].Issuer != "https://token.actions.githubusercontent.com" {
		t.Errorf("unexpected issuer: %s", rules[0].Issuer)
	}
	if rules[0].Claims["sub"] != "repo:my-org/*" || rules[0].Claims["repository_owner_id"] != "12345678" {
		t.Errorf("unexpected claims: %v", rules[0].Claims)
	}
	if rules[0].CreatedBy != "user-1" {
		t.Errorf("expected created_by 'user-1', got %s", rules[0].CreatedBy)
	}
	if rules[0].CreatedAt != 1234567890.5 {
		t.Errorf("expected created_at 1234567890.5, got %v", rules[0].CreatedAt)
	}
	if rules[0].MaxDurationSeconds == nil || *rules[0].MaxDurationSeconds != 900 {
		t.Errorf("expected max_duration_seconds 900, got %v", rules[0].MaxDurationSeconds)
	}

	if rules[1].CreatedBy != "" {
		t.Errorf("expected empty created_by for a rule Kosli made, got %q", rules[1].CreatedBy)
	}
	if rules[1].MaxDurationSeconds != nil {
		t.Errorf("expected nil max_duration_seconds, got %d", *rules[1].MaxDurationSeconds)
	}
}

func TestListServiceAccountTrustRules_EscapesServiceAccountName(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/service-accounts/test-org/a%2Fb/trust-rules" {
			t.Errorf("unexpected path: %s", r.URL.EscapedPath())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})

	if _, err := client.ListServiceAccountTrustRules(context.Background(), "a/b"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestListServiceAccountTrustRules_NotFound(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"message": "Service account not found"})
	})

	_, err := client.ListServiceAccountTrustRules(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected error for missing service account, got nil")
	}
	if !IsNotFound(err) {
		t.Errorf("expected not-found error, got %v", err)
	}
}

func TestCreateServiceAccountTrustRule_Success(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/service-accounts/test-org/ci-pipeline/trust-rules" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("failed to decode body: %v", err)
		}
		if req["issuer"] != "https://token.actions.githubusercontent.com" {
			t.Errorf("unexpected issuer: %v", req["issuer"])
		}
		claims, _ := req["claims"].(map[string]any)
		if claims["sub"] != "repo:my-org/my-repo:ref:refs/heads/main" || claims["repository_id"] != "987654321" {
			t.Errorf("unexpected claims: %v", req["claims"])
		}
		// The API takes a JSON integer and refuses anything else.
		if req["max_duration_seconds"] != float64(900) {
			t.Errorf("expected max_duration_seconds 900, got %v", req["max_duration_seconds"])
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": "rule-new", "issuer": "https://token.actions.githubusercontent.com",
			"claims": {"sub": "repo:my-org/my-repo:ref:refs/heads/main", "repository_id": "987654321"},
			"created_by": "user-1", "created_at": 1234567890.0, "max_duration_seconds": 900}`))
	})

	maxDuration := int64(900)
	rule, err := client.CreateServiceAccountTrustRule(context.Background(), "ci-pipeline", &CreateTrustRuleRequest{
		Issuer: "https://token.actions.githubusercontent.com",
		Claims: map[string]string{
			"sub":           "repo:my-org/my-repo:ref:refs/heads/main",
			"repository_id": "987654321",
		},
		MaxDurationSeconds: &maxDuration,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if rule.ID != "rule-new" {
		t.Errorf("expected id 'rule-new', got %s", rule.ID)
	}
	if rule.MaxDurationSeconds == nil || *rule.MaxDurationSeconds != 900 {
		t.Errorf("expected max_duration_seconds 900, got %v", rule.MaxDurationSeconds)
	}
}

func TestCreateServiceAccountTrustRule_OmitsUnsetMaxDuration(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("failed to decode body: %v", err)
		}
		if _, sent := req["max_duration_seconds"]; sent {
			t.Errorf("expected max_duration_seconds to be left out, got %v", req["max_duration_seconds"])
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id": "rule-new", "issuer": "https://sts.amazonaws.com",
			"claims": {"sub": "arn:aws:iam::111111111111:role/capture"}, "created_at": 1234567890.0}`))
	})

	rule, err := client.CreateServiceAccountTrustRule(context.Background(), "ci-pipeline", &CreateTrustRuleRequest{
		Issuer: "https://sts.amazonaws.com",
		Claims: map[string]string{"sub": "arn:aws:iam::111111111111:role/capture"},
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if rule.MaxDurationSeconds != nil {
		t.Errorf("expected nil max_duration_seconds, got %d", *rule.MaxDurationSeconds)
	}
}

func TestCreateServiceAccountTrustRule_Refused(t *testing.T) {
	const message = "a trust rule must name the claim 'sub', which says who the caller is"
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"message": message})
	})

	_, err := client.CreateServiceAccountTrustRule(context.Background(), "ci-pipeline", &CreateTrustRuleRequest{
		Issuer: "https://sts.amazonaws.com",
		Claims: map[string]string{"ref": "refs/heads/main"},
	})
	if err == nil {
		t.Fatal("expected error for a refused rule, got nil")
	}
	if !IsBadRequest(err) {
		t.Errorf("expected bad-request error, got %v", err)
	}
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.Message != message {
		t.Errorf("expected the API's message to be kept, got %v", err)
	}
}

func TestDeleteServiceAccountTrustRule_Success(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("expected DELETE, got %s", r.Method)
		}
		if r.URL.Path != "/service-accounts/test-org/ci-pipeline/trust-rules/rule-1" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`"OK"`))
	})

	if err := client.DeleteServiceAccountTrustRule(context.Background(), "ci-pipeline", "rule-1"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

func TestDeleteServiceAccountTrustRule_NotFound(t *testing.T) {
	client := newTrustRuleTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"message": "Trust rule with id 'rule-missing' not found"})
	})

	err := client.DeleteServiceAccountTrustRule(context.Background(), "ci-pipeline", "rule-missing")
	if err == nil {
		t.Fatal("expected error for missing rule, got nil")
	}
	if !IsNotFound(err) {
		t.Errorf("expected not-found error, got %v", err)
	}
}
