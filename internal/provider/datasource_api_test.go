package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func raw(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

var allSent = map[string]bool{"collectorAttribute": true, "autoDiscoveryConfig": true, "eriDiscoveryConfig": true, "dataPoints": true}

func TestLostFields(t *testing.T) {
	ok := raw(t, `{"collectorAttribute":{"name":"script"},"autoDiscoveryConfig":{"deleteInactiveInstance":true,"filters":[],"method":{"name":"ad_script"}},
		"dataPoints":[{"id":1,"dataSourceId":9,"name":"a","alertExpr":"> 1","originId":"o"}]}`)
	if lost := lostFields(ok, allSent); len(lost) != 0 {
		t.Errorf("unexpected %v", lost)
	}
	// unmodeled values are reported, empty ones ignored; unmasked unknown collector keys round-trip through
	// collector_attribute_extras, the masked password does not
	lossy := raw(t, `{"collectorAttribute":{"name":"jdbc","username":"u","password":"********","query":""},
		"autoDiscoveryConfig":{"method":{"name":"ad_paasjsonpath","instancePath":"$.results[*]"},
			"filters":[{"attribute":"a","operation":"Equal","value":"x","comment":""},{"attribute":"b","operation":"Equal","newKey":"y"}]},
		"eriDiscoveryConfig":{"name":"ad_script","groovyScript":"return 0","newEriField":"z"},
		"dataPoints":[{"name":"a","someNewField":"x"}]}`)
	want := []string{"collectorAttribute(jdbc).password",
		"autoDiscoveryConfig.method(ad_paasjsonpath).instancePath", "autoDiscoveryConfig.filters[1].newKey",
		"eriDiscoveryConfig(ad_script).newEriField", "dataPoints[a].someNewField"}
	if lost := lostFields(lossy, allSent); !reflect.DeepEqual(lost, want) {
		t.Errorf("got %v, want %v", lost, want)
	}
	// a PATCH that does not send those keys loses nothing
	if lost := lostFields(lossy, map[string]bool{"description": true}); len(lost) != 0 {
		t.Errorf("unexpected %v", lost)
	}
	if lost := lostFields(lossy, map[string]bool{"dataPoints": true}); !reflect.DeepEqual(lost, []string{"dataPoints[a].someNewField"}) {
		t.Errorf("got %v", lost)
	}
	if refusal("7", ok, allSent) != nil || refusal("7", lossy, allSent) == nil {
		t.Error("refusal must follow lostFields")
	}
}

func TestLostFieldsStatusDisplayNames(t *testing.T) {
	m := raw(t, `{"dataPoints":[{"name":"a","userParam1":"m",
		"statusDisplayNames":[{"id":1,"datapointId":2,"statusDisplayName":"up","operator":"EQ","metricValue":"1"},
		                      {"id":3,"datapointId":2,"statusDisplayName":"down","operator":"EQ","metricValue":"0","color":"red"}]}]}`)
	if lost := lostFields(m, allSent); !reflect.DeepEqual(lost, []string{"dataPoints[a].statusDisplayNames[1].color"}) {
		t.Errorf("got %v", lost)
	}
}

func TestKeepDataPointIDsMatchesByName(t *testing.T) {
	current := raw(t, `{"dataPoints":[{"id":10,"name":"a","originId":"oa"},{"id":11,"name":"b"}]}`)
	dps := []dataPoint{{Name: "new"}, {Name: "b"}, {Name: "a"}} // reordered, one added in front
	keepDataPointIDs(dps, current)
	if got := []int64{dps[0].ID, dps[1].ID, dps[2].ID}; !reflect.DeepEqual(got, []int64{0, 11, 10}) || dps[2].OriginID != "oa" {
		t.Errorf("ids %v origin %q", got, dps[2].OriginID)
	}
	// ids go out with the datapoint, the new one without
	b, _ := json.Marshal(dps)
	var sent []map[string]any
	json.Unmarshal(b, &sent)
	if _, ok := sent[0]["id"]; ok || sent[1]["id"] != float64(11) || sent[2]["originId"] != "oa" {
		t.Errorf("sent %v", sent)
	}
}

func TestOrderDataPointsLike(t *testing.T) {
	names := func(dps []dataPoint) (out []string) {
		for _, dp := range dps {
			out = append(out, dp.Name)
		}
		return out
	}
	got := orderDataPointsLike([]dataPoint{{Name: "a"}, {Name: "x"}, {Name: "c"}, {Name: "y"}}, []dataPoint{{Name: "c"}, {Name: "a"}})
	if !slices.Equal(names(got), []string{"c", "a", "x", "y"}) {
		t.Errorf("got %v", names(got))
	}
}

func TestEquivalence(t *testing.T) {
	if !sameScript("a\nb\n", "a\nb") || sameScript("a\nb", "a\nc") {
		t.Error("sameScript")
	}
	if !sameTags("b,a, c", "a,b,c") || sameTags("a,b", "a,c") {
		t.Error("sameTags")
	}
	if v := keep(types.StringValue("a\n"), "a", sameScript); v.ValueString() != "a\n" {
		t.Error("keep must keep the equivalent prior value")
	}
	if v := keep(types.StringNull(), "a", sameScript); v.ValueString() != "a" {
		t.Error("keep without prior")
	}
}

// Every collector and Active Discovery method type survives API -> state -> API unchanged.
func TestDatasourceRoundTrip(t *testing.T) {
	collectors := []string{
		`{"name":"openmetrics","url":"http://##HOSTNAME##:9100/metrics","headers":"Accept: text/plain","connectTimeout":2000,"readTimeout":10000,"followRedirect":true}`,
		`{"name":"webpage","ip":"dns","port":"443","request":"GET / HTTP/1.1\n","useSSL":true,"connectTimeout":30,"readTimeout":30,"followRedirect":true}`,
		`{"name":"batchscript","groovyScript":"println 1","scriptType":"embed","windowsScript":"w","linuxScript":"l","windowsCmdline":"wc","linuxCmdline":"lc","manualConnections":"m","properties":"p"}`,
		`{"name":"snmp","ip":"dns"}`,
		`{"name":"jmx","ip":"dns","queryUrl":"service:jmx"}`,
		`{"name":"ping","ip":"dns","sendPkts":5}`,
		`{"name":"wmi","namespace":"CIMv2","type":"Property","queryClass":"Win32_OS","queryIndex":"Name","queryValue":"x","targetPath":"t","methodName":"m","methodInputs":"i"}`,
		`{"name":"awscloudwatch","period":300}`,
		`{"name":"jdbc","url":"jdbc:x","username":"u","nested":{"a":1}}`,
	}
	methods := []string{
		`{"name":"ad_openmetrics","url":"http://x","headers":"h","connectTimeout":2000,"readTimeout":10000,"followRedirect":true,"metricName":"m","instanceLabel":"i","instancePropertyTags":"t","groupLabel":"g"}`,
		`{"name":"ad_script","groovyScript":"return 0\n","type":"embeded","linuxCmdline":"lc","linuxScript":"l","winCmdline":"wc","winScript":"w"}`,
		`{"name":"ad_snmp","OID":".1.3","descriptionOID":".1.4","lookupOID":".1.5","discoveryType":"lookup","enableSNMPILP":true,"ILP":[{"OID":".1.6","name":"x","method":"value"}]}`,
		`{"name":"ad_wmi","wmiClass":"Win32_X","property":"Name","namespace":"CIMv2","enableWmiClassILP":true,"enableLinkedClassILP":true,"ILP":[{"name":"a"}]}`,
		`{"name":"ad_jmx","url":"u","path":"p","ports":"9999"}`,
		`{"name":"ad_port","ports":"22,80","timeout":3}`,
		`{"name":"ad_http","uri":"/","regex":"ok","ports":"80","useSSL":true,"caseSensitive":true,"followRedirect":true}`,
		`{"name":"ad_jdbc","url":"u","ports":"1521","sid":"s","query":"q","type":"t","separator":","}`,
		`{"name":"ad_pdh","category":"c","objRegex":"r"}`,
		`{"name":"ad_xen","entity":"vm"}`,
		`{"name":"ad_cloudwatch","namespace":"AWS/EC2","metricName":"m","nodeDimension":"n","clusterDimension":"c","clusterDimensionValue":"v","period":"300"}`,
	}
	dp := `{"name":"a","alertBody":"b","userParam1":"u1","userParam2":"u2","userParam3":"u3","warnAdAdvSetting":"w","errorAdAdvSetting":"e",
		"criticalAdAdvSetting":"c","enableAnomalyAlertSuppression":"1,2","adAdvSettingEnabled":true,
		"statusDisplayNames":[{"statusDisplayName":"up","operator":"EQ","metricValue":"1"}],"alertClearTransitionInterval":3,
		"alertExpr":"> 1","alertExprNote":"n","alertForNoData":2,"alertSubject":"s","alertTransitionInterval":4,"dataType":7,
		"description":"d","maxDigits":4,"maxValue":"100","minValue":"0","postProcessorMethod":"namevalue","postProcessorParam":"p",
		"rawDataFieldName":"r","type":2}`
	ad := `{"deleteInactiveInstance":true,"disableInstance":true,"filters":[{"attribute":"a","comment":"c","operation":"Equal","value":"v"}],
		"instanceAutoGroupMethod":"none","instanceAutoGroupMethodParams":"p","persistentInstance":true,"scheduleInterval":15,"showDeletedInstanceDays":30,"method":%s}`
	for i := range max(len(collectors), len(methods)) {
		testRoundTrip(t, collectors[i%len(collectors)], fmt.Sprintf(ad, methods[i%len(methods)]), dp)
	}
}

func testRoundTrip(t *testing.T, collector, ad, dp string) {
	t.Helper()
	ctx := context.Background()
	in := `{"id":5,"name":"ds","displayName":"DS","description":"d","appliesTo":"true()","group":"g","tags":"a,b","technology":"t",
		"collectInterval":60,"collectMethod":"script","enableAutoDiscovery":true,"enableEriDiscovery":false,"eriDiscoveryInterval":-1,
		"hasMultiInstances":true,"useWildValueAsUUID":true,"accessGroupIds":[1],"collectorAttribute":` + collector + `,
		"dataPoints":[` + dp + `],"autoDiscoveryConfig":` + ad + `}`
	var a datasourceAPI
	if err := json.Unmarshal([]byte(in), &a); err != nil {
		t.Fatalf("%s: %v", collector, err)
	}
	var m dsModel
	if d := m.fromAPI(ctx, &a); d.HasError() {
		t.Fatalf("%v", d)
	}
	got, _ := json.Marshal(m.body(ctx))
	var gotMap, wantMap map[string]any
	json.Unmarshal(got, &gotMap)
	json.Unmarshal([]byte(in), &wantMap)
	delete(wantMap, "id")
	if !reflect.DeepEqual(gotMap, wantMap) {
		g, _ := json.MarshalIndent(gotMap, "", " ")
		w, _ := json.MarshalIndent(wantMap, "", " ")
		t.Errorf("round trip:\ngot  %s\nwant %s", g, w)
	}
}

// An update sends only the keys whose value changed.
func TestChangedKeys(t *testing.T) {
	ctx := context.Background()
	state := dsModel{Name: types.StringValue("x"), Description: types.StringValue("d"), CollectInterval: types.Int64Value(60),
		AccessGroupIDs:     types.ListUnknown(types.Int64Type),
		CollectorAttribute: []collectorAttribute{{Name: "script"}}, CollectorScript: []collectorScript{{GroovyScript: "a"}},
		DataPoints: []dataPoint{{Name: "a", AlertExpr: "> 1"}}}
	plan := state
	plan.DataPoints = []dataPoint{{Name: "a", AlertExpr: "> 2"}}
	if got := sortedKeys(changedKeys(plan.body(ctx), state.body(ctx))); !slices.Equal(got, []string{"dataPoints"}) {
		t.Errorf("got %v", got)
	}
	plan = state
	plan.CollectorScript = []collectorScript{{GroovyScript: "b"}}
	if got := sortedKeys(changedKeys(plan.body(ctx), state.body(ctx))); !slices.Equal(got, []string{"collectorAttribute"}) {
		t.Errorf("got %v", got)
	}
	if got := changedKeys(state.body(ctx), state.body(ctx)); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

// The unmodeled collector keys go back with the collector attribute, except after a change of collector.
func TestCollectorExtras(t *testing.T) {
	ca, cs, extras, err := splitCollectorAttribute(raw(t, `{"name":"jdbc","url":"u","username":"x","groovyScript":"s"}`))
	if err != nil || ca.URL != "u" || cs == nil || cs.GroovyScript != "s" || extras != `{"username":"x"}` {
		t.Fatalf("%v %v %q %v", ca, cs, extras, err)
	}
	if got := mergeCollectorAttribute(&ca, cs, extras); !reflect.DeepEqual(got, raw(t, `{"name":"jdbc","url":"u","username":"x","groovyScript":"s"}`)) {
		t.Errorf("got %v", got)
	}
	m := dsModel{CollectorAttribute: []collectorAttribute{{Name: "script"}}, CollectorAttributeExtras: types.StringUnknown(),
		AccessGroupIDs: types.ListNull(types.Int64Type)}
	if got := m.body(context.Background())["collectorAttribute"]; !reflect.DeepEqual(got, map[string]any{"name": "script"}) {
		t.Errorf("got %v", got)
	}
}
