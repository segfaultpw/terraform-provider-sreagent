package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/client"
)

var (
	_ resource.Resource                = (*facadeResource)(nil)
	_ resource.ResourceWithConfigure   = (*facadeResource)(nil)
	_ resource.ResourceWithImportState = (*facadeResource)(nil)
	_ resource.ResourceWithIdentity    = (*facadeResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*facadeResource)(nil)

	_ resource.ResourceWithValidateConfig = (*facadeResource)(nil)
)

type facadeResource struct {
	spec   Spec
	client *client.Client
}

// privateData is what the framework's private state accessors share.
type privateData interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

type op int

const (
	opCreate op = iota
	opUpdate
)

// NewResource returns a factory for spec.
func NewResource(spec Spec) func() resource.Resource {
	return func() resource.Resource { return &facadeResource{spec: spec} }
}

func (r *facadeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.TypeName
}

func (r *facadeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *facadeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true, Description: "The row's identifier on the platform.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
	}
	for _, a := range r.spec.Attrs {
		for name, sa := range resourceAttributes(r.spec, a, r.spec.Shape == Singleton) {
			attrs[name] = sa
		}
	}
	resp.Schema = schema.Schema{Description: r.spec.Description, Attributes: attrs}
}

// configView reads the configuration being validated, the plan being modified or
// the prior state, by API field name: src is whichever of the three the check is
// to judge.
type configView struct {
	ctx   context.Context
	src   valueSource
	attrs []Attr
	diags *diag.Diagnostics
}

var _ Config = configView{}

func (c configView) lookup(name string) (Attr, bool) {
	for _, a := range c.attrs {
		if a.Name == name {
			return a, true
		}
	}
	return Attr{}, false
}

// path is the path of a string attribute, a secret's write-only argument under
// the secret's own name.
func (c configView) path(name string) (path.Path, bool) {
	a, ok := c.lookup(name)
	if !ok {
		return path.Path{}, false
	}
	if a.Secret {
		return path.Root(a.Attribute() + "_wo"), true
	}
	if a.Kind != String {
		return path.Path{}, false
	}
	return path.Root(a.Attribute()), true
}

// issuePath is where a refusal about an attribute of any kind is shown.
func (c configView) issuePath(name string) (path.Path, bool) {
	a, ok := c.lookup(name)
	if !ok {
		return path.Path{}, false
	}
	if a.Secret {
		return path.Root(a.Attribute() + "_wo"), true
	}
	return path.Root(a.Attribute()), true
}

// attrOf is the attribute a check named, which must be of the kind it reads.
func (c configView) attrOf(name string, want Kind, kind string) (path.Path, bool) {
	a, ok := c.lookup(name)
	if !ok || a.Kind != want {
		c.diags.AddError("Provider bug", fmt.Sprintf("a configuration check names %q, which is not %s attribute of the resource", name, kind))
		return path.Path{}, false
	}
	if a.Secret {
		return path.Root(a.Attribute() + "_wo"), true
	}
	return path.Root(a.Attribute()), true
}

func (c configView) String(name string) (string, Presence) {
	p, ok := c.path(name)
	if !ok {
		c.diags.AddError("Provider bug", fmt.Sprintf("a configuration check names %q, which is not a string attribute of the resource", name))
		return "", Absent
	}
	var v types.String
	c.diags.Append(c.src.GetAttribute(c.ctx, p, &v)...)
	switch {
	case v.IsUnknown():
		return "", Unknown
	case v.IsNull():
		return "", Absent
	}
	return v.ValueString(), Present
}

func (c configView) Bool(name string) (bool, Presence) {
	p, ok := c.attrOf(name, Bool, "a boolean")
	if !ok {
		return false, Absent
	}
	var v types.Bool
	c.diags.Append(c.src.GetAttribute(c.ctx, p, &v)...)
	switch {
	case v.IsUnknown():
		return false, Unknown
	case v.IsNull():
		return false, Absent
	}
	return v.ValueBool(), Present
}

func (c configView) Int(name string) (int64, Presence) {
	p, ok := c.attrOf(name, Int, "an integer")
	if !ok {
		return 0, Absent
	}
	var v types.Int64
	c.diags.Append(c.src.GetAttribute(c.ctx, p, &v)...)
	switch {
	case v.IsUnknown():
		return 0, Unknown
	case v.IsNull():
		return 0, Absent
	}
	return v.ValueInt64(), Present
}

func (c configView) Strings(name string) ([]string, Presence) {
	if a, ok := c.lookup(name); ok && a.Kind == JSON {
		return c.jsonStrings(a)
	}
	p, ok := c.attrOf(name, StringList, "a list")
	if !ok {
		return nil, Absent
	}
	var v types.List
	c.diags.Append(c.src.GetAttribute(c.ctx, p, &v)...)
	switch {
	case v.IsUnknown():
		return nil, Unknown
	case v.IsNull():
		return nil, Absent
	}
	out := make([]string, 0, len(v.Elements()))
	for _, e := range v.Elements() {
		s, ok := e.(types.String)
		if !ok || s.IsUnknown() {
			return nil, Unknown
		}
		out = append(out, s.ValueString())
	}
	return out, Present
}

// jsonStrings reads a JSON attribute that holds an array of strings (the
// classes a platform answers as a computed list). A value that is not such an
// array is Unknown: a check never judges what it cannot read.
func (c configView) jsonStrings(a Attr) ([]string, Presence) {
	var v jsontypes.Normalized
	c.diags.Append(c.src.GetAttribute(c.ctx, path.Root(a.Attribute()), &v)...)
	switch {
	case v.IsUnknown():
		return nil, Unknown
	case v.IsNull():
		return nil, Absent
	}
	var out []string
	if err := json.Unmarshal([]byte(v.ValueString()), &out); err != nil {
		return nil, Unknown
	}
	if out == nil {
		out = []string{}
	}
	return out, Present
}

// List reports whether the configuration states a list attribute.
func (c configView) List(name string) Presence {
	for _, a := range c.attrs {
		if a.Name != name || a.Kind != StringList {
			continue
		}
		var v types.List
		c.diags.Append(c.src.GetAttribute(c.ctx, path.Root(a.Attribute()), &v)...)
		switch {
		case v.IsUnknown():
			return Unknown
		case v.IsNull():
			return Absent
		}
		return Present
	}
	c.diags.AddError("Provider bug", fmt.Sprintf("a configuration check names %q, which is not a list attribute of the resource", name))
	return Absent
}

// report shows an issue against its attribute, or against the resource when it
// names none; a Warning is said and does not fail the plan.
func (c configView) report(diags *diag.Diagnostics, issue Issue) {
	p, onAttr := c.issuePath(issue.Attr)
	switch {
	case issue.Warning && onAttr:
		diags.AddAttributeWarning(p, issue.Summary, issue.Detail)
	case issue.Warning:
		diags.AddWarning(issue.Summary, issue.Detail)
	case onAttr:
		diags.AddAttributeError(p, issue.Summary, issue.Detail)
	default:
		diags.AddError(issue.Summary, issue.Detail)
	}
}

// ValidateConfig runs the spec's Checks, then refuses at plan a non-empty list
// the platform would refuse beside another attribute (RefusedWith). Only a
// configuration that states both is judged: an unknown value could still turn
// out empty.
func (r *facadeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	view := configView{ctx: ctx, src: req.Config, attrs: r.spec.Attrs, diags: &resp.Diagnostics}
	for _, check := range r.spec.Checks {
		for _, issue := range check(view) {
			view.report(&resp.Diagnostics, issue)
		}
	}
	r.validateFollows(ctx, req, resp)
	for _, a := range r.spec.Attrs {
		if len(a.IgnoredValues) == 0 {
			continue
		}
		var list types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.Attribute()), &list)...)
		if list.IsNull() || list.IsUnknown() {
			continue
		}
		for _, e := range list.Elements() {
			if v, ok := e.(types.String); ok && !v.IsUnknown() && slices.Contains(a.IgnoredValues, v.ValueString()) {
				resp.Diagnostics.AddAttributeError(path.Root(a.Attribute()), fmt.Sprintf("%q is not managed by this list", v.ValueString()), a.IgnoredWhy)
			}
		}
	}
	for _, a := range r.spec.Attrs {
		if a.RefusedWith == "" {
			continue
		}
		var list types.List
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.Attribute()), &list)...)
		var other types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(a.RefusedWith), &other)...)
		if resp.Diagnostics.HasError() || list.IsNull() || list.IsUnknown() || len(list.Elements()) == 0 || other.IsNull() || other.IsUnknown() {
			continue
		}
		value := other.ValueString()
		for _, o := range r.spec.Attrs {
			if o.Name == a.RefusedWith && o.Normalize != nil {
				value = o.Normalize(value)
			}
		}
		if value == "" {
			continue
		}
		resp.Diagnostics.AddAttributeError(path.Root(a.Attribute()), "Not allowed with "+a.RefusedWith,
			fmt.Sprintf("%s Remove %s, or remove %s (now %q) and set it on the binding with none.", a.RefusedWhy, a.Attribute(), a.RefusedWith, other.ValueString()))
	}
}

func (r *facadeResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	if r.spec.Shape == ServiceBinding {
		resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
			"service":     identityschema.StringAttribute{RequiredForImport: true},
			"environment": identityschema.StringAttribute{OptionalForImport: true},
		}}
		return
	}
	if r.spec.Shape == PathAndQuery {
		resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
			r.spec.IDAttr:    identityschema.StringAttribute{RequiredForImport: true},
			r.spec.QueryAttr: identityschema.StringAttribute{OptionalForImport: true},
		}}
		return
	}
	resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
		"id": identityschema.StringAttribute{RequiredForImport: true},
	}}
}

func resourceAttributes(spec Spec, a Attr, singleton bool) map[string]schema.Attribute {
	if a.Address {
		return map[string]schema.Attribute{a.Attribute(): schema.StringAttribute{
			Required: true, Description: a.Description,
			PlanModifiers: []planmodifier.String{replaceAddress(spec, a)},
		}}
	}
	if a.Secret {
		n := a.Attribute()
		version := schema.Int64Attribute{Optional: true, Description: fmt.Sprintf("Change this number to send %s_wo again. Set it whenever %s_wo is set.", n, n)}
		if a.CreateOnly {
			version.PlanModifiers = []planmodifier.Int64{int64planmodifier.RequiresReplace()}
		}
		return map[string]schema.Attribute{
			// Optional even when the API requires the secret on create: an imported
			// row already holds it, and a required argument would force every import
			// to restate a value nobody can read back. Create checks it instead.
			n + "_wo":         schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true, Description: a.Description + " Write-only: never stored in state or plan."},
			n + "_wo_version": version,
			// Stable until ModifyPlan says the secret is being sent.
			n + "_set": schema.BoolAttribute{Computed: true, Description: fmt.Sprintf("Whether the platform holds a value for %s.", n), PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
		}
	}
	if a.Local {
		return map[string]schema.Attribute{a.Attribute(): schema.StringAttribute{Computed: true, Description: a.Description}}
	}
	if a.Kept {
		return map[string]schema.Attribute{a.Attribute(): schema.ListAttribute{
			ElementType: types.StringType, Optional: true,
			Description: describe(a),
			Validators:  []validator.List{listvalidator.UniqueValues(), listvalidator.ValueStringsAre(stringvalidator.OneOf(a.OneOf...))},
		}}
	}
	if a.WriteOnly {
		return map[string]schema.Attribute{a.Attribute(): schema.ListAttribute{
			ElementType: types.StringType, Optional: true, WriteOnly: true,
			Description: describe(a) + " Write-only: never stored in state or plan.",
			Validators:  []validator.List{listvalidator.UniqueValues(), listvalidator.ValueStringsAre(stringvalidator.OneOf(a.OneOf...))},
		}}
	}
	required := a.Required && !a.Computed
	optional := !required && !a.Computed
	clearable := a.Clearable && !singleton
	// A NotRead argument is never answered, so the platform can never fill it:
	// left out of the configuration it stays null rather than unknown.
	computed := a.Computed || (!required && !clearable && !a.NotRead)
	// A default makes the attribute Computed so that the framework can plan it.
	// It is never carried from state: removing a stated value must plan the
	// default, not the value the row still holds.
	_, defaulted := a.defaultValue()
	computed = computed || defaulted
	stable := computed && !a.Computed && !a.Recomputed && !defaulted
	switch a.Kind {
	case String, JSON:
		mods := []planmodifier.String{}
		if stable {
			mods = append(mods, stringplanmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, replaceString(a))
		}
		if a.Timestamp {
			mods = append([]planmodifier.String{sameInstantAsState{}}, mods...)
		}
		sa := schema.StringAttribute{Description: describe(a), Required: required, Optional: optional, Computed: computed, PlanModifiers: mods}
		if a.Kind == JSON {
			sa.CustomType = jsontypes.NormalizedType{}
		}
		if len(a.OneOf) > 0 {
			sa.Validators = append(sa.Validators, stringvalidator.OneOf(a.OneOf...))
		}
		if len(a.HiddenKeys) > 0 {
			sa.Validators = append(sa.Validators, refuseKeys{keys: a.HiddenKeys})
		}
		if a.Kind == String {
			if a.Trim {
				sa.Validators = append(sa.Validators, trimmed{})
			}
			if a.Timestamp {
				sa.Validators = append(sa.Validators, rfc3339{})
			}
			sa.Validators = append(sa.Validators, a.stringBounds()...)
		}
		if v, ok := a.defaultValue(); ok {
			sa.Default = stringdefault.StaticString(v.(types.String).ValueString())
		}
		return map[string]schema.Attribute{a.Attribute(): sa}
	case Int:
		mods := []planmodifier.Int64{}
		if stable {
			mods = append(mods, int64planmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, int64planmodifier.RequiresReplace())
		}
		ia := schema.Int64Attribute{Description: a.Description, Required: required, Optional: optional, Computed: computed, PlanModifiers: mods}
		var bounds []validator.Int64
		if a.Min != nil || a.Max != nil {
			bounds = append(bounds, intBounds{min: a.Min, max: a.Max})
		}
		if len(a.IntOneOf) > 0 {
			bounds = append(bounds, intOneOf{values: a.IntOneOf})
		}
		for _, v := range bounds {
			if sentinel, ok := a.nullAsValue(); ok {
				v = nullAsInt{sentinel: sentinel.(types.Int64).ValueInt64(), meaning: a.NullAsMeaning, inner: v}
			}
			ia.Validators = append(ia.Validators, v)
		}
		if v, ok := a.defaultValue(); ok {
			ia.Default = int64default.StaticInt64(v.(types.Int64).ValueInt64())
		}
		return map[string]schema.Attribute{a.Attribute(): ia}
	case Float:
		mods := []planmodifier.Float64{}
		if stable {
			mods = append(mods, float64planmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, float64planmodifier.RequiresReplace())
		}
		fa := schema.Float64Attribute{Description: a.Description, Required: required, Optional: optional, Computed: computed, PlanModifiers: mods}
		if v, ok := a.defaultValue(); ok {
			fa.Default = float64default.StaticFloat64(v.(types.Float64).ValueFloat64())
		}
		return map[string]schema.Attribute{a.Attribute(): fa}
	case Bool:
		mods := []planmodifier.Bool{}
		if stable {
			mods = append(mods, boolplanmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, boolplanmodifier.RequiresReplace())
		}
		ba := schema.BoolAttribute{Description: a.Description, Required: required, Optional: optional, Computed: computed, PlanModifiers: mods}
		if v, ok := a.defaultValue(); ok {
			ba.Default = booldefault.StaticBool(v.(types.Bool).ValueBool())
		}
		return map[string]schema.Attribute{a.Attribute(): ba}
	case StringList:
		mods := []planmodifier.List{}
		if stable {
			mods = append(mods, listplanmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, listplanmodifier.RequiresReplace())
		}
		if a.Unordered {
			mods = append([]planmodifier.List{sameSetAsState{normalize: a.Normalize}}, mods...)
		}
		if a.Normalize != nil {
			mods = append([]planmodifier.List{sameNormalizedAsState{normalize: a.Normalize}}, mods...)
		}
		// The platform trims and deduplicates list entries (field names aside,
		// which it keeps as written), so a padded or repeated one would read
		// back changed; refuse it at plan instead.
		validators := []validator.List{listvalidator.UniqueValues()}
		if a.FieldNames {
			validators = append(validators, listvalidator.ValueStringsAre(fieldName{}))
		} else {
			validators = append(validators, listvalidator.ValueStringsAre(trimmed{}))
		}
		if len(a.OneOf) > 0 {
			validators = append(validators, listvalidator.ValueStringsAre(stringvalidator.OneOf(a.OneOf...)))
		}
		if a.ItemMaxLength > 0 {
			validators = append(validators, listvalidator.ValueStringsAre(itemLength{max: a.ItemMaxLength}))
		}
		if a.ItemCheck != nil {
			validators = append(validators, listvalidator.ValueStringsAre(itemRefused{check: a.ItemCheck}))
		}
		if a.Normalize != nil {
			validators = append(validators, uniqueAfter{normalize: a.Normalize})
		}
		if a.MaxItems > 0 {
			validators = append(validators, listvalidator.SizeAtMost(a.MaxItems))
		}
		if a.MinItems > 0 {
			validators = append(validators, listvalidator.SizeAtLeast(a.MinItems))
		}
		la := schema.ListAttribute{ElementType: types.StringType, Description: describe(a), Required: required, Optional: optional, Computed: computed, PlanModifiers: mods, Validators: validators}
		if v, ok := a.defaultValue(); ok {
			la.Default = listdefault.StaticValue(v.(types.List))
		}
		return map[string]schema.Attribute{a.Attribute(): la}
	case StringMap:
		mods := []planmodifier.Map{}
		if stable {
			mods = append(mods, mapplanmodifier.UseStateForUnknown())
		}
		if a.CreateOnly || a.NotRead {
			mods = append(mods, mapplanmodifier.RequiresReplace())
		}
		if a.Normalize != nil {
			mods = append([]planmodifier.Map{sameNormalizedMapAsState{normalize: a.Normalize}}, mods...)
		}
		ma := schema.MapAttribute{ElementType: types.StringType, Description: a.Description, Required: required, Optional: optional, Computed: computed, PlanModifiers: mods,
			Validators: []validator.Map{mapShape{keys: a.MapKeys, maxLen: a.ItemMaxLength, check: a.ItemCheck}}}
		return map[string]schema.Attribute{a.Attribute(): ma}
	}
	return nil
}

// stringBounds are the validators the published length bounds and pattern
// become. A value the attribute reads a null as (NullAs) passes them, since it
// stands for none of the value the bounds describe.
func (a Attr) stringBounds() []validator.String {
	var out []validator.String
	if a.MinLength > 0 || a.MaxLength > 0 {
		out = append(out, codePoints{min: a.MinLength, max: a.MaxLength})
	}
	if a.Pattern != "" {
		out = append(out, matchesPattern{re: regexp.MustCompile(a.Pattern), raw: a.Pattern})
	}
	if sentinel, ok := a.nullAsValue(); ok {
		for i, v := range out {
			out[i] = nullAsString{sentinel: sentinel.(types.String).ValueString(), meaning: a.NullAsMeaning, inner: v}
		}
	}
	return out
}

// replaceString replaces the row when a CreateOnly string changes. For a
// value the platform normalizes, only a change that survives normalization
// counts: an import reads the stored "checkout", and a configured "Checkout"
// is the same service, not a new one.
func replaceString(a Attr) planmodifier.String {
	normalize := a.normalizer()
	if normalize == nil {
		return stringplanmodifier.RequiresReplace()
	}
	desc := "Changing it replaces the row; a change of case or surrounding space does not."
	if a.Timestamp {
		desc = "Changing it replaces the row; the same instant written another way does not."
	}
	return stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = req.PlanValue.IsUnknown() || normalize(req.PlanValue.ValueString()) != normalize(req.StateValue.ValueString())
	}, desc, desc)
}

// replaceAddress replaces the row when its address changes, unless the new text
// is, without doubt, the same row. The row's id holds the canonical halves the
// platform answered (the path value and the query value of a PathAndQuery id), so
// the only proof of identity is the new text equal to one of them: the path half
// exactly (a child's uuid), the query half, or a natural key that is a login,
// without regard to case (GitHub keeps a login unique in any case). A
// display name is never proof, because organization names are not unique: two
// siblings can differ only by case. Anything else, another case of a name, a name
// for an id, a login for a number, replaces the row, which is safe for a resource
// whose destroy writes nothing and whose create adopts the row and writes only
// what the block states.
func replaceAddress(spec Spec, a Attr) planmodifier.String {
	const desc = "Changing it replaces the row, unless the new text is the row's own id or account as the platform answered it (a login in another case); a name is never taken for the same row."
	return stringplanmodifier.RequiresReplaceIf(func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		if req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
			resp.RequiresReplace = !req.PlanValue.Equal(req.StateValue)
			return
		}
		var id types.String
		if d := req.State.GetAttribute(ctx, path.Root("id"), &id); d.HasError() || id.IsNull() || id.IsUnknown() {
			resp.RequiresReplace = true
			return
		}
		want := req.PlanValue.ValueString()
		if spec.Shape == NaturalKey {
			resp.RequiresReplace = !strings.EqualFold(want, id.ValueString())
			return
		}
		segment, value, ok := splitPathQueryID(spec.QueryAttr, id.ValueString())
		switch {
		case !ok:
			resp.RequiresReplace = true
		case a.Name == spec.IDAttr:
			resp.RequiresReplace = want != segment
		case a.Name == spec.QueryAttr:
			resp.RequiresReplace = !strings.EqualFold(want, value)
		default:
			resp.RequiresReplace = true
		}
	}, desc, desc)
}

func (r *facadeResource) title(verb string) string {
	return fmt.Sprintf("Could not %s sreagent_%s", verb, r.spec.TypeName)
}

// rowPath addresses one row; id is the resource's own id attribute.
func (r *facadeResource) rowPath(id string) (string, url.Values) {
	switch r.spec.Shape {
	case Singleton:
		return r.spec.Key, nil
	case ServiceBinding:
		service, env := splitBindingID(id)
		q := url.Values{}
		if env != "" {
			q.Set("environment", env)
		}
		return r.spec.Key + "/" + url.PathEscape(service), q
	case PathAndQuery:
		segment, value, _ := splitPathQueryID(r.spec.QueryAttr, id)
		q := url.Values{}
		if value != "" {
			q.Set(r.spec.QueryAttr, value)
		}
		return r.spec.Key + "/" + url.PathEscape(segment), q
	}
	return r.spec.Key + "/" + url.PathEscape(id), nil
}

// pathQueryID is the id of a PathAndQuery row: the escaped path value, and the
// query value when there is one, in the form an import takes.
func pathQueryID(queryName, segment, value string) string {
	id := url.PathEscape(segment)
	if value != "" {
		id += "?" + queryName + "=" + url.QueryEscape(value)
	}
	return id
}

// splitPathQueryID undoes pathQueryID. ok is false for an id that carries a
// query other than queryName, which an import refuses.
func splitPathQueryID(queryName, id string) (segment, value string, ok bool) {
	escaped, query, found := strings.Cut(id, "?")
	segment, err := url.PathUnescape(escaped)
	if err != nil {
		segment = escaped
	}
	if !found {
		return segment, "", true
	}
	name, raw, hasValue := strings.Cut(query, "=")
	if name != queryName || !hasValue || strings.ContainsAny(raw, "&?") {
		return segment, "", false
	}
	value, err = url.QueryUnescape(raw)
	if err != nil {
		value = raw
	}
	return segment, value, true
}

func bindingID(service, env string) string {
	id := url.PathEscape(service)
	if env != "" {
		id += "?environment=" + url.QueryEscape(env)
	}
	return id
}

func splitBindingID(id string) (string, string) {
	escaped, query, _ := strings.Cut(id, "?environment=")
	service, err := url.PathUnescape(escaped)
	if err != nil {
		service = escaped
	}
	env, err := url.QueryUnescape(query)
	if err != nil {
		env = query
	}
	return service, env
}

// RowID is the id Terraform holds for a row: the uuid, the natural key, the
// singleton's key, or a service binding's escaped Location form.
func RowID(spec Spec, row map[string]any) string {
	switch spec.Shape {
	case Singleton:
		return spec.Key
	case NaturalKey:
		return fmt.Sprint(row[spec.IDAttr])
	case ServiceBinding:
		env, _ := row["environment"].(string)
		return bindingID(fmt.Sprint(row["service"]), env)
	case PathAndQuery:
		value, _ := row[spec.QueryAttr].(string)
		return pathQueryID(spec.QueryAttr, fmt.Sprint(row[spec.IDAttr]), value)
	}
	if id, ok := row["id"].(string); ok {
		return id
	}
	if spec.ListIDAttr != "" {
		return fmt.Sprint(row[spec.ListIDAttr])
	}
	return ""
}

func (r *facadeResource) body(ctx context.Context, plan, config, state valueSource, o op) (map[string]any, []string, diag.Diagnostics) {
	var diags diag.Diagnostics
	body := map[string]any{}
	var secrets []string
	for _, a := range r.spec.Attrs {
		if a.Computed || a.WriteOnly || a.Local || a.Kept || a.Address || (o == opUpdate && (a.CreateOnly || a.NotRead)) || (o == opCreate && a.UpdateOnly) {
			continue
		}
		if a.Secret {
			dropped, d := r.clearing(ctx, a, config, plan, state)
			diags.Append(d...)
			if dropped {
				body[a.Name] = nil
				continue
			}
			value, sent, d := r.secretBody(ctx, a, plan, config, state, o)
			diags.Append(d...)
			if value != nil {
				body[a.Name] = value
				secrets = append(secrets, sent...)
			}
			continue
		}
		v, d := getValue(ctx, plan, a)
		diags.Append(d...)
		if v == nil || v.IsUnknown() {
			continue
		}
		var prior attr.Value
		if o == opUpdate && state != nil {
			prior, d = getValue(ctx, state, a)
			diags.Append(d...)
		}
		unchanged := prior != nil && !prior.IsUnknown() && (keep(a, prior, v) || (prior.IsNull() && v.IsNull()))
		// An upsert tool describes the row's whole state, so every field goes
		// out; the other tools change only the fields a call names, so a field
		// nobody changed stays out of the call (some, like a setting a person
		// decides, are refused even when resent unchanged).
		if o == opUpdate && !r.spec.Upsert && !a.Required && unchanged {
			continue
		}
		if v.IsNull() {
			// A null goes out only to clear a value the prior state held. An
			// omitted field keeps what the platform stores, and a platform older
			// than the field refuses a call that names it, so a binding that never
			// sets it must not send it. A change made in the app after the refresh
			// is refused by the row version.
			if o == opUpdate && a.Clearable && r.spec.Shape != Singleton && holdsValue(prior) {
				body[a.Name] = nil
			}
			continue
		}
		if o == opUpdate && len(a.HiddenKeys) > 0 && unchanged {
			continue
		}
		// The value the attribute reads a null as is how the platform's null is
		// written in the configuration; it goes out as the null it stands for.
		if sentinel, ok := a.nullAsValue(); ok && sentinel.Equal(v) {
			body[a.Name] = nil
			continue
		}
		j, err := toJSON(v)
		if err != nil {
			diags.AddAttributeError(path.Root(a.Attribute()), "Invalid value", err.Error())
			continue
		}
		if o == opUpdate && a.MergedObject {
			j = clearRemovedKeys(j, prior)
		}
		if list, ok := j.([]string); ok && len(a.IgnoredValues) > 0 {
			j = slices.DeleteFunc(slices.Clone(list), func(e string) bool { return slices.Contains(a.IgnoredValues, e) })
		}
		body[a.Name] = j
	}
	if o == opUpdate && r.spec.FollowsDefault != "" {
		names, d := r.resets(ctx, config, state)
		diags.Append(d...)
		if len(names) > 0 {
			body[r.spec.FollowsDefault] = names
		}
	}
	return body, secrets, diags
}

// secretBody is what a write-only argument sends, and the strings an error
// must never repeat: the whole value and, for a JSON secret, every string in
// it, since a refusal may quote one field rather than the whole object.
func (r *facadeResource) secretBody(ctx context.Context, a Attr, plan, config, state valueSource, o op) (any, []string, diag.Diagnostics) {
	var diags diag.Diagnostics
	n := a.Attribute()
	var wo types.String
	diags.Append(config.GetAttribute(ctx, path.Root(n+"_wo"), &wo)...)
	var planned types.Int64
	diags.Append(plan.GetAttribute(ctx, path.Root(n+"_wo_version"), &planned)...)
	changed := true
	if o == opUpdate && state != nil {
		var prior types.Int64
		diags.Append(state.GetAttribute(ctx, path.Root(n+"_wo_version"), &prior)...)
		changed = !prior.Equal(planned) || r.lost(ctx, state, n)
	}
	if wo.IsNull() || wo.IsUnknown() {
		switch {
		case o == opCreate && a.Required && r.spec.Shape != Singleton:
			diags.AddAttributeError(path.Root(n+"_wo"), "Missing required secret", fmt.Sprintf("%s_wo is required to create sreagent_%s.", n, r.spec.TypeName))
		case o == opUpdate && changed && !planned.IsNull():
			diags.AddAttributeError(path.Root(n+"_wo"), "Missing secret", fmt.Sprintf("%s_wo_version changed but %s_wo is not set, so there is nothing to send. Set %s_wo in the same apply.", n, n, n))
		}
		return nil, nil, diags
	}
	if planned.IsNull() {
		diags.AddAttributeError(path.Root(n+"_wo_version"), "Missing version", fmt.Sprintf("Set %s_wo_version whenever %s_wo is set, and change it to send a new value.", n, n))
		return nil, nil, diags
	}
	if !changed {
		return nil, nil, diags
	}
	sent := []string{wo.ValueString()}
	if a.Kind != JSON {
		return wo.ValueString(), sent, diags
	}
	var parsed any
	if err := json.Unmarshal([]byte(wo.ValueString()), &parsed); err != nil {
		diags.AddAttributeError(path.Root(n+"_wo"), "Invalid JSON", "Use jsonencode(...) for this value.")
		return nil, nil, diags
	}
	return parsed, append(sent, stringLeaves(parsed)...), diags
}

// clearing reports that the configuration drops a Clearable secret: its
// write-only value and its version are both gone while state still records a
// version and the platform still holds a value. Only an update that follows a
// send from this configuration can clear, so an import (no recorded version),
// a create, a value that is merely unknown, and an unchanged version never do.
// A secret that is not Clearable keeps its value when both are removed. The
// body and the plan both ask here, so they cannot disagree: a body that sends
// null while the plan keeps the secret set fails the apply as inconsistent.
func (r *facadeResource) clearing(ctx context.Context, a Attr, config, plan, state valueSource) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	if !a.Secret || !a.Clearable || r.spec.Shape == Singleton || state == nil {
		return false, diags
	}
	n := a.Attribute()
	var wo types.String
	var planned, prior types.Int64
	diags.Append(config.GetAttribute(ctx, path.Root(n+"_wo"), &wo)...)
	diags.Append(plan.GetAttribute(ctx, path.Root(n+"_wo_version"), &planned)...)
	diags.Append(state.GetAttribute(ctx, path.Root(n+"_wo_version"), &prior)...)
	if diags.HasError() {
		return false, diags
	}
	return wo.IsNull() && planned.IsNull() && !prior.IsNull() && !prior.IsUnknown() && !r.lost(ctx, state, n), diags
}

// discarded reports that the plan puts the row where the platform discards the
// secret a (DroppedWhenAttr is DroppedWhenValue), so no send can keep it.
func (r *facadeResource) discarded(ctx context.Context, a Attr, plan tfsdk.Plan) bool {
	if a.DroppedWhenAttr == "" {
		return false
	}
	for _, o := range r.spec.Attrs {
		if o.Name != a.DroppedWhenAttr {
			continue
		}
		var v types.String
		if plan.GetAttribute(ctx, path.Root(o.Attribute()), &v).HasError() {
			return false
		}
		return !v.IsNull() && !v.IsUnknown() && v.ValueString() == a.DroppedWhenValue
	}
	return false
}

// lost reports state saying the platform holds no value for the secret n.
func (r *facadeResource) lost(ctx context.Context, state valueSource, n string) bool {
	var set types.Bool
	if state.GetAttribute(ctx, path.Root(n+"_set"), &set).HasError() {
		return false
	}
	return !set.IsNull() && !set.IsUnknown() && !set.ValueBool()
}

// ModifyPlan plans a secret's send: when its version changes, and when state
// says the platform lost a value the configuration still sets. The second is
// the one drift a secret shows, since its value is never answered, and it
// plans a re-send at the same version. A cleared secret plans _set false.
func (r *facadeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		switch {
		case r.spec.LeaveOnDestroy != "":
			if !req.State.Raw.IsNull() {
				resp.Diagnostics.AddWarning("What destroying this resource leaves", r.leftInPlace())
			}
		case r.spec.Previewed && r.spec.Shape == Singleton:
			r.planDestroy(ctx, req, resp)
		}
		return
	}
	var current *rowSource
	if r.adopting(req) {
		current = r.currentRow(ctx, req, resp)
		if r.spec.AdoptOnly && resp.Diagnostics.HasError() {
			return
		}
	}
	r.planChecks(ctx, req, resp, current)
	if r.spec.Previewed && r.spec.Shape != Singleton {
		r.planRowPreview(ctx, req, resp, current)
	} else if r.spec.Previewed {
		r.planPreview(ctx, req, resp)
	} else {
		r.planConfirmations(ctx, req, resp)
	}
	r.planRepositoryWide(ctx, req, resp)
	if req.State.Raw.IsNull() {
		if current != nil {
			r.warnUnknown(ctx, req.Config, r.unknownIn(current.row), &resp.Diagnostics)
			r.planAdoptionWarnings(ctx, req.Plan, *current, &resp.Diagnostics)
		}
		return
	}
	r.settleEquivalentPlan(ctx, req, resp)
	r.warnUnknown(ctx, req.Config, r.unknownHeld(ctx, req.Private), &resp.Diagnostics)
	r.planWarnings(ctx, req.Plan, req.State, &resp.Diagnostics)
	r.planResets(ctx, req, resp)
	for _, a := range r.spec.Attrs {
		if !a.Secret {
			continue
		}
		n := a.Attribute()
		if r.discarded(ctx, a, req.Plan) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(n+"_set"), types.BoolValue(false))...)
			continue
		}
		dropped, d := r.clearing(ctx, a, req.Config, req.Plan, req.State)
		resp.Diagnostics.Append(d...)
		if dropped {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(n+"_set"), types.BoolValue(false))...)
			continue
		}
		var wo types.String
		var planned, prior types.Int64
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(n+"_wo"), &wo)...)
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(n+"_wo_version"), &planned)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(n+"_wo_version"), &prior)...)
		if wo.IsNull() || planned.IsNull() {
			continue
		}
		if !prior.Equal(planned) || r.lost(ctx, req.State, n) {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(n+"_set"), types.BoolUnknown())...)
		}
	}
}

// stringLeaves is every string in a decoded JSON value long enough that
// redacting it cannot mangle an unrelated message.
func stringLeaves(v any) []string {
	switch t := v.(type) {
	case string:
		if len(t) >= 4 {
			return []string{t}
		}
	case map[string]any:
		var out []string
		for _, x := range t {
			out = append(out, stringLeaves(x)...)
		}
		return out
	case []any:
		var out []string
		for _, x := range t {
			out = append(out, stringLeaves(x)...)
		}
		return out
	}
	return nil
}

// clearRemovedKeys names, with an empty string, every key the prior object
// held that the planned one dropped: a merged object keeps what a write
// leaves out, and an empty string is how it clears one.
func clearRemovedKeys(planned any, prior attr.Value) any {
	obj, ok := planned.(map[string]any)
	if !ok || prior == nil || prior.IsNull() || prior.IsUnknown() {
		return planned
	}
	n, ok := prior.(jsontypes.Normalized)
	if !ok {
		return planned
	}
	var before map[string]any
	if json.Unmarshal([]byte(n.ValueString()), &before) != nil {
		return planned
	}
	for k := range before {
		if _, kept := obj[k]; !kept {
			obj[k] = ""
		}
	}
	return obj
}

func (r *facadeResource) writeState(ctx context.Context, out *client.Response, prior valueSource, state *tfsdk.State, priv privateData, identity *tfsdk.ResourceIdentity) diag.Diagnostics {
	var diags diag.Diagnostics
	row, err := decodeRow(out.Data)
	if err != nil {
		diags.AddError("Unexpected API answer", err.Error())
		return diags
	}
	id := RowID(r.spec, row)
	heldUnknown := map[string][]string{}
	diags.Append(state.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
	for _, a := range r.spec.Attrs {
		if a.Address {
			// State keeps what the configuration says; only a row that arrives
			// with no stated address (an import) takes the platform's spelling.
			var held attr.Value = types.StringNull()
			if prior != nil {
				v, d := getValue(ctx, prior, a)
				diags.Append(d...)
				if v != nil && !v.IsNull() && !v.IsUnknown() {
					held = v
				}
			}
			if text, ok := row[a.Name].(string); ok && held.IsNull() {
				held = types.StringValue(text)
			}
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), held)...)
			continue
		}
		if a.Secret {
			version := types.Int64Null()
			if prior != nil {
				diags.Append(prior.GetAttribute(ctx, path.Root(a.Attribute()+"_wo_version"), &version)...)
			}
			set, _ := row[a.Name+"_set"].(bool)
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()+"_wo"), types.StringNull())...)
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()+"_wo_version"), version)...)
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()+"_set"), types.BoolValue(set))...)
			continue
		}
		if a.NotRead {
			if prior != nil {
				v, d := getValue(ctx, prior, a)
				diags.Append(d...)
				diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), v)...)
			}
			continue
		}
		if a.WriteOnly {
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), types.ListNull(types.StringType))...)
			continue
		}
		if a.Kept {
			held := attr.Value(types.ListNull(types.StringType))
			if prior != nil {
				v, d := getValue(ctx, prior, a)
				diags.Append(d...)
				if v != nil && !v.IsUnknown() {
					held = v
				}
			}
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), held)...)
			continue
		}
		if a.Local {
			held := types.StringNull()
			if prior != nil {
				diags.Append(prior.GetAttribute(ctx, path.Root(a.Attribute()), &held)...)
			}
			if held.IsUnknown() {
				held = types.StringNull()
			}
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), held)...)
			continue
		}
		if len(a.Complement) > 0 {
			diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), complement(a, row[a.Name]))...)
			continue
		}
		remote, err := fromJSON(a.Kind, row[a.Name])
		if err != nil {
			diags.AddAttributeError(path.Root(a.Attribute()), "Unexpected API answer", err.Error())
			continue
		}
		if sentinel, ok := a.nullAsValue(); ok && remote.IsNull() && answers(row, a.Name) {
			remote = sentinel
		}
		if len(a.IgnoredValues) > 0 {
			remote = withoutValues(remote, a.IgnoredValues)
		}
		if a.KeepUnknown {
			var unknown []string
			remote, unknown = a.splitUnknown(remote)
			heldUnknown[a.Name] = unknown
		}
		if prior != nil && !a.Computed {
			before, d := getValue(ctx, prior, a)
			diags.Append(d...)
			if a.NullUnlessIn != "" && before != nil && before.IsNull() && !before.IsUnknown() && follows(row[a.NullUnlessIn], a.Name) {
				remote = nullOf(a.Kind)
			}
			if keep(a, before, remote) {
				remote = before
			}
		}
		diags.Append(state.SetAttribute(ctx, path.Root(a.Attribute()), remote)...)
	}
	if priv != nil {
		// An answer without an ETag clears the stored one: a stale version
		// would refuse every later write, and a missing one refuses them too.
		b, _ := json.Marshal(out.ETag)
		diags.Append(priv.SetKey(ctx, "etag", b)...)
		for _, a := range r.spec.Attrs {
			if a.KeepUnknown {
				held, _ := json.Marshal(append([]string{}, heldUnknown[a.Name]...))
				diags.Append(priv.SetKey(ctx, a.unknownKey(), held)...)
			}
		}
		if out.ETag == "" {
			diags.AddWarning("No row version", fmt.Sprintf("The platform answered sreagent_%s without an ETag, so Terraform cannot prove a later write starts from this version; updates and deletes are refused until a refresh records one.", r.spec.TypeName))
		}
	}
	diags.Append(r.setIdentity(ctx, identity, id)...)
	return diags
}

// setIdentity records the identity of the row Terraform holds as id.
func (r *facadeResource) setIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, id string) diag.Diagnostics {
	var diags diag.Diagnostics
	if identity == nil {
		return diags
	}
	if r.spec.Shape == ServiceBinding {
		service, env := splitBindingID(id)
		diags.Append(identity.SetAttribute(ctx, path.Root("service"), types.StringValue(service))...)
		diags.Append(identity.SetAttribute(ctx, path.Root("environment"), types.StringValue(env))...)
		return diags
	}
	if r.spec.Shape == PathAndQuery {
		segment, value, _ := splitPathQueryID(r.spec.QueryAttr, id)
		diags.Append(identity.SetAttribute(ctx, path.Root(r.spec.IDAttr), types.StringValue(segment))...)
		diags.Append(identity.SetAttribute(ctx, path.Root(r.spec.QueryAttr), types.StringValue(value))...)
		return diags
	}
	diags.Append(identity.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
	return diags
}

// matchesState reports whether an answered row holds every configuration
// value state holds.
func (r *facadeResource) matchesState(ctx context.Context, state valueSource, out *client.Response) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	row, err := decodeRow(out.Data)
	if err != nil {
		diags.AddError("Unexpected API answer", err.Error())
		return false, diags
	}
	for _, a := range r.spec.Attrs {
		if a.Computed || a.Secret || a.NotRead || a.WriteOnly || a.Local || a.Kept {
			continue
		}
		held, d := getValue(ctx, state, a)
		diags.Append(d...)
		remote, err := fromJSON(a.Kind, row[a.Name])
		if err != nil || held == nil {
			return false, diags
		}
		if sentinel, ok := a.nullAsValue(); ok && remote.IsNull() && answers(row, a.Name) {
			remote = sentinel
		}
		remote, _ = a.splitUnknown(remote)
		if !keep(a, held, remote) && (!held.IsNull() || !remote.IsNull()) {
			return false, diags
		}
	}
	return true, diags
}

// conflict names the row a 409 says already holds this key, and how to
// adopt it, since the provider never adopts a row silently.
func (r *facadeResource) conflict(err error) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && len(apiErr.Existing) > 0 {
		if id := RowID(r.spec, apiErr.Existing); id != "" {
			return fmt.Sprintf("A row with this key already exists on the platform (id %s). Import it instead of creating it:\n\n  terraform import sreagent_%s.<name> '%s'\n\nor add an import block with id = %q.", id, r.spec.TypeName, id, id)
		}
	}
	return fmt.Sprintf("A row with this key already exists on the platform. Import it instead of creating it: %s", err)
}

// noVersion is the diagnostic for a write with no recorded row version:
// sending it without If-Match would overwrite a browser edit unchecked.
func (r *facadeResource) noVersion(verb string) (string, string) {
	return r.title(verb), fmt.Sprintf("No row version was recorded for sreagent_%s, so the write could overwrite a change made in the app. Nothing was written. Run terraform plan to refresh it, then apply again.", r.spec.TypeName)
}

func (r *facadeResource) etag(ctx context.Context, priv privateData) (string, diag.Diagnostics) {
	b, diags := priv.GetKey(ctx, "etag")
	if len(b) == 0 {
		return "", diags
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return "", diags
	}
	return s, diags
}

// readOnly is the diagnostic for a write refused because the configured key is
// the plan-only api:config_read kind.
func (r *facadeResource) readOnly(verb string) (string, string) {
	return r.title(verb), "The configured API key holds api:config_read, which can plan but not apply. Apply with an api:admin key."
}

func (r *facadeResource) precondition(verb string, err error) (string, string) {
	if client.IsRetried(err) {
		return r.title(verb), fmt.Sprintf("sreagent_%s: the platform answered 412 to a retried request after a gateway error, so the first attempt may have been applied. Run terraform plan to see the row as it is now.", r.spec.TypeName)
	}
	return r.title(verb), fmt.Sprintf("sreagent_%s changed outside Terraform after the last refresh (the platform answered 412). Nothing was written. Run terraform plan again to review the change.", r.spec.TypeName)
}

func (r *facadeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.spec.AdoptOnly {
		r.createAdopted(ctx, req, resp)
		return
	}
	body, secrets, diags := r.body(ctx, req.Plan, req.Config, nil, opCreate)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.spec.Previewed {
		r.createPreviewed(ctx, req, resp, body)
		return
	}
	resp.Diagnostics.Append(r.addConfirm(ctx, req.Config, body)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out *client.Response
	var err error
	if r.spec.Shape == Singleton {
		out, err = r.adoptSingleton(ctx, body, secrets)
	} else {
		out, err = r.client.Do(ctx, client.Request{Method: http.MethodPost, Path: r.spec.Key, Body: body, Secrets: secrets})
	}
	if client.IsReadOnlyKey(err) {
		summary, detail := r.readOnly("create")
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	if client.IsConflict(err) {
		resp.Diagnostics.AddError(r.title("create"), r.conflict(err))
		return
	}
	if client.IsNotFound(err) && r.alwaysThere() {
		resp.Diagnostics.AddError(r.title("create"), r.platformTooOld(err))
		return
	}
	if err != nil {
		summary, detail := r.failure("create", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	// The row exists from here on: state records it before the follow-up, so a
	// failed follow-up leaves it tainted in state rather than orphaned.
	resp.Diagnostics.Append(r.writeState(ctx, out, req.Plan, &resp.State, resp.Private, resp.Identity)...)
	if resp.Diagnostics.HasError() {
		return
	}
	followed, err := r.followUp(ctx, req.Plan, req.Config, out)
	if err != nil {
		resp.Diagnostics.AddError(r.title("create"), "The row was created, but setting the fields its create does not take failed; it is marked tainted and the next apply replaces it. "+err.Error())
		return
	}
	if followed != out {
		resp.Diagnostics.Append(r.writeState(ctx, followed, req.Plan, &resp.State, resp.Private, resp.Identity)...)
	}
	if row, err := decodeRow(followed.Data); err == nil && r.followsIgnored(ctx, req.Config, answered{row: row}) {
		resp.Diagnostics.AddAttributeWarning(path.Root(r.spec.FollowsDefault), "follows_default is ignored", r.followsIgnoredWarning())
	}
}

// followUp sends UpdateOnly fields whose planned value differs from the created row, and the resets a create cannot carry.
func (r *facadeResource) followUp(ctx context.Context, plan, config valueSource, created *client.Response) (*client.Response, error) {
	row, err := decodeRow(created.Data)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	for _, a := range r.spec.Attrs {
		if !a.UpdateOnly {
			continue
		}
		v, d := getValue(ctx, plan, a)
		if d.HasError() || v == nil || v.IsNull() || v.IsUnknown() {
			continue
		}
		remote, err := fromJSON(a.Kind, row[a.Name])
		if err == nil && keep(a, v, remote) {
			continue
		}
		j, err := toJSON(v)
		if err != nil {
			return nil, err
		}
		body[a.Name] = j
	}
	// A create leaves every setting it is not given following already; one the
	// answer lists as held (a branch row copies its repository's runner) and the
	// configuration puts back on the default is reset by this second write, so a
	// platform that does not know the argument is never sent it.
	if names, d := r.resets(ctx, config, answered{row: row}); !d.HasError() && len(names) > 0 {
		body[r.spec.FollowsDefault] = names
		// A reset can turn a setting on (it follows a default that says on), and
		// the platform wants the confirmation for that write too.
		if d := r.addConfirm(ctx, config, body); d.HasError() {
			return nil, fmt.Errorf("reading the confirmation: %s", d.Errors()[0].Detail())
		}
	}
	if len(body) == 0 {
		return created, nil
	}
	if created.ETag == "" {
		return nil, fmt.Errorf("the create answered no row version, so the fields it does not take were not sent")
	}
	p, q := r.rowPath(RowID(r.spec, row))
	return r.client.Do(ctx, client.Request{Method: http.MethodPut, Path: p, Query: q, Body: body, IfMatch: created.ETag})
}

func (r *facadeResource) adoptSingleton(ctx context.Context, body map[string]any, secrets []string) (*client.Response, error) {
	current, err := r.client.Do(ctx, client.Request{Method: http.MethodGet, Path: r.spec.Key})
	ifMatch := ""
	switch {
	case err == nil:
		ifMatch = current.ETag
		if len(body) == 0 {
			return current, nil
		}
		if ifMatch == "" {
			return nil, fmt.Errorf("the platform answered the current sreagent_%s without a row version, so adopting it could overwrite a change made in the app; nothing was written", r.spec.TypeName)
		}
		if row, err := decodeRow(current.Data); err == nil {
			r.withUnknown(body, r.unknownIn(row))
		}
	case client.IsNotFound(err):
		if len(body) == 0 {
			return nil, fmt.Errorf("sreagent_%s has no row of its own yet; set at least one attribute to create it", r.spec.TypeName)
		}
	default:
		return nil, err
	}
	return r.client.Do(ctx, client.Request{Method: http.MethodPut, Path: r.spec.Key, Body: body, IfMatch: ifMatch, Secrets: secrets})
}

func (r *facadeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The framework refuses a read that answers no identity, even one that
	// removes the resource, and a row can reach here without one stored
	// (after a failed apply on Terraform 1.12, for one).
	resp.Diagnostics.Append(r.setIdentity(ctx, resp.Identity, id.ValueString())...)
	p, q := r.rowPath(id.ValueString())
	out, err := r.client.Do(ctx, client.Request{Method: http.MethodGet, Path: p, Query: q})
	if client.IsNotFound(err) && r.alwaysThere() && !r.spec.Previewed {
		resp.Diagnostics.AddError(r.title("read"), r.platformTooOld(err))
		return
	}
	if client.IsNotFound(err) {
		if r.spec.AdoptOnly {
			why := "the child was unlinked, or the GitHub account disconnected"
			if r.spec.AdoptFixed {
				why = "the platform removed it"
			}
			resp.Diagnostics.AddWarning("The row is gone on the platform", fmt.Sprintf("The platform no longer has the sreagent_%s %s (%s), so Terraform dropped it from state. The next plan proposes to adopt it again, which fails until it exists.", r.spec.TypeName, id.ValueString(), why))
		}
		if r.spec.Previewed && r.spec.Shape == Singleton && followsParent(err) {
			resp.Diagnostics.AddWarning("Following the parent again", fmt.Sprintf("This organization now follows its parent's %s, so sreagent_%s no longer manages anything here. The next plan proposes to create it again, which gives the organization its own and says what moves.", r.spec.Key, r.spec.TypeName))
		}
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		summary, detail := r.failure("read", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	resp.Diagnostics.Append(r.writeState(ctx, out, req.State, &resp.State, resp.Private, resp.Identity)...)
}

func (r *facadeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	// A failed update keeps the prior state, and with it this identity: some
	// Terraform versions send no planned identity, and a row stored without one
	// fails the next refresh that finds it deleted.
	resp.Diagnostics.Append(r.setIdentity(ctx, resp.Identity, id.ValueString())...)
	body, secrets, diags := r.body(ctx, req.Plan, req.Config, req.State, opUpdate)
	resp.Diagnostics.Append(diags...)
	r.withUnknown(body, r.unknownHeld(ctx, req.Private))
	etag, d := r.etag(ctx, req.Private)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, q := r.rowPath(id.ValueString())
	if len(body) > 0 && !r.spec.Previewed {
		resp.Diagnostics.Append(r.addConfirm(ctx, req.Config, body)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	request := client.Request{Method: http.MethodPut, Path: p, Query: q, Body: body, IfMatch: etag, Secrets: secrets}
	if len(body) == 0 {
		// Nothing to write: read the row for state instead.
		request = client.Request{Method: http.MethodGet, Path: p, Query: q}
	} else if etag == "" {
		summary, detail := r.noVersion("update")
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	var out *client.Response
	var err error
	used := ""
	var planned types.String
	if r.spec.Previewed {
		resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root(fingerprintAttr), &planned)...)
	}
	if r.spec.Previewed && len(body) > 0 {
		confirm, _, d := r.configuredConfirm(ctx, req.Config)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if r.spec.Shape == Singleton {
			out, used, err = r.previewedWrite(ctx, &resp.Diagnostics, "update", body, etag, confirm, planned.ValueString())
		} else {
			out, used, err = r.writeRow(ctx, &resp.Diagnostics, "update", id.ValueString(), body, etag, confirm, planned)
		}
		if errors.Is(err, errReported) {
			return
		}
	} else {
		out, err = r.client.Do(ctx, request)
	}
	switch {
	case client.IsReadOnlyKey(err):
		summary, detail := r.readOnly("update")
		resp.Diagnostics.AddError(summary, detail)
		return
	case client.IsPreconditionFailed(err):
		summary, detail := r.precondition("update", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	case client.IsNotFound(err):
		resp.Diagnostics.AddError(r.title("update"), "The row was deleted outside Terraform. Run terraform plan to recreate it.")
		return
	case err != nil:
		summary, detail := r.failure("update", err)
		resp.Diagnostics.AddError(summary, detail)
		return
	}
	resp.Diagnostics.Append(r.writeState(ctx, out, req.Plan, &resp.State, resp.Private, resp.Identity)...)
	if r.spec.Previewed {
		r.recordFingerprint(ctx, &resp.State, &resp.Diagnostics, planned, used)
	}
}

func (r *facadeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.spec.LeaveOnDestroy != "" {
		resp.Diagnostics.AddWarning("Left in place", r.leftInPlace())
		return
	}
	if r.spec.Shape == Singleton && r.destroyFollows(ctx, req.State) {
		r.destroyPreviewed(ctx, req, resp)
		return
	}
	if r.spec.Shape == Singleton {
		resp.Diagnostics.AddWarning("Settings left in place", fmt.Sprintf("sreagent_%s is one row per organization and cannot be deleted; Terraform stopped managing it and the platform keeps its current values.%s", r.spec.TypeName, r.destroyNote()))
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	discovered := types.BoolNull()
	if r.spec.DiscoveredAttr != "" {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root(r.spec.DiscoveredAttr), &discovered)...)
	}
	etag, d := r.etag(ctx, req.Private)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, q := r.rowPath(id.ValueString())
	if etag == "" {
		// Terraform keeps a tainted row's state but not its private data, so a
		// replacement can arrive here with no version. The row is deleted only
		// when it still holds what state says, under the version just read.
		current, err := r.client.Do(ctx, client.Request{Method: http.MethodGet, Path: p, Query: q})
		if client.IsNotFound(err) {
			return
		}
		if err != nil {
			summary, detail := r.failure("delete", err)
			resp.Diagnostics.AddError(summary, detail)
			return
		}
		same, d := r.matchesState(ctx, req.State, current)
		resp.Diagnostics.Append(d...)
		if !same || current.ETag == "" {
			summary, detail := r.noVersion("delete")
			resp.Diagnostics.AddError(summary, detail)
			return
		}
		etag = current.ETag
	}
	_, err := r.client.Do(ctx, client.Request{Method: http.MethodDelete, Path: p, Query: q, IfMatch: etag})
	switch {
	case err == nil, client.IsNotFound(err):
		if w := discoveredWarning(r.spec, discovered.ValueBool()); w != "" && err == nil {
			resp.Diagnostics.AddWarning("Discovered row", w)
		}
		return
	case client.IsReadOnlyKey(err):
		summary, detail := r.readOnly("delete")
		resp.Diagnostics.AddError(summary, detail)
	case client.IsPreconditionFailed(err):
		summary, detail := r.precondition("delete", err)
		resp.Diagnostics.AddError(summary, detail)
	default:
		summary, detail := r.failure("delete", err)
		resp.Diagnostics.AddError(summary, detail)
	}
}

// destroyNote is what the spec says stays in force when its destroy leaves the settings.
func (r *facadeResource) destroyNote() string {
	if r.spec.DestroyNote == "" {
		return ""
	}
	return " " + r.spec.DestroyNote
}

// describe is an attribute's description, naming its allowed values.
func describe(a Attr) string {
	if len(a.OneOf) == 0 {
		return a.Description
	}
	return fmt.Sprintf("%s One of: %s.", a.Description, strings.Join(a.OneOf, ", "))
}

// discoveredWarning is said when Terraform destroys a row a discovery sweep
// filed: the platform deletes it, and the next sweep files it again.
func discoveredWarning(spec Spec, discovered bool) string {
	if !discovered || spec.DiscoveredAttr == "" {
		return ""
	}
	return fmt.Sprintf("A discovery sweep filed this sreagent_%s. It was deleted, and the next sweep files it again while the estate still runs it; stop it at the source (the connector) to keep it gone.", spec.TypeName)
}

func (r *facadeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	if id == "" && req.Identity != nil {
		switch r.spec.Shape {
		case PathAndQuery:
			var segment, value types.String
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root(r.spec.IDAttr), &segment)...)
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root(r.spec.QueryAttr), &value)...)
			id = pathQueryID(r.spec.QueryAttr, segment.ValueString(), value.ValueString())
		case ServiceBinding:
			var service, env types.String
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("service"), &service)...)
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("environment"), &env)...)
			id = bindingID(service.ValueString(), env.ValueString())
		default:
			var v types.String
			resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &v)...)
			id = v.ValueString()
		}
	}
	if r.spec.Shape == Singleton && id != r.spec.Key {
		resp.Diagnostics.AddError("Import a singleton by its name", fmt.Sprintf("Import sreagent_%s with the ID %q.", r.spec.TypeName, r.spec.Key))
		return
	}
	if r.spec.Shape == PathAndQuery {
		r.importAddressed(ctx, id, resp)
		return
	}
	if r.spec.Previewed {
		r.importCheck(ctx, resp)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
}

// importAddressed imports a PathAndQuery row by <path value>?<query attribute>=<value>
// and records both halves, which a refresh then keeps.
func (r *facadeResource) importAddressed(ctx context.Context, id string, resp *resource.ImportStateResponse) {
	segment, value, ok := splitPathQueryID(r.spec.QueryAttr, id)
	if !ok || segment == "" {
		resp.Diagnostics.AddError("Import the row by its key", fmt.Sprintf("Import sreagent_%s with the ID <%s>?%s=<%s>, for example %q. Got %q.",
			r.spec.TypeName, r.spec.IDAttr, r.spec.QueryAttr, r.spec.QueryAttr, "00000000-0000-0000-0000-000000000000?"+r.spec.QueryAttr+"=acme", id))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(pathQueryID(r.spec.QueryAttr, segment, value)))...)
	for _, a := range r.spec.Attrs {
		if !a.Address {
			continue
		}
		held := types.StringNull()
		switch a.Name {
		case r.spec.IDAttr:
			held = types.StringValue(segment)
		case r.spec.QueryAttr:
			if value != "" {
				held = types.StringValue(value)
			}
		}
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(a.Attribute()), held)...)
	}
}

// planChecks runs the spec's PlanChecks over the planned values and, on an
// update, the prior state. On a create that adopts a singleton the prior is the
// row the organization holds (current), and a value the block leaves out is the
// one the apply leaves as it is.
func (r *facadeResource) planChecks(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, current *rowSource) {
	if len(r.spec.PlanChecks) == 0 {
		return
	}
	planned := configView{ctx: ctx, src: req.Plan, attrs: r.spec.Attrs, diags: &resp.Diagnostics}
	var plan, prior Config = planned, nil
	switch {
	case !req.State.Raw.IsNull():
		prior = configView{ctx: ctx, src: req.State, attrs: r.spec.Attrs, diags: &resp.Diagnostics}
	case current != nil:
		held := configView{ctx: ctx, src: *current, attrs: r.spec.Attrs, diags: &resp.Diagnostics}
		left := configView{ctx: ctx, src: req.Config, attrs: r.spec.Attrs, diags: &resp.Diagnostics}
		plan, prior = adoptedConfig{plan: planned, config: left, current: held}, held
	}
	for _, check := range r.spec.PlanChecks {
		for _, issue := range check(plan, prior) {
			planned.report(&resp.Diagnostics, issue)
		}
	}
}

// planWarnings says what a change does beyond the setting itself: a ChangeWarning
// when the planned value is not the one the prior holds, a RemovedWarning for each
// entry of a list the plan drops, a ClearedWarning when the plan removes a value.
// The prior is the state of an update, or the row an adopting create overwrites.
func (r *facadeResource) planWarnings(ctx context.Context, plan, prior valueSource, diags *diag.Diagnostics) {
	for _, a := range r.spec.Attrs {
		if a.ChangeWarning == "" && a.RemovedWarning == "" && a.ClearedWarning == "" {
			continue
		}
		planned, d := getValue(ctx, plan, a)
		diags.Append(d...)
		held, d := getValue(ctx, prior, a)
		diags.Append(d...)
		if planned == nil || held == nil || planned.IsUnknown() || held.IsUnknown() {
			continue
		}
		p := path.Root(a.Attribute())
		if a.ChangeWarning != "" && !planned.Equal(held) && !keep(a, held, planned) {
			diags.AddAttributeWarning(p, "A change with effects beyond this setting", a.ChangeWarning)
		}
		if a.ClearedWarning != "" && planned.IsNull() && !held.IsNull() {
			diags.AddAttributeWarning(p, "A scope is being removed", a.ClearedWarning)
		}
		if a.RemovedWarning == "" {
			continue
		}
		before, ok1 := held.(types.List)
		after, ok2 := planned.(types.List)
		if !ok1 || !ok2 || before.IsNull() {
			continue
		}
		kept := stringsOf(after)
		for _, entry := range stringsOf(before) {
			if !slices.Contains(kept, entry) {
				diags.AddAttributeWarning(p, "An entry is being removed", fmt.Sprintf(a.RemovedWarning, entry))
			}
		}
	}
}

// equivalence reports that the spec has an attribute whose configuration can
// differ from state in spelling alone (a list in another order, a time in another
// zone).
func (r *facadeResource) equivalence() bool {
	for _, a := range r.spec.Attrs {
		if a.Unordered || a.Timestamp || (a.Kind == StringMap && a.Normalize != nil) {
			return true
		}
	}
	return false
}

// settleEquivalentPlan ends a diff that is only spelling. The framework marks the
// attributes the platform answers unknown as soon as the configuration differs
// from state at all, before the attribute modifiers have put the stored list or
// time back; when every attribute the configuration sets then holds what state
// holds, those answers are what state has too, and the plan is empty.
func (r *facadeResource) settleEquivalentPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || !r.equivalence() {
		return
	}
	for _, a := range r.spec.Attrs {
		// A secret's version is part of the diff: sending or clearing the secret changes what
		// the platform answers (the host of a URL), so it is not only spelling.
		if a.Secret && r.versionChanged(ctx, resp.Plan, req.State, a.Attribute()) {
			return
		}
		if a.Computed || a.Secret || a.Local || a.WriteOnly || a.Kept || a.NotRead || len(a.Complement) > 0 {
			continue
		}
		planned, d := getValue(ctx, resp.Plan, a)
		if d.HasError() || planned == nil || planned.IsUnknown() {
			return
		}
		held, d := getValue(ctx, req.State, a)
		if d.HasError() || held == nil || !planned.Equal(held) {
			return
		}
	}
	for _, a := range r.spec.Attrs {
		if !a.Computed || a.Secret || a.Local || a.WriteOnly || a.Kept {
			continue
		}
		held, d := getValue(ctx, req.State, a)
		if d.HasError() || held == nil {
			continue
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(a.Attribute()), held)...)
	}
}

// versionChanged reports that the plan's <n>_wo_version differs from state's.
func (r *facadeResource) versionChanged(ctx context.Context, plan tfsdk.Plan, state tfsdk.State, n string) bool {
	var planned, prior types.Int64
	if plan.GetAttribute(ctx, path.Root(n+"_wo_version"), &planned).HasError() || state.GetAttribute(ctx, path.Root(n+"_wo_version"), &prior).HasError() {
		return true
	}
	return !planned.Equal(prior)
}

// addConfirm sends the configuration's confirmations with a write of a spec
// that is not Previewed (a Previewed one sends them with its preview). The
// write-only list is read from the configuration and never held in plan or
// state, and a confirmation the write does not need is harmless: the platform
// asks for it only when a write turns the setting on.
func (r *facadeResource) addConfirm(ctx context.Context, config valueSource, body map[string]any) diag.Diagnostics {
	if r.spec.Previewed || len(r.spec.Confirmations) == 0 {
		return nil
	}
	names, known, diags := r.configuredConfirm(ctx, config)
	if diags.HasError() || !known || len(names) == 0 {
		return diags
	}
	body[confirmAttr] = names
	return diags
}

// planConfirmations fails the plan of a write that turns on a setting the
// platform wants confirmed, when the configuration does not confirm it: the
// platform would refuse the apply with the same sentence. It judges what the
// plan can see, a setting stated on that state does not already read on; a
// reset onto a default that says on is left to the platform's refusal.
func (r *facadeResource) planConfirmations(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if len(r.spec.Confirmations) == 0 {
		return
	}
	confirm, known, d := r.configuredConfirm(ctx, req.Config)
	resp.Diagnostics.Append(d...)
	if !known || d.HasError() {
		return
	}
	var prior valueSource
	if !req.State.Raw.IsNull() {
		prior = req.State
	}
	r.addProblems(&resp.Diagnostics, r.confirmedFromState(ctx, req.Plan, prior, confirm))
}
