package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// Nested objects of logicmonitor_datasource. One struct per object serves the Terraform state (tfsdk tags, schema
// built by nestedSchema) and the API body (json tags). Every field is Required or has a Default, so plan and state
// values are never null or unknown and plain Go types hold them.

// collectorAttribute is the API collectorAttribute without its script fields (collector_script) and the keys this
// provider does not model (collector_attribute_extras). Polymorphic on name: openmetrics (url, headers,
// connect_timeout, read_timeout, follow_redirect), webpage (ip, port, request, use_ssl, ...), snmp (ip), jmx (ip,
// query_url), ping (ip, send_pkts), wmi (namespace, type, query_*, target_path, method_*), cloud collectors (period).
type collectorAttribute struct {
	Name           string `tfsdk:"name" tf:"required" json:"name"`
	URL            string `tfsdk:"url" json:"url,omitempty"`
	Headers        string `tfsdk:"headers" json:"headers,omitempty"`
	ConnectTimeout int64  `tfsdk:"connect_timeout" json:"connectTimeout,omitempty"`
	ReadTimeout    int64  `tfsdk:"read_timeout" json:"readTimeout,omitempty"`
	FollowRedirect bool   `tfsdk:"follow_redirect" json:"followRedirect,omitempty"`
	IP             string `tfsdk:"ip" json:"ip,omitempty"`
	Port           string `tfsdk:"port" json:"port,omitempty"`
	Request        string `tfsdk:"request" json:"request,omitempty"`
	UseSSL         bool   `tfsdk:"use_ssl" json:"useSSL,omitempty"`
	Period         int64  `tfsdk:"period" json:"period,omitempty"`
	QueryURL       string `tfsdk:"query_url" json:"queryUrl,omitempty"`
	Namespace      string `tfsdk:"namespace" json:"namespace,omitempty"`
	QueryClass     string `tfsdk:"query_class" json:"queryClass,omitempty"`
	QueryIndex     string `tfsdk:"query_index" json:"queryIndex,omitempty"`
	QueryValue     string `tfsdk:"query_value" json:"queryValue,omitempty"`
	TargetPath     string `tfsdk:"target_path" json:"targetPath,omitempty"`
	MethodName     string `tfsdk:"method_name" json:"methodName,omitempty"`
	MethodInputs   string `tfsdk:"method_inputs" json:"methodInputs,omitempty"`
	Type           string `tfsdk:"type" json:"type,omitempty"`
	SendPkts       int64  `tfsdk:"send_pkts" json:"sendPkts,omitempty"`
}

// collectorScript holds the script fields of collectorAttribute (script, batchscript collectors).
type collectorScript struct {
	GroovyScript      string `tfsdk:"groovy_script" tf:"script" json:"groovyScript,omitempty"`
	ScriptType        string `tfsdk:"script_type" json:"scriptType,omitempty"`
	WindowsScript     string `tfsdk:"windows_script" json:"windowsScript,omitempty"`
	LinuxScript       string `tfsdk:"linux_script" json:"linuxScript,omitempty"`
	WindowsCmdline    string `tfsdk:"windows_cmdline" json:"windowsCmdline,omitempty"`
	LinuxCmdline      string `tfsdk:"linux_cmdline" json:"linuxCmdline,omitempty"`
	ManualConnections string `tfsdk:"manual_connections" json:"manualConnections,omitempty"`
	Properties        string `tfsdk:"properties" json:"properties,omitempty"`
}

type dataPoint struct {
	ID                            int64               `tfsdk:"-" json:"id,omitempty"`
	OriginID                      string              `tfsdk:"-" json:"originId,omitempty"`
	Name                          string              `tfsdk:"name" tf:"required" json:"name"`
	AlertBody                     string              `tfsdk:"alert_body" json:"alertBody"`
	UserParam1                    string              `tfsdk:"user_param1" json:"userParam1"`
	UserParam2                    string              `tfsdk:"user_param2" json:"userParam2"`
	UserParam3                    string              `tfsdk:"user_param3" json:"userParam3"`
	WarnAdAdvSetting              string              `tfsdk:"warn_ad_adv_setting" json:"warnAdAdvSetting"`
	ErrorAdAdvSetting             string              `tfsdk:"error_ad_adv_setting" json:"errorAdAdvSetting"`
	CriticalAdAdvSetting          string              `tfsdk:"critical_ad_adv_setting" json:"criticalAdAdvSetting"`
	EnableAnomalyAlertSuppression string              `tfsdk:"enable_anomaly_alert_suppression" json:"enableAnomalyAlertSuppression"`
	AdAdvSettingEnabled           bool                `tfsdk:"ad_adv_setting_enabled" json:"adAdvSettingEnabled"`
	StatusDisplayNames            []statusDisplayName `tfsdk:"status_display_names" json:"statusDisplayNames"`
	AlertClearTransitionInterval  int64               `tfsdk:"alert_clear_transition_interval" json:"alertClearTransitionInterval"`
	AlertExpr                     string              `tfsdk:"alert_expr" json:"alertExpr"`
	AlertExprNote                 string              `tfsdk:"alert_expr_note" json:"alertExprNote"`
	AlertForNoData                int64               `tfsdk:"alert_for_no_data" json:"alertForNoData"`
	AlertSubject                  string              `tfsdk:"alert_subject" json:"alertSubject"`
	AlertTransitionInterval       int64               `tfsdk:"alert_transition_interval" json:"alertTransitionInterval"`
	DataType                      int64               `tfsdk:"data_type" json:"dataType"`
	Description                   string              `tfsdk:"description" json:"description"`
	MaxDigits                     int64               `tfsdk:"max_digits" json:"maxDigits"`
	MaxValue                      string              `tfsdk:"max_value" json:"maxValue"`
	MinValue                      string              `tfsdk:"min_value" json:"minValue"`
	PostProcessorMethod           string              `tfsdk:"post_processor_method" json:"postProcessorMethod"`
	PostProcessorParam            string              `tfsdk:"post_processor_param" json:"postProcessorParam"`
	RawDataFieldName              string              `tfsdk:"raw_data_field_name" json:"rawDataFieldName"`
	Type                          int64               `tfsdk:"type" json:"type"`
}

type statusDisplayName struct {
	StatusDisplayName string `tfsdk:"status_display_name" tf:"required" json:"statusDisplayName"`
	Operator          string `tfsdk:"operator" tf:"required" json:"operator"`
	MetricValue       string `tfsdk:"metric_value" tf:"required" json:"metricValue"`
}

type autoDiscoveryConfig struct {
	DataSourceName                string     `tfsdk:"data_source_name" tf:"computed" json:"dataSourceName,omitempty"`
	DeleteInactiveInstance        bool       `tfsdk:"delete_inactive_instance" json:"deleteInactiveInstance"`
	DisableInstance               bool       `tfsdk:"disable_instance" json:"disableInstance"`
	Filters                       []adFilter `tfsdk:"filters" json:"filters"`
	InstanceAutoGroupMethod       string     `tfsdk:"instance_auto_group_method" json:"instanceAutoGroupMethod"`
	InstanceAutoGroupMethodParams string     `tfsdk:"instance_auto_group_method_params" json:"instanceAutoGroupMethodParams"`
	Method                        []adMethod `tfsdk:"method" tf:"block" json:"-"` // an object in the API
	PersistentInstance            bool       `tfsdk:"persistent_instance" json:"persistentInstance"`
	ScheduleInterval              int64      `tfsdk:"schedule_interval" json:"scheduleInterval"`
	ShowDeletedInstanceDays       int64      `tfsdk:"show_deleted_instance_days" json:"showDeletedInstanceDays"`
}

type adConfigJSON struct {
	adConfigPlain
	Method *adMethod `json:"method"`
}

type adConfigPlain autoDiscoveryConfig

func (c autoDiscoveryConfig) MarshalJSON() ([]byte, error) {
	v := adConfigJSON{adConfigPlain: adConfigPlain(c)}
	if len(c.Method) > 0 {
		v.Method = &c.Method[0]
	}
	return json.Marshal(v)
}

func (c *autoDiscoveryConfig) UnmarshalJSON(b []byte) error {
	var v adConfigJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*c = autoDiscoveryConfig(v.adConfigPlain)
	if v.Method != nil {
		c.Method = []adMethod{*v.Method}
	}
	return nil
}

type adFilter struct {
	Attribute string `tfsdk:"attribute" tf:"required" json:"attribute"`
	Comment   string `tfsdk:"comment" json:"comment"`
	Operation string `tfsdk:"operation" tf:"required" json:"operation"`
	Value     string `tfsdk:"value" json:"value"`
}

// adMethod is the Active Discovery method, polymorphic on name: ad_openmetrics, ad_script, ad_snmp, ad_wmi, ad_jmx,
// ad_port, ad_http, ad_jdbc, ad_pdh, ad_xen, ad_cloudwatch.
type adMethod struct {
	Name                  string              `tfsdk:"name" tf:"required" json:"name"`
	URL                   string              `tfsdk:"url" json:"url,omitempty"`
	Headers               string              `tfsdk:"headers" json:"headers,omitempty"`
	ConnectTimeout        int64               `tfsdk:"connect_timeout" json:"connectTimeout,omitempty"`
	ReadTimeout           int64               `tfsdk:"read_timeout" json:"readTimeout,omitempty"`
	FollowRedirect        bool                `tfsdk:"follow_redirect" json:"followRedirect,omitempty"`
	MetricName            string              `tfsdk:"metric_name" json:"metricName,omitempty"`
	InstanceLabel         string              `tfsdk:"instance_label" json:"instanceLabel,omitempty"`
	InstancePropertyTags  string              `tfsdk:"instance_property_tags" json:"instancePropertyTags,omitempty"`
	GroupLabel            string              `tfsdk:"group_label" json:"groupLabel,omitempty"`
	GroovyScript          string              `tfsdk:"groovy_script" tf:"script" json:"groovyScript,omitempty"`
	Type                  string              `tfsdk:"type" json:"type,omitempty"`
	LinuxCmdline          string              `tfsdk:"linux_cmdline" json:"linuxCmdline,omitempty"`
	LinuxScript           string              `tfsdk:"linux_script" json:"linuxScript,omitempty"`
	WinCmdline            string              `tfsdk:"win_cmdline" json:"winCmdline,omitempty"`
	WinScript             string              `tfsdk:"win_script" json:"winScript,omitempty"`
	OID                   string              `tfsdk:"oid" json:"OID,omitempty"`
	DescriptionOID        string              `tfsdk:"description_oid" json:"descriptionOID,omitempty"`
	LookupOID             string              `tfsdk:"lookup_oid" json:"lookupOID,omitempty"`
	DiscoveryType         string              `tfsdk:"discovery_type" json:"discoveryType,omitempty"`
	EnableSNMPILP         bool                `tfsdk:"enable_snmp_ilp" json:"enableSNMPILP,omitempty"`
	ILP                   []map[string]string `tfsdk:"ilp" json:"ILP,omitempty"`
	WmiClass              string              `tfsdk:"wmi_class" json:"wmiClass,omitempty"`
	Property              string              `tfsdk:"property" json:"property,omitempty"`
	Namespace             string              `tfsdk:"namespace" json:"namespace,omitempty"`
	EnableWmiClassILP     bool                `tfsdk:"enable_wmi_class_ilp" json:"enableWmiClassILP,omitempty"`
	EnableLinkedClassILP  bool                `tfsdk:"enable_linked_class_ilp" json:"enableLinkedClassILP,omitempty"`
	Path                  string              `tfsdk:"path" json:"path,omitempty"`
	Ports                 string              `tfsdk:"ports" json:"ports,omitempty"`
	Timeout               int64               `tfsdk:"timeout" json:"timeout,omitempty"`
	URI                   string              `tfsdk:"uri" json:"uri,omitempty"`
	Regex                 string              `tfsdk:"regex" json:"regex,omitempty"`
	UseSSL                bool                `tfsdk:"use_ssl" json:"useSSL,omitempty"`
	CaseSensitive         bool                `tfsdk:"case_sensitive" json:"caseSensitive,omitempty"`
	Sid                   string              `tfsdk:"sid" json:"sid,omitempty"`
	Query                 string              `tfsdk:"query" json:"query,omitempty"`
	Separator             string              `tfsdk:"separator" json:"separator,omitempty"`
	Category              string              `tfsdk:"category" json:"category,omitempty"`
	ObjRegex              string              `tfsdk:"obj_regex" json:"objRegex,omitempty"`
	Entity                string              `tfsdk:"entity" json:"entity,omitempty"`
	NodeDimension         string              `tfsdk:"node_dimension" json:"nodeDimension,omitempty"`
	ClusterDimension      string              `tfsdk:"cluster_dimension" json:"clusterDimension,omitempty"`
	ClusterDimensionValue string              `tfsdk:"cluster_dimension_value" json:"clusterDimensionValue,omitempty"`
	Period                string              `tfsdk:"period" json:"period,omitempty"`
}

type eriDiscoveryConfig struct {
	Name         string `tfsdk:"name" tf:"required" json:"name"`
	GroovyScript string `tfsdk:"groovy_script" json:"groovyScript,omitempty"`
	LinuxCmdline string `tfsdk:"linux_cmdline" json:"linuxCmdline,omitempty"`
	LinuxScript  string `tfsdk:"linux_script" json:"linuxScript,omitempty"`
	Type         string `tfsdk:"type" json:"type,omitempty"`
	WinCmdline   string `tfsdk:"win_cmdline" json:"winCmdline,omitempty"`
	WinScript    string `tfsdk:"win_script" json:"winScript,omitempty"`
}

// Read-only objects.
type accessGroup struct {
	CreatedBy   string `tfsdk:"created_by" tf:"readonly" json:"createdBy"`
	CreatedOn   int64  `tfsdk:"created_on" tf:"readonly" json:"createdOn"`
	Description string `tfsdk:"description" tf:"readonly" json:"description"`
	ID          int64  `tfsdk:"id" tf:"readonly" json:"id"`
	Name        string `tfsdk:"name" tf:"readonly" json:"name"`
	TenantID    string `tfsdk:"tenant_id" tf:"readonly" json:"tenantId"`
	UpdatedOn   int64  `tfsdk:"updated_on" tf:"readonly" json:"updatedOn"`
}

type installationMetadata struct {
	AuditedRegistryID                string `tfsdk:"audited_registry_id" tf:"readonly" json:"auditedRegistryId"`
	AuditedVersion                   string `tfsdk:"audited_version" tf:"readonly" json:"auditedVersion"`
	IsChangedFromOrigin              bool   `tfsdk:"is_changed_from_origin" tf:"readonly" json:"isChangedFromOrigin"`
	IsChangedFromTargetLastPublished bool   `tfsdk:"is_changed_from_target_last_published" tf:"readonly" json:"isChangedFromTargetLastPublished"`
	LocalModuleID                    int64  `tfsdk:"local_module_id" tf:"readonly" json:"localModuleId"`
	LogicModuleType                  string `tfsdk:"logic_module_type" tf:"readonly" json:"logicModuleType"`
	OriginAuthorCompanyUUID          string `tfsdk:"origin_author_company_uuid" tf:"readonly" json:"originAuthorCompanyUUID"`
	OriginAuthorNamespace            string `tfsdk:"origin_author_namespace" tf:"readonly" json:"originAuthorNamespace"`
	OriginChecksum                   string `tfsdk:"origin_checksum" tf:"readonly" json:"originChecksum"`
	OriginLineageID                  string `tfsdk:"origin_lineage_id" tf:"readonly" json:"originLineageId"`
	OriginLocator                    string `tfsdk:"origin_locator" tf:"readonly" json:"originLocator"`
	OriginName                       string `tfsdk:"origin_name" tf:"readonly" json:"originName"`
	OriginRegistryID                 string `tfsdk:"origin_registry_id" tf:"readonly" json:"originRegistryId"`
	OriginVersion                    string `tfsdk:"origin_version" tf:"readonly" json:"originVersion"`
	TargetLastPublishedChecksum      string `tfsdk:"target_last_published_checksum" tf:"readonly" json:"targetLastPublishedChecksum"`
	TargetLastPublishedID            string `tfsdk:"target_last_published_id" tf:"readonly" json:"targetLastPublishedId"`
	TargetLastPublishedVersion       string `tfsdk:"target_last_published_version" tf:"readonly" json:"targetLastPublishedVersion"`
	TargetLineageID                  string `tfsdk:"target_lineage_id" tf:"readonly" json:"targetLineageId"`
}

// datasourceAPI is a GET /setting/datasources/{id} response.
type datasourceAPI struct {
	ID                   int64                 `json:"id"`
	Name                 string                `json:"name"`
	DisplayName          string                `json:"displayName"`
	Description          string                `json:"description"`
	AppliesTo            string                `json:"appliesTo"`
	Group                string                `json:"group"`
	Tags                 string                `json:"tags"`
	Technology           string                `json:"technology"`
	CollectInterval      int64                 `json:"collectInterval"`
	CollectMethod        string                `json:"collectMethod"`
	EnableAutoDiscovery  bool                  `json:"enableAutoDiscovery"`
	EnableEriDiscovery   bool                  `json:"enableEriDiscovery"`
	EriDiscoveryInterval int64                 `json:"eriDiscoveryInterval"`
	HasMultiInstances    bool                  `json:"hasMultiInstances"`
	UseWildValueAsUUID   bool                  `json:"useWildValueAsUUID"`
	AccessGroupIDs       []int64               `json:"accessGroupIds"`
	CollectorAttribute   map[string]any        `json:"collectorAttribute"`
	DataPoints           []dataPoint           `json:"dataPoints"`
	AutoDiscoveryConfig  *autoDiscoveryConfig  `json:"autoDiscoveryConfig"`
	EriDiscoveryConfig   *eriDiscoveryConfig   `json:"eriDiscoveryConfig"`
	AccessGroups         []accessGroup         `json:"accessGroups"`
	InstallationMetadata *installationMetadata `json:"installationMetadata"`
	AuditVersion         int64                 `json:"auditVersion"`
	PayloadVersion       int64                 `json:"payloadVersion"`
	Version              int64                 `json:"version"`
	Checksum             string                `json:"checksum"`
	LineageID            string                `json:"lineageId"`
}

// splitCollectorAttribute splits the API collectorAttribute into its modeled fields, its script fields (nil when it
// has none) and the JSON of every other non-empty key (sorted keys, "" when none).
func splitCollectorAttribute(raw map[string]any) (collectorAttribute, *collectorScript, string, error) {
	var ca collectorAttribute
	var cs collectorScript
	b, _ := json.Marshal(raw)
	if err := json.Unmarshal(b, &ca); err != nil {
		return ca, nil, "", fmt.Errorf("collectorAttribute: %w", err)
	}
	if err := json.Unmarshal(b, &cs); err != nil {
		return ca, nil, "", fmt.Errorf("collectorAttribute: %w", err)
	}
	known := jsonKeys(collectorAttribute{}, collectorScript{})
	extras := map[string]any{}
	for k, v := range raw {
		if !known[k] {
			extras[k] = v
		}
	}
	extrasJSON := ""
	if len(extras) > 0 {
		e, _ := json.Marshal(extras)
		extrasJSON = string(e)
	}
	if cs == (collectorScript{}) {
		return ca, nil, extrasJSON, nil
	}
	return ca, &cs, extrasJSON, nil
}

// mergeCollectorAttribute is the inverse: the API collectorAttribute from its parts.
func mergeCollectorAttribute(ca *collectorAttribute, cs *collectorScript, extras string) map[string]any {
	out := map[string]any{}
	if extras != "" {
		_ = json.Unmarshal([]byte(extras), &out)
	}
	for _, part := range []any{ca, cs} {
		if reflect.ValueOf(part).IsNil() {
			continue
		}
		b, _ := json.Marshal(part)
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// keepDataPointIDs gives every datapoint the id (and Exchange originId) of the stored datapoint with the same name.
// Matching by name, not position, so reordering or inserting datapoints never moves history from one datapoint to
// another; new names get no id and are created. Datapoints missing from dps are deleted by LogicMonitor.
func keepDataPointIDs(dps []dataPoint, current map[string]any) {
	byName := map[string]map[string]any{}
	list, _ := current["dataPoints"].([]any)
	for _, v := range list {
		if dp, ok := v.(map[string]any); ok {
			if name, ok := dp["name"].(string); ok {
				byName[name] = dp
			}
		}
	}
	for i := range dps {
		if cur, ok := byName[dps[i].Name]; ok {
			if id, ok := cur["id"].(float64); ok {
				dps[i].ID = int64(id)
			}
			if origin, ok := cur["originId"].(string); ok {
				dps[i].OriginID = origin
			}
		}
	}
}

// orderDataPointsLike returns dps in the order their names have in prior, followed by the others in server order.
func orderDataPointsLike(dps []dataPoint, prior []dataPoint) []dataPoint {
	rank := map[string]int{}
	for i, dp := range prior {
		rank[dp.Name] = i + 1
	}
	out := slices.Clone(dps)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank[out[i].Name], rank[out[j].Name]
		if ri == 0 || rj == 0 {
			return ri != 0 && rj == 0
		}
		return ri < rj
	})
	return out
}

// lostFields lists the stored values an update sending the given body keys would erase: masked collectorAttribute
// secrets (the API returns "********", and sending that back overwrites the real value) and values in the keys this
// provider does not model. Keys not sent are untouched, since the update is a PATCH.
func lostFields(current map[string]any, sent map[string]bool) []string {
	var lost []string
	add := func(prefix string, raw any, ignore []string, models ...any) {
		obj, ok := raw.(map[string]any)
		if !ok {
			return
		}
		known := jsonKeys(models...)
		for _, k := range ignore {
			known[k] = true
		}
		var keys []string
		for k, v := range obj {
			if !known[k] && !isEmptyJSON(v) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			lost = append(lost, prefix+"."+k)
		}
	}
	if ca, ok := current["collectorAttribute"].(map[string]any); ok && sent["collectorAttribute"] {
		var masked []string
		for k, v := range ca {
			if v == "********" {
				masked = append(masked, k)
			}
		}
		sort.Strings(masked)
		for _, k := range masked {
			lost = append(lost, fmt.Sprintf("collectorAttribute(%v).%s", ca["name"], k))
		}
	}
	if ad, ok := current["autoDiscoveryConfig"].(map[string]any); ok && sent["autoDiscoveryConfig"] {
		add("autoDiscoveryConfig", ad, []string{"method"}, autoDiscoveryConfig{})
		if m, ok := ad["method"].(map[string]any); ok {
			add(fmt.Sprintf("autoDiscoveryConfig.method(%v)", m["name"]), m, nil, adMethod{})
		}
		filters, _ := ad["filters"].([]any)
		for i, f := range filters {
			add(fmt.Sprintf("autoDiscoveryConfig.filters[%d]", i), f, nil, adFilter{})
		}
	}
	if eri, ok := current["eriDiscoveryConfig"].(map[string]any); ok && sent["eriDiscoveryConfig"] {
		add(fmt.Sprintf("eriDiscoveryConfig(%v)", eri["name"]), eri, nil, eriDiscoveryConfig{})
	}
	if sent["dataPoints"] {
		dps, _ := current["dataPoints"].([]any)
		for _, v := range dps {
			dp, ok := v.(map[string]any)
			if !ok {
				continue
			}
			add(fmt.Sprintf("dataPoints[%v]", dp["name"]), dp, []string{"dataSourceId"}, dataPoint{})
			names, _ := dp["statusDisplayNames"].([]any)
			for i, sdn := range names { // id and datapointId are assigned by LogicMonitor
				add(fmt.Sprintf("dataPoints[%v].statusDisplayNames[%d]", dp["name"], i), sdn, []string{"id", "datapointId"}, statusDisplayName{})
			}
		}
	}
	return lost
}

func refusal(id string, current map[string]any, sent map[string]bool) error {
	if lost := lostFields(current, sent); len(lost) > 0 {
		return fmt.Errorf("refusing to update datasource %s: it has values this provider cannot represent, and the update would erase them: %s",
			id, strings.Join(lost, ", "))
	}
	return nil
}

// jsonKeys returns the json field names of the given structs.
func jsonKeys(models ...any) map[string]bool {
	known := map[string]bool{}
	for _, m := range models {
		t := reflect.TypeOf(m)
		for i := range t.NumField() {
			known[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
		}
	}
	return known
}

func isEmptyJSON(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// nonNil replaces nil slices in v (a pointer) with empty ones, recursively: a nil slice becomes a null list in
// Terraform state, while the state written by the SDKv2 provider and the schema defaults hold empty lists.
func nonNil(v any) {
	var walk func(r reflect.Value)
	walk = func(r reflect.Value) {
		switch r.Kind() {
		case reflect.Pointer:
			if !r.IsNil() {
				walk(r.Elem())
			}
		case reflect.Struct:
			for i := range r.NumField() {
				if r.Type().Field(i).IsExported() {
					walk(r.Field(i))
				}
			}
		case reflect.Slice:
			if r.IsNil() && r.CanSet() {
				r.Set(reflect.MakeSlice(r.Type(), 0, 0))
			}
			for i := range r.Len() {
				walk(r.Index(i))
			}
		}
	}
	walk(reflect.ValueOf(v))
}
