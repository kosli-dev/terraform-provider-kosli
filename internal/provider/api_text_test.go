package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNormalizeAPIText(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"unchanged":             {"Production cluster.", "Production cluster."},
		"trailing newline":      {"Production cluster.\n", "Production cluster."},
		"surrounding":           {" \t Production cluster. \r\n", "Production cluster."},
		"inner whitespace kept": {"line one\n\n  line two", "line one\n\n  line two"},
		"whitespace only":       {" \n ", ""},
		"no-break space":        {"\u00a0text\u2003", "text"},
		"separator controls":    {"\x1ctext\x1f", "text"},
		"decomposed to NFC":     {"cafe\u0301", "caf\u00e9"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := normalizeAPIText(tc.in); got != tc.want {
				t.Errorf("normalizeAPIText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAPITextToState(t *testing.T) {
	for name, tc := range map[string]struct {
		current types.String
		api     string
		want    types.String
	}{
		// The configured spelling is kept when the API stores it as returned.
		"same":                   {types.StringValue("text"), "text", types.StringValue("text")},
		"trailing newline":       {types.StringValue("text\n"), "text", types.StringValue("text\n")},
		"leading whitespace":     {types.StringValue("  text"), "text", types.StringValue("  text")},
		"not NFC":                {types.StringValue("cafe\u0301"), "caf\u00e9", types.StringValue("cafe\u0301")},
		"configured empty":       {types.StringValue(""), "", types.StringValue("")},
		"configured whitespace":  {types.StringValue(" "), "", types.StringValue(" ")},
		"stored before trimming": {types.StringValue("text\n"), "text\n", types.StringValue("text\n")},
		// Otherwise the API's value is used.
		"changed in Kosli":         {types.StringValue("text\n"), "other", types.StringValue("other")},
		"inner whitespace differs": {types.StringValue("a  b"), "a b", types.StringValue("a b")},
		"cleared in Kosli":         {types.StringValue("text"), "", types.StringNull()},
		"set in Kosli":             {types.StringNull(), "text", types.StringValue("text")},
		"unset":                    {types.StringNull(), "", types.StringNull()},
		"imported":                 {types.StringNull(), "text", types.StringValue("text")},
		"unknown":                  {types.StringUnknown(), "text", types.StringValue("text")},
		"unknown and empty":        {types.StringUnknown(), "", types.StringNull()},
	} {
		t.Run(name, func(t *testing.T) {
			if got := apiTextToState(tc.current, tc.api); !got.Equal(tc.want) {
				t.Errorf("apiTextToState(%s, %q) = %s, want %s", tc.current, tc.api, got, tc.want)
			}
		})
	}
}
