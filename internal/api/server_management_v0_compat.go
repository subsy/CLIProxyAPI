package api

// registerManagementV0CompatRoutes keeps the /v0/management routes that released
// clients still call now that upstream has removed the v0 API. Upstream still
// reserves them, so no plugin can take them. If upstream registers one of them
// again, gin panics at startup and in the tests; drop it here then.
//
// This belongs to the fork, not upstream. Once no client calls these routes, delete
// this file, its test and the defer in registerManagementRoutes, and restore
// upstream's TestV0OnlyServesPluginRoutes.
func (s *Server) registerManagementV0CompatRoutes() {
	group := s.engine.Group("/v0/management", s.managementAvailabilityMiddleware(), s.mgmt.Middleware())
	group.GET("/auth-files", s.mgmt.ListAuthFiles)
	group.GET("/auth-files/models", s.mgmt.GetAuthFileModels)
	group.POST("/api-call", s.mgmt.APICall)
	group.POST("/reset-quota", s.mgmt.ResetQuota)
}
