package client

import (
	"context"
)

// TrustRule represents an OIDC trust rule on a service account. A trust rule
// lets a workload act as the service account without an API key: the workload
// presents an identity token from Issuer, and Kosli gives it a short-lived
// access token when the token carries every claim in Claims.
//
// The API has no endpoint for a single rule and none to change one: rules are
// listed, created and deleted.
type TrustRule struct {
	ID     string            `json:"id"`
	Issuer string            `json:"issuer"`
	Claims map[string]string `json:"claims"`
	// CreatedBy is the id of the user who created the rule. It is absent for
	// a rule that Kosli created itself.
	CreatedBy string  `json:"created_by"`
	CreatedAt float64 `json:"created_at"`
	// MaxDurationSeconds is the longest access token the rule may yield. It
	// is absent (nil) for a rule that sets no limit of its own.
	MaxDurationSeconds *int64 `json:"max_duration_seconds"`
}

// CreateTrustRuleRequest represents the request body for creating a trust rule
// via POST /api/v2/service-accounts/{org}/{name}/trust-rules.
//
// MaxDurationSeconds is omitted when nil, which leaves the rule without a
// limit of its own.
type CreateTrustRuleRequest struct {
	Issuer             string            `json:"issuer"`
	Claims             map[string]string `json:"claims"`
	MaxDurationSeconds *int64            `json:"max_duration_seconds,omitempty"`
}

// ListServiceAccountTrustRules retrieves the trust rules of a service account,
// the oldest first. Only an admin of the organization may list them.
func (c *Client) ListServiceAccountTrustRules(ctx context.Context, serviceAccountName string) ([]TrustRule, error) {
	// Build path: GET /api/v2/service-accounts/{org}/{name}/trust-rules
	path := apiPath("service-accounts", c.Organization(), serviceAccountName, "trust-rules")

	resp, err := c.Get(ctx, path)
	if err != nil {
		return nil, err
	}

	var result []TrustRule
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return result, nil
}

// CreateServiceAccountTrustRule creates a trust rule on a service account and
// returns the created rule. Kosli refuses the request (403) when it is made
// with an access token rather than an API key.
func (c *Client) CreateServiceAccountTrustRule(ctx context.Context, serviceAccountName string, req *CreateTrustRuleRequest) (*TrustRule, error) {
	// Build path: POST /api/v2/service-accounts/{org}/{name}/trust-rules
	path := apiPath("service-accounts", c.Organization(), serviceAccountName, "trust-rules")

	resp, err := c.Post(ctx, path, req)
	if err != nil {
		return nil, err
	}

	var result TrustRule
	if err := ParseResponse(resp, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// DeleteServiceAccountTrustRule deletes a trust rule by its id, so that no new
// access token is issued because of it. The endpoint returns a bare JSON
// string on success, which is ignored. Kosli refuses the request (403) when it
// is made with an access token rather than an API key.
func (c *Client) DeleteServiceAccountTrustRule(ctx context.Context, serviceAccountName, ruleID string) error {
	// Build path: DELETE /api/v2/service-accounts/{org}/{name}/trust-rules/{rule_id}
	path := apiPath("service-accounts", c.Organization(), serviceAccountName, "trust-rules", ruleID)

	resp, err := c.Delete(ctx, path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	return nil
}
