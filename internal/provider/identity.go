package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// identityAttribute is one string attribute of a resource identity. It has the
// name of the state attribute it mirrors.
type identityAttribute struct {
	Name        string
	Description string
}

// stringIdentitySchema builds a resource identity of string attributes, each
// required when importing by identity.
func stringIdentitySchema(attributes ...identityAttribute) identityschema.Schema {
	schemaAttributes := make(map[string]identityschema.Attribute, len(attributes))
	for _, attribute := range attributes {
		schemaAttributes[attribute.Name] = identityschema.StringAttribute{
			RequiredForImport: true,
			Description:       attribute.Description,
		}
	}
	return identityschema.Schema{Attributes: schemaAttributes}
}

// syncIdentityFromState copies the named string attributes from state into the
// resource identity. Create, Read and Update defer it, so the identity follows
// whatever state the method leaves, on every return path.
//
// identity is nil when the running Terraform does not support resource
// identity (before 1.12), and state is null once a resource is removed; there
// is nothing to set in either case.
func syncIdentityFromState(ctx context.Context, state tfsdk.State, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics, attributes ...string) {
	if identity == nil || state.Raw.IsNull() {
		return
	}

	values := make(map[string]types.String, len(attributes))
	for _, attribute := range attributes {
		var value types.String
		if d := state.GetAttribute(ctx, path.Root(attribute), &value); d.HasError() {
			diags.Append(d...)
			return
		}
		// Deliberate: a state without the value, such as a partial one a
		// failed create leaves, has no identity to give yet.
		if value.IsNull() || value.IsUnknown() {
			return
		}
		values[attribute] = value
	}

	for _, attribute := range attributes {
		diags.Append(identity.SetAttribute(ctx, path.Root(attribute), values[attribute])...)
	}
}

// importStateFromIDOrIdentity resolves the string attributes a resource is
// imported by. An import ID (`terraform import`, or an import block with `id`)
// goes through parseID, which reports a malformed ID on diags; otherwise the
// values come from the import block's `identity`. ok is false when an error
// diagnostic was added.
func importStateFromIDOrIdentity(ctx context.Context, id string, identity *tfsdk.ResourceIdentity, diags *diag.Diagnostics, parseID func(id string, diags *diag.Diagnostics) (map[string]string, bool), attributes ...string) (map[string]string, bool) {
	if id != "" {
		return parseID(id, diags)
	}

	if identity == nil {
		diags.AddError(
			"Missing Import Identifier",
			"The import has neither an ID nor a resource identity. Give the import an `id`, or an `identity` on Terraform 1.12 or later.",
		)
		return nil, false
	}

	values := make(map[string]string, len(attributes))
	for _, attribute := range attributes {
		var value types.String
		if d := identity.GetAttribute(ctx, path.Root(attribute), &value); d.HasError() {
			diags.Append(d...)
			return nil, false
		}
		if value.IsNull() || value.IsUnknown() || value.ValueString() == "" {
			diags.AddAttributeError(
				path.Root(attribute),
				"Missing Import Identity Attribute",
				"The import identity needs a value for `"+attribute+"`.",
			)
			return nil, false
		}
		values[attribute] = value.ValueString()
	}
	return values, true
}
