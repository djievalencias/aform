package monitoring

import (
	"time"

	"github.com/gin-gonic/gin"
)

func PrometheusMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		method := c.Request.Method

		requestSize := int(c.Request.ContentLength)
		if requestSize < 0 {
			requestSize = 0
		}

		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}

		httpRequestsInFlight.WithLabelValues(method).Inc()

		defer func() {
			httpRequestsInFlight.WithLabelValues(method).Dec()

			duration := time.Since(start).Seconds()

			responseSize := c.Writer.Size()
			if responseSize < 0 {
				responseSize = 0
			}

			recordRequestMetrics(path, method, c.Writer.Status(), duration, responseSize, requestSize)
		}()

		c.Next()
	}
}
