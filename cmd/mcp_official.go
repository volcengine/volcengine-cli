package cmd

import (
	"fmt"
	"sort"
	"strings"
)

// The MCP tools identify an API the way the official API catalog does: by
// OpenAPI service code, API version and action (iam, 2021-08-01,
// CreateProject). The CLI service names (iam20210801, rdsmysqlv2) are
// command-line spellings and never appear in the MCP protocol.

// mcpOfficialService returns the OpenAPI service code and API version of a
// CLI service.
func mcpOfficialService(support *RootSupport, cliService string) (string, string) {
	code, _ := GetServiceMapping(cliService)
	return strings.ToLower(code), support.GetVersion(cliService)
}

// mcpServicesOfCode returns the CLI services of an OpenAPI service code,
// ordered by API version. Service codes match case-insensitively: the catalog
// spells some with capitals (Redis, Volc_Observe).
func mcpServicesOfCode(support *RootSupport, service string) []string {
	service = strings.ToLower(strings.TrimSpace(service))
	var services []string
	for _, cliService := range support.GetAllSvc() {
		if code, _ := mcpOfficialService(support, cliService); code == service {
			services = append(services, cliService)
		}
	}
	sort.Slice(services, func(i, j int) bool {
		return support.GetVersion(services[i]) < support.GetVersion(services[j])
	})
	return services
}

// mcpVersionsOf lists the API versions of CLI services that can be called.
// Retired versions are left out, so a hint never points to a version that is
// then rejected as retired.
func mcpVersionsOf(support *RootSupport, cliServices []string) string {
	versions := make([]string, 0, len(cliServices))
	for _, cliService := range cliServices {
		if _, retired := deprecatedServiceByCanonical(cliService); !retired {
			versions = append(versions, support.GetVersion(cliService))
		}
	}
	return strings.Join(versions, ", ")
}

// resolveMCPService returns the CLI service for an OpenAPI service code and
// API version.
func resolveMCPService(support *RootSupport, service, version string) (string, error) {
	if support == nil {
		return "", fmt.Errorf("unsupported service %q", service)
	}
	version = strings.TrimSpace(version)
	services := mcpServicesOfCode(support, service)
	if len(services) == 0 {
		return "", fmt.Errorf("unsupported service %q; use search_api or list_services to find supported services", service)
	}
	for _, cliService := range services {
		if support.GetVersion(cliService) == version {
			return cliService, nil
		}
	}
	return "", fmt.Errorf("unsupported version %q of service %q; supported versions: %s", version, service, mcpVersionsOf(support, services))
}

// resolveMCPAPI returns the CLI service that holds an API identified by
// service code, version and action.
func resolveMCPAPI(support *RootSupport, service, version, api string) (string, error) {
	cliService, err := resolveMCPService(support, service, version)
	if err != nil {
		return "", err
	}
	if support.IsValidAction(cliService, api) {
		return cliService, nil
	}
	var others []string
	for _, other := range mcpServicesOfCode(support, service) {
		if _, retired := deprecatedServiceByCanonical(other); !retired && support.IsValidAction(other, api) {
			others = append(others, other)
		}
	}
	if len(others) > 0 {
		return "", fmt.Errorf("unsupported API %s %s %s; %s is in version %s of %s", service, version, api, api, mcpVersionsOf(support, others), service)
	}
	return "", fmt.Errorf("unsupported API %s %s %s; use list_apis to find the supported APIs of this version", service, version, api)
}

// mcpAPISupport reports whether this CLI can call a catalog API and, when it
// cannot call that version, the versions of the service that have the action.
func mcpAPISupport(support *RootSupport, service, version, api string) (bool, []string) {
	if support == nil {
		return false, nil
	}
	var versions []string
	for _, cliService := range mcpServicesOfCode(support, service) {
		if _, retired := deprecatedServiceByCanonical(cliService); retired || !support.IsValidAction(cliService, api) {
			continue
		}
		if support.GetVersion(cliService) == version {
			return true, nil
		}
		versions = append(versions, support.GetVersion(cliService))
	}
	return false, versions
}

// mcpRetiredServiceError returns the error for a retired API version named
// through the MCP tools. It points to the replacement version of the same
// service code, not to a CLI command.
func mcpRetiredServiceError(support *RootSupport, cliService string) error {
	d, ok := deprecatedServiceByCanonical(cliService)
	if !ok {
		return nil
	}
	service, _ := mcpOfficialService(support, cliService)
	return fmt.Errorf("%s API %s has been retired and is no longer available; use version %s of %s", d.productName, d.deprecatedVersion, d.replacementVersion, service)
}
