package monitoring

import (
	"strconv"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const slowRequestThreshold = 1.0 // seconds

type pathStats struct {
	mu          sync.Mutex
	total       int64
	errors      int64
	durationSum float64
}

var pathStatsMap sync.Map

var (
	// httpLatency measures HTTP request latency with pre-calculated P50, P90, and P99 percentiles.
	httpLatency = promauto.NewSummaryVec(prometheus.SummaryOpts{
		Name: "http_request_duration_seconds",
		Help: "Pre-calculated latency percentiles (P50, P90, P99) for HTTP requests in seconds",
		Objectives: map[float64]float64{
			0.5:  0.05,
			0.9:  0.01,
			0.99: 0.001,
		},
	}, []string{"path", "method"})

	// httpLatencyAvg tracks the pre-calculated running average request latency per path and method.
	httpLatencyAvg = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "http_request_duration_avg_seconds",
		Help: "Pre-calculated average HTTP request latency in seconds per path and method",
	}, []string{"path", "method"})

	// httpRequestErrorsTotal counts HTTP error responses (4xx and 5xx) per path and method.
	httpRequestErrorsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_request_errors_total",
		Help: "Total number of HTTP error responses (4xx and 5xx) by path and method",
	}, []string{"path", "method"})

	// httpRequestErrorRate is the pre-calculated error rate (errors/total) per path and method.
	httpRequestErrorRate = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "http_request_error_rate",
		Help: "Pre-calculated HTTP error rate (errors/total) per path and method",
	}, []string{"path", "method"})

	// httpRequestsTotal counts all HTTP requests labeled by path, method, and HTTP status code.
	httpRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests by path, method, and status code",
	}, []string{"path", "method", "status_code"})

	// httpRequestsInFlight tracks the number of currently active HTTP requests by method.
	httpRequestsInFlight = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "Number of currently active HTTP requests by method",
	}, []string{"method"})

	// httpResponseSizeBytes measures response body size with pre-calculated P50, P90, P99.
	httpResponseSizeBytes = promauto.NewSummaryVec(prometheus.SummaryOpts{
		Name: "http_response_size_bytes",
		Help: "Pre-calculated percentiles of HTTP response body size in bytes",
		Objectives: map[float64]float64{
			0.5:  0.05,
			0.9:  0.01,
			0.99: 0.001,
		},
	}, []string{"path", "method"})

	// httpRequestSizeBytes measures incoming request body size with pre-calculated P50, P90, P99.
	httpRequestSizeBytes = promauto.NewSummaryVec(prometheus.SummaryOpts{
		Name: "http_request_size_bytes",
		Help: "Pre-calculated percentiles of HTTP request body size in bytes",
		Objectives: map[float64]float64{
			0.5:  0.05,
			0.9:  0.01,
			0.99: 0.001,
		},
	}, []string{"path", "method"})

	// httpSlowRequestsTotal counts requests exceeding the slow request threshold (1 second).
	httpSlowRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_slow_requests_total",
		Help: "Total number of HTTP requests exceeding 1 second response time",
	}, []string{"path", "method"})
)

// recordRequestMetrics updates all HTTP request metrics after a request completes.
func recordRequestMetrics(path, method string, statusCode int, duration float64, responseSize, requestSize int) {
	isError := statusCode >= 400

	httpLatency.WithLabelValues(path, method).Observe(duration)
	httpRequestsTotal.WithLabelValues(path, method, strconv.Itoa(statusCode)).Inc()
	httpResponseSizeBytes.WithLabelValues(path, method).Observe(float64(responseSize))
	httpRequestSizeBytes.WithLabelValues(path, method).Observe(float64(requestSize))

	// Initialize these counters to 0 on first use so they always appear in
	// /metrics output even before any errors or slow requests have occurred.
	httpRequestErrorsTotal.WithLabelValues(path, method).Add(0)
	httpSlowRequestsTotal.WithLabelValues(path, method).Add(0)

	if isError {
		httpRequestErrorsTotal.WithLabelValues(path, method).Inc()
	}

	if duration > slowRequestThreshold {
		httpSlowRequestsTotal.WithLabelValues(path, method).Inc()
	}

	key := path + "|" + method
	val, _ := pathStatsMap.LoadOrStore(key, &pathStats{})
	stats := val.(*pathStats)

	stats.mu.Lock()
	stats.total++
	if isError {
		stats.errors++
	}
	stats.durationSum += duration
	total := stats.total
	errors := stats.errors
	avg := stats.durationSum / float64(total)
	stats.mu.Unlock()

	httpLatencyAvg.WithLabelValues(path, method).Set(avg)
	httpRequestErrorRate.WithLabelValues(path, method).Set(float64(errors) / float64(total))
}
