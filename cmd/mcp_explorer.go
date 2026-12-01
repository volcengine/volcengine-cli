package cmd

import (
	"sort"
	"strings"
)

type mcpServiceResult struct {
	Service     string `json:"service"`
	Version     string `json:"version"`
	NameCN      string `json:"name_cn,omitempty"`
	Description string `json:"description,omitempty"`
}

type mcpAPIResult struct {
	Service     string `json:"service"`
	Version     string `json:"version"`
	API         string `json:"api"`
	NameCN      string `json:"name_cn,omitempty"`
	NameEN      string `json:"name_en,omitempty"`
	Description string `json:"description,omitempty"`
}

type mcpParameter struct {
	Name     string `json:"name"`
	Type     string `json:"type,omitempty"`
	Required bool   `json:"required"`
}

type mcpAPIParameters struct {
	Service     string                 `json:"service"`
	API         string                 `json:"api"`
	Method      string                 `json:"method"`
	Version     string                 `json:"version"`
	ContentType string                 `json:"content_type,omitempty"`
	Parameters  []mcpParameter         `json:"parameters"`
	Example     map[string]interface{} `json:"example,omitempty"`
}

func listMCPServices(support *RootSupport) []mcpServiceResult {
	if support == nil {
		return nil
	}
	// One entry per service code and API version; retired versions are left out.
	visible := support.GetVisibleSvc()
	results := make([]mcpServiceResult, 0, len(visible))
	for _, cliService := range visible {
		service, version := mcpOfficialService(support, cliService)
		description := getServiceDescription(cliService)
		results = append(results, mcpServiceResult{
			Service: service, Version: version, NameCN: description.ServiceCn, Description: description.ServiceEn,
		})
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Service != results[j].Service {
			return results[i].Service < results[j].Service
		}
		return results[i].Version < results[j].Version
	})
	return results
}

func listMCPAPIs(support *RootSupport, service, version string) ([]mcpAPIResult, error) {
	cliService, err := resolveMCPService(support, service, version)
	if err != nil {
		return nil, err
	}
	if d, ok := deprecatedServiceByCanonical(cliService); ok {
		return nil, d.retiredCallError()
	}
	service, version = mcpOfficialService(support, cliService)
	results := make([]mcpAPIResult, 0, len(support.GetAllAction(cliService)))
	for _, api := range support.GetAllAction(cliService) {
		description := getApiDescription(cliService, api)
		text := firstNonEmpty(description.DescriptionEn, description.DescriptionCn, description.Description)
		results = append(results, mcpAPIResult{
			Service: service, Version: version, API: api, NameCN: description.NameCn, NameEN: description.NameEn, Description: firstLine(text),
		})
	}
	sort.Slice(results, func(i, j int) bool { return results[i].API < results[j].API })
	return results, nil
}

func getMCPAPIParameters(support *RootSupport, service, version, api string) (*mcpAPIParameters, error) {
	cliService, err := resolveMCPAPI(support, service, version, api)
	if err != nil {
		return nil, err
	}
	if d, ok := deprecatedServiceByCanonical(cliService); ok {
		return nil, d.retiredCallError()
	}
	service, version = mcpOfficialService(support, cliService)
	info := support.GetApiInfo(cliService, api)
	method := "GET"
	contentType := ""
	if info != nil {
		if info.Method != "" {
			method = info.Method
		}
		contentType = info.ContentType
	}
	meta := support.GetApiMeta(cliService, api)
	params := make([]mcpParameter, 0)
	if meta != nil {
		for _, parameter := range meta.GetRequestParams() {
			params = append(params, mcpParameter{Name: parameter.key, Type: strings.TrimSpace(parameter.typeName), Required: parameter.required})
		}
	}
	result := &mcpAPIParameters{
		Service: service, API: api, Method: method, Version: version,
		ContentType: contentType, Parameters: params,
	}
	if meta != nil && meta.Request != nil {
		result.Example = meta.Request.GetReqBody()
	}
	return result, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
