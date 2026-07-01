package monitoring

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewPrometheus_Default_BindsTo9091(t *testing.T) {
	p := NewPrometheus()
	require.NotNil(t, p)
	assert.Equal(t, ":9091", p.srv.Addr)
}

func TestNewPrometheus_WithPromHTTP_ServesMetrics(t *testing.T) {
	p := NewPrometheus(WithPromHTTP())

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	p.mx.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "http_request")
}

func TestNewPrometheus_WithoutPromHTTP_MetricsRouteUnregistered(t *testing.T) {
	p := NewPrometheus()

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	p.mx.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestNewPrometheus_WithHostEnv_AppliesEnvOverride(t *testing.T) {
	t.Setenv("MONITORING_HOST", "127.0.0.1:9999")
	p := NewPrometheus(WithHostEnv())
	assert.Equal(t, "127.0.0.1:9999", p.srv.Addr)
}

func TestNewPrometheus_WithHostEnv_EmptyKeepsDefault(t *testing.T) {
	t.Setenv("MONITORING_HOST", "")
	p := NewPrometheus(WithHostEnv())
	assert.Equal(t, ":9091", p.srv.Addr)
}

func TestNewPrometheus_NilConfigsAreSkipped(t *testing.T) {
	// A nil PrometheusConfig must be ignored, not panic.
	require.NotPanics(t, func() {
		NewPrometheus(nil, WithPromHTTP(), nil)
	})
}
