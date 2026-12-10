package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Generated config (terraform plan -generate-config-out) leaves out the attributes that hold their default.
func TestGenerateResourceConfigIsLean(t *testing.T) {
	ctx := context.Background()
	srv := Server("test")()
	if _, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{}); err != nil {
		t.Fatal(err)
	}
	r := newEventsource()
	s := schemaOf(r)
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	for k, v := range map[string]any{"id": types.StringValue("1"), "name": types.StringValue("e"), "collector": types.StringValue("scriptevent"),
		"description": types.StringValue(""), "schedule": types.Int64Value(0), "alert_effective_ival": types.Int64Value(60),
		"clear_after_ack": types.BoolValue(false), "suppress_duplicates_es": types.BoolValue(true),
		"access_group_ids": types.ListValueMust(types.Int64Type, nil), "filters": []eventFilter{}} {
		if d := state.SetAttribute(ctx, path.Root(k), v); d.HasError() {
			t.Fatal(d)
		}
	}
	dv, err := tfprotov6.NewDynamicValue(s.Type().TerraformType(ctx), state.Raw)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.GenerateResourceConfig(ctx, &tfprotov6.GenerateResourceConfigRequest{TypeName: "logicmonitor_eventsource", State: &dv})
	if err != nil || len(resp.Diagnostics) > 0 {
		t.Fatalf("%v %v", err, resp.Diagnostics)
	}
	v, _ := resp.Config.Unmarshal(s.Type().TerraformType(ctx))
	var m map[string]tftypes.Value
	v.As(&m)
	for k, x := range m {
		kept := !x.IsNull()
		if want := k == "name" || k == "collector" || k == "suppress_duplicates_es" || k == "filters"; kept != want { // filters: a block, never null
			t.Errorf("%s = %v: kept %v, want %v", k, x, kept, want)
		}
	}
}

// The muxed server accepts both provider schemas and serves every resource and data source once.
func TestServerServesEverything(t *testing.T) {
	resp, err := Server("test")().GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || len(resp.Diagnostics) > 0 {
		t.Fatalf("%v %v", err, resp.Diagnostics[0])
	}
	if len(resp.ResourceSchemas) != 23 || len(resp.DataSourceSchemas) != 37 {
		t.Errorf("%d resources, %d data sources", len(resp.ResourceSchemas), len(resp.DataSourceSchemas))
	}
	for _, r := range []string{"logicmonitor_datasource", "logicmonitor_eventsource", "logicmonitor_dashboard", "logicmonitor_alert_rule", "logicmonitor_access_group"} {
		if resp.ResourceSchemas[r] == nil {
			t.Errorf("missing %s", r)
		}
	}
}
