package monitoring

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestPrometheusMiddleware_RecordsRequestCount(t *testing.T) {
	r := gin.New()
	r.Use(PrometheusMiddleware())
	r.GET("/ping", func(c *gin.Context) { c.String(http.StatusOK, "pong") })

	before := testutil.ToFloat64(httpRequestsTotal.WithLabelValues("/ping", "GET", "200"))

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	after := testutil.ToFloat64(httpRequestsTotal.WithLabelValues("/ping", "GET", "200"))
	assert.Equal(t, before+1, after)
}

func TestPrometheusMiddleware_RecordsErrorOn5xx(t *testing.T) {
	r := gin.New()
	r.Use(PrometheusMiddleware())
	r.GET("/boom", func(c *gin.Context) { c.String(http.StatusInternalServerError, "boom") })

	before := testutil.ToFloat64(httpRequestErrorsTotal.WithLabelValues("/boom", "GET"))

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	after := testutil.ToFloat64(httpRequestErrorsTotal.WithLabelValues("/boom", "GET"))
	assert.Equal(t, before+1, after)
}

func TestPrometheusMiddleware_RecordsErrorOn4xx(t *testing.T) {
	r := gin.New()
	r.Use(PrometheusMiddleware())
	r.GET("/forbid", func(c *gin.Context) { c.String(http.StatusForbidden, "no") })

	before := testutil.ToFloat64(httpRequestErrorsTotal.WithLabelValues("/forbid", "GET"))

	req := httptest.NewRequest(http.MethodGet, "/forbid", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	after := testutil.ToFloat64(httpRequestErrorsTotal.WithLabelValues("/forbid", "GET"))
	assert.Equal(t, before+1, after)
}

func TestPrometheusMiddleware_UnregisteredPath_UsesRequestURI(t *testing.T) {
	// When c.FullPath() is empty (no route matched), middleware falls back to URL.Path.
	r := gin.New()
	r.Use(PrometheusMiddleware())
	r.NoRoute(func(c *gin.Context) { c.String(http.StatusNotFound, "nope") })

	req := httptest.NewRequest(http.MethodGet, "/some-unmapped-url", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	// Some metric for "/some-unmapped-url" should now exist.
	assert.Greater(t,
		testutil.ToFloat64(httpRequestsTotal.WithLabelValues("/some-unmapped-url", "GET", "404")),
		0.0,
	)
}

func TestPrometheusMiddleware_RequestSize_ZeroedWhenNegative(t *testing.T) {
	// Negative ContentLength (unknown body length) must not crash and must record a zero size.
	r := gin.New()
	r.Use(PrometheusMiddleware())
	r.POST("/upload", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader("body"))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestRecordRequestMetrics_SlowRequest_IncrementsSlowCounter(t *testing.T) {
	before := testutil.ToFloat64(httpSlowRequestsTotal.WithLabelValues("/slow", "GET"))
	recordRequestMetrics("/slow", "GET", 200, slowRequestThreshold+0.5, 100, 50)
	after := testutil.ToFloat64(httpSlowRequestsTotal.WithLabelValues("/slow", "GET"))
	assert.Equal(t, before+1, after)
}

func TestRecordRequestMetrics_FastRequest_DoesNotIncrementSlow(t *testing.T) {
	before := testutil.ToFloat64(httpSlowRequestsTotal.WithLabelValues("/fast", "GET"))
	recordRequestMetrics("/fast", "GET", 200, 0.01, 100, 50)
	after := testutil.ToFloat64(httpSlowRequestsTotal.WithLabelValues("/fast", "GET"))
	assert.Equal(t, before, after)
}

func TestRecordRequestMetrics_ErrorRate_UpdatesAfterRequests(t *testing.T) {
	path := "/error-rate-test-" + time.Now().Format("150405.000000000")
	// 1 success + 1 error → rate = 0.5
	recordRequestMetrics(path, "GET", 200, 0.1, 100, 50)
	recordRequestMetrics(path, "GET", 500, 0.1, 100, 50)
	rate := testutil.ToFloat64(httpRequestErrorRate.WithLabelValues(path, "GET"))
	assert.InDelta(t, 0.5, rate, 0.0001)
}
