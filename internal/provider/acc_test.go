package provider

// Acceptance tests. They change a real portal, so besides TF_ACC=1 they need LM_ACC_COMPANY (use a sandbox) and
// LM_BEARER_TOKEN or LM_API_ID/LM_API_KEY. Every module they create is named ZZ_tf_acc_* with applies_to false(), so it
// never lands on a device, and is deleted at the end.
//
//	TF_ACC=1 LM_ACC_COMPANY=<sandbox> LM_BEARER_TOKEN=... go test ./internal/provider -run TestAcc -v

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var accProviders = map[string]func() (tfprotov6.ProviderServer, error){
	"logicmonitor": providerserver.NewProtocol6WithError(New("acc")()),
}

func accClient() *client {
	return newClient(os.Getenv("LM_ACC_COMPANY"), "logicmonitor.com", os.Getenv("LM_BEARER_TOKEN"), os.Getenv("LM_API_ID"), os.Getenv("LM_API_KEY"), "acc")
}

func accPreCheck(t *testing.T) {
	if os.Getenv("LM_ACC_COMPANY") == "" {
		t.Skip("set LM_ACC_COMPANY to a sandbox portal to run acceptance tests")
	}
}

func accGet(path string) (map[string]any, error) {
	var out map[string]any
	return out, accClient().do(context.Background(), http.MethodGet, path, nil, &out)
}

func accModule(s *terraform.State, res string) (map[string]any, error) {
	rs, ok := s.RootModule().Resources[res]
	if !ok {
		return nil, fmt.Errorf("%s not in state", res)
	}
	return accGet("/setting/datasources/" + rs.Primary.ID)
}

func accDataPointIDs(ds map[string]any) map[string]float64 {
	ids := map[string]float64{}
	for _, v := range ds["dataPoints"].([]any) {
		dp := v.(map[string]any)
		ids[dp["name"].(string)] = dp["id"].(float64)
	}
	return ids
}

func apiField(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		mm, _ := v.(map[string]any)
		v = mm[p]
	}
	return v
}

// checkFields compares API values (dotted paths into the module) with the expected ones.
func checkFields(res string, want map[string]any) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := accModule(s, res)
		if err != nil {
			return err
		}
		for path, w := range want {
			if got := apiField(ds, strings.Split(path, ".")...); fmt.Sprint(got) != fmt.Sprint(w) {
				return fmt.Errorf("%s: API has %v, want %v", path, got, w)
			}
		}
		return nil
	}
}

// recordIDs stores the module's datapoint ids; keptIDs checks that every recorded datapoint still has its id.
func recordIDs(res string, into map[string]float64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := accModule(s, res)
		if err != nil {
			return err
		}
		for k, v := range accDataPointIDs(ds) {
			into[k] = v
		}
		return nil
	}
}

func keptIDs(res string, before map[string]float64, added ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := accModule(s, res)
		if err != nil {
			return err
		}
		now := accDataPointIDs(ds)
		for name, id := range before {
			if now[name] != id {
				return fmt.Errorf("datapoint %s: id %v became %v (history lost)", name, id, now[name])
			}
		}
		for _, name := range added {
			if now[name] == 0 {
				return fmt.Errorf("datapoint %s was not added", name)
			}
		}
		return nil
	}
}

// graphRefsOwnIDs checks that every datapoint of the graph points at this module's datapoint of the same name.
func graphRefsOwnIDs(dsRes, graphRes, kind string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := accModule(s, dsRes)
		if err != nil {
			return err
		}
		ids := accDataPointIDs(ds)
		g, err := accGet(fmt.Sprintf("/setting/datasources/%s/%s/%s", s.RootModule().Resources[dsRes].Primary.ID, kind,
			s.RootModule().Resources[graphRes].Primary.ID))
		if err != nil {
			return err
		}
		for _, v := range g["dataPoints"].([]any) {
			dp := v.(map[string]any)
			name, _ := dp["name"].(string)
			if kind == "ographs" {
				name, _ = dp["dataPointName"].(string)
			}
			if dp["dataPointId"] != ids[name] {
				return fmt.Errorf("graph datapoint %s points at %v, module datapoint has id %v", name, dp["dataPointId"], ids[name])
			}
		}
		return nil
	}
}

func accCheckDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "logicmonitor_datasource" {
			continue
		}
		if _, err := accGet("/setting/datasources/" + rs.Primary.ID); !isNotFound(err) {
			return fmt.Errorf("datasource %s still exists (%v)", rs.Primary.ID, err)
		}
	}
	return nil
}

func graphImportID(res string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs := s.RootModule().Resources[res]
		return rs.Primary.Attributes["datasource_id"] + "/" + rs.Primary.ID, nil
	}
}

func accCase(t *testing.T, steps ...resource.TestStep) resource.TestCase {
	return resource.TestCase{
		PreCheck:                 func() { accPreCheck(t) },
		ProtoV6ProviderFactories: accProviders,
		CheckDestroy:             accCheckDestroyed,
		Steps:                    steps,
	}
}

func accProviderBlock() string {
	return fmt.Sprintf("provider \"logicmonitor\" {\n  company = %q\n}\n", os.Getenv("LM_ACC_COMPANY"))
}

const omURL = "http://##system.hostname##:9100/metrics"

// accOpenMetricsConfig is a small OpenMetrics module with Active Discovery, OpenMetrics datapoints, an expression
// datapoint with a threshold, a graph and an overview graph. Only the fields that are set are written.
func accOpenMetricsConfig(name, threshold, userColor string, extraDataPoint bool) string {
	extra := ""
	if extraDataPoint {
		extra = accOMDataPoint("systemSeconds", "system")
	}
	return accProviderBlock() + fmt.Sprintf(`
resource "logicmonitor_datasource" "om" {
  name                   = %[1]q
  display_name           = "ZZ tf acc OpenMetrics"
  description            = "terraform provider acceptance test; safe to delete"
  applies_to             = "false()"
  collect_method         = "openmetrics"
  collect_interval       = 60
  has_multi_instances    = true
  enable_auto_discovery  = true
  eri_discovery_interval = -1
  tags                   = "tfacc,openmetrics"
  collector_attribute = [{
    name            = "openmetrics"
    url             = %[2]q
    connect_timeout = 2000
    read_timeout    = 10000
  }]
  auto_discovery_config {
    schedule_interval          = 60
    instance_auto_group_method = "none"
    method {
      name                   = "ad_openmetrics"
      url                    = %[2]q
      connect_timeout        = 2000
      read_timeout           = 10000
      metric_name            = "node_cpu_seconds_total.*"
      instance_label         = "cpu"
      instance_property_tags = "cpu"
      group_label            = "None"
    }
  }
  data_points = [
    %[3]s,
    %[4]s,
    {
      name                  = "busyPercent"
      type                  = 2
      data_type             = 7
      max_digits            = 4
      alert_for_no_data     = 1
      post_processor_method = "expression"
      post_processor_param  = "100*userSeconds/(userSeconds+idleSeconds)"
      alert_expr            = %[5]q
      status_display_names  = [{ status_display_name = "idle", operator = "EQ", metric_value = "0" }]
    },
    %[6]s
  ]
}

resource "logicmonitor_datasource_graph" "time" {
  datasource_id  = logicmonitor_datasource.om.id
  name           = "CPU Time"
  title          = "CPU Time"
  vertical_label = "seconds"
  data_points {
    name = "idleSeconds"
  }
  data_points {
    name = "userSeconds"
  }
  lines {
    data_point_name = "idleSeconds"
    color_name      = "gray"
  }
  lines {
    data_point_name = "userSeconds"
    color_name      = %[7]q
  }
}

resource "logicmonitor_datasource_overview_graph" "busy" {
  datasource_id  = logicmonitor_datasource.om.id
  name           = "CPU Busy"
  title          = "CPU Busy"
  vertical_label = "%%"
  data_points {
    name             = "busyPercent"
    aggregate_method = "sum"
  }
  lines {
    data_point_name = "busyPercent"
    legend          = "##INSTANCE##"
  }
}
`, name, omURL, accOMDataPoint("idleSeconds", "idle"), accOMDataPoint("userSeconds", "user"), threshold, extra, userColor)
}

func accOMDataPoint(name, mode string) string {
	return fmt.Sprintf(`{
      name                  = %q
      type                  = 3
      data_type             = 7
      max_digits            = 4
      alert_for_no_data     = 1
      post_processor_method = "regex"
      raw_data_field_name   = "body"
      user_param1           = "node_cpu_seconds_total"
      user_param2           = "cpu=\"\\Q##auto.cpu##\\E\",mode=\"\\Q%s\\E\""
      user_param3           = "none"
    }`, name, mode)
}

// Create, import round trip, then update in place: a threshold change and a new datapoint keep every existing
// datapoint id, the collector and discovery settings, and the graphs' datapoint references.
func TestAccDatasource_OpenMetrics(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_om_%d", time.Now().Unix())
	ids := map[string]float64{}
	resource.Test(t, accCase(t,
		resource.TestStep{
			Config: accOpenMetricsConfig(name, ">= 90", "green", false),
			Check: resource.ComposeTestCheckFunc(
				checkFields("logicmonitor_datasource.om", map[string]any{
					"collectorAttribute.name":                   "openmetrics",
					"collectorAttribute.url":                    omURL,
					"autoDiscoveryConfig.method.name":           "ad_openmetrics",
					"autoDiscoveryConfig.method.metricName":     "node_cpu_seconds_total.*",
					"autoDiscoveryConfig.method.instanceLabel":  "cpu",
					"autoDiscoveryConfig.method.connectTimeout": 2000,
					"appliesTo": "false()",
				}),
				recordIDs("logicmonitor_datasource.om", ids),
				graphRefsOwnIDs("logicmonitor_datasource.om", "logicmonitor_datasource_graph.time", "graphs"),
				graphRefsOwnIDs("logicmonitor_datasource.om", "logicmonitor_datasource_overview_graph.busy", "ographs"),
			),
		},
		resource.TestStep{ResourceName: "logicmonitor_datasource.om", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"checksum"}}, // computed by LogicMonitor some time after the create
		resource.TestStep{ResourceName: "logicmonitor_datasource_graph.time", ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: graphImportID("logicmonitor_datasource_graph.time")},
		resource.TestStep{ResourceName: "logicmonitor_datasource_overview_graph.busy", ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: graphImportID("logicmonitor_datasource_overview_graph.busy")},
		resource.TestStep{
			Config: accOpenMetricsConfig(name, ">= 95", "red", true),
			Check: resource.ComposeTestCheckFunc(
				keptIDs("logicmonitor_datasource.om", ids, "systemSeconds"),
				checkFields("logicmonitor_datasource.om", map[string]any{
					"collectorAttribute.url":                omURL,
					"autoDiscoveryConfig.method.metricName": "node_cpu_seconds_total.*",
				}),
				resource.TestCheckResourceAttr("logicmonitor_datasource.om", "data_points.2.alert_expr", ">= 95"),
				graphRefsOwnIDs("logicmonitor_datasource.om", "logicmonitor_datasource_graph.time", "graphs"),
			),
		},
	))
}

func accScriptConfig(name, description, script string) string {
	return accProviderBlock() + fmt.Sprintf(`
resource "logicmonitor_datasource" "script" {
  name                   = %q
  display_name           = "ZZ tf acc script"
  description            = %q
  applies_to             = "false()"
  collect_method         = "batchscript"
  collect_interval       = 300
  has_multi_instances    = true
  enable_auto_discovery  = true
  use_wild_value_as_uuid = true
  eri_discovery_interval = -1
  collector_attribute    = [{ name = "batchscript" }]
  collector_script {
    script_type   = "embed"
    groovy_script = %q
  }
  auto_discovery_config {
    schedule_interval          = 60
    instance_auto_group_method = "none"
    method {
      name          = "ad_script"
      type          = "embeded"
      groovy_script = "println \"a##a\"\nreturn 0\n"
    }
  }
  data_points = [{
    name                  = "value"
    type                  = 2
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "namevalue"
    post_processor_param  = "##WILDVALUE##.value"
  }]
}
`, name, description, script)
}

// Scripts round-trip: LogicMonitor strips the trailing newline of the collector script (not of the AD script), the
// plan stays empty, and a script change keeps the datapoint ids.
func TestAccDatasource_Script(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_script_%d", time.Now().Unix())
	ids := map[string]float64{}
	script := "println \"a.value=1\"\nreturn 0\n"
	resource.Test(t, accCase(t,
		resource.TestStep{
			Config: accScriptConfig(name, "first", script),
			Check: resource.ComposeTestCheckFunc(checkFields("logicmonitor_datasource.script", map[string]any{
				"collectorAttribute.groovyScript":         strings.TrimSuffix(script, "\n"),
				"autoDiscoveryConfig.method.groovyScript": "println \"a##a\"\nreturn 0\n",
				"useWildValueAsUUID":                      true,
			}), recordIDs("logicmonitor_datasource.script", ids)),
		},
		resource.TestStep{ResourceName: "logicmonitor_datasource.script", ImportState: true, ImportStateVerify: true,
			ImportStateVerifyIgnore: []string{"collector_script.0.groovy_script"}}, // imported as LogicMonitor stores it
		resource.TestStep{
			Config: accScriptConfig(name, "second", "println \"a.value=2\"\nreturn 0\n"),
			Check: resource.ComposeTestCheckFunc(checkFields("logicmonitor_datasource.script", map[string]any{
				"collectorAttribute.groovyScript": "println \"a.value=2\"\nreturn 0",
				"description":                     "second",
			}), keptIDs("logicmonitor_datasource.script", ids)),
		},
	))
}

func accSNMPConfig(name, ilpName string) string {
	return accProviderBlock() + fmt.Sprintf(`
resource "logicmonitor_datasource" "snmp" {
  name                   = %q
  display_name           = "ZZ tf acc SNMP"
  applies_to             = "false()"
  collect_method         = "snmp"
  collect_interval       = 120
  has_multi_instances    = true
  enable_auto_discovery  = true
  eri_discovery_interval = -1
  collector_attribute    = [{ name = "snmp", ip = "dns" }] # LogicMonitor stores ##HOSTNAME## as dns
  auto_discovery_config {
    schedule_interval          = 1440
    instance_auto_group_method = "none"
    method {
      name            = "ad_snmp"
      oid             = ".1.3.6.1.2.1.2.2.1.2"
      description_oid = ".1.3.6.1.2.1.31.1.1.1.18"
      discovery_type  = "value"
      enable_snmp_ilp = true
      ilp             = [{ OID = ".1.3.6.1.2.1.2.2.1.3", name = %q, method = "get" }]
    }
  }
  data_points = [{
    name                  = "inOctets"
    type                  = 1
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "none"
    user_param1           = ".1.3.6.1.2.1.2.2.1.10.##WILDVALUE##"
  }]
}
`, name, ilpName)
}

// SNMP with ad_snmp discovery and instance level properties: create, import, update keeps everything.
func TestAccDatasource_SNMPDiscovery(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_snmp_%d", time.Now().Unix())
	ids := map[string]float64{}
	resource.Test(t, accCase(t,
		resource.TestStep{
			Config: accSNMPConfig(name, "auto.ifType"),
			Check: resource.ComposeTestCheckFunc(
				checkFields("logicmonitor_datasource.snmp", map[string]any{
					"collectorAttribute.ip":                     "dns",
					"autoDiscoveryConfig.method.OID":            ".1.3.6.1.2.1.2.2.1.2",
					"autoDiscoveryConfig.method.discoveryType":  "value",
					"autoDiscoveryConfig.method.enableSNMPILP":  true,
					"autoDiscoveryConfig.method.descriptionOID": ".1.3.6.1.2.1.31.1.1.1.18",
				}),
				recordIDs("logicmonitor_datasource.snmp", ids),
			),
		},
		resource.TestStep{ResourceName: "logicmonitor_datasource.snmp", ImportState: true, ImportStateVerify: true},
		resource.TestStep{
			Config: accSNMPConfig(name, "auto.ifTypeRenamed"),
			Check: resource.ComposeTestCheckFunc(
				keptIDs("logicmonitor_datasource.snmp", ids),
				resource.TestCheckResourceAttr("logicmonitor_datasource.snmp", "auto_discovery_config.0.method.0.ilp.0.name", "auto.ifTypeRenamed"),
			),
		},
	))
}

// jdbc: the API masks the password. An update that does not send the collector attribute keeps it; one that would
// send it back masked is refused at plan time, and nothing changes.
func TestAccDatasource_RefusesLossyUpdate(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_jdbc_%d", time.Now().Unix())
	var id string
	config := func(description, url string) string {
		return accProviderBlock() + fmt.Sprintf(`
resource "logicmonitor_datasource" "jdbc" {
  name                   = %q
  display_name           = "ZZ tf acc jdbc"
  description            = %q
  applies_to             = "false()"
  collect_method         = "jdbc"
  collect_interval       = 300
  eri_discovery_interval = -1
  collector_attribute    = [{ name = "jdbc", url = %q }]
  data_points = [{
    name                  = "value"
    type                  = 2
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "none"
  }]
}
`, name, description, url)
	}
	url := "jdbc:mysql://##HOSTNAME##:3306/test"
	secretsKept := func(*terraform.State) error {
		ds, err := accGet("/setting/datasources/" + id)
		if err != nil {
			return err
		}
		if u := apiField(ds, "collectorAttribute", "username"); u != "monitor" {
			return fmt.Errorf("username is %v", u)
		}
		return nil
	}
	resource.Test(t, accCase(t,
		resource.TestStep{
			Config: config("first", url),
			Check: func(s *terraform.State) error {
				// give the module values the provider does not model, outside Terraform
				id = s.RootModule().Resources["logicmonitor_datasource.jdbc"].Primary.ID
				return accClient().do(context.Background(), http.MethodPatch, "/setting/datasources/"+id, map[string]any{
					"collectorAttribute": map[string]any{"name": "jdbc", "url": url, "username": "monitor", "password": "s3cret", "query": "select 1"}}, nil)
			},
		},
		resource.TestStep{Config: config("second", url), Check: secretsKept},
		resource.TestStep{
			Config:      config("second", url+"?x=1"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)refusing to update datasource \d+: .*collectorAttribute\(jdbc\)\.password`),
		},
		resource.TestStep{Config: config("second", url), Check: secretsKept},
	))
}
