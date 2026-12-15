package provider

import (
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"golang.org/x/text/unicode/norm"
)

// normalizeAPIText applies the normalization Kosli applies to every top-level
// string of a request body before storing it: leading and trailing whitespace
// is stripped, and the rest is normalized to Unicode NFC.
func normalizeAPIText(value string) string {
	return norm.NFC.String(strings.TrimFunc(value, isAPIWhitespace))
}

// isAPIWhitespace reports whether the API strips r from the ends of a string.
// The API is written in Python, whose str.strip() also removes the four
// separator control characters U+001C to U+001F, which Go does not count as
// whitespace.
func isAPIWhitespace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// apiTextToState returns the state value for a free-text attribute that the
// API returned as api. current is the attribute's value in the model being
// mapped: the plan on create and update, the prior state on read.
//
// When api is what Kosli stores for current, current is kept. State then
// matches the plan, which Terraform requires after apply ("Provider produced
// inconsistent result after apply" otherwise), and matches the configuration
// on the next plan. This covers a configured value with surrounding
// whitespace, such as a description ending in a newline, and a configured "",
// which the API stores as no value.
//
// Otherwise the value was changed outside Terraform or there is no configured
// value (after an import), and the API's value is used: null for "", so an
// unset attribute does not show as a diff.
func apiTextToState(current types.String, api string) types.String {
	if !current.IsNull() && !current.IsUnknown() && normalizeAPIText(current.ValueString()) == normalizeAPIText(api) {
		return current
	}
	if api == "" {
		return types.StringNull()
	}
	return types.StringValue(api)
}
