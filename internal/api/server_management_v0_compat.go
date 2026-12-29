package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// registerManagementV0CompatRoutes keeps the /v0/management routes that released
// clients still call after upstream removes the v0 API. It adds only routes that
// are missing, because gin panics when a route is registered twice, so it must run
// after every other management route is registered.
//
// This belongs to the fork, not upstream. Once no client calls these routes, delete
// this file, its test and the defer in registerManagementRoutes.
func (s *Server) registerManagementV0CompatRoutes() {
	const prefix = "/v0/management"
	existing := s.registeredManagementRouteKeys()
	group := s.engine.Group(prefix, s.managementAvailabilityMiddleware(), s.mgmt.Middleware())
	added := false
	for _, route := range []struct {
		method, path string
		handler      gin.HandlerFunc
	}{
		{http.MethodGet, "/auth-files", s.mgmt.ListAuthFiles},
		{http.MethodGet, "/auth-files/models", s.mgmt.GetAuthFileModels},
		{http.MethodPost, "/api-call", s.mgmt.APICall},
		{http.MethodPost, "/reset-quota", s.mgmt.ResetQuota},
	} {
		if _, ok := existing[route.method+" "+prefix+route.path]; ok {
			continue
		}
		group.Handle(route.method, route.path, route.handler)
		added = true
	}
	if added && s.pluginHost != nil {
		s.pluginHost.UpdateReservedManagementRoutes(s.registeredManagementRouteKeys())
	}
}
