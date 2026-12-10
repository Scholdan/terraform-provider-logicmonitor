package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type datasourceResource struct{ withClient }

var (
	_ resource.ResourceWithModifyPlan  = &datasourceResource{}
	_ resource.ResourceWithImportState = &datasourceResource{}
)

type dsModel struct {
	ID                       types.String          `tfsdk:"id"`
	Name                     types.String          `tfsdk:"name"`
	DisplayName              types.String          `tfsdk:"display_name"`
	Description              types.String          `tfsdk:"description"`
	AppliesTo                types.String          `tfsdk:"applies_to"`
	Group                    types.String          `tfsdk:"group"`
	Tags                     types.String          `tfsdk:"tags"`
	Technology               types.String          `tfsdk:"technology"`
	CollectInterval          types.Int64           `tfsdk:"collect_interval"`
	CollectMethod            types.String          `tfsdk:"collect_method"`
	EnableAutoDiscovery      types.Bool            `tfsdk:"enable_auto_discovery"`
	EnableEriDiscovery       types.Bool            `tfsdk:"enable_eri_discovery"`
	EriDiscoveryInterval     types.Int64           `tfsdk:"eri_discovery_interval"`
	HasMultiInstances        types.Bool            `tfsdk:"has_multi_instances"`
	UseWildValueAsUUID       types.Bool            `tfsdk:"use_wild_value_as_uuid"`
	AccessGroupIDs           types.List            `tfsdk:"access_group_ids"`
	CollectorAttribute       []collectorAttribute  `tfsdk:"collector_attribute"`
	CollectorScript          []collectorScript     `tfsdk:"collector_script"`
	CollectorAttributeExtras types.String          `tfsdk:"collector_attribute_extras"`
	DataPoints               []dataPoint           `tfsdk:"data_points"`
	AutoDiscoveryConfig      []autoDiscoveryConfig `tfsdk:"auto_discovery_config"`
	EriDiscoveryConfig       []eriDiscoveryConfig  `tfsdk:"eri_discovery_config"`
	AccessGroups             types.List            `tfsdk:"access_groups"`
	InstallationMetadata     types.List            `tfsdk:"installation_metadata"`
	AuditVersion             types.Int64           `tfsdk:"audit_version"`
	PayloadVersion           types.Int64           `tfsdk:"payload_version"`
	Version                  types.Int64           `tfsdk:"version"`
	Checksum                 types.String          `tfsdk:"checksum"`
	LineageID                types.String          `tfsdk:"lineage_id"`
}

var (
	accessGroupObj = schema.NestedAttributeObject{Attributes: attrsOf(accessGroup{})}
	metadataObj    = schema.NestedAttributeObject{Attributes: attrsOf(installationMetadata{})}
)

func (r *datasourceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_datasource"
}

func (r *datasourceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepList := []planmodifier.List{listplanmodifier.UseStateForUnknown()}
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	tags := optString()
	tags.PlanModifiers = []planmodifier.String{keepEquivalent(sameTags)}
	_, scriptBlocks := nestedSchema(reflect.TypeOf(struct {
		CollectorScript     []collectorScript     `tfsdk:"collector_script" tf:"block"`
		AutoDiscoveryConfig []autoDiscoveryConfig `tfsdk:"auto_discovery_config" tf:"block"`
		EriDiscoveryConfig  []eriDiscoveryConfig  `tfsdk:"eri_discovery_config" tf:"block"`
	}{}))
	nested := attrsOf(struct {
		CollectorAttribute []collectorAttribute `tfsdk:"collector_attribute" tf:"required"`
		DataPoints         []dataPoint          `tfsdk:"data_points"`
	}{})
	resp.Schema = schema.Schema{
		Description: "A LogicMonitor DataSource. Updates send only the changed fields; datapoints are matched by name.",
		Attributes: map[string]schema.Attribute{
			"id":                     idAttribute(),
			"name":                   schema.StringAttribute{Required: true},
			"display_name":           optString(),
			"description":            optString(),
			"applies_to":             optString(),
			"group":                  optString(),
			"tags":                   tags,
			"technology":             optString(),
			"collect_interval":       schema.Int64Attribute{Required: true},
			"collect_method":         schema.StringAttribute{Required: true},
			"enable_auto_discovery":  optBool(),
			"enable_eri_discovery":   optBool(),
			"eri_discovery_interval": optInt(),
			"has_multi_instances":    optBool(),
			"use_wild_value_as_uuid": optBool(),
			"access_group_ids": schema.ListAttribute{ElementType: types.Int64Type, Optional: true, Computed: true,
				PlanModifiers: keepList},
			"collector_attribute": nested["collector_attribute"],
			"data_points":         nested["data_points"],
			"collector_attribute_extras": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keepString,
				Description: "JSON of the collectorAttribute keys this provider does not model; sent back on update."},
			"access_groups":         schema.ListNestedAttribute{Computed: true, NestedObject: accessGroupObj, PlanModifiers: keepList},
			"installation_metadata": schema.ListNestedAttribute{Computed: true, NestedObject: metadataObj, PlanModifiers: keepList},
			"audit_version":         schema.Int64Attribute{Computed: true},
			"payload_version":       schema.Int64Attribute{Computed: true},
			"version":               schema.Int64Attribute{Computed: true},
			"checksum":              schema.StringAttribute{Computed: true},
			"lineage_id":            schema.StringAttribute{Computed: true, PlanModifiers: keepString},
		},
		Blocks: scriptBlocks,
	}
}

// body is the API representation of the configured fields.
func (m *dsModel) body(ctx context.Context) map[string]any {
	b := map[string]any{
		"name":                 m.Name.ValueString(),
		"displayName":          m.DisplayName.ValueString(),
		"description":          m.Description.ValueString(),
		"appliesTo":            m.AppliesTo.ValueString(),
		"group":                m.Group.ValueString(),
		"tags":                 m.Tags.ValueString(),
		"technology":           m.Technology.ValueString(),
		"collectInterval":      m.CollectInterval.ValueInt64(),
		"collectMethod":        m.CollectMethod.ValueString(),
		"enableAutoDiscovery":  m.EnableAutoDiscovery.ValueBool(),
		"enableEriDiscovery":   m.EnableEriDiscovery.ValueBool(),
		"eriDiscoveryInterval": m.EriDiscoveryInterval.ValueInt64(),
		"hasMultiInstances":    m.HasMultiInstances.ValueBool(),
		"useWildValueAsUUID":   m.UseWildValueAsUUID.ValueBool(),
		"dataPoints":           m.DataPoints,
	}
	if !m.AccessGroupIDs.IsUnknown() && !m.AccessGroupIDs.IsNull() {
		var ids []int64
		m.AccessGroupIDs.ElementsAs(ctx, &ids, false)
		b["accessGroupIds"] = ids
	}
	if len(m.CollectorAttribute) > 0 {
		var cs *collectorScript
		if len(m.CollectorScript) > 0 {
			cs = &m.CollectorScript[0]
		}
		// unknown extras (the collector changed) are not carried over to the new collector
		b["collectorAttribute"] = mergeCollectorAttribute(&m.CollectorAttribute[0], cs, m.CollectorAttributeExtras.ValueString())
	}
	if len(m.AutoDiscoveryConfig) > 0 {
		b["autoDiscoveryConfig"] = m.AutoDiscoveryConfig[0]
	}
	if len(m.EriDiscoveryConfig) > 0 {
		b["eriDiscoveryConfig"] = m.EriDiscoveryConfig[0]
	}
	return b
}

// changedKeys returns the body keys whose value differs between plan and state, with the planned values.
func changedKeys(plan, state map[string]any) map[string]any {
	out := map[string]any{}
	for k, pv := range plan {
		if !jsonEqual(pv, state[k]) {
			out[k] = pv
		}
	}
	for k := range state {
		if _, ok := plan[k]; !ok {
			out[k] = nil
		}
	}
	return out
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

func keySet(m map[string]any) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

// fromAPI sets m from the API, keeping the prior (state) spelling of equivalent scripts and tags and the prior order
// of datapoints.
func (m *dsModel) fromAPI(ctx context.Context, a *datasourceAPI) diag.Diagnostics {
	var diags diag.Diagnostics
	nonNil(a)
	prior := *m
	m.ID = idString(a.ID)
	m.Name = types.StringValue(a.Name)
	m.DisplayName = types.StringValue(a.DisplayName)
	m.Description = types.StringValue(a.Description)
	m.AppliesTo = types.StringValue(a.AppliesTo)
	m.Group = types.StringValue(a.Group)
	m.Tags = keep(prior.Tags, a.Tags, sameTags)
	m.Technology = types.StringValue(a.Technology)
	m.CollectInterval = types.Int64Value(a.CollectInterval)
	m.CollectMethod = types.StringValue(a.CollectMethod)
	m.EnableAutoDiscovery = types.BoolValue(a.EnableAutoDiscovery)
	m.EnableEriDiscovery = types.BoolValue(a.EnableEriDiscovery)
	m.EriDiscoveryInterval = types.Int64Value(a.EriDiscoveryInterval)
	m.HasMultiInstances = types.BoolValue(a.HasMultiInstances)
	m.UseWildValueAsUUID = types.BoolValue(a.UseWildValueAsUUID)

	m.CollectorAttribute, m.CollectorScript = []collectorAttribute{}, []collectorScript{}
	m.CollectorAttributeExtras = types.StringValue("")
	if a.CollectorAttribute != nil {
		ca, cs, extras, err := splitCollectorAttribute(a.CollectorAttribute)
		if err != nil {
			diags.AddError("Unexpected collectorAttribute", err.Error())
			return diags
		}
		m.CollectorAttribute = []collectorAttribute{ca}
		if cs != nil {
			if len(prior.CollectorScript) > 0 && sameScript(prior.CollectorScript[0].GroovyScript, cs.GroovyScript) {
				cs.GroovyScript = prior.CollectorScript[0].GroovyScript
			}
			m.CollectorScript = []collectorScript{*cs}
		}
		m.CollectorAttributeExtras = types.StringValue(extras)
	}
	m.DataPoints = orderDataPointsLike(a.DataPoints, prior.DataPoints)
	m.AutoDiscoveryConfig = []autoDiscoveryConfig{}
	if c := a.AutoDiscoveryConfig; c != nil {
		if len(c.Method) > 0 && len(prior.AutoDiscoveryConfig) > 0 && len(prior.AutoDiscoveryConfig[0].Method) > 0 &&
			sameScript(prior.AutoDiscoveryConfig[0].Method[0].GroovyScript, c.Method[0].GroovyScript) {
			c.Method[0].GroovyScript = prior.AutoDiscoveryConfig[0].Method[0].GroovyScript
		}
		m.AutoDiscoveryConfig = []autoDiscoveryConfig{*c}
	}
	m.EriDiscoveryConfig = []eriDiscoveryConfig{}
	if a.EriDiscoveryConfig != nil {
		m.EriDiscoveryConfig = []eriDiscoveryConfig{*a.EriDiscoveryConfig}
	}
	m.fillComputed(ctx, a, true, &diags)
	return diags
}

// fillComputed sets the values LogicMonitor assigns: all of them on read (force), else only those unknown in the plan
// (a known planned value must not change on apply).
func (m *dsModel) fillComputed(ctx context.Context, a *datasourceAPI, force bool, diags *diag.Diagnostics) {
	nonNil(a)
	var d diag.Diagnostics
	if force || m.ID.IsUnknown() {
		m.ID = idString(a.ID)
	}
	if force || m.AccessGroupIDs.IsUnknown() {
		m.AccessGroupIDs, d = types.ListValueFrom(ctx, types.Int64Type, a.AccessGroupIDs)
		diags.Append(d...)
	}
	if force || m.AccessGroups.IsUnknown() {
		m.AccessGroups, d = types.ListValueFrom(ctx, accessGroupObj.Type(), a.AccessGroups)
		diags.Append(d...)
	}
	if force || m.InstallationMetadata.IsUnknown() {
		md := []installationMetadata{}
		if a.InstallationMetadata != nil && *a.InstallationMetadata != (installationMetadata{}) {
			md = append(md, *a.InstallationMetadata)
		}
		m.InstallationMetadata, d = types.ListValueFrom(ctx, metadataObj.Type(), md)
		diags.Append(d...)
	}
	if force || m.AuditVersion.IsUnknown() {
		m.AuditVersion = types.Int64Value(a.AuditVersion)
	}
	if force || m.PayloadVersion.IsUnknown() {
		m.PayloadVersion = types.Int64Value(a.PayloadVersion)
	}
	if force || m.Version.IsUnknown() {
		m.Version = types.Int64Value(a.Version)
	}
	if force || m.Checksum.IsUnknown() {
		m.Checksum = types.StringValue(a.Checksum)
	}
	if force || m.LineageID.IsUnknown() {
		m.LineageID = types.StringValue(a.LineageID)
	}
	if m.CollectorAttributeExtras.IsUnknown() {
		_, _, extras, _ := splitCollectorAttribute(a.CollectorAttribute)
		m.CollectorAttributeExtras = types.StringValue(extras)
	}
	nonNil(m)
}

func (r *datasourceResource) get(ctx context.Context, id string) (*datasourceAPI, map[string]any, error) {
	var raw json.RawMessage
	if err := r.c.do(ctx, http.MethodGet, "/setting/datasources/"+id, nil, &raw); err != nil {
		return nil, nil, err
	}
	var a datasourceAPI
	var m map[string]any
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, err
	}
	ids := make(map[string]float64, len(a.DataPoints))
	for _, dp := range a.DataPoints {
		ids[dp.Name] = float64(dp.ID)
	}
	r.c.store(id, ids)
	return &a, m, nil
}

func (r *datasourceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state dsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// the unmodeled keys belong to the old collector type
	if len(plan.CollectorAttribute) > 0 && len(state.CollectorAttribute) > 0 &&
		state.CollectorAttribute[0].Name != "" && plan.CollectorAttribute[0].Name != state.CollectorAttribute[0].Name {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("collector_attribute_extras"), types.StringUnknown())...)
		plan.CollectorAttributeExtras = types.StringUnknown()
	}
	changed := changedKeys(plan.body(ctx), state.body(ctx))
	if len(changed) == 0 && !plan.CollectorAttributeExtras.IsUnknown() {
		// nothing configured changes (an equivalent script or tag order was planned as the state value after the
		// framework had already marked the computed values unknown): plan the state as it is
		resp.Plan.Raw = req.State.Raw
		return
	}
	if len(changed) == 0 || r.c == nil {
		return
	}
	_, current, err := r.get(ctx, state.ID.ValueString())
	if isNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading datasource", err.Error())
		return
	}
	if err := refusal(state.ID.ValueString(), current, keySet(changed)); err != nil {
		resp.Diagnostics.AddError("Lossy update", err.Error())
	}
}

func (r *datasourceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var a datasourceAPI
	if err := r.c.do(ctx, http.MethodPost, "/setting/datasources", plan.body(ctx), &a); err != nil {
		resp.Diagnostics.AddError("Creating datasource", err.Error())
		return
	}
	plan.fillComputed(ctx, &a, false, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *datasourceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m dsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, _, err := r.get(ctx, m.ID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading datasource", err.Error())
		return
	}
	resp.Diagnostics.Append(m.fromAPI(ctx, a)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *datasourceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	patch := changedKeys(plan.body(ctx), state.body(ctx))
	var a datasourceAPI
	if len(patch) > 0 {
		_, current, err := r.get(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Reading datasource", err.Error())
			return
		}
		if err := refusal(id, current, keySet(patch)); err != nil {
			resp.Diagnostics.AddError("Lossy update", err.Error())
			return
		}
		if _, ok := patch["dataPoints"]; ok {
			dps := append([]dataPoint{}, plan.DataPoints...)
			keepDataPointIDs(dps, current)
			patch["dataPoints"] = dps
		}
		p := "/setting/datasources/" + id
		if r.c.reason != "" {
			p += "?reason=" + url.QueryEscape(r.c.reason)
		}
		if err := r.c.do(ctx, http.MethodPatch, p, patch, &a); err != nil {
			resp.Diagnostics.AddError("Updating datasource", fmt.Sprintf("PATCH %s: %s", sortedKeys(patch), err))
			return
		}
	}
	if a.ID == 0 { // nothing sent, or an empty PATCH response
		got, _, err := r.get(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Reading datasource", err.Error())
			return
		}
		a = *got
	}
	plan.fillComputed(ctx, &a, false, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *datasourceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m dsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.do(ctx, http.MethodDelete, "/setting/datasources/"+m.ID.ValueString(), nil, nil); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Deleting datasource", err.Error())
	}
}

func (r *datasourceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
