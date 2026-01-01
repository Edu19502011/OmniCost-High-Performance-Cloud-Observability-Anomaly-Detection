package main

import (
	"net/http"
	"time"

	"cloud-cost-observability/api/handlers"
	"cloud-cost-observability/internal/metrics"
	
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/cors"
)

func setupRouter(costHandler *handlers.CostHandler) http.Handler {
	r := mux.NewRouter()

	// Middleware de métricas
	r.Use(metricsMiddleware)
	r.Use(loggingMiddleware)

	// Health check
	r.HandleFunc("/health", healthCheckHandler).Methods("GET")
	r.HandleFunc("/ready", readinessHandler).Methods("GET")

	// API v1
	api := r.PathPrefix("/api/v1").Subrouter()
	
	// Custos
	api.HandleFunc("/costs/by-service", costHandler.GetCostByService).Methods("GET")
	api.HandleFunc("/costs/trend", costHandler.GetCostTrend).Methods("GET")
	api.HandleFunc("/costs/summary", costHandler.GetCostSummary).Methods("GET")
	api.HandleFunc("/costs/comparison", costHandler.GetCostComparison).Methods("GET")
	
	// Anomalias
	api.HandleFunc("/anomalies", costHandler.GetAnomalies).Methods("GET")
	
	// Recomendações
	api.HandleFunc("/recommendations", costHandler.GetRecommendations).Methods("GET")
	
	// Previsões
	api.HandleFunc("/forecast", costHandler.GetCostForecast).Methods("GET")

	// Métricas Prometheus
	r.Handle("/metrics", promhttp.Handler())

	// CORS
	corsHandler := cors.New(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	})

	return corsHandler.Handler(r)
}

func metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		
		// Wrapper para capturar status code
		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		
		next.ServeHTTP(wrapped, r)
		
		duration := time.Since(start)
		metrics.RecordAPIMetrics(r.Method, r.URL.Path, wrapped.statusCode, duration)
	})
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		// Log request (usar zap em produção)
		_ = start
	})
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"healthy"}`))
}

func readinessHandler(w http.ResponseWriter, r *http.Request) {
	// Verificar dependências (ClickHouse, Redis, Vault)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(`{"status":"ready"}`))
}
