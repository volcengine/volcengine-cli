package cmd

import "testing"

func TestMCPListServicesReturnsEveryService(t *testing.T) {
	results := listMCPServices(rootSupport)
	if len(results) != len(rootSupport.GetVisibleSvc()) {
		t.Fatalf("service count = %d, want %d", len(results), len(rootSupport.GetVisibleSvc()))
	}
	for i := 1; i < len(results); i++ {
		previous, current := results[i-1].Service+" "+results[i-1].Version, results[i].Service+" "+results[i].Version
		if previous >= current {
			t.Fatalf("services are not strictly sorted by service and version: %q then %q", previous, current)
		}
	}
}

func TestMCPListServicesAreCallable(t *testing.T) {
	for _, result := range listMCPServices(rootSupport) {
		if result.Service == "" || result.Version == "" {
			t.Fatalf("service or version is empty: %#v", result)
		}
		apis, err := listMCPAPIs(rootSupport, result.Service, result.Version)
		if err != nil || len(apis) == 0 {
			t.Fatalf("listMCPAPIs(%q, %q) = %d APIs, error %v", result.Service, result.Version, len(apis), err)
		}
		// What list_apis returns goes unchanged into get_api_parameters.
		api := apis[0]
		if _, err := getMCPAPIParameters(rootSupport, api.Service, api.Version, api.API); err != nil {
			t.Fatalf("getMCPAPIParameters(%q, %q, %q) error = %v", api.Service, api.Version, api.API, err)
		}
	}
}

func TestMCPListAPIsReturnsEveryAPIForService(t *testing.T) {
	results, err := listMCPAPIs(rootSupport, "ecs", "2020-04-01")
	if err != nil {
		t.Fatalf("listMCPAPIs() error = %v", err)
	}
	if len(results) != len(rootSupport.GetAllAction("ecs")) {
		t.Fatalf("API count = %d, want %d", len(results), len(rootSupport.GetAllAction("ecs")))
	}
	for i := 1; i < len(results); i++ {
		if results[i-1].API >= results[i].API {
			t.Fatalf("APIs are not strictly sorted: %q then %q", results[i-1].API, results[i].API)
		}
	}
}

func TestMCPAPIParametersAreStableAndStructured(t *testing.T) {
	result, err := getMCPAPIParameters(rootSupport, "sts", "2018-01-01", "GetCallerIdentity")
	if err != nil {
		t.Fatalf("getMCPAPIParameters() error = %v", err)
	}
	if result.Service != "sts" || result.Version != "2018-01-01" || result.API != "GetCallerIdentity" {
		t.Fatalf("unexpected result: %#v", result)
	}
}
