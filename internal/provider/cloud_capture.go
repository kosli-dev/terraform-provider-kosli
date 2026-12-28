package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/kosli-dev/terraform-provider-kosli/pkg/client"
)

// cloudProviders are the keys of the per-cloud settings, and the values of an
// account's cloud_provider.
var cloudProviders = []string{client.CloudProviderAWS, client.CloudProviderAzure, client.CloudProviderGCP}

// cloudCaptureBetaNote ends the description of everything that talks to the
// Cloud Capture API, which Kosli has not published yet.
const cloudCaptureBetaNote = "\n\n~> **Beta:** Cloud Capture is in beta. Until Kosli publishes the Cloud Capture API, " +
	"this may change in a minor release of the provider."

var (
	cloudCaptureRegionsType = types.SetType{ElemType: types.StringType}
	cloudCaptureTagType     = types.ObjectType{AttrTypes: map[string]attr.Type{
		"key":   types.StringType,
		"value": types.StringType,
	}}
	cloudCaptureTagsType = types.SetType{ElemType: cloudCaptureTagType}
)

// cloudCaptureRegionsFromMap reads a map of cloud provider to region set. A
// null or unknown map, and a null or unknown set inside it, read as absent.
func cloudCaptureRegionsFromMap(ctx context.Context, regions types.Map) (map[string][]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	result := map[string][]string{}
	if regions.IsNull() || regions.IsUnknown() {
		return result, diags
	}
	for provider, element := range regions.Elements() {
		set, ok := element.(types.Set)
		if !ok || set.IsNull() || set.IsUnknown() {
			continue
		}
		var values []string
		diags.Append(set.ElementsAs(ctx, &values, false)...)
		sort.Strings(values)
		result[provider] = values
	}
	return result, diags
}

// cloudCaptureRegionsToMap builds the map of cloud provider to region set, or
// a null map when no provider lists any: the API stores no empty list, so
// nothing set is the only thing an empty answer can mean.
func cloudCaptureRegionsToMap(ctx context.Context, regions map[string][]string) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := make(map[string]attr.Value, len(regions))
	for provider, values := range regions {
		if len(values) == 0 {
			continue
		}
		set, d := types.SetValueFrom(ctx, types.StringType, uniqueStrings(values))
		diags.Append(d...)
		elements[provider] = set
	}
	if len(elements) == 0 {
		return types.MapNull(cloudCaptureRegionsType), diags
	}
	result, d := types.MapValue(cloudCaptureRegionsType, elements)
	diags.Append(d...)
	return result, diags
}

// cloudCaptureTagsFromMap reads a map of cloud provider to tag set, each
// provider's tags ordered by key then value. Null and unknown values read as
// absent, at every level.
func cloudCaptureTagsFromMap(tags types.Map) map[string][]client.CloudCaptureTag {
	result := map[string][]client.CloudCaptureTag{}
	if tags.IsNull() || tags.IsUnknown() {
		return result
	}
	for provider, element := range tags.Elements() {
		set, ok := element.(types.Set)
		if !ok || set.IsNull() || set.IsUnknown() {
			continue
		}
		providerTags := []client.CloudCaptureTag{}
		for _, tagElement := range set.Elements() {
			object, ok := tagElement.(types.Object)
			if !ok || object.IsNull() || object.IsUnknown() {
				continue
			}
			key, keyOK := object.Attributes()["key"].(types.String)
			value, valueOK := object.Attributes()["value"].(types.String)
			if !keyOK || !valueOK || key.IsNull() || key.IsUnknown() || value.IsNull() || value.IsUnknown() {
				continue
			}
			providerTags = append(providerTags, client.CloudCaptureTag{Key: key.ValueString(), Value: value.ValueString()})
		}
		sort.Slice(providerTags, func(i, j int) bool {
			if providerTags[i].Key != providerTags[j].Key {
				return providerTags[i].Key < providerTags[j].Key
			}
			return providerTags[i].Value < providerTags[j].Value
		})
		result[provider] = providerTags
	}
	return result
}

// cloudCaptureTagsToMap builds the map of cloud provider to tag set, or a
// null map when no provider has any tags.
func cloudCaptureTagsToMap(tags map[string][]client.CloudCaptureTag) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	elements := make(map[string]attr.Value, len(tags))
	for provider, providerTags := range tags {
		if len(providerTags) == 0 {
			continue
		}
		seen := make(map[client.CloudCaptureTag]bool, len(providerTags))
		objects := make([]attr.Value, 0, len(providerTags))
		for _, tag := range providerTags {
			if seen[tag] {
				continue
			}
			seen[tag] = true
			object, d := types.ObjectValue(cloudCaptureTagType.AttrTypes, map[string]attr.Value{
				"key":   types.StringValue(tag.Key),
				"value": types.StringValue(tag.Value),
			})
			diags.Append(d...)
			objects = append(objects, object)
		}
		set, d := types.SetValue(cloudCaptureTagType, objects)
		diags.Append(d...)
		elements[provider] = set
	}
	if len(elements) == 0 {
		return types.MapNull(cloudCaptureTagsType), diags
	}
	result, d := types.MapValue(cloudCaptureTagsType, elements)
	diags.Append(d...)
	return result, diags
}

// stringPointerToState maps an optional API string to state: null when the
// API left it out.
func stringPointerToState(value *string) types.String {
	if value == nil || *value == "" {
		return types.StringNull()
	}
	return types.StringValue(*value)
}

// cloudCaptureTagsValidator checks every tag of a map of cloud provider to tag
// set. Kosli strips surrounding whitespace from a tag's key and value and
// normalizes them to NFC before storing them, so a tag written any other way
// would come back different from the plan.
type cloudCaptureTagsValidator struct{}

func (cloudCaptureTagsValidator) Description(context.Context) string {
	return "each tag has a key, and neither its key nor its value starts or ends with whitespace"
}

func (v cloudCaptureTagsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (cloudCaptureTagsValidator) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	for provider, tags := range cloudCaptureTagsFromMap(req.ConfigValue) {
		for _, tag := range tags {
			if tag.Key == "" {
				resp.Diagnostics.AddAttributeError(req.Path, "Invalid Tag",
					fmt.Sprintf("A tag for %q has an empty key.", provider))
			}
			if normalizeAPIText(tag.Key) != tag.Key || normalizeAPIText(tag.Value) != tag.Value {
				resp.Diagnostics.AddAttributeError(req.Path, "Invalid Tag",
					fmt.Sprintf("The tag %q = %q for %q starts or ends with whitespace, or is not in Unicode "+
						"normalization form C. Kosli would store it differently from how it is written.",
						tag.Key, tag.Value, provider))
			}
		}
	}
}
