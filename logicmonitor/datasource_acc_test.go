package logicmonitor

// Acceptance tests for logicmonitor_datasource and its graphs. They change a real portal, so besides TF_ACC=1 they need
// LM_ACC_COMPANY: the portal to test against (use a sandbox), plus LM_BEARER_TOKEN or LM_API_ID/LM_API_KEY.
// Every module they create is named ZZ_tf_acc_* with applies_to false(), so it never lands on a device, and is deleted
// at the end.
//
//	TF_ACC=1 LM_ACC_COMPANY=<sandbox> LM_BEARER_TOKEN=... go test ./logicmonitor/ -run TestAcc -v

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"terraform-provider-logicmonitor/client"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

var testAccProvider = Provider()

var testAccProviders = map[string]func() (*schema.Provider, error){
	"logicmonitor": func() (*schema.Provider, error) { return testAccProvider, nil },
}

func testAccPreCheck(t *testing.T) {
	if os.Getenv("LM_ACC_COMPANY") == "" {
		t.Skip("set LM_ACC_COMPANY to a sandbox portal to run acceptance tests")
	}
}

func testAccGet(path string) (map[string]interface{}, error) {
	return testAccProvider.Meta().(*client.LogicMonitorRESTAPI).PolymorphicREST(context.Background(), http.MethodGet, path, nil)
}

// testAccModule reads the module behind a datasource resource from the API.
func testAccModule(s *terraform.State, res string) (map[string]interface{}, error) {
	rs, ok := s.RootModule().Resources[res]
	if !ok {
		return nil, fmt.Errorf("%s not in state", res)
	}
	return testAccGet("/setting/datasources/" + rs.Primary.ID)
}

func dataPointIDs(ds map[string]interface{}) map[string]float64 {
	ids := map[string]float64{}
	for _, v := range ds["dataPoints"].([]interface{}) {
		dp := v.(map[string]interface{})
		ids[dp["name"].(string)] = dp["id"].(float64)
	}
	return ids
}

func field(m map[string]interface{}, path ...string) interface{} {
	var v interface{} = m
	for _, p := range path {
		mm, _ := v.(map[string]interface{})
		v = mm[p]
	}
	return v
}

// checkFields compares API values (dotted paths into the module) with the expected ones.
func checkFields(res string, want map[string]interface{}) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := testAccModule(s, res)
		if err != nil {
			return err
		}
		for path, w := range want {
			if got := field(ds, strings.Split(path, ".")...); fmt.Sprint(got) != fmt.Sprint(w) {
				return fmt.Errorf("%s: API has %v, want %v", path, got, w)
			}
		}
		return nil
	}
}

// recordIDs stores the module's datapoint ids; keptIDs checks that every recorded datapoint still has its id.
func recordIDs(res string, into map[string]float64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := testAccModule(s, res)
		for k, v := range dataPointIDs(ds) {
			into[k] = v
		}
		return err
	}
}

func keptIDs(res string, before map[string]float64, added ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ds, err := testAccModule(s, res)
		if err != nil {
			return err
		}
		now := dataPointIDs(ds)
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
		ds, err := testAccModule(s, dsRes)
		if err != nil {
			return err
		}
		ids := dataPointIDs(ds)
		g, err := testAccGet(fmt.Sprintf("/setting/datasources/%s/%s/%s", s.RootModule().Resources[dsRes].Primary.ID, kind,
			s.RootModule().Resources[graphRes].Primary.ID))
		if err != nil {
			return err
		}
		for _, v := range g["dataPoints"].([]interface{}) {
			dp := v.(map[string]interface{})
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

func testAccCheckDatasourceDestroyed(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "logicmonitor_datasource" {
			continue
		}
		if _, err := testAccGet("/setting/datasources/" + rs.Primary.ID); err == nil {
			return fmt.Errorf("datasource %s still exists", rs.Primary.ID)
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

const omURL = "http://##system.hostname##:9100/metrics"

// testAccOpenMetricsConfig is a small native OpenMetrics module with Active Discovery, OpenMetrics datapoints (metric and
// label filter in user_param1/2), an expression datapoint with a threshold, a graph and an overview graph.
func testAccOpenMetricsConfig(name, threshold, userColor string, extraDataPoint bool) string {
	extra := ""
	if extraDataPoint {
		extra = testAccOMDataPoint("systemSeconds", "system")
	}
	return fmt.Sprintf(`
provider "logicmonitor" {
  company = %[1]q
}

resource "logicmonitor_datasource" "om" {
  name                   = %[2]q
  display_name           = "ZZ tf acc OpenMetrics"
  description            = "terraform provider acceptance test; safe to delete"
  applies_to             = "false()"
  collect_method         = "openmetrics"
  collect_interval       = 60
  has_multi_instances    = true
  enable_auto_discovery  = true
  eri_discovery_interval = -1
  tags                   = "tfacc,openmetrics"
  collector_attribute {
    name            = "openmetrics"
    url             = %[3]q
    connect_timeout = 2000
    read_timeout    = 10000
  }
  auto_discovery_config {
    schedule_interval          = 60
    instance_auto_group_method = "none"
    method {
      name                   = "ad_openmetrics"
      url                    = %[3]q
      connect_timeout        = 2000
      read_timeout           = 10000
      metric_name            = "node_cpu_seconds_total.*"
      instance_label         = "cpu"
      instance_property_tags = "cpu"
      group_label            = "None"
    }
  }
  %[4]s
  %[5]s
  data_points {
    name                  = "busyPercent"
    type                  = 2
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "expression"
    post_processor_param  = "100*userSeconds/(userSeconds+idleSeconds)"
    alert_expr            = %[6]q
    status_display_names {
      status_display_name = "idle"
      operator            = "EQ"
      metric_value        = "0"
    }
  }
  %[7]s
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
    color_name      = %[8]q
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
`, os.Getenv("LM_ACC_COMPANY"), name, omURL, testAccOMDataPoint("idleSeconds", "idle"), testAccOMDataPoint("userSeconds", "user"),
		threshold, extra, userColor)
}

func testAccOMDataPoint(name, mode string) string {
	return fmt.Sprintf(`data_points {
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

// Create from HCL (lossless), import round trip, then update in place: a threshold change and a new datapoint must keep
// every existing datapoint id, the OpenMetrics collector and discovery settings, and the graphs' datapoint references.
func TestAccDatasource_OpenMetrics(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_om_%d", time.Now().Unix())
	ids := map[string]float64{}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckDatasourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccOpenMetricsConfig(name, ">= 90", "green", false),
				Check: resource.ComposeTestCheckFunc(
					checkFields("logicmonitor_datasource.om", map[string]interface{}{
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
			{ResourceName: "logicmonitor_datasource.om", ImportState: true, ImportStateVerify: true},
			{ResourceName: "logicmonitor_datasource_graph.time", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: graphImportID("logicmonitor_datasource_graph.time")},
			{ResourceName: "logicmonitor_datasource_overview_graph.busy", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: graphImportID("logicmonitor_datasource_overview_graph.busy")},
			{
				Config: testAccOpenMetricsConfig(name, ">= 95", "red", true),
				Check: resource.ComposeTestCheckFunc(
					keptIDs("logicmonitor_datasource.om", ids, "systemSeconds"),
					checkFields("logicmonitor_datasource.om", map[string]interface{}{
						"collectorAttribute.url":                omURL,
						"autoDiscoveryConfig.method.metricName": "node_cpu_seconds_total.*",
					}),
					resource.TestCheckResourceAttr("logicmonitor_datasource.om", "data_points.2.alert_expr", ">= 95"),
					graphRefsOwnIDs("logicmonitor_datasource.om", "logicmonitor_datasource_graph.time", "graphs"),
				),
			},
		},
	})
}

func testAccScriptConfig(name, description string) string {
	return fmt.Sprintf(`
provider "logicmonitor" {
  company = %q
}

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
  collector_attribute {
    name = "batchscript"
  }
  collector_script {
    script_type   = "embed"
    groovy_script = "println \"a.value=1\"\nreturn 0\n"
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
  data_points {
    name                  = "value"
    type                  = 2
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "namevalue"
    post_processor_param  = "##WILDVALUE##.value"
  }
}
`, os.Getenv("LM_ACC_COMPANY"), name, description)
}

// Issue #172: an imported script DataSource lost its groovyScript on the next apply, and the plan showed nothing.
func TestAccDatasource_ScriptKeepsGroovyScript(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_script_%d", time.Now().Unix())
	ids := map[string]float64{}
	scripts := map[string]interface{}{
		"collectorAttribute.groovyScript":         "println \"a.value=1\"\nreturn 0", // the collector script loses its trailing newline
		"autoDiscoveryConfig.method.groovyScript": "println \"a##a\"\nreturn 0\n",    // kept here
		"useWildValueAsUUID":                      true,
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckDatasourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccScriptConfig(name, "first"),
				Check:  resource.ComposeTestCheckFunc(checkFields("logicmonitor_datasource.script", scripts), recordIDs("logicmonitor_datasource.script", ids)),
			},
			{ResourceName: "logicmonitor_datasource.script", ImportState: true, ImportStateVerify: true},
			{
				Config: testAccScriptConfig(name, "second"),
				Check:  resource.ComposeTestCheckFunc(checkFields("logicmonitor_datasource.script", scripts), keptIDs("logicmonitor_datasource.script", ids)),
			},
		},
	})
}

func testAccSNMPConfig(name, ilpName string) string {
	return fmt.Sprintf(`
provider "logicmonitor" {
  company = %q
}

resource "logicmonitor_datasource" "snmp" {
  name                   = %q
  display_name           = "ZZ tf acc SNMP"
  applies_to             = "false()"
  collect_method         = "snmp"
  collect_interval       = 120
  has_multi_instances    = true
  enable_auto_discovery  = true
  eri_discovery_interval = -1
  collector_attribute {
    name = "snmp"
    ip   = "dns" # LogicMonitor stores ##HOSTNAME## as dns
  }
  auto_discovery_config {
    schedule_interval          = 1440
    instance_auto_group_method = "none"
    method {
      name            = "ad_snmp"
      oid             = ".1.3.6.1.2.1.2.2.1.2"
      description_oid = ".1.3.6.1.2.1.31.1.1.1.18"
      discovery_type  = "value"
      enable_snmp_ilp = true
      ilp = [
        { OID = ".1.3.6.1.2.1.2.2.1.3", name = %q, method = "get" },
      ]
    }
  }
  data_points {
    name                  = "inOctets"
    type                  = 1
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "none"
    user_param1           = ".1.3.6.1.2.1.2.2.1.10.##WILDVALUE##"
  }
}
`, os.Getenv("LM_ACC_COMPANY"), name, ilpName)
}

// SNMP with ad_snmp discovery (and instance level properties): create, import, update keeps everything.
func TestAccDatasource_SNMPDiscovery(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_snmp_%d", time.Now().Unix())
	ids := map[string]float64{}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckDatasourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: testAccSNMPConfig(name, "auto.ifType"),
				Check: resource.ComposeTestCheckFunc(
					checkFields("logicmonitor_datasource.snmp", map[string]interface{}{
						"collectorAttribute.ip":                     "dns",
						"autoDiscoveryConfig.method.OID":            ".1.3.6.1.2.1.2.2.1.2",
						"autoDiscoveryConfig.method.discoveryType":  "value",
						"autoDiscoveryConfig.method.enableSNMPILP":  true,
						"autoDiscoveryConfig.method.descriptionOID": ".1.3.6.1.2.1.31.1.1.1.18",
					}),
					recordIDs("logicmonitor_datasource.snmp", ids),
				),
			},
			{ResourceName: "logicmonitor_datasource.snmp", ImportState: true, ImportStateVerify: true},
			{
				Config: testAccSNMPConfig(name, "auto.ifTypeRenamed"),
				Check: resource.ComposeTestCheckFunc(
					keptIDs("logicmonitor_datasource.snmp", ids),
					resource.TestCheckResourceAttr("logicmonitor_datasource.snmp", "auto_discovery_config.0.method.0.ilp.0.name", "auto.ifTypeRenamed"),
				),
			},
		},
	})
}

// A module with values the provider cannot represent (jdbc: the API masks its password) is refused at plan time,
// before anything is sent, and stays untouched.
func TestAccDatasource_RefusesLossyUpdate(t *testing.T) {
	name := fmt.Sprintf("ZZ_tf_acc_jdbc_%d", time.Now().Unix())
	var id string
	config := func(description string) string {
		return fmt.Sprintf(`
provider "logicmonitor" {
  company = %q
}

resource "logicmonitor_datasource" "jdbc" {
  name                   = %q
  display_name           = "ZZ tf acc jdbc"
  description            = %q
  applies_to             = "false()"
  collect_method         = "jdbc"
  collect_interval       = 300
  eri_discovery_interval = -1
  collector_attribute {
    name = "jdbc"
    url  = "jdbc:mysql://##HOSTNAME##:3306/test"
  }
  data_points {
    name                  = "value"
    type                  = 2
    data_type             = 7
    max_digits            = 4
    alert_for_no_data     = 1
    post_processor_method = "none"
  }
}
`, os.Getenv("LM_ACC_COMPANY"), name, description)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviders,
		CheckDestroy:      testAccCheckDatasourceDestroyed,
		Steps: []resource.TestStep{
			{
				Config: config("first"),
				Check: func(s *terraform.State) error {
					// give the module values the provider does not model, outside Terraform
					id = s.RootModule().Resources["logicmonitor_datasource.jdbc"].Primary.ID
					_, err := testAccProvider.Meta().(*client.LogicMonitorRESTAPI).PolymorphicREST(context.Background(), http.MethodPatch,
						"/setting/datasources/"+id, map[string]interface{}{"collectorAttribute": map[string]interface{}{
							"name": "jdbc", "url": "jdbc:mysql://##HOSTNAME##:3306/test", "username": "monitor", "password": "s3cret", "query": "select 1"}})
					return err
				},
			},
			{
				Config:      config("second"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`refusing to update datasource \d+: .*collectorAttribute\(jdbc\)\.password`),
			},
			{
				Config: config("first"), // no change, so nothing is sent; Check runs (it does not on PlanOnly steps)
				Check: func(s *terraform.State) error {
					ds, err := testAccGet("/setting/datasources/" + id)
					if err != nil {
						return err
					}
					if u := field(ds, "collectorAttribute", "username"); u != "monitor" {
						return fmt.Errorf("username is %v after the refused update", u)
					}
					return nil
				},
			},
		},
	})
}
