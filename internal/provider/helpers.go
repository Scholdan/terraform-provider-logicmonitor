package provider

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// withClient is embedded by every resource for the provider-configured API client.
type withClient struct{ c *client }

func (w *withClient) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData != nil {
		w.c = req.ProviderData.(*client)
	}
}

// nestedSchema builds the attributes and blocks of a nested object from a struct whose fields carry the tags:
//
//	tfsdk:"<name>"     the attribute name
//	tf:"required"      Required; otherwise Optional+Computed with the zero value (or tf:"default=<v>") as Default,
//	                   so an omitted field plans no change against state that holds the empty value
//	tf:"computed"      Computed only (still defaults to the zero value)
//	tf:"readonly"      Computed only, no Default (fields of read-only objects: a Default would overwrite the state)
//	tf:"script"        a script: a planned value differing from state only in trailing whitespace keeps the state value
//	tf:"block"         a nested list block instead of a nested list attribute (keeps the block syntax of configs)
//
// Field types: string, int64, bool, []map[string]string, and slices of such structs.
func nestedSchema(t reflect.Type) (map[string]schema.Attribute, map[string]schema.Block) {
	attrs, blocks := map[string]schema.Attribute{}, map[string]schema.Block{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			a, b := nestedSchema(f.Type)
			maps.Copy(attrs, a)
			maps.Copy(blocks, b)
			continue
		}
		name := f.Tag.Get("tfsdk")
		if name == "" || name == "-" {
			continue
		}
		opts := strings.Split(f.Tag.Get("tf"), ",")
		required, readonly := slices.Contains(opts, "required"), slices.Contains(opts, "readonly")
		computedOnly := readonly || slices.Contains(opts, "computed")
		def := ""
		for _, o := range opts {
			if v, ok := strings.CutPrefix(o, "default="); ok {
				def = v
			}
		}
		optional, computed := !required && !computedOnly, !required
		withDefault := computed && !readonly
		switch {
		case f.Type.Kind() == reflect.String:
			a := schema.StringAttribute{Required: required, Optional: optional, Computed: computed}
			if withDefault {
				a.Default = stringdefault.StaticString(def)
			}
			if slices.Contains(opts, "script") {
				a.PlanModifiers = []planmodifier.String{keepEquivalent(sameScript)}
			}
			attrs[name] = a
		case f.Type.Kind() == reflect.Int64:
			a := schema.Int64Attribute{Required: required, Optional: optional, Computed: computed}
			if withDefault {
				n, _ := strconv.ParseInt(def, 10, 64)
				a.Default = int64default.StaticInt64(n)
			}
			attrs[name] = a
		case f.Type.Kind() == reflect.Bool:
			a := schema.BoolAttribute{Required: required, Optional: optional, Computed: computed}
			if withDefault {
				a.Default = booldefault.StaticBool(def == "true")
			}
			attrs[name] = a
		case f.Type == reflect.TypeOf([]map[string]string{}):
			elem := types.MapType{ElemType: types.StringType}
			attrs[name] = schema.ListAttribute{ElementType: elem, Optional: true, Computed: true,
				Default: listdefault.StaticValue(types.ListValueMust(elem, []attr.Value{}))}
		case f.Type.Kind() == reflect.Slice && f.Type.Elem().Kind() == reflect.Struct:
			a, b := nestedSchema(f.Type.Elem())
			if slices.Contains(opts, "block") {
				blocks[name] = schema.ListNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: a, Blocks: b}}
				continue
			}
			obj := schema.NestedAttributeObject{Attributes: a}
			la := schema.ListNestedAttribute{NestedObject: obj, Required: required, Optional: optional, Computed: computed}
			if computed {
				la.Default = listdefault.StaticValue(types.ListValueMust(obj.Type(), []attr.Value{}))
			}
			attrs[name] = la
		default:
			panic(fmt.Sprintf("nestedSchema: %s.%s: unsupported type %s", t.Name(), f.Name, f.Type))
		}
	}
	return attrs, blocks
}

func attrsOf(v any) map[string]schema.Attribute {
	a, _ := nestedSchema(reflect.TypeOf(v))
	return a
}

// idAttribute is the resource id, known once created.
func idAttribute() schema.StringAttribute {
	return schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
}

func optString() schema.StringAttribute {
	return schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")}
}

func optInt() schema.Int64Attribute {
	return schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(0)}
}

func optBool() schema.BoolAttribute {
	return schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false)}
}

// sameScript: LogicMonitor strips the trailing newline of some scripts, so a script that differs only in trailing
// whitespace is the same script.
func sameScript(a, b string) bool {
	return strings.TrimRight(a, " \t\r\n") == strings.TrimRight(b, " \t\r\n")
}

// sameTags: LogicMonitor does not keep the order of a comma separated tag list.
func sameTags(a, b string) bool {
	norm := func(s string) string {
		l := strings.Split(s, ",")
		for i := range l {
			l[i] = strings.TrimSpace(l[i])
		}
		slices.Sort(l)
		return strings.Join(l, ",")
	}
	return norm(a) == norm(b)
}

// keep returns prior when it is equivalent to read, so a refresh keeps the configured spelling.
func keep(prior types.String, read string, same func(a, b string) bool) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && same(prior.ValueString(), read) {
		return prior
	}
	return types.StringValue(read)
}

func idString(id int64) types.String { return types.StringValue(strconv.FormatInt(id, 10)) }

// keepEquivalent plans the state value when the configured value is equivalent to it, so a script LogicMonitor
// stored without its trailing newline, or a tag list in another order, shows no change.
func keepEquivalent(same func(a, b string) bool) planmodifier.String {
	return keepEquivalentModifier{same}
}

type keepEquivalentModifier struct{ same func(a, b string) bool }

func (m keepEquivalentModifier) Description(context.Context) string {
	return "keeps the state value when the planned value is equivalent"
}
func (m keepEquivalentModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m keepEquivalentModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if m.same(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
