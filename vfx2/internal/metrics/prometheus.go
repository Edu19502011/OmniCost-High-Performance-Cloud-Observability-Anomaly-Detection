package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Métricas Prometheus para observabilidade completa
var (
	// Ingestão
	RecordsIngested = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_records_ingested_total",
			Help: "Total number of cost records ingested",
		},
		[]string{"provider", "account_id"},
	)

	IngestionDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "cost_ingestion_duration_seconds",
			Help:    "Duration of cost data ingestion",
			Buckets: prometheus.ExponentialBuckets(0.1, 2, 10),
		},
		[]string{"provider"},
	)

	IngestionErrors = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_ingestion_errors_total",
			Help: "Total number of ingestion errors",
		},
		[]string{"provider", "error_type"},
	)

	// API
	APIRequests = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_api_requests_total",
			Help: "Total number of API requests",
		},
		[]string{"method", "endpoint", "status"},
	)

	APILatency = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "cost_api_latency_seconds",
			Help:    "API request latency",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 12),
		},
		[]string{"method", "endpoint"},
	)

	// Queries
	QueryDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "cost_query_duration_seconds",
			Help:    "Duration of database queries",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 10),
		},
		[]string{"query_type"},
	)

	QueryErrors = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_query_errors_total",
			Help: "Total number of query errors",
		},
		[]string{"query_type"},
	)

	// Cache
	CacheHits = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_cache_hits_total",
			Help: "Total number of cache hits",
		},
		[]string{"cache_type"},
	)

	CacheMisses = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_cache_misses_total",
			Help: "Total number of cache misses",
		},
		[]string{"cache_type"},
	)

	// Anomalias
	AnomaliesDetected = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_anomalies_detected_total",
			Help: "Total number of cost anomalies detected",
		},
		[]string{"severity", "account_id"},
	)

	// Recomendações
	RecommendationsGenerated = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_recommendations_generated_total",
			Help: "Total number of cost optimization recommendations",
		},
		[]string{"type", "priority"},
	)

	PotentialSavings = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "cost_potential_savings_dollars",
			Help: "Potential cost savings from recommendations",
		},
		[]string{"account_id", "recommendation_type"},
	)

	// Custos
	TotalCost = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "cost_total_dollars",
			Help: "Total cloud costs",
		},
		[]string{"provider", "account_id", "service"},
	)

	DailyCost = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "cost_daily_dollars",
			Help: "Daily cloud costs",
		},
		[]string{"account_id"},
	)

	// Worker Pool
	ActiveWorkers = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "cost_active_workers",
			Help: "Number of active worker goroutines",
		},
	)

	QueuedJobs = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "cost_queued_jobs",
			Help: "Number of jobs waiting in queue",
		},
	)

	// Rate Limiting
	RateLimitHits = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "cost_rate_limit_hits_total",
			Help: "Total number of rate limit hits",
		},
		[]string{"provider"},
	)

	// Sistema
	SystemHealth = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "cost_system_health",
			Help: "System health status (1=healthy, 0=unhealthy)",
		},
		[]string{"component"},
	)
)

// Timer helper para medir duração
type Timer struct {
	start time.Time
	hist  prometheus.Observer
}

func NewTimer(hist prometheus.Observer) *Timer {
	return &Timer{
		start: time.Now(),
		hist:  hist,
	}
}

func (t *Timer) ObserveDuration() {
	t.hist.Observe(time.Since(t.start).Seconds())
}

// Middleware para métricas de API
func RecordAPIMetrics(method, endpoint string, statusCode int, duration time.Duration) {
	APIRequests.WithLabelValues(method, endpoint, string(rune(statusCode))).Inc()
	APILatency.WithLabelValues(method, endpoint).Observe(duration.Seconds())
}

// Helper para registrar ingestão
func RecordIngestion(provider, accountID string, count int, duration time.Duration, err error) {
	if err != nil {
		IngestionErrors.WithLabelValues(provider, "ingestion_failed").Inc()
	} else {
		RecordsIngested.WithLabelValues(provider, accountID).Add(float64(count))
		IngestionDuration.WithLabelValues(provider).Observe(duration.Seconds())
	}
}

// Helper para cache
func RecordCacheAccess(cacheType string, hit bool) {
	if hit {
		CacheHits.WithLabelValues(cacheType).Inc()
	} else {
		CacheMisses.WithLabelValues(cacheType).Inc()
	}
}
