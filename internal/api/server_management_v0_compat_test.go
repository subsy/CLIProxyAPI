package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/api/handlers/management"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/pluginhost"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

// The statuses come from each handler's own checks, so they show that the request
// got past authentication and reached the right handler. Only v0 answers list
// quota_probe, so it shows that the routes keep the v0 response format.
var managementV0CompatRequests = []struct {
	method, path, body string
	want               int
	contains           string
}{
	{http.MethodGet, "/v0/management/auth-files", "", http.StatusOK, `"quota_probe"`},
	{http.MethodGet, "/v0/management/auth-files/models?name=none", "", http.StatusOK, `"models"`},
	{http.MethodPost, "/v0/management/api-call", "{}", http.StatusBadRequest, "missing method"},
	{http.MethodPost, "/v0/management/reset-quota", "{}", http.StatusBadRequest, "auth_index is required"},
}

func registerManagementV0CompatAuth(t *testing.T, manager *auth.Manager) {
	t.Helper()
	if _, err := manager.Register(context.Background(), &auth.Auth{
		ID:         "probe-auth",
		FileName:   "probe.json",
		Provider:   "custom",
		Attributes: map[string]string{"runtime_only": "true"},
		Metadata:   map[string]any{"quota_probe": map[string]any{"url": "https://api.example.com/quota"}},
	}); err != nil {
		t.Fatal(err)
	}
}

func newManagementV0CompatServer(t *testing.T) *Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{AuthDir: t.TempDir()}
	cfg.RemoteManagement.SecretKey = "configured-secret"
	manager := auth.NewManager(nil, nil, nil)
	registerManagementV0CompatAuth(t, manager)
	h := management.NewHandlerWithoutConfigFilePath(cfg, manager)
	h.SetLocalPassword("test-password")
	s := &Server{cfg: cfg, engine: gin.New(), mgmt: h}
	s.managementRoutesEnabled.Store(true)
	return s
}

func serveManagementV0Compat(s *Server, method, path, body string, authorized bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:1234"
	if authorized {
		req.Header.Set("Authorization", "Bearer test-password")
	}
	recorder := httptest.NewRecorder()
	s.engine.ServeHTTP(recorder, req)
	return recorder
}

func expectManagementV0CompatRoutes(t *testing.T, s *Server) {
	t.Helper()
	for _, r := range managementV0CompatRequests {
		if got := serveManagementV0Compat(s, r.method, r.path, r.body, true); got.Code != r.want || !strings.Contains(got.Body.String(), r.contains) {
			t.Errorf("%s %s: status=%d body=%s, want %d and %q", r.method, r.path, got.Code, got.Body.String(), r.want, r.contains)
		}
		if got := serveManagementV0Compat(s, r.method, r.path, r.body, false); got.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a key: status=%d want=401", r.method, r.path, got.Code)
		}
	}
}

func expectManagementV0CompatRoutesDisabled(t *testing.T, s *Server) {
	t.Helper()
	for _, r := range managementV0CompatRequests {
		if got := serveManagementV0Compat(s, r.method, r.path, r.body, true); got.Code != http.StatusNotFound {
			t.Errorf("%s %s with management disabled: status=%d want=404", r.method, r.path, got.Code)
		}
	}
}

func TestManagementV0CompatRoutes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		register func(*Server)
	}{
		{"upstream without v0", func(s *Server) {
			s.registerManagementV8Routes()
			s.registerManagementV0CompatRoutes()
		}},
		{"upstream with some v0 routes", func(s *Server) {
			s.engine.GET("/v0/management/auth-files", s.managementAvailabilityMiddleware(), s.mgmt.Middleware(), s.mgmt.ListAuthFiles)
			s.registerManagementV0CompatRoutes()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newManagementV0CompatServer(t)
			tc.register(s)
			expectManagementV0CompatRoutes(t, s)
			s.managementRoutesEnabled.Store(false)
			expectManagementV0CompatRoutesDisabled(t, s)
		})
	}
}

// Once upstream has no v0 routes, these fail if a merge drops the call that
// registers the compatibility routes, at startup or when a reload sets the secret.
func TestManagementV0CompatRoutesOnServer(t *testing.T) {
	t.Setenv("MANAGEMENT_PASSWORD", "")
	withSecret := func(cfg config.Config, secret string) *config.Config {
		cfg.RemoteManagement.SecretKey = secret
		return &cfg
	}

	t.Run("secret at startup", func(t *testing.T) {
		s := newTestServerWithConfig(t, withSecret(config.Config{}, "configured-secret"))
		s.mgmt.SetLocalPassword("test-password")
		registerManagementV0CompatAuth(t, s.handlers.AuthManager)
		expectManagementV0CompatRoutes(t, s)
	})

	t.Run("secret set, removed and set again by reloads", func(t *testing.T) {
		s := newTestServerWithConfig(t, &config.Config{})
		s.mgmt.SetLocalPassword("test-password")
		registerManagementV0CompatAuth(t, s.handlers.AuthManager)
		base := *s.getConfig()
		expectManagementV0CompatRoutesDisabled(t, s)
		s.UpdateClients(withSecret(base, "configured-secret"))
		expectManagementV0CompatRoutes(t, s)
		s.UpdateClients(withSecret(base, ""))
		expectManagementV0CompatRoutesDisabled(t, s)
		s.UpdateClients(withSecret(base, "configured-secret"))
		expectManagementV0CompatRoutes(t, s)
	})
}

// A plugin loaded before the secret is set must not keep a route that the
// compatibility routes take over.
func TestManagementV0CompatRoutesReservePluginRoutes(t *testing.T) {
	s := newManagementV0CompatServer(t)
	enabled := true
	s.cfg.Plugins = config.PluginsConfig{Enabled: true, Dir: t.TempDir(), Configs: map[string]config.PluginInstanceConfig{"alpha": {Enabled: &enabled, Priority: 10}}}
	s.mgmt.SetConfig(s.cfg)
	handler := v8TestManagementHandlerFunc(func(context.Context, pluginapi.ManagementRequest) (pluginapi.ManagementResponse, error) {
		return pluginapi.ManagementResponse{StatusCode: http.StatusOK, Body: []byte("plugin")}, nil
	})
	s.pluginHost = pluginhost.New()
	s.pluginHost.RegisterPluginWithPriorityForTest("alpha", 10, pluginapi.Plugin{
		SchemaVersion: pluginabi.SchemaVersionRawManagementResponse,
		Capabilities: pluginapi.Capabilities{ManagementAPI: &v8TestManagementPlugin{routes: []pluginapi.ManagementRoute{
			{Method: http.MethodGet, Path: "/auth-files", Handler: handler},
			{Method: http.MethodGet, Path: "/example/ok", Handler: handler},
		}}},
	})
	s.mgmt.SetPluginHost(s.pluginHost)
	s.refreshPluginManagementRoutes()
	s.registerManagementV8Routes()

	const taken, kept = "/v0/management/auth-files", "/v0/management/example/ok"
	listing := func() string {
		return serveManagementV0Compat(s, http.MethodGet, "/v8/management/plugins", "", true).Body.String()
	}
	if got := listing(); !strings.Contains(got, taken) || !strings.Contains(got, kept) {
		t.Fatalf("before the compatibility routes: want both plugin routes listed, got %s", got)
	}
	s.registerManagementV0CompatRoutes()
	if got := listing(); strings.Contains(got, taken) || !strings.Contains(got, kept) {
		t.Fatalf("after the compatibility routes: want only %s listed, got %s", kept, got)
	}
}
