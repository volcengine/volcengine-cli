package cmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ThinkInAIXYZ/go-mcp/protocol"
	"github.com/volcengine/volcengine-cli/internal/safety"
)

// Service code and API version identify exactly one CLI service, so the MCP
// tools can use the official identity alone.
func TestMCPOfficialIdentityIsUnique(t *testing.T) {
	seen := map[string]string{}
	for _, cliService := range rootSupport.GetAllSvc() {
		service, version := mcpOfficialService(rootSupport, cliService)
		if service == "" || version == "" {
			t.Fatalf("%s has service code %q and version %q", cliService, service, version)
		}
		key := service + " " + version
		if other, ok := seen[key]; ok {
			t.Fatalf("%s and %s are both %s", other, cliService, key)
		}
		seen[key] = cliService
		if got, err := resolveMCPService(rootSupport, service, version); err != nil || got != cliService {
			t.Fatalf("resolveMCPService(%q, %q) = %q, %v; want %q", service, version, got, err, cliService)
		}
	}
}

func TestResolveMCPAPI(t *testing.T) {
	for _, test := range []struct{ service, version, api, want, wantErr string }{
		{service: "iam", version: "2021-08-01", api: "CreateProject", want: "iam20210801"},
		{service: "iam", version: "2018-01-01", api: "ListUsers", want: "iam"},
		{service: "rds_mysql", version: "2022-01-01", api: "DescribeDBInstances", want: "rdsmysqlv2"},
		{service: "rds_mysql", version: "2018-01-01", api: "CreateDBInstance", want: "rdsmysql"},
		{service: "storage_ebs", version: "2020-04-01", api: "CreateVolume", want: "storageebs"},
		// The catalog spells some service codes with capitals.
		{service: "Redis", version: "2020-12-07", api: "DescribeDBInstances", want: "redis"},
		{service: "Volc_Observe", version: "2018-01-01", api: "ListAlertGroup", want: "volcobserve"},
		{service: "vod", version: "2026-01-01", api: "DescribeVodContentQuota", want: "vod20260101"},
		{service: "iam", version: "2099-01-01", api: "CreateProject", wantErr: `unsupported version "2099-01-01" of service "iam"; supported versions: 2018-01-01, 2021-08-01`},
		{service: "iam", version: "", api: "CreateProject", wantErr: `unsupported version "" of service "iam"; supported versions: 2018-01-01, 2021-08-01`},
		{service: "iam", version: "2018-01-01", api: "CreateProject", wantErr: "unsupported API iam 2018-01-01 CreateProject; CreateProject is in version 2021-08-01 of iam"},
		{service: "iam", version: "2018-01-01", api: "NoSuchAPI", wantErr: "unsupported API iam 2018-01-01 NoSuchAPI; use list_apis to find the supported APIs of this version"},
		// Hints never point to a retired version: ListDBInstances exists only
		// in the retired rds_mysql 2018-01-01.
		{service: "rds_mysql", version: "2022-01-01", api: "ListDBInstances", wantErr: "unsupported API rds_mysql 2022-01-01 ListDBInstances; use list_apis to find the supported APIs of this version"},
		{service: "rds_mysql", version: "2099-01-01", api: "DescribeDBInstances", wantErr: `unsupported version "2099-01-01" of service "rds_mysql"; supported versions: 2022-01-01`},
		// CLI service names are not part of the protocol.
		{service: "iam20210801", version: "2021-08-01", api: "CreateProject", wantErr: `unsupported service "iam20210801"; use search_api or list_services to find supported services`},
		{service: "rdsmysqlv2", version: "2022-01-01", api: "DescribeDBInstances", wantErr: `unsupported service "rdsmysqlv2"; use search_api or list_services to find supported services`},
	} {
		got, err := resolveMCPAPI(rootSupport, test.service, test.version, test.api)
		if test.wantErr != "" {
			if err == nil || err.Error() != test.wantErr {
				t.Errorf("resolveMCPAPI(%q, %q, %q) error = %v, want %q", test.service, test.version, test.api, err, test.wantErr)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("resolveMCPAPI(%q, %q, %q) = %q, %v; want %q", test.service, test.version, test.api, got, err, test.want)
		}
	}
}

// list_services and list_apis return the official identity, one entry per
// version, and no CLI service name or retired version.
func TestMCPListToolsReturnServiceVersionAPI(t *testing.T) {
	versions := map[string][]string{}
	for _, result := range listMCPServices(rootSupport) {
		if rootSupport.IsValidSvc(result.Service) && result.Service != strings.ToLower(serviceMapping[result.Service]) {
			t.Errorf("list_services returned the CLI service name %q", result.Service)
		}
		versions[result.Service] = append(versions[result.Service], result.Version)
	}
	for service, want := range map[string]string{"iam": "2018-01-01,2021-08-01", "vod": "2018-01-01,2020-08-01,2021-01-01,2021-12-01,2022-01-01,2022-12-01,2023-01-01,2023-02-01,2023-07-01,2025-01-01,2025-03-03,2026-01-01", "rds_mysql": "2022-01-01", "storage_ebs": "2020-04-01"} {
		if got := strings.Join(versions[service], ","); got != want {
			t.Errorf("list_services versions of %s = %q, want %q", service, got, want)
		}
	}
	apis, err := listMCPAPIs(rootSupport, "iam", "2021-08-01")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, api := range apis {
		if api.Service != "iam" || api.Version != "2021-08-01" {
			t.Fatalf("list_apis entry = %+v", api)
		}
		found = found || api.API == "CreateProject"
	}
	if !found {
		t.Error("list_apis(iam, 2021-08-01) does not list CreateProject")
	}
	// The retired version points to the current one, not to a CLI command.
	for name, call := range map[string]func() error{
		"list_apis": func() error { _, err := listMCPAPIs(rootSupport, "rds_mysql", "2018-01-01"); return err },
		"get_api_parameters": func() error {
			_, err := getMCPAPIParameters(rootSupport, "rds_mysql", "2018-01-01", "CreateDBInstance")
			return err
		},
	} {
		if err := call(); err == nil || err.Error() != "RDS MySQL API 2018-01-01 has been retired and is no longer available; use version 2022-01-01 of rds_mysql" {
			t.Errorf("%s of the retired version error = %v", name, err)
		}
	}
	parameters, err := getMCPAPIParameters(rootSupport, "RDS_MySQL", "2022-01-01", "DescribeDBInstances")
	if err != nil || parameters.Service != "rds_mysql" || parameters.Version != "2022-01-01" {
		t.Errorf("get_api_parameters = %+v, %v", parameters, err)
	}
}

// version is a required argument of the three tools that name an API.
func TestMCPToolsRequireVersion(t *testing.T) {
	registrar := &recordingMCPRegistrar{}
	registerMCPTools(registrar, rootSupport, stubMCPInvoker{}, &fakeDocsModule{}, nil, nil)
	for tool, arguments := range map[string]map[string]interface{}{
		"list_apis":          {"service": "ecs"},
		"get_api_parameters": {"service": "ecs", "api": "DescribeInstances"},
		"call_api":           {"service": "ecs", "api": "DescribeInstances"},
	} {
		var schema struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(registrar.tools[tool].RawInputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(","+strings.Join(schema.Required, ",")+",", ",version,") {
			t.Errorf("%s required = %v, want version", tool, schema.Required)
		}
		result, err := registrar.handlers[tool](context.Background(), &protocol.CallToolRequest{Name: tool, Arguments: arguments})
		if err != nil || !result.IsError || !strings.Contains(result.Content[0].(*protocol.TextContent).Text, "version") {
			t.Errorf("%s without version = %#v, %v", tool, result, err)
		}
		arguments["version"] = "2020-04-01"
		if result, err := registrar.handlers[tool](context.Background(), &protocol.CallToolRequest{Name: tool, Arguments: arguments}); err != nil || result.IsError {
			t.Errorf("%s with version = %#v, %v", tool, result, err)
		}
	}
}

// A safety rule written with any spelling of a service applies to a call_api
// that names the service by code and version, for every version of it.
func TestMCPCallAPISafetyPolicyCoversServiceVersion(t *testing.T) {
	for _, pattern := range []string{"iam:CreateProject", "IAM:createproject", "iam20210801:CreateProject", "iam:Create*", "*:CreateProject"} {
		dir, cleanup := withTestConfigDir(t)
		if err := safety.SavePolicy(dir, &safety.Policy{Enabled: true, Rules: []safety.Rule{{Pattern: pattern, Action: safety.ActionDeny}}}); err != nil {
			cleanup()
			t.Fatal(err)
		}
		invoker, err := newVolcengineMCPInvoker(&Configure{Profiles: map[string]*Profile{}}, "", "cn-beijing")
		if err != nil {
			cleanup()
			t.Fatal(err)
		}
		registrar := &recordingMCPRegistrar{}
		registerMCPTools(registrar, rootSupport, invoker, &fakeDocsModule{}, nil, nil)
		result, err := registrar.handlers["call_api"](context.Background(), &protocol.CallToolRequest{Name: "call_api", Arguments: map[string]interface{}{
			"service": "iam", "version": "2021-08-01", "api": "CreateProject", "parameters": map[string]interface{}{}, "yes": true,
		}})
		cleanup()
		if err != nil || !result.IsError || !strings.Contains(result.Content[0].(*protocol.TextContent).Text, "blocked by safety policy") {
			t.Errorf("rule %s: call_api(iam, 2021-08-01, CreateProject) = %#v, %v", pattern, result, err)
		}
	}
}

// A retired version is named by its own version and stays blocked; the
// current version of the same service code is unaffected.
func TestMCPCallAPIRetiredVersion(t *testing.T) {
	dir, cleanup := withTestConfigDir(t)
	defer cleanup()
	if err := safety.SavePolicy(dir, &safety.Policy{Enabled: true, Rules: []safety.Rule{{Pattern: "*:*", Action: safety.ActionDeny}}}); err != nil {
		t.Fatal(err)
	}
	invoker, err := newVolcengineMCPInvoker(&Configure{Profiles: map[string]*Profile{}}, "", "cn-beijing")
	if err != nil {
		t.Fatal(err)
	}
	registrar := &recordingMCPRegistrar{}
	registerMCPTools(registrar, rootSupport, invoker, &fakeDocsModule{}, nil, nil)
	call := func(version string) string {
		result, err := registrar.handlers["call_api"](context.Background(), &protocol.CallToolRequest{Name: "call_api", Arguments: map[string]interface{}{
			"service": "rds_mysql", "version": version, "api": "CreateDBInstance",
		}})
		if err != nil || !result.IsError {
			t.Fatalf("call_api(rds_mysql, %s) = %#v, %v", version, result, err)
		}
		return result.Content[0].(*protocol.TextContent).Text
	}
	if text := call("2018-01-01"); text != "RDS MySQL API 2018-01-01 has been retired and is no longer available; use version 2022-01-01 of rds_mysql" {
		t.Errorf("2018-01-01: %s", text)
	}
	if text := call("2022-01-01"); !strings.Contains(text, "blocked by safety policy") {
		t.Errorf("2022-01-01: %s", text)
	}
}

func TestMCPAPISupport(t *testing.T) {
	for _, test := range []struct {
		service, version, api string
		supported             bool
		versions              string
	}{
		{"iam", "2021-08-01", "CreateProject", true, ""},
		{"Redis", "2020-12-07", "DescribeDBInstances", true, ""},
		{"vpc", "2025-09-01", "CreateVpc", false, "2020-04-01"},
		{"rds_mysql", "2018-01-01", "CreateDBInstance", false, "2022-01-01"},
		{"iam", "2018-01-01", "NoSuchAPI", false, ""},
		{"tos", "2024-01-01", "ListObjects", false, ""},
	} {
		supported, versions := mcpAPISupport(rootSupport, test.service, test.version, test.api)
		if supported != test.supported || strings.Join(versions, ",") != test.versions {
			t.Errorf("mcpAPISupport(%s, %s, %s) = %v, %v; want %v, [%s]", test.service, test.version, test.api, supported, versions, test.supported, test.versions)
		}
	}
}

// No hint for any action of the retired rds_mysql 2018-01-01 points back to
// that version, so a model is never sent round in a loop.
func TestMCPHintsSkipRetiredVersions(t *testing.T) {
	retiredOnly := 0
	for _, api := range rootSupport.GetAllAction("rdsmysql") {
		_, err := resolveMCPAPI(rootSupport, "rds_mysql", "2022-01-01", api)
		if err == nil {
			continue
		}
		retiredOnly++
		if strings.Contains(err.Error(), "2018-01-01") {
			t.Errorf("resolveMCPAPI(rds_mysql, 2022-01-01, %s) = %v", api, err)
		}
		if supported, versions := mcpAPISupport(rootSupport, "rds_mysql", "2018-01-01", api); supported || len(versions) != 0 {
			t.Errorf("mcpAPISupport(rds_mysql, 2018-01-01, %s) = %v, %v", api, supported, versions)
		}
	}
	if retiredOnly == 0 {
		t.Fatal("expected actions that exist only in rds_mysql 2018-01-01")
	}
}
