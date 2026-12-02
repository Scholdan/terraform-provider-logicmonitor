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
}

func (p *lmProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "logicmonitor"
	resp.Version = p.version
}

func (p *lmProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{Attributes: map[string]schema.Attribute{
		"company":      schema.StringAttribute{Optional: true, Description: "Portal name, the <company> in <company>.logicmonitor.com (or LM_COMPANY)."},
		"domain":       schema.StringAttribute{Optional: true, Description: "Portal domain, default logicmonitor.com."},
		"bearer_token": schema.StringAttribute{Optional: true, Sensitive: true, Description: "API bearer token (or LM_BEARER_TOKEN). Wins over api_id/api_key."},
		"api_id":       schema.StringAttribute{Optional: true, Description: "LMv1 access id (or LM_API_ID)."},
		"api_key":      schema.StringAttribute{Optional: true, Sensitive: true, Description: "LMv1 access key (or LM_API_KEY)."},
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
