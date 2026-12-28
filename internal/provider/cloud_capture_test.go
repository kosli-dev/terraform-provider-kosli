package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// testCloudCaptureTagsMap builds a map of cloud provider to tag set.
func testCloudCaptureTagsMap(t *testing.T, tags map[string][]client.CloudCaptureTag) types.Map {
	t.Helper()
	value, diags := cloudCaptureTagsToMap(tags)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return value
}

// testCloudCaptureRegionsMap builds a map of cloud provider to region set.
func testCloudCaptureRegionsMap(t *testing.T, regions map[string][]string) types.Map {
	t.Helper()
	value, diags := cloudCaptureRegionsToMap(context.TODO(), regions)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	return value
}

func TestCloudCaptureRegions_RoundTrip(t *testing.T) {
	ctx := context.TODO()
	value := testCloudCaptureRegionsMap(t, map[string][]string{
		"aws": {"us-east-1", "eu-west-1", "us-east-1"},
		"gcp": {"europe-west1"},
	})

	got, diags := cloudCaptureRegionsFromMap(ctx, value)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	// A repeated region is dropped, since a set cannot hold it, and each
	// provider's regions come back sorted.
	want := map[string][]string{"aws": {"eu-west-1", "us-east-1"}, "gcp": {"europe-west1"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestCloudCaptureRegionsToMap_NothingSetIsNull(t *testing.T) {
	for name, regions := range map[string]map[string][]string{
		"nil":             nil,
		"empty":           {},
		"an empty region": {"aws": {}},
	} {
		if value := testCloudCaptureRegionsMap(t, regions); !value.IsNull() {
			t.Errorf("%s: expected a null map, got %v", name, value)
		}
	}
}

func TestCloudCaptureRegionsFromMap_NullAndUnknownAreEmpty(t *testing.T) {
	ctx := context.TODO()
	unknownSet := types.MapValueMust(cloudCaptureRegionsType, map[string]attr.Value{
		"aws": types.SetUnknown(types.StringType),
	})
	for name, value := range map[string]types.Map{
		"null":           types.MapNull(cloudCaptureRegionsType),
		"unknown":        types.MapUnknown(cloudCaptureRegionsType),
		"an unknown set": unknownSet,
	} {
		got, diags := cloudCaptureRegionsFromMap(ctx, value)
		if diags.HasError() {
			t.Fatalf("%s: unexpected diagnostics: %v", name, diags)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("%s: expected an empty, non-nil map, got %v", name, got)
		}
	}
}

func TestCloudCaptureTags_RoundTrip(t *testing.T) {
	value := testCloudCaptureTagsMap(t, map[string][]client.CloudCaptureTag{
		"aws": {
			{Key: "kosli-capture", Value: "false"},
			{Key: "env", Value: "sandbox"},
			{Key: "env", Value: "dev"},
			{Key: "env", Value: "sandbox"},
		},
		"azure": {{Key: "kosli-capture", Value: ""}},
		"gcp":   {},
	})

	got := cloudCaptureTagsFromMap(value)
	// A repeated tag is dropped, a provider with no tags is left out, and
	// each provider's tags come back ordered by key then value.
	want := map[string][]client.CloudCaptureTag{
		"aws": {
			{Key: "env", Value: "dev"},
			{Key: "env", Value: "sandbox"},
			{Key: "kosli-capture", Value: "false"},
		},
		"azure": {{Key: "kosli-capture", Value: ""}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}
}

func TestCloudCaptureTagsToMap_NothingSetIsNull(t *testing.T) {
	if value := testCloudCaptureTagsMap(t, map[string][]client.CloudCaptureTag{"aws": {}}); !value.IsNull() {
		t.Errorf("expected a null map, got %v", value)
	}
}

// Null and unknown values are skipped at every level, so the validator can
// run over a configuration that is not fully known yet.
func TestCloudCaptureTagsFromMap_SkipsNullAndUnknown(t *testing.T) {
	tag := func(key, value attr.Value) attr.Value {
		return types.ObjectValueMust(cloudCaptureTagType.AttrTypes, map[string]attr.Value{"key": key, "value": value})
	}
	value := types.MapValueMust(cloudCaptureTagsType, map[string]attr.Value{
		"aws": types.SetValueMust(cloudCaptureTagType, []attr.Value{
			tag(types.StringValue("known"), types.StringValue("yes")),
			tag(types.StringUnknown(), types.StringValue("yes")),
			tag(types.StringValue("known"), types.StringNull()),
			types.ObjectUnknown(cloudCaptureTagType.AttrTypes),
		}),
		"azure": types.SetUnknown(cloudCaptureTagType),
		"gcp":   types.SetNull(cloudCaptureTagType),
	})

	got := cloudCaptureTagsFromMap(value)
	want := map[string][]client.CloudCaptureTag{"aws": {{Key: "known", Value: "yes"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %v, got %v", want, got)
	}

	for name, value := range map[string]types.Map{
		"null":    types.MapNull(cloudCaptureTagsType),
		"unknown": types.MapUnknown(cloudCaptureTagsType),
	} {
		if got := cloudCaptureTagsFromMap(value); got == nil || len(got) != 0 {
			t.Errorf("%s: expected an empty, non-nil map, got %v", name, got)
		}
	}
}

func TestStringPointerToState(t *testing.T) {
	empty, value := "", "kosli-abc"
	if got := stringPointerToState(nil); !got.IsNull() {
		t.Errorf("expected null for nil, got %v", got)
	}
	if got := stringPointerToState(&empty); !got.IsNull() {
		t.Errorf("expected null for an empty string, got %v", got)
	}
	if got := stringPointerToState(&value); got.ValueString() != "kosli-abc" {
		t.Errorf("expected %q, got %v", value, got)
	}
}

func TestCloudCaptureTagsValidator(t *testing.T) {
	cases := map[string]struct {
		tags      map[string][]client.CloudCaptureTag
		wantError string
	}{
		"plain tags": {
			tags: map[string][]client.CloudCaptureTag{"aws": {{Key: "kosli-capture", Value: "false"}, {Key: "aws:cloudformation:stack-name", Value: ""}}},
		},
		"an inner space": {
			tags: map[string][]client.CloudCaptureTag{"aws": {{Key: "cost centre", Value: "platform team"}}},
		},
		"an empty key": {
			tags:      map[string][]client.CloudCaptureTag{"aws": {{Key: "", Value: "false"}}},
			wantError: "empty key",
		},
		"a key ending in a space": {
			tags:      map[string][]client.CloudCaptureTag{"gcp": {{Key: "env ", Value: "sandbox"}}},
			wantError: "starts or ends with whitespace",
		},
		"a value starting with a newline": {
			tags:      map[string][]client.CloudCaptureTag{"azure": {{Key: "env", Value: "\nsandbox"}}},
			wantError: "starts or ends with whitespace",
		},
		"a value not in NFC": {
			tags:      map[string][]client.CloudCaptureTag{"aws": {{Key: "owner", Value: "Rene\u0301"}}},
			wantError: "normalization form C",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := &validator.MapResponse{}
			cloudCaptureTagsValidator{}.ValidateMap(context.TODO(), validator.MapRequest{
				Path:        path.Root("skip_tags"),
				ConfigValue: testCloudCaptureTagsMap(t, tc.tags),
			}, resp)

			if tc.wantError == "" {
				if resp.Diagnostics.HasError() {
					t.Errorf("expected no error, got %v", resp.Diagnostics)
				}
				return
			}
			if resp.Diagnostics.ErrorsCount() != 1 {
				t.Fatalf("expected 1 error, got %v", resp.Diagnostics)
			}
			if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, tc.wantError) {
				t.Errorf("expected the error to mention %q, got %q", tc.wantError, detail)
			}
		})
	}
}

func TestCloudCaptureTagsValidator_Descriptions(t *testing.T) {
	v := cloudCaptureTagsValidator{}
	if v.Description(context.TODO()) == "" || v.MarkdownDescription(context.TODO()) == "" {
		t.Error("expected non-empty descriptions")
	}
}
