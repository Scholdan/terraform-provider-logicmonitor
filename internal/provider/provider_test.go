package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Requirement: an omitted optional attribute plans no change. Every Optional attribute is therefore Computed, with a
// Default (empty value) or a plan modifier keeping the state value. Set block elements get theirs in ModifyPlan.
func TestSchemas(t *testing.T) {
	ctx := context.Background()
	for _, r := range resources() {
		s := schemaOf(r)
		if d := s.ValidateImplementation(ctx); d.HasError() {
			t.Errorf("%T: %v", r, d)
		}
		var walk func(prefix string, attrs map[string]schema.Attribute, blocks map[string]schema.Block, inSet bool)
		walk = func(prefix string, attrs map[string]schema.Attribute, blocks map[string]schema.Block, inSet bool) {
			for name, a := range attrs {
				if !a.IsOptional() {
					continue
				}
				if !a.IsComputed() {
					t.Errorf("%s%s: Optional but not Computed", prefix, name)
				}
				has := false
				switch x := a.(type) {
				case schema.StringAttribute:
					has = x.Default != nil || len(x.PlanModifiers) > 0
				case schema.Int64Attribute:
					has = x.Default != nil || len(x.PlanModifiers) > 0
				case schema.BoolAttribute:
					has = x.Default != nil || len(x.PlanModifiers) > 0
				case schema.ListAttribute:
					has = x.Default != nil || len(x.PlanModifiers) > 0
				case schema.ListNestedAttribute:
					has = x.Default != nil
					walk(prefix+name+".", x.NestedObject.Attributes, nil, false)
				}
				if !has && !inSet {
					t.Errorf("%s%s: Optional without Default or plan modifier", prefix, name)
				}
			}
			for name, b := range blocks {
				switch x := b.(type) {
				case schema.ListNestedBlock:
					walk(prefix+name+".", x.NestedObject.Attributes, x.NestedObject.Blocks, false)
				case schema.SetNestedBlock:
					walk(prefix+name+".", x.NestedObject.Attributes, x.NestedObject.Blocks, true)
				}
			}
		}
		walk(typeName(r)+".", s.Attributes, s.Blocks, false)
	}
}

func TestClientAuth(t *testing.T) {
	var got *http.Request
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, body = r, must(io.ReadAll(r.Body))
		w.Write([]byte(`{"id":7}`))
	}))
	defer srv.Close()
	newTestClient := func(bearer, id, key string) *client {
		c := newClient("x", "y", bearer, id, key, "1.2.3")
		c.baseURL = srv.URL + "/santaba/rest"
		c.http.Transport.(*retryTransport).next = srv.Client().Transport
		return c
	}
	ctx := context.Background()

	c := newTestClient("", "myid", "mykey")
	var out struct{ ID int }
	if err := c.do(ctx, http.MethodPut, "/setting/datasources/1/graphs/7?x=1", map[string]any{"a": "<b>"}, &out); err != nil || out.ID != 7 {
		t.Fatalf("%v %v", err, out)
	}
	// the server side of LMv1: method + epoch + body + path without /santaba/rest and query
	auth := got.Header.Get("Authorization")
	parts := strings.Split(strings.TrimPrefix(auth, "LMv1 "), ":")
	if len(parts) != 3 || parts[0] != "myid" {
		t.Fatalf("Authorization %q", auth)
	}
	h := hmac.New(sha256.New, []byte("mykey"))
	h.Write([]byte("PUT" + parts[2] + string(body) + "/setting/datasources/1/graphs/7"))
	if want := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(h.Sum(nil)))); parts[1] != want {
		t.Errorf("signature %s, want %s", parts[1], want)
	}
	if string(body) != "{\"a\":\"<b>\"}\n" || got.Header.Get("X-Version") != "3" || got.Header.Get("User-Agent") != "logicmonitor-terraform-provider/v1.2.3" {
		t.Errorf("body %q headers %v", body, got.Header)
	}

	c = newTestClient("tok123", "myid", "mykey") // bearer wins
	c.do(ctx, http.MethodGet, "/setting/datasources/1", nil, nil)
	if got.Header.Get("Authorization") != "Bearer tok123" || len(body) != 0 {
		t.Errorf("Authorization %q body %q", got.Header.Get("Authorization"), body)
	}
}

func TestClientRetriesTooManyRequestsAndLogsNoSecrets(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodies = append(bodies, string(must(io.ReadAll(r.Body))))
		if len(bodies) < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(io.Discard)
	c := newClient("x", "y", "secret-token", "", "", "1")
	c.baseURL = srv.URL
	err := c.do(context.Background(), http.MethodPatch, "/p", map[string]any{"a": 1}, nil)
	if !isNotFound(err) || len(bodies) != 3 || bodies[2] != bodies[0] || bodies[0] == "" {
		t.Errorf("err %v bodies %q", err, bodies)
	}
	if !strings.Contains(logs.String(), "PATCH") || !strings.Contains(logs.String(), `{"a":1}`) || strings.Contains(logs.String(), "secret-token") {
		t.Errorf("logs %s", logs.String())
	}
	if d := (&retryTransport{baseDelay: time.Second, maxDelay: 60 * time.Second}).backoff(10, ""); d > 60*time.Second {
		t.Errorf("backoff %s", d)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestGraphMapping(t *testing.T) {
	ids := map[string]float64{"new_users": 11, "cpu": 12}
	r := &graphResource{overview: true}
	g := graph{graphCommon: graphCommon{Name: types.StringValue("g"), MinValue: types.StringValue("0"), MaxValue: types.StringValue("NaN"),
		Width: types.Int64Value(0)}, DataPoints: []ographDataPoint{
		{graphDataPoint: graphDataPoint{Name: "new_users_combined", DataPointName: "new_users", ConsolidateFunc: 1}, AggregateMethod: "sum"}}}
	b, err := r.body(g, ids)
	if err != nil {
		t.Fatal(err)
	}
	dp := b["dataPoints"].([]map[string]any)[0]
	if dp["dataPointId"] != float64(11) || dp["dataPointName"] != "new_users_combined" || b["minValue"] != float64(0) || b["maxValue"] != "NaN" {
		t.Errorf("body %v", b)
	}
	if _, ok := b["width"]; ok {
		t.Error("zero width must not be sent")
	}
	g.DataPoints[0].DataPointName = "missing"
	if _, err := r.body(g, ids); err == nil {
		t.Error("unknown datapoint must fail")
	}

	var a graphAPI
	a.MinValue, a.MaxValue = float64(0.5), "NaN"
	a.DataPoints = append(a.DataPoints, struct {
		DataPointID     float64 `json:"dataPointId"`
		Name            string  `json:"name"`
		DataPointName   string  `json:"dataPointName"`
		ConsolidateFunc int64   `json:"consolidateFunc"`
		AggregateMethod string  `json:"aggregateMethod"`
	}{DataPointID: 11, Name: "x", DataPointName: "new_users_combined", ConsolidateFunc: 2})
	var read graph
	r.fromAPI(&read, a, ids)
	if read.DataPoints[0].Name != "new_users_combined" || read.DataPoints[0].DataPointName != "new_users" || read.MinValue.ValueString() != "0.5" {
		t.Errorf("overview read %+v", read)
	}
	(&graphResource{}).fromAPI(&read, a, ids) // instance graph: name is dp.name
	if read.DataPoints[0].Name != "x" || read.DataPoints[0].DataPointName != "new_users" {
		t.Errorf("graph read %+v", read.DataPoints[0])
	}
	a.DataPoints[0].Name = "new_users"
	(&graphResource{}).fromAPI(&read, a, ids)
	if read.DataPoints[0].DataPointName != "" {
		t.Error("data_point_name only when it differs")
	}
}

func TestElementDefaults(t *testing.T) {
	d := elementDefaults(reflect.TypeOf(graphLine{}))
	if d["type"].(types.Int64).ValueInt64() != 1 || d["color_name"].(types.String).ValueString() != "Auto" || d["legend"].(types.String).ValueString() != "" {
		t.Errorf("%v", d)
	}
}

// PropertySource interval 0 is sent; unchanged fields and unknown (LogicMonitor default) fields are not.
func TestFlatBody(t *testing.T) {
	ctx := context.Background()
	r := newPropertysource().(*flatResource)
	s := schemaOf(r)
	obj := func(vals map[string]any) tfsdk.Plan {
		p := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
		for k, v := range vals {
			if d := p.SetAttribute(ctx, path.Root(k), v); d.HasError() {
				t.Fatal(d)
			}
		}
		return p
	}
	plan := obj(map[string]any{"name": types.StringValue("p"), "interval": types.Int64Value(0), "data_type": types.Int64Unknown(),
		"access_group_ids": types.ListUnknown(types.Int64Type)})
	var diags diag.Diagnostics
	b := r.body(ctx, plan, nil, &diags)
	if b["interval"] != int64(0) || b["name"] != "p" {
		t.Errorf("create body %v", b)
	}
	if _, ok := b["dataType"]; ok {
		t.Error("unknown data_type must not be sent on create")
	}
	state := obj(map[string]any{"name": types.StringValue("p"), "interval": types.Int64Value(5)})
	b = r.body(ctx, plan, state, &diags)
	if len(b) != 1 || b["interval"] != int64(0) {
		t.Errorf("update body %v", b)
	}
	if diags.HasError() {
		t.Error(diags)
	}
}
