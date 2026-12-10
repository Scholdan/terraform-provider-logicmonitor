package provider

import (
	"context"
	"net/http"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// flatResource is an object whose attributes map one to one to top-level API fields: logicmonitor_propertysource,
// logicmonitor_eventsource and logicmonitor_access_group. Updates PATCH only the changed fields; the API keeps every field a PATCH does not name,
// so the fields this provider does not model survive.
type flatResource struct {
	withClient
	typeName, apiPath string
	fields            []field
	filters           bool // EventSource filters
	notModule         bool // no access_group_ids (the access group itself)
}

type field struct {
	attr, key string
	kind      byte // 's' string, 'i' int, 'b' bool
	required  bool
	computed  bool // has a LogicMonitor default: Optional+Computed, sent on create only when configured
	def       any  // Default of an optional field, the zero value when nil
	same      func(a, b string) bool
}

type eventFilter struct {
	Name     string `tfsdk:"name" tf:"required" json:"name"`
	Operator string `tfsdk:"operator" tf:"required" json:"operator"`
	Value    string `tfsdk:"value" json:"value"`
	Comment  string `tfsdk:"comment" json:"comment"`
}

var (
	_ resource.ResourceWithImportState = &flatResource{}
	_ resource.ResourceWithModifyPlan  = &flatResource{}
)

// ModifyPlan plans the state as it is when no field would be sent (see datasourceResource.ModifyPlan).
func (r *flatResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if len(r.body(ctx, req.Plan, req.State, &resp.Diagnostics)) == 0 && !resp.Diagnostics.HasError() {
		resp.Plan.Raw = req.State.Raw
	}
}

func newPropertysource() resource.Resource {
	return &flatResource{typeName: "_propertysource", apiPath: "/setting/propertyrules", fields: append(moduleFields(),
		field{attr: "script_type", key: "scriptType", kind: 's', def: "embed"},
		field{attr: "interval", key: "interval", kind: 'i', computed: true},
		field{attr: "data_type", key: "dataType", kind: 'i', computed: true},
	)}
}

func newEventsource() resource.Resource {
	return &flatResource{typeName: "_eventsource", apiPath: "/setting/eventsources", filters: true, fields: append(moduleFields(),
		field{attr: "collector", key: "collector", kind: 's', required: true},
		field{attr: "script_type", key: "scriptType", kind: 's', computed: true},
		field{attr: "alert_level", key: "alertLevel", kind: 's', computed: true},
		field{attr: "alert_subject_template", key: "alertSubjectTemplate", kind: 's'},
		field{attr: "alert_body_template", key: "alertBodyTemplate", kind: 's'},
		field{attr: "schedule", key: "schedule", kind: 'i', computed: true},
		field{attr: "alert_effective_ival", key: "alertEffectiveIval", kind: 'i', def: int64(60)},
		field{attr: "suppress_duplicates_es", key: "suppressDuplicatesES", kind: 'b', computed: true},
		field{attr: "clear_after_ack", key: "clearAfterAck", kind: 'b', computed: true},
	)}
}

func newAccessGroup() resource.Resource {
	return &flatResource{typeName: "_access_group", apiPath: "/setting/accessgroup", notModule: true, fields: []field{
		{attr: "name", key: "name", kind: 's', required: true},
		{attr: "description", key: "description", kind: 's'},
		{attr: "tenant_id", key: "tenantId", kind: 's'},
	}}
}

// moduleFields are common to PropertySources and EventSources.
func moduleFields() []field {
	return []field{
		{attr: "name", key: "name", kind: 's', required: true},
		{attr: "description", key: "description", kind: 's'},
		{attr: "group", key: "group", kind: 's'},
		{attr: "tags", key: "tags", kind: 's', same: sameTags},
		{attr: "technology", key: "technology", kind: 's'},
		{attr: "applies_to", key: "appliesTo", kind: 's'},
		{attr: "groovy_script", key: "groovyScript", kind: 's', same: sameScript},
		{attr: "windows_script", key: "windowsScript", kind: 's'},
		{attr: "linux_script", key: "linuxScript", kind: 's'},
		{attr: "windows_cmdline", key: "windowsCmdline", kind: 's'},
		{attr: "linux_cmdline", key: "linuxCmdline", kind: 's'},
	}
}

func (r *flatResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + r.typeName
}

func (r *flatResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{"id": idAttribute()}
	if !r.notModule {
		attrs["access_group_ids"] = schema.ListAttribute{ElementType: types.Int64Type, Optional: true, Computed: true,
			PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}}
	}
	for _, f := range r.fields {
		optional := !f.required
		switch f.kind {
		case 's':
			a := schema.StringAttribute{Required: f.required, Optional: optional, Computed: optional}
			switch {
			case f.required:
				a.Validators = []validator.String{notEmptyValidator{}}
			case f.computed:
				a.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
			default:
				def, _ := f.def.(string)
				a.Default = stringdefault.StaticString(def)
			}
			if f.same != nil {
				a.PlanModifiers = append(a.PlanModifiers, keepEquivalent(f.same))
			}
			attrs[f.attr] = a
		case 'i':
			a := schema.Int64Attribute{Optional: true, Computed: true}
			if f.computed {
				a.PlanModifiers = []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
			} else {
				def, _ := f.def.(int64)
				a.Default = int64default.StaticInt64(def)
			}
			attrs[f.attr] = a
		case 'b':
			a := schema.BoolAttribute{Optional: true, Computed: true}
			if f.computed {
				a.PlanModifiers = []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
			} else {
				a.Default = booldefault.StaticBool(false)
			}
			attrs[f.attr] = a
		}
	}
	resp.Schema = schema.Schema{Attributes: attrs}
	if r.filters {
		a, _ := nestedSchema(reflect.TypeOf(eventFilter{}))
		resp.Schema.Blocks = map[string]schema.Block{"filters": schema.ListNestedBlock{
			Description: "Event filters, in order", NestedObject: schema.NestedBlockObject{Attributes: a}}}
	}
}

type getter interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

// value returns the field's Terraform value and its JSON value (nil when unknown).
func (f field) value(ctx context.Context, src getter, diags *diag.Diagnostics) (attr.Value, any) {
	p := path.Root(f.attr)
	switch f.kind {
	case 's':
		var v types.String
		diags.Append(src.GetAttribute(ctx, p, &v)...)
		return v, ifKnown(v, v.ValueString())
	case 'i':
		var v types.Int64
		diags.Append(src.GetAttribute(ctx, p, &v)...)
		return v, ifKnown(v, v.ValueInt64())
	default:
		var v types.Bool
		diags.Append(src.GetAttribute(ctx, p, &v)...)
		return v, ifKnown(v, v.ValueBool())
	}
}

func ifKnown(v attr.Value, x any) any {
	if v.IsUnknown() || v.IsNull() {
		return nil
	}
	return x
}

// body returns the API fields of plan: on create (state nil) every known field, else the fields that changed.
func (r *flatResource) body(ctx context.Context, plan, state getter, diags *diag.Diagnostics) map[string]any {
	b := map[string]any{}
	for _, f := range r.fields {
		pv, x := f.value(ctx, plan, diags)
		if x == nil {
			continue
		}
		if state != nil {
			if sv, _ := f.value(ctx, state, diags); sv.Equal(pv) {
				continue
			}
		}
		b[f.key] = x
	}
	if r.notModule {
		return b
	}
	var pIDs, sIDs types.List
	diags.Append(plan.GetAttribute(ctx, path.Root("access_group_ids"), &pIDs)...)
	if state != nil {
		diags.Append(state.GetAttribute(ctx, path.Root("access_group_ids"), &sIDs)...)
	}
	if !pIDs.IsUnknown() && !pIDs.IsNull() && (state == nil || !pIDs.Equal(sIDs)) {
		var ids []int64
		diags.Append(pIDs.ElementsAs(ctx, &ids, false)...)
		b["accessGroupIds"] = ids
	}
	if r.filters {
		var pf, sf []eventFilter
		diags.Append(plan.GetAttribute(ctx, path.Root("filters"), &pf)...)
		if state != nil {
			diags.Append(state.GetAttribute(ctx, path.Root("filters"), &sf)...)
		}
		if state == nil || !jsonEqual(nonNilSlice(pf), nonNilSlice(sf)) {
			b["filters"] = nonNilSlice(pf)
		}
	}
	return b
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

type setter interface {
	getter
	SetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

// fromAPI sets the attributes from an API response: all of them (force) or only those unknown in dst. Equivalent
// scripts and tags keep the spelling dst already has.
func (r *flatResource) fromAPI(ctx context.Context, dst setter, a map[string]any, force bool, diags *diag.Diagnostics) {
	set := func(attr string, v any) { diags.Append(dst.SetAttribute(ctx, path.Root(attr), v)...) }
	id, _ := a["id"].(float64)
	set("id", idString(int64(id)))
	for _, f := range r.fields {
		cur, _ := f.value(ctx, dst, diags)
		if !force && !cur.IsUnknown() {
			continue
		}
		switch f.kind {
		case 's':
			s, _ := a[f.key].(string)
			v := types.StringValue(s)
			if f.same != nil {
				v = keep(cur.(types.String), s, f.same)
			}
			set(f.attr, v)
		case 'i':
			n, _ := a[f.key].(float64)
			set(f.attr, types.Int64Value(int64(n)))
		case 'b':
			b, _ := a[f.key].(bool)
			set(f.attr, types.BoolValue(b))
		}
	}
	if r.notModule {
		return
	}
	var ids types.List
	diags.Append(dst.GetAttribute(ctx, path.Root("access_group_ids"), &ids)...)
	if force || ids.IsUnknown() {
		out := []int64{}
		l, _ := a["accessGroupIds"].([]any)
		for _, v := range l {
			f, _ := v.(float64)
			out = append(out, int64(f))
		}
		list, d := types.ListValueFrom(ctx, types.Int64Type, out)
		diags.Append(d...)
		set("access_group_ids", list)
	}
	if r.filters && force {
		// filter ids are not kept: LogicMonitor gives the filters new ids on every update
		filters := []eventFilter{}
		l, _ := a["filters"].([]any)
		for _, v := range l {
			m, _ := v.(map[string]any)
			s := func(k string) string { x, _ := m[k].(string); return x }
			filters = append(filters, eventFilter{s("name"), s("operator"), s("value"), s("comment")})
		}
		set("filters", filters)
	}
}

func (r *flatResource) idPath(src getter, diags *diag.Diagnostics) string {
	var id types.String
	diags.Append(src.GetAttribute(context.Background(), path.Root("id"), &id)...)
	return r.apiPath + "/" + id.ValueString()
}

func (r *flatResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var created map[string]any
	if err := r.c.do(ctx, http.MethodPost, r.apiPath, r.body(ctx, req.Plan, nil, &resp.Diagnostics), &created); err != nil {
		resp.Diagnostics.AddError("Creating "+r.typeName[1:], err.Error())
		return
	}
	resp.State.Raw = req.Plan.Raw
	id, _ := created["id"].(float64)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), idString(int64(id)))...)
	r.refill(ctx, &resp.State, &resp.Diagnostics)
}

func (r *flatResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	body := r.body(ctx, req.Plan, req.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(body) > 0 {
		if err := r.c.do(ctx, http.MethodPatch, r.idPath(req.State, &resp.Diagnostics), body, nil); err != nil {
			resp.Diagnostics.AddError("Updating "+r.typeName[1:], err.Error())
			return
		}
	}
	resp.State.Raw = req.Plan.Raw
	r.refill(ctx, &resp.State, &resp.Diagnostics)
}

// refill reads the module after a write and fills in the values unknown in the plan.
func (r *flatResource) refill(ctx context.Context, state setter, diags *diag.Diagnostics) {
	var a map[string]any
	if err := r.c.do(ctx, http.MethodGet, r.idPath(state, diags), nil, &a); err != nil {
		diags.AddError("Reading "+r.typeName[1:], err.Error())
		return
	}
	r.fromAPI(ctx, state, a, false, diags)
}

func (r *flatResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var a map[string]any
	err := r.c.do(ctx, http.MethodGet, r.idPath(req.State, &resp.Diagnostics), nil, &a)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading "+r.typeName[1:], err.Error())
		return
	}
	r.fromAPI(ctx, &resp.State, a, true, &resp.Diagnostics)
}

func (r *flatResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.c.do(ctx, http.MethodDelete, r.idPath(req.State, &resp.Diagnostics), nil, nil); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Deleting "+r.typeName[1:], err.Error())
	}
}

func (r *flatResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
