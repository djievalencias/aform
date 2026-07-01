package monitoring

import (
	"log"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Prometheus struct {
	mx  *http.ServeMux
	srv *http.Server
}

func NewPrometheus(configs ...PrometheusConfig) *Prometheus {
	router := http.NewServeMux()
	p := &Prometheus{
		mx: router,
	}
	p.srv = &http.Server{
		Handler: p.mx,
		Addr:    ":9091",
	}
	for _, config := range configs {
		if config != nil {
			config(p)
		}
	}
	return p
}

type PrometheusConfig func(*Prometheus)

func WithPromHTTP() PrometheusConfig {
	return func(p *Prometheus) {
		p.mx.Handle("/metrics", promhttp.Handler())
	}
}

func WithHostEnv() PrometheusConfig {
	return func(p *Prometheus) {
		val := os.Getenv("MONITORING_HOST")
		if val != "" {
			p.srv.Addr = val
		}
	}
}

func (p *Prometheus) Monitor() {
	log.Printf("monitoring service is listening on %s", p.srv.Addr)
	if err := p.srv.ListenAndServe(); err != nil {
		log.Printf("monitoring server error: %v", err)
	}
}
