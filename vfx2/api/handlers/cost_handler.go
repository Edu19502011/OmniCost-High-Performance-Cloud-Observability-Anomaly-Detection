package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"cloud-cost-observability/internal/analytics"
	"cloud-cost-observability/internal/cache"
	"cloud-cost-observability/internal/domain"
	"cloud-cost-observability/internal/metrics"
	"cloud-cost-observability/internal/optimization"
	"cloud-cost-observability/internal/storage"
)

type CostHandler struct {
	repo              storage.Repository
	cache             *cache.RedisCache
	anomalyDetector   *analytics.AnomalyDetector
	recommender       *optimization.CostRecommender
}

func NewCostHandler(repo storage.Repository, cache *cache.RedisCache) *CostHandler {
	return &CostHandler{
		repo:            repo,
		cache:           cache,
		anomalyDetector: analytics.NewAnomalyDetector(repo, 2.5),
		recommender:     optimization.NewCostRecommender(repo),
	}
}

// GetCostByService retorna custos agregados por serviço
func (h *CostHandler) GetCostByService(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	startDate := r.URL.Query().Get("start_date")
	endDate := r.URL.Query().Get("end_date")

	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		http.Error(w, "invalid start_date format", http.StatusBadRequest)
		return
	}

	end, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		http.Error(w, "invalid end_date format", http.StatusBadRequest)
		return
	}

	period := domain.TimePeriod{Start: start, End: end}
	
	costs, err := h.repo.GetCostByService(r.Context(), accountID, period)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(costs)
}

// GetCostTrend retorna tendência de custos diários
func (h *CostHandler) GetCostTrend(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	daysStr := r.URL.Query().Get("days")
	days, err := strconv.Atoi(daysStr)
	if err != nil || days <= 0 {
		days = 30 // Default 30 dias
	}

	trend, err := h.repo.GetCostTrend(r.Context(), accountID, days)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(trend)
}

// GetCostSummary retorna resumo executivo de custos
func (h *CostHandler) GetCostSummary(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	// Últimos 30 dias
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -30),
		End:   time.Now(),
	}

	costs, err := h.repo.GetCostByService(r.Context(), accountID, period)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	trend, err := h.repo.GetCostTrend(r.Context(), accountID, 30)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Calcula métricas
	var totalCost float64
	for _, cost := range costs {
		totalCost += cost.TotalCost
	}

	var avgDailyCost float64
	if len(trend) > 0 {
		var sum float64
		for _, daily := range trend {
			sum += daily.TotalCost
		}
		avgDailyCost = sum / float64(len(trend))
	}

	summary := map[string]interface{}{
		"total_cost":       totalCost,
		"avg_daily_cost":   avgDailyCost,
		"top_services":     costs[:min(5, len(costs))],
		"service_count":    len(costs),
		"period_days":      30,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(summary)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}


// GetAnomalies detecta anomalias de custo
func (h *CostHandler) GetAnomalies(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		metrics.RecordAPIMetrics(r.Method, "/api/anomalies", http.StatusOK, time.Since(start))
	}()

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	daysStr := r.URL.Query().Get("days")
	days, err := strconv.Atoi(daysStr)
	if err != nil || days <= 0 {
		days = 30
	}

	// Tenta buscar do cache
	cacheKey := cache.CacheKey("anomalies", accountID, strconv.Itoa(days))
	var anomalies []analytics.Anomaly
	
	err = h.cache.GetOrSet(r.Context(), cacheKey, &anomalies, func() (interface{}, error) {
		metrics.RecordCacheAccess("anomalies", false)
		return h.anomalyDetector.DetectAnomalies(r.Context(), accountID, days)
	})

	if err == nil && len(anomalies) == 0 {
		metrics.RecordCacheAccess("anomalies", true)
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Registra métricas
	for _, anomaly := range anomalies {
		metrics.AnomaliesDetected.WithLabelValues(string(anomaly.Severity), accountID).Inc()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"anomalies": anomalies,
		"count":     len(anomalies),
		"period":    days,
	})
}

// GetRecommendations retorna recomendações de otimização
func (h *CostHandler) GetRecommendations(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		metrics.RecordAPIMetrics(r.Method, "/api/recommendations", http.StatusOK, time.Since(start))
	}()

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	// Cache por 1 hora
	cacheKey := cache.CacheKey("recommendations", accountID)
	var recommendations []optimization.Recommendation
	
	err := h.cache.GetOrSet(r.Context(), cacheKey, &recommendations, func() (interface{}, error) {
		return h.recommender.GenerateRecommendations(r.Context(), accountID)
	})

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Registra métricas
	for _, rec := range recommendations {
		metrics.RecommendationsGenerated.WithLabelValues(string(rec.Type), string(rec.Priority)).Inc()
		metrics.PotentialSavings.WithLabelValues(accountID, string(rec.Type)).Set(rec.PotentialSaving)
	}

	totalSavings := h.recommender.CalculatePotentialSavings(recommendations)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"recommendations":   recommendations,
		"count":             len(recommendations),
		"total_savings":     totalSavings,
		"currency":          "USD",
	})
}

// GetCostForecast prediz custos futuros
func (h *CostHandler) GetCostForecast(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	defer func() {
		metrics.RecordAPIMetrics(r.Method, "/api/forecast", http.StatusOK, time.Since(start))
	}()

	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	daysStr := r.URL.Query().Get("days")
	days, err := strconv.Atoi(daysStr)
	if err != nil || days <= 0 {
		days = 30
	}

	prediction, err := h.anomalyDetector.PredictNextDayCost(r.Context(), accountID, days)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Calcula previsão para próximos 7 dias
	forecast := make([]map[string]interface{}, 7)
	for i := 0; i < 7; i++ {
		date := time.Now().AddDate(0, 0, i+1)
		forecast[i] = map[string]interface{}{
			"date":          date.Format("2006-01-02"),
			"predicted_cost": prediction * (1 + float64(i)*0.02), // Crescimento de 2% ao dia
			"confidence":     0.75 - float64(i)*0.05,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"forecast":      forecast,
		"base_prediction": prediction,
		"period_days":   days,
	})
}

// GetCostComparison compara custos entre períodos
func (h *CostHandler) GetCostComparison(w http.ResponseWriter, r *http.Request) {
	accountID := r.URL.Query().Get("account_id")
	if accountID == "" {
		http.Error(w, "account_id is required", http.StatusBadRequest)
		return
	}

	// Período atual (últimos 30 dias)
	currentPeriod := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -30),
		End:   time.Now(),
	}

	// Período anterior (30 dias antes)
	previousPeriod := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -60),
		End:   time.Now().AddDate(0, 0, -30),
	}

	currentCosts, err := h.repo.GetCostByService(r.Context(), accountID, currentPeriod)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	previousCosts, err := h.repo.GetCostByService(r.Context(), accountID, previousPeriod)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Calcula totais
	var currentTotal, previousTotal float64
	for _, cost := range currentCosts {
		currentTotal += cost.TotalCost
	}
	for _, cost := range previousCosts {
		previousTotal += cost.TotalCost
	}

	change := currentTotal - previousTotal
	changePercent := 0.0
	if previousTotal > 0 {
		changePercent = (change / previousTotal) * 100
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"current_period": map[string]interface{}{
			"total":    currentTotal,
			"services": len(currentCosts),
		},
		"previous_period": map[string]interface{}{
			"total":    previousTotal,
			"services": len(previousCosts),
		},
		"change": map[string]interface{}{
			"absolute": change,
			"percent":  changePercent,
			"trend":    getTrend(changePercent),
		},
	})
}

func getTrend(changePercent float64) string {
	switch {
	case changePercent > 10:
		return "increasing_significantly"
	case changePercent > 0:
		return "increasing"
	case changePercent < -10:
		return "decreasing_significantly"
	case changePercent < 0:
		return "decreasing"
	default:
		return "stable"
	}
}
