package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Server serves the provider over protocol 6. It wraps the framework server so that the configuration Terraform
// generates on import (terraform plan -generate-config-out) leaves out every optional attribute that holds its
// default: Terraform omits null attributes, the framework only nulls empty strings.
func Server(version string) func() tfprotov6.ProviderServer {
	return func() tfprotov6.ProviderServer {
		byType := map[string]resource.Resource{}
		for _, r := range resources() {
			byType[typeName(r)] = r
		}
		return &leanConfigServer{ProviderServer: providerserver.NewProtocol6(New(version)())(), resources: byType}
	}
}

type leanConfigServer struct {
	tfprotov6.ProviderServer
	resources map[string]resource.Resource
}

// GetProviderSchema and GetMetadata announce GenerateResourceConfig: framework v1.19 implements it but does not
// announce it, so Terraform falls back to its own generation.
func (s *leanConfigServer) GetProviderSchema(ctx context.Context, req *tfprotov6.GetProviderSchemaRequest) (*tfprotov6.GetProviderSchemaResponse, error) {
	resp, err := s.ProviderServer.GetProviderSchema(ctx, req)
	if resp != nil && resp.ServerCapabilities != nil {
		resp.ServerCapabilities.GenerateResourceConfig = true
	}
	return resp, err
}

func (s *leanConfigServer) GetMetadata(ctx context.Context, req *tfprotov6.GetMetadataRequest) (*tfprotov6.GetMetadataResponse, error) {
	resp, err := s.ProviderServer.GetMetadata(ctx, req)
	if resp != nil && resp.ServerCapabilities != nil {
		resp.ServerCapabilities.GenerateResourceConfig = true
	}
	return resp, err
}

func (s *leanConfigServer) GenerateResourceConfig(ctx context.Context, req *tfprotov6.GenerateResourceConfigRequest) (*tfprotov6.GenerateResourceConfigResponse, error) {
	resp, err := s.ProviderServer.GenerateResourceConfig(ctx, req)
	r, ok := s.resources[req.TypeName]
	if err != nil || resp == nil || resp.Config == nil || !ok {
		return resp, err
	}
	sch := schemaOf(r)
	typ := sch.Type().TerraformType(ctx)
	v, err := resp.Config.Unmarshal(typ)
	if err != nil {
		return resp, nil // keep the framework's config
	}
	v, err = tftypes.Transform(v, func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		if def, ok := defaultAt(ctx, r, sch, p, v.Type()); ok && v.Equal(def) {
			return tftypes.NewValue(v.Type(), nil), nil
		}
		return v, nil
	})
	if err != nil {
		return resp, nil
	}
	if dv, err := tfprotov6.NewDynamicValue(typ, v); err == nil {
		resp.Config = &dv
	}
	return resp, nil
}

// defaultAt returns the value an optional attribute takes when it is left out of the configuration.
func defaultAt(ctx context.Context, r resource.Resource, sch schema.Schema, p *tftypes.AttributePath, typ tftypes.Type) (tftypes.Value, bool) {
	a, err := sch.AttributeAtTerraformPath(ctx, p)
	if err != nil || !a.IsOptional() {
		return tftypes.Value{}, false
	}
	var d attr.Value
	switch x := a.(type) {
	case schema.StringAttribute:
		if x.Default != nil {
			resp := &defaults.StringResponse{}
			x.Default.DefaultString(ctx, defaults.StringRequest{}, resp)
			d = resp.PlanValue
		}
	case schema.Int64Attribute:
		if x.Default != nil {
			resp := &defaults.Int64Response{}
			x.Default.DefaultInt64(ctx, defaults.Int64Request{}, resp)
			d = resp.PlanValue
		}
	case schema.BoolAttribute:
		if x.Default != nil {
			resp := &defaults.BoolResponse{}
			x.Default.DefaultBool(ctx, defaults.BoolRequest{}, resp)
			d = resp.PlanValue
		}
	}
	if g, ok := r.(*graphResource); ok && d == nil && len(p.Steps()) == 3 { // <set block>[element].<attribute>
		block, _ := p.Steps()[0].(tftypes.AttributeName)
		name, _ := p.Steps()[2].(tftypes.AttributeName)
		d = g.elementDefault(string(block), string(name))
	}
	if d != nil {
		v, err := d.ToTerraformValue(ctx)
		return v, err == nil
	}
	switch {
	case typ.Is(tftypes.String):
		return tftypes.NewValue(typ, ""), true
	case typ.Is(tftypes.Number):
		return tftypes.NewValue(typ, 0), true
	case typ.Is(tftypes.Bool):
		return tftypes.NewValue(typ, false), true
	case typ.Is(tftypes.List{}), typ.Is(tftypes.Set{}):
		return tftypes.NewValue(typ, []tftypes.Value{}), true
	case typ.Is(tftypes.Map{}):
		return tftypes.NewValue(typ, map[string]tftypes.Value{}), true
	}
	return tftypes.Value{}, false
}
