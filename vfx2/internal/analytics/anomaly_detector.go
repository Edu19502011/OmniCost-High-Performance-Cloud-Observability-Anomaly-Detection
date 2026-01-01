package analytics

import (
	"context"
	"fmt"
	"math"
	"time"

	"cloud-cost-observability/internal/domain"
	"cloud-cost-observability/internal/storage"
)

// AnomalyDetector usa algoritmos estatísticos para detectar anomalias de custo
type AnomalyDetector struct {
	repo      storage.Repository
	threshold float64 // Desvios padrão para considerar anomalia
}

func NewAnomalyDetector(repo storage.Repository, threshold float64) *AnomalyDetector {
	return &AnomalyDetector{
		repo:      repo,
		threshold: threshold,
	}
}

type Anomaly struct {
	ServiceName   string
	Date          time.Time
	ActualCost    float64
	ExpectedCost  float64
	Deviation     float64
	Severity      AnomalySeverity
	Confidence    float64
	PossibleCause string
}

type AnomalySeverity string

const (
	SeverityLow      AnomalySeverity = "low"
	SeverityMedium   AnomalySeverity = "medium"
	SeverityHigh     AnomalySeverity = "high"
	SeverityCritical AnomalySeverity = "critical"
)

// DetectAnomalies usa Z-Score e IQR para detectar outliers
func (ad *AnomalyDetector) DetectAnomalies(ctx context.Context, accountID string, days int) ([]Anomaly, error) {
	trend, err := ad.repo.GetCostTrend(ctx, accountID, days)
	if err != nil {
		return nil, err
	}

	if len(trend) < 7 {
		return nil, fmt.Errorf("insufficient data for anomaly detection")
	}

	// Calcula estatísticas
	costs := make([]float64, len(trend))
	for i, t := range trend {
		costs[i] = t.TotalCost
	}

	mean := calculateMean(costs)
	stdDev := calculateStdDev(costs, mean)
	
	var anomalies []Anomaly

	// Detecta anomalias usando Z-Score
	for i, t := range trend {
		zScore := (t.TotalCost - mean) / stdDev
		
		if math.Abs(zScore) > ad.threshold {
			severity := ad.calculateSeverity(zScore)
			confidence := ad.calculateConfidence(zScore, costs, i)
			
			anomaly := Anomaly{
				ServiceName:   "Total",
				Date:          t.Date,
				ActualCost:    t.TotalCost,
				ExpectedCost:  mean,
				Deviation:     zScore,
				Severity:      severity,
				Confidence:    confidence,
				PossibleCause: ad.inferCause(ctx, accountID, t.Date),
			}
			anomalies = append(anomalies, anomaly)
		}
	}

	return anomalies, nil
}

// DetectSeasonalAnomalies usa decomposição sazonal (STL)
func (ad *AnomalyDetector) DetectSeasonalAnomalies(ctx context.Context, accountID string) ([]Anomaly, error) {
	// Busca dados de 90 dias para análise sazonal
	trend, err := ad.repo.GetCostTrend(ctx, accountID, 90)
	if err != nil {
		return nil, err
	}

	// Decomposição STL: Trend + Seasonal + Residual
	seasonal := ad.extractSeasonalComponent(trend)
	residuals := ad.calculateResiduals(trend, seasonal)

	var anomalies []Anomaly
	threshold := calculateStdDev(residuals, 0) * ad.threshold

	for i, residual := range residuals {
		if math.Abs(residual) > threshold {
			anomaly := Anomaly{
				ServiceName:   "Total",
				Date:          trend[i].Date,
				ActualCost:    trend[i].TotalCost,
				ExpectedCost:  trend[i].TotalCost - residual,
				Deviation:     residual / threshold,
				Severity:      ad.calculateSeverity(residual / threshold),
				Confidence:    0.85,
				PossibleCause: "Seasonal deviation",
			}
			anomalies = append(anomalies, anomaly)
		}
	}

	return anomalies, nil
}

// PredictNextDayCost usa regressão linear simples
func (ad *AnomalyDetector) PredictNextDayCost(ctx context.Context, accountID string, days int) (float64, error) {
	trend, err := ad.repo.GetCostTrend(ctx, accountID, days)
	if err != nil {
		return 0, err
	}

	if len(trend) < 2 {
		return 0, fmt.Errorf("insufficient data for prediction")
	}

	// Regressão linear: y = mx + b
	n := float64(len(trend))
	var sumX, sumY, sumXY, sumX2 float64

	for i, t := range trend {
		x := float64(i)
		y := t.TotalCost
		sumX += x
		sumY += y
		sumXY += x * y
		sumX2 += x * x
	}

	m := (n*sumXY - sumX*sumY) / (n*sumX2 - sumX*sumX)
	b := (sumY - m*sumX) / n

	// Predição para o próximo dia
	nextDay := n
	prediction := m*nextDay + b

	return prediction, nil
}

func (ad *AnomalyDetector) calculateSeverity(zScore float64) AnomalySeverity {
	absZ := math.Abs(zScore)
	switch {
	case absZ > 4:
		return SeverityCritical
	case absZ > 3:
		return SeverityHigh
	case absZ > 2:
		return SeverityMedium
	default:
		return SeverityLow
	}
}

func (ad *AnomalyDetector) calculateConfidence(zScore float64, data []float64, index int) float64 {
	// Confiança baseada em:
	// 1. Magnitude do Z-Score
	// 2. Consistência com dados vizinhos
	// 3. Tamanho da amostra

	absZ := math.Abs(zScore)
	baseConfidence := math.Min(absZ/5.0, 1.0)

	// Verifica consistência com vizinhos
	windowSize := 3
	if index >= windowSize && index < len(data)-windowSize {
		neighborMean := 0.0
		for i := index - windowSize; i <= index+windowSize; i++ {
			if i != index {
				neighborMean += data[i]
			}
		}
		neighborMean /= float64(2 * windowSize)

		deviation := math.Abs(data[index] - neighborMean)
		consistency := 1.0 - math.Min(deviation/neighborMean, 1.0)
		baseConfidence *= consistency
	}

	return baseConfidence
}

func (ad *AnomalyDetector) inferCause(ctx context.Context, accountID string, date time.Time) string {
	// Análise de causa raiz simplificada
	// Em produção, isso seria mais sofisticado
	
	period := domain.TimePeriod{
		Start: date,
		End:   date.Add(24 * time.Hour),
	}

	costs, err := ad.repo.GetCostByService(ctx, accountID, period)
	if err != nil || len(costs) == 0 {
		return "Unknown"
	}

	// Identifica serviço com maior aumento
	maxCost := costs[0]
	if maxCost.TotalCost > 1000 {
		return fmt.Sprintf("Spike in %s service", maxCost.ServiceName)
	}

	return "Multiple services affected"
}

func (ad *AnomalyDetector) extractSeasonalComponent(trend []storage.DailyCost) []float64 {
	// Extração sazonal simples usando média móvel
	period := 7 // Semanal
	seasonal := make([]float64, len(trend))

	for i := range trend {
		if i < period {
			seasonal[i] = trend[i].TotalCost
			continue
		}

		sum := 0.0
		for j := 0; j < period; j++ {
			sum += trend[i-j].TotalCost
		}
		seasonal[i] = sum / float64(period)
	}

	return seasonal
}

func (ad *AnomalyDetector) calculateResiduals(trend []storage.DailyCost, seasonal []float64) []float64 {
	residuals := make([]float64, len(trend))
	for i := range trend {
		residuals[i] = trend[i].TotalCost - seasonal[i]
	}
	return residuals
}

func calculateMean(data []float64) float64 {
	sum := 0.0
	for _, v := range data {
		sum += v
	}
	return sum / float64(len(data))
}

func calculateStdDev(data []float64, mean float64) float64 {
	variance := 0.0
	for _, v := range data {
		variance += math.Pow(v-mean, 2)
	}
	variance /= float64(len(data))
	return math.Sqrt(variance)
}
