package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// unixToTime converts a unix timestamp with optional fractional seconds (as
// returned by the Kosli API) to a UTC time.
func unixToTime(seconds float64) time.Time {
	sec, frac := math.Modf(seconds)
	return time.Unix(int64(sec), int64(frac*1e9)).UTC()
}

// timestampToState renders an API unix timestamp as an RFC3339 UTC string
// attribute value. Zero renders as null — the API uses 0 for "never" (no
// expiry, never used).
func timestampToState(seconds float64) types.String {
	if seconds == 0 {
		return types.StringNull()
	}
	return types.StringValue(unixToTime(seconds).Format(time.RFC3339))
}

// timestampToRFC3339State is timestampToState for timetypes.RFC3339
// attributes (user-facing timestamp inputs with semantic equality).
func timestampToRFC3339State(seconds float64) timetypes.RFC3339 {
	if seconds == 0 {
		return timetypes.NewRFC3339Null()
	}
	return timetypes.NewRFC3339TimeValue(unixToTime(seconds))
}

// wholeSecondTimestampValidator rejects RFC3339 values with sub-second
// precision. The API stores whole unix seconds, so a fractional-second value
// could never round-trip: the refreshed state would differ from config by the
// fraction and force a replacement on every plan.
type wholeSecondTimestampValidator struct{}

func (wholeSecondTimestampValidator) Description(context.Context) string {
	return "timestamp must not have sub-second precision"
}

func (v wholeSecondTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (wholeSecondTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	t, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString())
	if err != nil {
		// Malformed values are reported by the timetypes.RFC3339 type itself.
		return
	}
	if t.Nanosecond() != 0 {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Unsupported Timestamp Precision",
			"Sub-second precision is not supported; the API stores whole unix seconds. Remove the fractional seconds.",
		)
	}
}

// unixTimestampStateUpgrader upgrades a state written before the named
// attributes changed from unix-seconds numbers to RFC3339 strings.
func unixTimestampStateUpgrader(attributes ...string) resource.StateUpgrader {
	return rawStateUpgrader(unixTimestampsToRFC3339(attributes...))
}

// unixTimestampsToRFC3339 is upgradeUnixTimestamps as a rawStateUpgrader step.
func unixTimestampsToRFC3339(attributes ...string) func([]byte) ([]byte, error) {
	return func(stateJSON []byte) ([]byte, error) {
		return upgradeUnixTimestamps(stateJSON, attributes)
	}
}

// rawStateUpgrader upgrades a prior state by running its JSON through each
// step in order. The steps rewrite the raw state, so every attribute they do
// not touch passes through as stored.
func rawStateUpgrader(steps ...func([]byte) ([]byte, error)) resource.StateUpgrader {
	return resource.StateUpgrader{
		StateUpgrader: func(_ context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			if req.RawState == nil || req.RawState.JSON == nil {
				resp.Diagnostics.AddError(
					"Unable to Upgrade Resource State",
					"The prior state has no JSON representation to upgrade. Remove the resource from the state and import it again.",
				)
				return
			}

			upgraded := req.RawState.JSON
			for _, step := range steps {
				var err error
				upgraded, err = step(upgraded)
				if err != nil {
					resp.Diagnostics.AddError(
						"Unable to Upgrade Resource State",
						fmt.Sprintf("Could not upgrade the prior state: %s. Remove the resource from the state and import it again.", err),
					)
					return
				}
			}
			resp.DynamicValue = &tfprotov6.DynamicValue{JSON: upgraded}
		},
	}
}

// upgradeUnixTimestamps returns stateJSON with each named attribute converted
// from a unix-seconds number to what timestampToState stores for it. An
// attribute that is absent, null or already a string is left alone.
func upgradeUnixTimestamps(stateJSON []byte, attributes []string) ([]byte, error) {
	var state map[string]json.RawMessage
	if err := json.Unmarshal(stateJSON, &state); err != nil {
		return nil, fmt.Errorf("the prior state is not a JSON object: %w", err)
	}

	for _, attribute := range attributes {
		raw, ok := state[attribute]
		if !ok || string(raw) == "null" || bytes.HasPrefix(raw, []byte(`"`)) {
			continue
		}
		var seconds float64
		if err := json.Unmarshal(raw, &seconds); err != nil {
			return nil, fmt.Errorf("%s is %s, not a number", attribute, raw)
		}
		converted := timestampToState(seconds)
		if converted.IsNull() {
			state[attribute] = json.RawMessage("null")
			continue
		}
		encoded, err := json.Marshal(converted.ValueString())
		if err != nil {
			return nil, err
		}
		state[attribute] = encoded
	}

	return json.Marshal(state)
}
