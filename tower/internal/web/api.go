package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/kenzok8/tower/internal/generator"
	"github.com/kenzok8/tower/internal/model"
	"github.com/kenzok8/tower/internal/service"
)

// apiRequest is the union of every rpcd method's arguments. The console sends
// exactly the parameters a method declares, so one permissive struct keeps the
// handler table readable without rejecting a field the frontend added later.
type apiRequest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	UserAgent   string `json:"user_agent"`
	Content     string `json:"content"`
	NodeJSON    string `json:"node_json"`
	Config      string `json:"config"`
	SourceURL   string `json:"source_url"`
	Destination string `json:"destination"`

	Target             string `json:"target"`
	Protocols          string `json:"protocols"`
	Nodes              string `json:"nodes"`
	Scheme             string `json:"scheme"`
	PlanDigest         string `json:"plan_digest"`
	AcceptDegradations string `json:"accept_degradations"`
	ServiceRegions     string `json:"service_regions"`

	// PreferRuleSets defaults to true, so an absent field must stay
	// distinguishable from an explicit false.
	PreferRuleSets *bool `json:"prefer_rule_sets"`
	Strict         bool  `json:"strict"`
	Offset         *int  `json:"offset"`
}

func (r apiRequest) preferRuleSets() bool {
	return r.PreferRuleSets == nil || *r.PreferRuleSets
}

func (r apiRequest) protocols() []model.ProxyKind {
	return service.ParseProtocols(r.Protocols)
}

func (r apiRequest) nodeIDs() []string {
	return service.ParseNodeIDs(r.Nodes)
}

// handleAPI dispatches /api/v1/<method> to the matching operation. Every reply
// uses the envelope the rpcd backend returns, so the LuCI-derived frontend
// needs no changes.
func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if method == "" {
		writeError(w, http.StatusNotFound, "missing method")
		return
	}

	var req apiRequest
	if r.ContentLength != 0 {
		if err := decodeAPIBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	handler, ok := s.methods()[method]
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown method %q", method))
		return
	}
	result, err := handler(r, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// handlerFunc returns the reply envelope for one method.
type handlerFunc func(r *http.Request, req apiRequest) (any, error)

func (s *Server) methods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"subscriptions":       s.apiSubscriptions,
		"nodes":               s.apiNodes,
		"update_node":         s.apiUpdateNode,
		"remove_node":         s.apiRemoveNode,
		"add_subscription":    s.apiAddSubscription,
		"remove_subscription": s.apiRemoveSubscription,
		"import_nodes":        s.apiImportNodes,
		"refresh":             s.apiRefresh,
		"export_begin":        s.apiExportBegin,
		"export_read":         s.apiExportRead,
		"export_discard":      s.apiExportDiscard,
		"preflight_export":    s.apiPreflightExport,
		"capabilities":        s.apiCapabilities,
		"schemes":             s.apiSchemes,
		"scheme_detail":       s.apiSchemeDetail,
		"add_scheme":          s.apiAddScheme,
		"refresh_scheme":      s.apiRefreshScheme,
		"remove_scheme":       s.apiRemoveScheme,
		"rename_scheme":       s.apiRenameScheme,
		"links":               s.apiLinks,
		"share_create":        s.apiShareCreate,
		"share_revoke":        s.apiShareRevoke,
	}
}

func data(v any) (any, error) { return map[string]any{"data": v}, nil }
func ok() (any, error)        { return map[string]any{"success": true}, nil }

func (s *Server) apiSubscriptions(r *http.Request, req apiRequest) (any, error) {
	state, err := s.svc.Store.Load()
	if err != nil {
		return nil, err
	}
	return data(state.Subscriptions)
}

func (s *Server) apiNodes(r *http.Request, req apiRequest) (any, error) {
	nodes, err := s.svc.Nodes()
	if err != nil {
		return nil, err
	}
	return data(nodes)
}

func (s *Server) apiUpdateNode(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.NodeJSON) == "" {
		return nil, fmt.Errorf("node is required")
	}
	var node model.ProxyNode
	if err := json.Unmarshal([]byte(req.NodeJSON), &node); err != nil {
		return nil, fmt.Errorf("invalid node JSON: %w", err)
	}
	if err := s.svc.UpdateOwnedNode(node); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiRemoveNode(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	if err := s.svc.RemoveOwnedNode(req.ID); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiAddSubscription(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.URL) == "" {
		return nil, fmt.Errorf("url is required")
	}
	sub, err := s.svc.AddSubscription(req.Name, req.URL, req.UserAgent)
	if err != nil {
		return nil, err
	}
	return data(sub)
}

func (s *Server) apiRemoveSubscription(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	if err := s.svc.RemoveSubscription(req.ID); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiImportNodes(r *http.Request, req apiRequest) (any, error) {
	if req.Content == "" {
		return nil, fmt.Errorf("content is required")
	}
	n, err := s.svc.ImportNodes(req.Content)
	if err != nil {
		return nil, err
	}
	return map[string]any{"imported": n}, nil
}

func (s *Server) apiRefresh(r *http.Request, req apiRequest) (any, error) {
	results, err := s.svc.Refresh(req.ID)
	if err != nil {
		return nil, err
	}
	return data(results)
}

func (s *Server) apiExportBegin(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.Target) == "" {
		return nil, fmt.Errorf("target is required")
	}
	regions, err := parseServiceRegions(req.ServiceRegions)
	if err != nil {
		return nil, err
	}
	if len(regions) != 0 && !req.Strict {
		return nil, fmt.Errorf("service-regions requires strict")
	}

	target := model.ClientTarget(req.Target)
	var result service.ExportBeginResult
	if req.Strict {
		result, err = s.svc.BeginExportStrictWithServiceRegions(target, req.protocols(), req.nodeIDs(), req.Scheme, req.preferRuleSets(), req.PlanDigest, regions)
	} else {
		result, err = s.svc.BeginExport(target, req.protocols(), req.nodeIDs(), req.Scheme, req.preferRuleSets(), req.PlanDigest, service.ParseNodeIDs(req.AcceptDegradations))
	}
	if err != nil {
		return nil, err
	}
	return data(result)
}

func (s *Server) apiExportRead(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" || req.Offset == nil || *req.Offset < 0 {
		return nil, fmt.Errorf("id and a valid offset are required")
	}
	result, err := s.svc.ReadExport(req.ID, *req.Offset)
	if err != nil {
		return nil, err
	}
	return data(result)
}

func (s *Server) apiExportDiscard(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	if err := s.svc.DiscardExport(req.ID); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiPreflightExport(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.Target) == "" {
		return nil, fmt.Errorf("target is required")
	}
	regions, err := parseServiceRegions(req.ServiceRegions)
	if err != nil {
		return nil, err
	}
	if len(regions) != 0 && !req.Strict {
		return nil, fmt.Errorf("service-regions requires strict")
	}

	target := model.ClientTarget(req.Target)
	var result generator.PreflightResult
	if req.Strict {
		result, err = s.svc.PreflightExportStrictWithServiceRegions(target, req.protocols(), req.nodeIDs(), req.Scheme, req.preferRuleSets(), regions)
	} else {
		result, err = s.svc.PreflightExportWithOptions(target, req.protocols(), req.nodeIDs(), req.Scheme, req.preferRuleSets())
	}
	if err != nil {
		return nil, err
	}
	return data(result)
}

func (s *Server) apiCapabilities(r *http.Request, req apiRequest) (any, error) {
	return data(generator.TargetCapabilities())
}

func (s *Server) apiSchemes(r *http.Request, req apiRequest) (any, error) {
	summaries, err := s.svc.SchemeSummaries()
	if err != nil {
		return nil, err
	}
	return data(summaries)
}

func (s *Server) apiSchemeDetail(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	scheme, err := s.svc.Scheme(req.ID)
	if err != nil {
		return nil, err
	}
	return data(scheme)
}

func (s *Server) apiAddScheme(r *http.Request, req apiRequest) (any, error) {
	if req.Config == "" && req.SourceURL == "" {
		return nil, fmt.Errorf("config is required")
	}

	var (
		scheme model.RuleScheme
		err    error
	)
	if req.Config != "" {
		scheme, err = s.svc.AddScheme(req.Name, req.Config, req.SourceURL)
	} else {
		scheme, err = s.svc.AddSchemeFromURL(req.Name, req.SourceURL)
	}
	if err != nil {
		return nil, err
	}

	// The frontend renders the summary shape, so answer with the new entry from
	// the summary list rather than the full scheme.
	summaries, err := s.svc.SchemeSummaries()
	if err != nil {
		return nil, err
	}
	for _, summary := range summaries {
		if summary.ID == scheme.ID {
			return data(summary)
		}
	}
	return nil, fmt.Errorf("imported scheme missing from summary")
}

func (s *Server) apiRefreshScheme(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	updated, failed, err := s.svc.RefreshSchemeRulesets(req.ID)
	if err != nil {
		return nil, err
	}
	return data(map[string]int{"updated": updated, "failed": failed})
}

func (s *Server) apiRemoveScheme(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" {
		return nil, fmt.Errorf("id is required")
	}
	if err := s.svc.RemoveScheme(req.ID); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiRenameScheme(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.ID) == "" || strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("id and name are required")
	}
	if err := s.svc.RenameScheme(req.ID, req.Name); err != nil {
		return nil, err
	}
	return ok()
}

func (s *Server) apiLinks(r *http.Request, req apiRequest) (any, error) {
	results, err := s.svc.Links(req.protocols(), req.nodeIDs())
	if err != nil {
		return nil, err
	}
	return data(results)
}

// apiShareCreate builds a LAN-reachable subscription URL.
//
// The CLI hardcodes 127.0.0.1 because it runs next to the plugins that consume
// the URL. A console operator is on another machine, so the URL has to carry
// the host they are already talking to.
func (s *Server) apiShareCreate(r *http.Request, req apiRequest) (any, error) {
	if strings.TrimSpace(req.Destination) == "" {
		return nil, fmt.Errorf("destination is required")
	}
	regions, err := parseServiceRegions(req.ServiceRegions)
	if err != nil {
		return nil, err
	}
	if len(regions) != 0 && !req.Strict {
		return nil, fmt.Errorf("service-regions requires strict")
	}

	nodeIDs := req.nodeIDs()
	var result service.ShareResult
	if req.Strict {
		result, err = s.svc.CreateLocalShareStrictWithServiceRegions(req.Destination, nodeIDs, req.Scheme, req.preferRuleSets(), req.PlanDigest, regions)
	} else {
		result, err = s.svc.CreateLocalShareWithConsent(req.Destination, nodeIDs, req.Scheme, req.preferRuleSets(), req.PlanDigest, service.ParseNodeIDs(req.AcceptDegradations))
	}
	if err != nil {
		return nil, err
	}

	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	return data(map[string]any{
		"url":      scheme + "://" + r.Host + "/share/v1/" + result.Token,
		"included": result.Included,
		"skipped":  result.Skipped,
	})
}

func (s *Server) apiShareRevoke(r *http.Request, req apiRequest) (any, error) {
	if err := s.svc.RevokeLocalShare(); err != nil {
		return nil, err
	}
	return ok()
}

func parseServiceRegions(raw string) (map[string]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	regions := make(map[string]string)
	if err := json.Unmarshal([]byte(raw), &regions); err != nil || regions == nil {
		return nil, fmt.Errorf("service-regions must be a JSON object")
	}
	return regions, nil
}
