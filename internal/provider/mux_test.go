package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// The SDKv2 and Framework provider schemas must stay identical for the mux, also when LM_COMPANY is set
// (SDKv2 turns Required + DefaultFunc into Optional when the env var has a value).
func TestMuxSchema(t *testing.T) {
	for _, env := range []string{"", "acme"} {
		t.Setenv("LM_COMPANY", env)
		resp, err := Server("test")().GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range resp.Diagnostics {
			t.Errorf("LM_COMPANY=%q: %s: %s", env, d.Summary, d.Detail)
		}
	}
}
