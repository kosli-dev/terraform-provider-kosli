package provider

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestFormatTimeout(t *testing.T) {
	tests := map[time.Duration]string{
		5 * time.Minute:              "5m",
		10 * time.Minute:             "10m",
		time.Hour:                    "1h",
		90 * time.Minute:             "1h30m",
		2*time.Hour + 10*time.Minute: "2h10m",
		time.Hour + 5*time.Second:    "1h0m5s",
		10 * time.Second:             "10s",
		30 * time.Second:             "30s",
		90 * time.Second:             "1m30s",
		20 * time.Millisecond:        "20ms",
		0:                            "0s",
	}
	for d, want := range tests {
		if got := formatTimeout(d); got != want {
			t.Errorf("formatTimeout(%v) = %q, want %q", d, got, want)
		}
		// What the docs print must be a duration the block accepts back.
		if parsed, err := time.ParseDuration(formatTimeout(d)); err != nil || parsed != d {
			t.Errorf("formatTimeout(%v) = %q does not parse back (%v, %v)", d, formatTimeout(d), parsed, err)
		}
	}
}

var regoTimeoutsAttrTypes = map[string]attr.Type{"create": types.StringType, "update": types.StringType}

// regoTimeouts builds the value of a timeouts block; an empty string leaves
// that timeout unset.
func regoTimeouts(create, update string) timeouts.Value {
	value := func(s string) attr.Value {
		if s == "" {
			return types.StringNull()
		}
		return types.StringValue(s)
	}
	return timeouts.Value{Object: types.ObjectValueMust(regoTimeoutsAttrTypes,
		map[string]attr.Value{"create": value(create), "update": value(update)})}
}

// regoNoTimeouts is what the model holds when the configuration has no
// timeouts block.
func regoNoTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(regoTimeoutsAttrTypes)}
}

func regoPolicySchema(t *testing.T) schema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	(&regoPolicyResource{}).Schema(context.Background(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

// regoPlan turns a model into the plan Terraform would send, with the
// computed attributes unknown as they are for a new version.
func regoPlan(t *testing.T, model regoPolicyResourceModel) tfsdk.Plan {
	t.Helper()
	if model.Version.IsNull() {
		model.Version = types.Int64Unknown()
		model.Digest = types.StringUnknown()
		model.Entrypoint = types.StringUnknown()
		model.ParamsSchema = types.StringUnknown()
		model.CreatedAt = types.StringUnknown()
		model.CreatedBy = types.StringUnknown()
	}
	plan := tfsdk.Plan{Schema: regoPolicySchema(t)}
	if diags := plan.Set(context.Background(), &model); diags.HasError() {
		t.Fatalf("failed to build the plan: %v", diags)
	}
	return plan
}

func regoCreate(t *testing.T, r *regoPolicyResource, model regoPolicyResourceModel) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: regoPolicySchema(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: regoPlan(t, model)}, resp)
	return resp
}

func regoUpdate(t *testing.T, r *regoPolicyResource, prior tfsdk.State, model regoPolicyResourceModel) *resource.UpdateResponse {
	t.Helper()
	resp := &resource.UpdateResponse{State: prior}
	r.Update(context.Background(), resource.UpdateRequest{Plan: regoPlan(t, model), State: prior}, resp)
	return resp
}

func regoStateModel(t *testing.T, state tfsdk.State) regoPolicyResourceModel {
	t.Helper()
	var model regoPolicyResourceModel
	if diags := state.Get(context.Background(), &model); diags.HasError() {
		t.Fatalf("failed to read the state: %v", diags)
	}
	return model
}

func assertStillPendingAfter(t *testing.T, diagsText string, hasError bool, want string) {
	t.Helper()
	if !hasError {
		t.Fatal("expected the apply to fail while the version is still pending")
	}
	if !strings.Contains(diagsText, "still pending after "+want+" ") {
		t.Errorf("expected the wait to end after %s, got: %s", want, diagsText)
	}
}

// diagsDetail joins the details of error diagnostics, for message assertions.
func diagsDetail(hasError bool, errs diag.Diagnostics) string {
	if !hasError {
		return ""
	}
	details := make([]string, 0, len(errs))
	for _, d := range errs {
		details = append(details, d.Detail())
	}
	return strings.Join(details, "\n")
}

func TestRegoPolicyResource_Publish_UsesTheGivenTimeout(t *testing.T) {
	r := newRegoPolicyTestResource(t, &fakeRegoAPI{pendingPolls: 1 << 30})
	r.pollTimeout = time.Hour
	data := regoPolicyModel(t, regoValidFiles)

	diags := r.publish(context.Background(), &data, 20*time.Millisecond)

	assertStillPendingAfter(t, diagsDetail(diags.HasError(), diags.Errors()), diags.HasError(), "20ms")
}

func TestRegoPolicyResource_Create_TimeoutsBlockSetsTheWait(t *testing.T) {
	r := newRegoPolicyTestResource(t, &fakeRegoAPI{pendingPolls: 1 << 30})
	r.pollTimeout = time.Hour
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoTimeouts("20ms", "1h")

	resp := regoCreate(t, r, model)

	assertStillPendingAfter(t, diagsDetail(resp.Diagnostics.HasError(), resp.Diagnostics.Errors()), resp.Diagnostics.HasError(), "20ms")
}

func TestRegoPolicyResource_Create_WithoutTimeoutsBlockUsesTheDefault(t *testing.T) {
	for name, block := range map[string]timeouts.Value{
		"no block":             regoNoTimeouts(),
		"block without create": regoTimeouts("", "1h"),
	} {
		t.Run(name, func(t *testing.T) {
			r := newRegoPolicyTestResource(t, &fakeRegoAPI{pendingPolls: 1 << 30})
			r.pollTimeout = 30 * time.Millisecond
			model := regoPolicyModel(t, regoValidFiles)
			model.Timeouts = block

			resp := regoCreate(t, r, model)

			assertStillPendingAfter(t, diagsDetail(resp.Diagnostics.HasError(), resp.Diagnostics.Errors()), resp.Diagnostics.HasError(), "30ms")
		})
	}
}

func TestRegoPolicyResource_Update_TimeoutsBlockSetsTheWait(t *testing.T) {
	api := &fakeRegoAPI{}
	r := newRegoPolicyTestResource(t, api)
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoTimeouts("1h", "20ms")
	created := regoCreate(t, r, model)
	if created.Diagnostics.HasError() {
		t.Fatalf("create failed: %v", created.Diagnostics.Errors())
	}

	api.pendingPolls = 1 << 30
	r.pollTimeout = time.Hour
	changed := regoPolicyModel(t, map[string]string{"policy.rego": "package policy\n\nallow := false\n"})
	changed.Timeouts = model.Timeouts
	resp := regoUpdate(t, r, created.State, changed)

	assertStillPendingAfter(t, diagsDetail(resp.Diagnostics.HasError(), resp.Diagnostics.Errors()), resp.Diagnostics.HasError(), "20ms")
}

// Changing only the timeouts block must not publish: Kosli stores a new
// version on a publish when the newest one is rejected or failed.
func TestRegoPolicyResource_Update_OnlyTimeoutsChangedCallsNoAPI(t *testing.T) {
	api := &fakeRegoAPI{}
	r := newRegoPolicyTestResource(t, api)
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoNoTimeouts()
	created := regoCreate(t, r, model)
	if created.Diagnostics.HasError() {
		t.Fatalf("create failed: %v", created.Diagnostics.Errors())
	}
	before := regoStateModel(t, created.State)
	publishes := len(api.publishBodies)

	planned := before
	planned.Timeouts = regoTimeouts("10m", "15m")
	resp := regoUpdate(t, r, created.State, planned)

	if resp.Diagnostics.HasError() {
		t.Fatalf("update failed: %v", resp.Diagnostics.Errors())
	}
	if got := len(api.publishBodies); got != publishes {
		t.Errorf("expected no publish for a timeouts-only change, got %d more", got-publishes)
	}
	after := regoStateModel(t, resp.State)
	if !after.Timeouts.Equal(planned.Timeouts) {
		t.Errorf("expected the new timeouts in state, got %s", after.Timeouts)
	}
	if !after.Version.Equal(before.Version) || !after.Digest.Equal(before.Digest) {
		t.Errorf("expected version and digest to stay, got version %s digest %s", after.Version, after.Digest)
	}
}

// The timeouts block changing together with something Kosli stores is an
// ordinary update: it publishes, and the plan cannot promise the version.
func TestRegoPolicyResource_Update_TimeoutsAndNameChangedPublishes(t *testing.T) {
	api := &fakeRegoAPI{}
	r := newRegoPolicyTestResource(t, api)
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoNoTimeouts()
	created := regoCreate(t, r, model)
	if created.Diagnostics.HasError() {
		t.Fatalf("create failed: %v", created.Diagnostics.Errors())
	}
	publishes := len(api.publishBodies)

	planned := regoStateModel(t, created.State)
	planned.Name = types.StringValue("Renamed policy")
	planned.Timeouts = regoTimeouts("10m", "15m")
	planned.Version = types.Int64Unknown()
	resp := regoUpdate(t, r, created.State, planned)

	if resp.Diagnostics.HasError() {
		t.Fatalf("update failed: %v", resp.Diagnostics.Errors())
	}
	if got := len(api.publishBodies) - publishes; got != 1 {
		t.Errorf("expected one publish, got %d", got)
	}
	after := regoStateModel(t, resp.State)
	if got := after.Name.ValueString(); got != "Renamed policy" {
		t.Errorf("expected the new name in state, got %q", got)
	}
	if !after.Timeouts.Equal(planned.Timeouts) {
		t.Errorf("expected the new timeouts in state, got %s", after.Timeouts)
	}
}

func TestRegoPolicyResource_ModifyPlan_TimeoutsAndNameChangedLeavesVersionUnknown(t *testing.T) {
	r := newRegoPolicyTestResource(t, &fakeRegoAPI{})
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoNoTimeouts()
	created := regoCreate(t, r, model)
	if created.Diagnostics.HasError() {
		t.Fatalf("create failed: %v", created.Diagnostics.Errors())
	}

	planned := regoStateModel(t, created.State)
	planned.Name = types.StringValue("Renamed policy")
	planned.Version = types.Int64Unknown()
	planned.Timeouts = regoTimeouts("10m", "")
	plan := tfsdk.Plan{Schema: regoPolicySchema(t)}
	if diags := plan.Set(context.Background(), &planned); diags.HasError() {
		t.Fatalf("failed to build the plan: %v", diags)
	}
	resp := &resource.ModifyPlanResponse{Plan: plan}

	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan, State: created.State}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("ModifyPlan failed: %v", resp.Diagnostics.Errors())
	}
	var got regoPolicyResourceModel
	if diags := resp.Plan.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("failed to read the plan: %v", diags)
	}
	if !got.Version.IsUnknown() {
		t.Errorf("expected version to stay unknown, got %s", got.Version)
	}
}

func TestRegoPolicyResource_ModifyPlan_OnlyTimeoutsChangedKeepsVersion(t *testing.T) {
	r := newRegoPolicyTestResource(t, &fakeRegoAPI{})
	model := regoPolicyModel(t, regoValidFiles)
	model.Timeouts = regoNoTimeouts()
	created := regoCreate(t, r, model)
	if created.Diagnostics.HasError() {
		t.Fatalf("create failed: %v", created.Diagnostics.Errors())
	}
	state := regoStateModel(t, created.State)

	planned := state
	planned.Version = types.Int64Unknown()
	planned.Timeouts = regoTimeouts("10m", "")
	plan := tfsdk.Plan{Schema: regoPolicySchema(t)}
	if diags := plan.Set(context.Background(), &planned); diags.HasError() {
		t.Fatalf("failed to build the plan: %v", diags)
	}
	resp := &resource.ModifyPlanResponse{Plan: plan}

	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan, State: created.State}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("ModifyPlan failed: %v", resp.Diagnostics.Errors())
	}
	var got regoPolicyResourceModel
	if diags := resp.Plan.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("failed to read the plan: %v", diags)
	}
	if !got.Version.Equal(state.Version) {
		t.Errorf("expected version to stay %s, got %s", state.Version, got.Version)
	}
}

func TestRegoPolicyPublishesNothing(t *testing.T) {
	base := func() regoPolicyResourceModel {
		m := regoPolicyModel(t, regoValidFiles)
		m.Version = types.Int64Value(3)
		return m
	}
	tests := []struct {
		name   string
		change func(plan, state *regoPolicyResourceModel)
		want   bool
	}{
		{"identical", func(_, _ *regoPolicyResourceModel) {}, true},
		{"timeouts differ", func(p, _ *regoPolicyResourceModel) { p.Timeouts = regoTimeouts("10m", "") }, true},
		{"timeouts and name differ", func(p, _ *regoPolicyResourceModel) {
			p.Timeouts = regoTimeouts("10m", "")
			p.Name = types.StringValue("Other")
		}, false},
		{"files differ", func(p, _ *regoPolicyResourceModel) {
			p.Files = regoFilesMap(t, map[string]string{"policy.rego": "package policy\n"})
		}, false},
		{"name differs", func(p, _ *regoPolicyResourceModel) { p.Name = types.StringValue("Other") }, false},
		{"description differs", func(p, _ *regoPolicyResourceModel) { p.Description = types.StringValue("d") }, false},
		{"input schema differs", func(p, _ *regoPolicyResourceModel) { p.InputSchema = types.StringValue("trails") }, false},
		{"comment differs", func(p, _ *regoPolicyResourceModel) { p.Comment = types.StringValue("c") }, false},
		{"identifier case differs", func(p, _ *regoPolicyResourceModel) { p.Identifier = types.StringValue("Image-Provenance") }, false},
		{"no version in state", func(_, s *regoPolicyResourceModel) { s.Version = types.Int64Null() }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, state := base(), base()
			tt.change(&plan, &state)
			if got := regoPolicyPublishesNothing(&plan, &state); got != tt.want {
				t.Errorf("regoPolicyPublishesNothing = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRegoPolicyResource_Schema_TimeoutsBlock(t *testing.T) {
	block, ok := regoPolicySchema(t).Blocks["timeouts"].(schema.SingleNestedBlock)
	if !ok {
		t.Fatalf("expected a single nested timeouts block, got %T", regoPolicySchema(t).Blocks["timeouts"])
	}
	for _, name := range []string{"create", "update"} {
		a, ok := block.Attributes[name]
		if !ok || !a.IsOptional() {
			t.Errorf("expected timeouts.%s to be an optional attribute", name)
			continue
		}
		for _, want := range []string{"Defaults to `5m`", "bounded by the provider's `timeout`"} {
			if !strings.Contains(a.GetDescription(), want) {
				t.Errorf("expected timeouts.%s to say %q, got: %s", name, want, a.GetDescription())
			}
		}
	}
	for _, name := range []string{"read", "delete"} {
		if _, ok := block.Attributes[name]; ok {
			t.Errorf("timeouts.%s has no wait to bound and should not be offered", name)
		}
	}
}
