package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// graphResource is logicmonitor_datasource_graph (instance graph, API "graphs") or
// logicmonitor_datasource_overview_graph (API "ographs"). Its id is the graph id; it is imported as
// "<datasource id>/<graph id>".
type graphResource struct {
	withClient
	overview bool
}

var (
	_ resource.ResourceWithImportState = &graphResource{}
	_ resource.ResourceWithModifyPlan  = &graphResource{}
)

type graphLine struct {
	DataPointName      string `tfsdk:"data_point_name" tf:"required"`
	Legend             string `tfsdk:"legend"`
	Type               int64  `tfsdk:"type" tf:"default=1"`
	ColorName          string `tfsdk:"color_name" tf:"default=Auto"`
	IsVirtualDataPoint bool   `tfsdk:"is_virtual_data_point"`
}

type graphVirtualDataPoint struct {
	Name string `tfsdk:"name" tf:"required"`
	RPN  string `tfsdk:"rpn" tf:"required"`
}

// graphDataPoint shows the datasource datapoint data_point_name (default: name) under name.
type graphDataPoint struct {
	Name            string `tfsdk:"name" tf:"required"`
	DataPointName   string `tfsdk:"data_point_name"`
	ConsolidateFunc int64  `tfsdk:"consolidate_func" tf:"default=1"`
}

type ographDataPoint struct {
	graphDataPoint
	AggregateMethod string `tfsdk:"aggregate_method"`
}

type graphCommon struct {
	ID                types.String            `tfsdk:"id"`
	DatasourceID      types.String            `tfsdk:"datasource_id"`
	Name              types.String            `tfsdk:"name"`
	Title             types.String            `tfsdk:"title"`
	VerticalLabel     types.String            `tfsdk:"vertical_label"`
	TimeScale         types.String            `tfsdk:"time_scale"`
	Width             types.Int64             `tfsdk:"width"`
	Height            types.Int64             `tfsdk:"height"`
	DisplayPrio       types.Int64             `tfsdk:"display_prio"`
	Rigid             types.Bool              `tfsdk:"rigid"`
	Base1024          types.Bool              `tfsdk:"base1024"`
	MinValue          types.String            `tfsdk:"min_value"`
	MaxValue          types.String            `tfsdk:"max_value"`
	VirtualDataPoints []graphVirtualDataPoint `tfsdk:"virtual_data_points"`
	Lines             []graphLine             `tfsdk:"lines"`
}

type graphModel struct {
	graphCommon
	DataPoints []graphDataPoint `tfsdk:"data_points"`
}

type ographModel struct {
	graphCommon
	Aggregated types.Bool        `tfsdk:"aggregated"`
	DataPoints []ographDataPoint `tfsdk:"data_points"`
}

// graph is either model, handled as one.
type graph struct {
	graphCommon
	Aggregated types.Bool
	DataPoints []ographDataPoint
}

func (r *graphResource) load(ctx context.Context, src interface {
	Get(context.Context, any) diag.Diagnostics
}) (graph, diag.Diagnostics) {
	if r.overview {
		var m ographModel
		d := src.Get(ctx, &m)
		return graph{m.graphCommon, m.Aggregated, m.DataPoints}, d
	}
	var m graphModel
	d := src.Get(ctx, &m)
	g := graph{graphCommon: m.graphCommon}
	for _, dp := range m.DataPoints {
		g.DataPoints = append(g.DataPoints, ographDataPoint{graphDataPoint: dp})
	}
	return g, d
}

func (r *graphResource) store(ctx context.Context, state *tfsdk.State, g graph) diag.Diagnostics {
	nonNil(&g)
	if r.overview {
		return state.Set(ctx, &ographModel{g.graphCommon, g.Aggregated, g.DataPoints})
	}
	m := graphModel{graphCommon: g.graphCommon, DataPoints: []graphDataPoint{}}
	for _, dp := range g.DataPoints {
		m.DataPoints = append(m.DataPoints, dp.graphDataPoint)
	}
	return state.Set(ctx, &m)
}

func (r *graphResource) kind() string {
	if r.overview {
		return "ographs"
	}
	return "graphs"
}

func (r *graphResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	if r.overview {
		resp.TypeName = req.ProviderTypeName + "_datasource_overview_graph"
	} else {
		resp.TypeName = req.ProviderTypeName + "_datasource_graph"
	}
}

func (r *graphResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepInt := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	keepBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	notEmpty := []validator.String{notEmptyValidator{}}
	attrs := map[string]schema.Attribute{
		"id": idAttribute(),
		"datasource_id": schema.StringAttribute{Required: true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
		"name":           schema.StringAttribute{Required: true},
		"title":          schema.StringAttribute{Required: true, Validators: notEmpty},
		"vertical_label": schema.StringAttribute{Required: true, Validators: notEmpty},
		"time_scale":     schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepString},
		"width":          schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: keepInt},
		"height":         schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: keepInt},
		"display_prio":   schema.Int64Attribute{Optional: true, Computed: true, PlanModifiers: keepInt},
		"rigid":          schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: keepBool},
		"base1024":       schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: keepBool},
		"min_value":      schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepString},
		"max_value":      schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepString},
	}
	var dp any = graphDataPoint{}
	if r.overview {
		attrs["aggregated"] = schema.BoolAttribute{Optional: true, Computed: true, PlanModifiers: keepBool}
		dp = ographDataPoint{}
	}
	// no framework Defaults inside sets (they overwrite configured values: once one default changes an element, its
	// set key no longer matches the config); ModifyPlan fills them in instead
	set := func(v any) schema.SetNestedBlock {
		a, _ := nestedSchema(reflect.TypeOf(v))
		for name, at := range a {
			switch x := at.(type) {
			case schema.StringAttribute:
				x.Default = nil
				a[name] = x
			case schema.Int64Attribute:
				x.Default = nil
				a[name] = x
			case schema.BoolAttribute:
				x.Default = nil
				a[name] = x
			}
		}
		return schema.SetNestedBlock{NestedObject: schema.NestedBlockObject{Attributes: a}}
	}
	resp.Schema = schema.Schema{
		Description: "A graph of a LogicMonitor DataSource. Import id: <datasource id>/<graph id>.",
		Attributes:  attrs,
		Blocks: map[string]schema.Block{
			"data_points":         set(dp),
			"virtual_data_points": set(graphVirtualDataPoint{}),
			"lines":               set(graphLine{}),
		},
	}
}

// ModifyPlan plans each set element as configured, with the default for every attribute left out.
func (r *graphResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	for name, elem := range r.elements() {
		var cfg types.Set
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(name), &cfg)...)
		if cfg.IsNull() || cfg.IsUnknown() {
			continue
		}
		planned, d := withElementDefaults(ctx, cfg, elementDefaults(reflect.TypeOf(elem)))
		resp.Diagnostics.Append(d...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(name), planned)...)
	}
}

// elements are the struct types of the set blocks' elements.
func (r *graphResource) elements() map[string]any {
	var dp any = graphDataPoint{}
	if r.overview {
		dp = ographDataPoint{}
	}
	return map[string]any{"data_points": dp, "virtual_data_points": graphVirtualDataPoint{}, "lines": graphLine{}}
}

// elementDefault is the value an attribute of a set block element takes when left out (nil if none).
func (r *graphResource) elementDefault(block, name string) attr.Value {
	if e, ok := r.elements()[block]; ok {
		return elementDefaults(reflect.TypeOf(e))[name]
	}
	return nil
}

// withElementDefaults returns set with every null element attribute replaced by its default.
func withElementDefaults(ctx context.Context, set types.Set, defaults map[string]attr.Value) (types.Set, diag.Diagnostics) {
	elemType := set.ElementType(ctx).(types.ObjectType)
	var elems []attr.Value
	for _, e := range set.Elements() {
		attrs := maps.Clone(e.(types.Object).Attributes())
		for k, v := range attrs {
			if v.IsNull() {
				attrs[k] = defaults[k]
			}
		}
		obj, d := types.ObjectValue(elemType.AttrTypes, attrs)
		if d.HasError() {
			return set, d
		}
		elems = append(elems, obj)
	}
	return types.SetValue(elemType, elems)
}

// elementDefaults are the defaults of a struct's optional fields, as nestedSchema sets them.
func elementDefaults(t reflect.Type) map[string]attr.Value {
	out := map[string]attr.Value{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			maps.Copy(out, elementDefaults(f.Type))
			continue
		}
		def := ""
		for _, o := range strings.Split(f.Tag.Get("tf"), ",") {
			if v, ok := strings.CutPrefix(o, "default="); ok {
				def = v
			}
		}
		name := f.Tag.Get("tfsdk")
		switch f.Type.Kind() {
		case reflect.String:
			out[name] = types.StringValue(def)
		case reflect.Int64:
			n, _ := strconv.ParseInt(def, 10, 64)
			out[name] = types.Int64Value(n)
		case reflect.Bool:
			out[name] = types.BoolValue(def == "true")
		}
	}
	return out
}

func (r *graphResource) path(g graph) string {
	p := fmt.Sprintf("/setting/datasources/%s/%s", g.DatasourceID.ValueString(), r.kind())
	if id := g.ID.ValueString(); id != "" {
		p += "/" + id
	}
	return p
}

// dataPointIDs maps the datasource's datapoint names to ids.
func (r *graphResource) dataPointIDs(ctx context.Context, dsID string) (map[string]float64, error) {
	v, err := r.c.cached(dsID, func() (any, error) {
		var ds struct {
			DataPoints []struct {
				ID   float64 `json:"id"`
				Name string  `json:"name"`
			} `json:"dataPoints"`
		}
		if err := r.c.do(ctx, http.MethodGet, "/setting/datasources/"+dsID+"?fields=dataPoints", nil, &ds); err != nil {
			return nil, err
		}
		ids := map[string]float64{}
		for _, dp := range ds.DataPoints {
			ids[dp.Name] = dp.ID
		}
		return ids, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(map[string]float64), nil
}

// get reads the graph from one list call per datasource (LogicMonitor allows 500 GETs a minute per endpoint, fewer
// than our graphs), or on its own when the list does not have it.
func (r *graphResource) get(ctx context.Context, g graph, out *graphAPI) error {
	list := fmt.Sprintf("/setting/datasources/%s/%s", g.DatasourceID.ValueString(), r.kind())
	v, err := r.c.cached(strings.TrimPrefix(list, "/setting/datasources/"), func() (any, error) {
		var page struct {
			Total int               `json:"total"`
			Items []json.RawMessage `json:"items"`
		}
		if err := r.c.do(ctx, http.MethodGet, list+"?size=1000", nil, &page); err != nil {
			return nil, err
		}
		if len(page.Items) != page.Total {
			return nil, fmt.Errorf("%s: %d of %d graphs listed", list, len(page.Items), page.Total)
		}
		byID := map[int64]json.RawMessage{}
		for _, raw := range page.Items {
			var item struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				return nil, err
			}
			byID[item.ID] = raw
		}
		return byID, nil
	})
	if err == nil {
		id, _ := strconv.ParseInt(g.ID.ValueString(), 10, 64)
		if raw, ok := v.(map[int64]json.RawMessage)[id]; ok {
			return json.Unmarshal(raw, out)
		}
	}
	return r.c.do(ctx, http.MethodGet, r.path(g), nil, out)
}

// body is the full graph for POST/PUT: optional values only when set, graph datapoints with the id of the
// datasource datapoint they show.
func (r *graphResource) body(g graph, ids map[string]float64) (map[string]any, error) {
	b := map[string]any{
		"name":          g.Name.ValueString(),
		"title":         g.Title.ValueString(),
		"verticalLabel": g.VerticalLabel.ValueString(),
		"rigid":         g.Rigid.ValueBool(),
		"base1024":      g.Base1024.ValueBool(),
	}
	if r.overview {
		b["aggregated"] = g.Aggregated.ValueBool()
	}
	if v := g.TimeScale.ValueString(); v != "" {
		b["timeScale"] = v
	}
	for key, v := range map[string]types.Int64{"width": g.Width, "height": g.Height, "displayPrio": g.DisplayPrio} {
		if n := v.ValueInt64(); n != 0 {
			b[key] = n
		}
	}
	for key, v := range map[string]types.String{"minValue": g.MinValue, "maxValue": g.MaxValue} {
		if s := v.ValueString(); s != "" {
			if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) {
				b[key] = f
			} else {
				b[key] = s
			}
		}
	}
	dps := []map[string]any{}
	for _, dp := range g.DataPoints {
		source := dp.DataPointName
		if source == "" {
			source = dp.Name
		}
		id, ok := ids[source]
		if !ok {
			return nil, fmt.Errorf("graph %q: datasource has no datapoint %q", g.Name.ValueString(), source)
		}
		out := map[string]any{"dataPointId": id, "dataSourceDataPointId": id, "consolidateFunc": dp.ConsolidateFunc}
		if r.overview {
			out["dataPointName"] = dp.Name
			out["aggregateMethod"] = dp.AggregateMethod
		} else {
			out["name"] = dp.Name
		}
		dps = append(dps, out)
	}
	b["dataPoints"] = dps
	vdps := []map[string]any{}
	for _, v := range g.VirtualDataPoints {
		vdps = append(vdps, map[string]any{"name": v.Name, "rpn": v.RPN})
	}
	b["virtualDataPoints"] = vdps
	lines := []map[string]any{}
	for _, l := range g.Lines {
		lines = append(lines, map[string]any{"dataPointName": l.DataPointName, "legend": l.Legend, "type": l.Type,
			"colorName": l.ColorName, "isVirtualDataPoint": l.IsVirtualDataPoint})
	}
	b["lines"] = lines
	return b, nil
}

// graphAPI is a graph as the API returns it.
type graphAPI struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Title         string `json:"title"`
	VerticalLabel string `json:"verticalLabel"`
	TimeScale     string `json:"timeScale"`
	Width         int64  `json:"width"`
	Height        int64  `json:"height"`
	DisplayPrio   int64  `json:"displayPrio"`
	Rigid         bool   `json:"rigid"`
	Base1024      bool   `json:"base1024"`
	Aggregated    bool   `json:"aggregated"`
	MinValue      any    `json:"minValue"`
	MaxValue      any    `json:"maxValue"`
	DataPoints    []struct {
		DataPointID     float64 `json:"dataPointId"`
		Name            string  `json:"name"`
		DataPointName   string  `json:"dataPointName"`
		ConsolidateFunc int64   `json:"consolidateFunc"`
		AggregateMethod string  `json:"aggregateMethod"`
	} `json:"dataPoints"`
	VirtualDataPoints []struct {
		Name string `json:"name"`
		RPN  string `json:"rpn"`
	} `json:"virtualDataPoints"`
	Lines []struct {
		DataPointName      string `json:"dataPointName"`
		Legend             string `json:"legend"`
		Type               int64  `json:"type"`
		ColorName          string `json:"colorName"`
		IsVirtualDataPoint bool   `json:"isVirtualDataPoint"`
	} `json:"lines"`
}

// fromAPI sets g from the API. datasource_id is not in the response and stays as it is.
func (r *graphResource) fromAPI(g *graph, a graphAPI, ids map[string]float64) {
	names := map[float64]string{}
	for n, id := range ids {
		names[id] = n
	}
	value := func(v any) types.String {
		if f, ok := v.(float64); ok {
			return types.StringValue(strconv.FormatFloat(f, 'f', -1, 64))
		}
		s, _ := v.(string)
		return types.StringValue(s)
	}
	g.ID = idString(a.ID)
	g.Name = types.StringValue(a.Name)
	g.Title = types.StringValue(a.Title)
	g.VerticalLabel = types.StringValue(a.VerticalLabel)
	g.TimeScale = types.StringValue(a.TimeScale)
	g.Width = types.Int64Value(a.Width)
	g.Height = types.Int64Value(a.Height)
	g.DisplayPrio = types.Int64Value(a.DisplayPrio)
	g.Rigid = types.BoolValue(a.Rigid)
	g.Base1024 = types.BoolValue(a.Base1024)
	g.MinValue = value(a.MinValue)
	g.MaxValue = value(a.MaxValue)
	g.Aggregated = types.BoolValue(a.Aggregated)
	g.DataPoints = nil
	for _, dp := range a.DataPoints {
		out := ographDataPoint{graphDataPoint: graphDataPoint{ConsolidateFunc: dp.ConsolidateFunc}}
		source := names[dp.DataPointID]
		if r.overview {
			out.Name, out.AggregateMethod = dp.DataPointName, dp.AggregateMethod
			// an overview graph datapoint can be named differently from the datasource datapoint it shows
			if source != "" && source != dp.DataPointName {
				out.DataPointName = source
			}
		} else {
			out.Name = dp.Name
			if source != dp.Name {
				out.DataPointName = source
			}
		}
		g.DataPoints = append(g.DataPoints, out)
	}
	g.VirtualDataPoints = nil
	for _, v := range a.VirtualDataPoints {
		g.VirtualDataPoints = append(g.VirtualDataPoints, graphVirtualDataPoint{v.Name, v.RPN})
	}
	g.Lines = nil
	for _, l := range a.Lines {
		g.Lines = append(g.Lines, graphLine{l.DataPointName, l.Legend, l.Type, l.ColorName, l.IsVirtualDataPoint})
	}
}

// write POSTs or PUTs the planned graph and fills in what LogicMonitor assigned.
func (r *graphResource) write(ctx context.Context, plan tfsdk.Plan, state *tfsdk.State, method string) diag.Diagnostics {
	var diags diag.Diagnostics
	g, d := r.load(ctx, plan)
	if diags.Append(d...); diags.HasError() {
		return diags
	}
	ids, err := r.dataPointIDs(ctx, g.DatasourceID.ValueString())
	if err != nil {
		diags.AddError("Reading datasource datapoints", err.Error())
		return diags
	}
	body, err := r.body(g, ids)
	if err != nil {
		diags.AddError("Invalid graph", err.Error())
		return diags
	}
	if method == http.MethodPost {
		g.ID = types.StringValue("")
	}
	var a graphAPI
	if err := r.c.do(ctx, method, r.path(g), body, &a); err != nil {
		diags.AddError("Writing graph", err.Error())
		return diags
	}
	if method == http.MethodPost {
		g.ID = idString(a.ID)
	}
	if a.ID == 0 || g.TimeScale.IsUnknown() || g.Width.IsUnknown() || g.Height.IsUnknown() || g.DisplayPrio.IsUnknown() ||
		g.Rigid.IsUnknown() || g.Base1024.IsUnknown() || g.MinValue.IsUnknown() || g.MaxValue.IsUnknown() || g.Aggregated.IsUnknown() {
		if err := r.c.do(ctx, http.MethodGet, r.path(g), nil, &a); err != nil {
			diags.AddError("Reading graph", err.Error())
			return diags
		}
	}
	var read graph
	read.DatasourceID = g.DatasourceID
	r.fromAPI(&read, a, ids)
	// configured values stay as planned; only the unknown ones come from LogicMonitor
	for _, f := range []struct {
		planned *types.String
		read    types.String
	}{{&g.TimeScale, read.TimeScale}, {&g.MinValue, read.MinValue}, {&g.MaxValue, read.MaxValue}} {
		if f.planned.IsUnknown() {
			*f.planned = f.read
		}
	}
	for _, f := range []struct {
		planned *types.Int64
		read    types.Int64
	}{{&g.Width, read.Width}, {&g.Height, read.Height}, {&g.DisplayPrio, read.DisplayPrio}} {
		if f.planned.IsUnknown() {
			*f.planned = f.read
		}
	}
	for _, f := range []struct {
		planned *types.Bool
		read    types.Bool
	}{{&g.Rigid, read.Rigid}, {&g.Base1024, read.Base1024}, {&g.Aggregated, read.Aggregated}} {
		if f.planned.IsUnknown() {
			*f.planned = f.read
		}
	}
	if !r.overview {
		g.Aggregated = types.BoolNull()
	}
	diags.Append(r.store(ctx, state, g)...)
	return diags
}

func (r *graphResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	resp.Diagnostics.Append(r.write(ctx, req.Plan, &resp.State, http.MethodPost)...)
}

func (r *graphResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.Append(r.write(ctx, req.Plan, &resp.State, http.MethodPut)...)
}

func (r *graphResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	g, d := r.load(ctx, req.State)
	if resp.Diagnostics.Append(d...); resp.Diagnostics.HasError() {
		return
	}
	var a graphAPI
	err := r.get(ctx, g, &a)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading graph", err.Error())
		return
	}
	ids, err := r.dataPointIDs(ctx, g.DatasourceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading datasource datapoints", err.Error())
		return
	}
	r.fromAPI(&g, a, ids)
	resp.Diagnostics.Append(r.store(ctx, &resp.State, g)...)
}

func (r *graphResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	g, d := r.load(ctx, req.State)
	if resp.Diagnostics.Append(d...); resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.do(ctx, http.MethodDelete, r.path(g), nil, nil); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Deleting graph", err.Error())
	}
}

func (r *graphResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ds, id, ok := strings.Cut(req.ID, "/")
	if _, err := strconv.ParseInt(ds, 10, 64); err != nil || !ok {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("import id must be <datasource id>/<graph id>, got %q", req.ID))
		return
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("import id must be <datasource id>/<graph id>, got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("datasource_id"), ds)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

type notEmptyValidator struct{}

func (notEmptyValidator) Description(context.Context) string         { return "must not be empty" }
func (notEmptyValidator) MarkdownDescription(context.Context) string { return "must not be empty" }
func (notEmptyValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !req.ConfigValue.IsNull() && !req.ConfigValue.IsUnknown() && req.ConfigValue.ValueString() == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Empty value", req.Path.String()+" must not be empty")
	}
}
