package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func New(version string) func() provider.Provider {
	return func() provider.Provider { return &lmProvider{version: version} }
}

type lmProvider struct{ version string }

type providerModel struct {
	Company     types.String `tfsdk:"company"`
	Domain      types.String `tfsdk:"domain"`
	BearerToken types.String `tfsdk:"bearer_token"`
	APIID       types.String `tfsdk:"api_id"`
	APIKey      types.String `tfsdk:"api_key"`
	BulkRes     types.Bool   `tfsdk:"bulk_resource"` // SDKv2 resources only
}

func (p *lmProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "logicmonitor"
	resp.Version = p.version
}

func (p *lmProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	// identical to the SDKv2 provider's schema (logicmonitor/provider.go): terraform-plugin-mux requires it
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"api_id":        schema.StringAttribute{Optional: true, Description: "LMv1 access id; required together with api_key unless bearer_token is set"},
		"api_key":       schema.StringAttribute{Optional: true, Sensitive: true},
		"bearer_token":  schema.StringAttribute{Optional: true, Sensitive: true, Description: "LogicMonitor API bearer token; used instead of api_id/api_key when set"},
		"domain":        schema.StringAttribute{Optional: true},
		"company":       schema.StringAttribute{Optional: true}, // or LM_COMPANY, checked in Configure
		"bulk_resource": schema.BoolAttribute{Optional: true, Description: "true if going for bulk resource, default is false"},
	}}
}

func (p *lmProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var m providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	get := func(v types.String, env, def string) string {
		if s := v.ValueString(); s != "" {
			return s
		}
		if s := os.Getenv(env); s != "" {
			return s
		}
		return def
	}
	company := get(m.Company, "LM_COMPANY", "")
	bearer := get(m.BearerToken, "LM_BEARER_TOKEN", "")
	id, key := get(m.APIID, "LM_API_ID", ""), get(m.APIKey, "LM_API_KEY", "")
	if company == "" {
		resp.Diagnostics.AddError("Missing company", "set company or LM_COMPANY")
	}
	if bearer == "" && (id == "" || key == "") {
		resp.Diagnostics.AddError("Missing credentials", "set either bearer_token, or both api_id and api_key")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	c := newClient(company, get(m.Domain, "", "logicmonitor.com"), bearer, id, key, p.version)
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *lmProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		func() resource.Resource { return &datasourceResource{} },
		func() resource.Resource { return &graphResource{overview: false} },
		func() resource.Resource { return &graphResource{overview: true} },
		newPropertysource,
		newEventsource,
		newAccessGroup,
	}
}

func (p *lmProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }

// resources, schemaOf and typeName give the resources with their schemas and type names outside a running server.
func resources() []resource.Resource {
	var out []resource.Resource
	for _, f := range (&lmProvider{}).Resources(context.Background()) {
		out = append(out, f())
	}
	return out
}

func schemaOf(r resource.Resource) resourceschema.Schema {
	resp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, resp)
	return resp.Schema
}

func typeName(r resource.Resource) string {
	resp := &resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "logicmonitor"}, resp)
	return resp.TypeName
}
