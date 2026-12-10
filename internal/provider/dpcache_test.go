package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// One Terraform run reads a DataSource's datapoint ids and graph list once; a write drops only what it changes.
func TestRunCache(t *testing.T) {
	gets := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Write([]byte(`{}`))
			return
		}
		gets[r.URL.Path]++
		switch r.URL.Path {
		case "/setting/datasources/5":
			w.Write([]byte(`{"dataPoints":[{"id":7,"name":"x"}]}`))
		case "/setting/datasources/5/graphs":
			w.Write([]byte(`{"total":1,"items":[{"id":1,"name":"listed"}]}`))
		case "/setting/datasources/5/graphs/2":
			w.Write([]byte(`{"id":2,"name":"single"}`))
		}
	}))
	defer srv.Close()
	c := &client{baseURL: srv.URL, bearer: "t", http: srv.Client()}
	r := &graphResource{withClient: withClient{c: c}}
	ctx := context.Background()
	read := func(id, want string) {
		t.Helper()
		var a graphAPI
		if err := r.get(ctx, graph{graphCommon: graphCommon{DatasourceID: types.StringValue("5"), ID: types.StringValue(id)}}, &a); err != nil || a.Name != want {
			t.Fatalf("graph %s: %+v, %v", id, a, err)
		}
		if ids, err := r.dataPointIDs(ctx, "5"); err != nil || ids["x"] != 7 {
			t.Fatalf("ids %v, %v", ids, err)
		}
	}
	expect := func(list, single, ds int) {
		t.Helper()
		if gets["/setting/datasources/5/graphs"] != list || gets["/setting/datasources/5/graphs/2"] != single || gets["/setting/datasources/5"] != ds {
			t.Fatalf("GETs %v, want list %d, single %d, datasource %d", gets, list, single, ds)
		}
	}
	read("1", "listed")
	read("1", "listed")
	read("2", "single") // not in the list: read on its own
	expect(1, 1, 1)
	c.do(ctx, http.MethodPost, "/setting/datasources/5/graphs", map[string]any{}, nil)
	read("1", "listed")
	expect(2, 1, 1)
	c.do(ctx, http.MethodPatch, "/setting/datasources/5?reason=x", map[string]any{}, nil)
	read("1", "listed")
	expect(2, 1, 2)
}
