package optimization

import (
	"context"
	"fmt"
	"time"

	"cloud-cost-observability/internal/domain"
	"cloud-cost-observability/internal/storage"
)

// CostRecommender gera recomendações de otimização de custos
type CostRecommender struct {
	repo storage.Repository
}

func NewCostRecommender(repo storage.Repository) *CostRecommender {
	return &CostRecommender{repo: repo}
}

type Recommendation struct {
	ID              string
	Type            RecommendationType
	Provider        domain.ProviderType
	ServiceName     string
	ResourceID      string
	CurrentCost     float64
	PotentialSaving float64
	Confidence      float64
	Priority        Priority
	Description     string
	ActionSteps     []string
	Impact          string
	RiskLevel       RiskLevel
}

type RecommendationType string

const (
	RecommendationRightSizing      RecommendationType = "right_sizing"
	RecommendationReservedInstance RecommendationType = "reserved_instance"
	RecommendationSpotInstance     RecommendationType = "spot_instance"
	RecommendationIdleResource     RecommendationType = "idle_resource"
	RecommendationStorageClass     RecommendationType = "storage_class"
	RecommendationRegionMigration  RecommendationType = "region_migration"
	RecommendationScheduling       RecommendationType = "scheduling"
)

type Priority string

const (
	PriorityLow      Priority = "low"
	PriorityMedium   Priority = "medium"
	PriorityHigh     Priority = "high"
	PriorityCritical Priority = "critical"
)

type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// GenerateRecommendations analisa padrões e gera recomendações
func (cr *CostRecommender) GenerateRecommendations(ctx context.Context, accountID string) ([]Recommendation, error) {
	var recommendations []Recommendation

	// 1. Detecta recursos ociosos
	idleRecs, err := cr.detectIdleResources(ctx, accountID)
	if err == nil {
		recommendations = append(recommendations, idleRecs...)
	}

	// 2. Analisa oportunidades de Reserved Instances
	riRecs, err := cr.analyzeReservedInstanceOpportunities(ctx, accountID)
	if err == nil {
		recommendations = append(recommendations, riRecs...)
	}

	// 3. Identifica recursos oversized
	rightSizeRecs, err := cr.identifyRightSizingOpportunities(ctx, accountID)
	if err == nil {
		recommendations = append(recommendations, rightSizeRecs...)
	}

	// 4. Analisa otimização de storage
	storageRecs, err := cr.analyzeStorageOptimization(ctx, accountID)
	if err == nil {
		recommendations = append(recommendations, storageRecs...)
	}

	// 5. Sugere scheduling para ambientes não-produção
	scheduleRecs, err := cr.suggestScheduling(ctx, accountID)
	if err == nil {
		recommendations = append(recommendations, scheduleRecs...)
	}

	return recommendations, nil
}

func (cr *CostRecommender) detectIdleResources(ctx context.Context, accountID string) ([]Recommendation, error) {
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -30),
		End:   time.Now(),
	}

	costs, err := cr.repo.GetCostByService(ctx, accountID, period)
	if err != nil {
		return nil, err
	}

	var recommendations []Recommendation

	for _, cost := range costs {
		// Heurística: recursos com custo constante mas baixo uso podem estar ociosos
		if cost.TotalCost > 100 && cost.RecordCount < 100 {
			rec := Recommendation{
				ID:              fmt.Sprintf("idle-%s-%d", cost.ServiceName, time.Now().Unix()),
				Type:            RecommendationIdleResource,
				ServiceName:     cost.ServiceName,
				CurrentCost:     cost.TotalCost,
				PotentialSaving: cost.TotalCost * 0.9, // 90% de economia
				Confidence:      0.75,
				Priority:        PriorityHigh,
				Description:     fmt.Sprintf("Resource %s appears to be idle or underutilized", cost.ServiceName),
				ActionSteps: []string{
					"Review resource utilization metrics",
					"Verify if resource is still needed",
					"Consider terminating or downsizing",
				},
				Impact:    "High cost reduction with minimal risk",
				RiskLevel: RiskLow,
			}
			recommendations = append(recommendations, rec)
		}
	}

	return recommendations, nil
}

func (cr *CostRecommender) analyzeReservedInstanceOpportunities(ctx context.Context, accountID string) ([]Recommendation, error) {
	// Analisa padrões de uso consistente que se beneficiariam de RIs
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, -3, 0), // 3 meses
		End:   time.Now(),
	}

	costs, err := cr.repo.GetCostByService(ctx, accountID, period)
	if err != nil {
		return nil, err
	}

	var recommendations []Recommendation

	for _, cost := range costs {
		// Heurística: uso consistente e alto custo = candidato a RI
		if cost.TotalCost > 1000 && cost.RecordCount > 2000 {
			monthlyCost := cost.TotalCost / 3
			riSaving := monthlyCost * 0.4 // 40% de economia típica com RI

			rec := Recommendation{
				ID:              fmt.Sprintf("ri-%s-%d", cost.ServiceName, time.Now().Unix()),
				Type:            RecommendationReservedInstance,
				ServiceName:     cost.ServiceName,
				CurrentCost:     monthlyCost,
				PotentialSaving: riSaving,
				Confidence:      0.85,
				Priority:        PriorityCritical,
				Description:     fmt.Sprintf("Consistent usage of %s qualifies for Reserved Instance savings", cost.ServiceName),
				ActionSteps: []string{
					"Analyze usage patterns for the last 90 days",
					"Purchase 1-year or 3-year Reserved Instances",
					"Consider Convertible RIs for flexibility",
				},
				Impact:    fmt.Sprintf("Save approximately $%.2f/month", riSaving),
				RiskLevel: RiskLow,
			}
			recommendations = append(recommendations, rec)
		}
	}

	return recommendations, nil
}

func (cr *CostRecommender) identifyRightSizingOpportunities(ctx context.Context, accountID string) ([]Recommendation, error) {
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -14),
		End:   time.Now(),
	}

	costs, err := cr.repo.GetCostByService(ctx, accountID, period)
	if err != nil {
		return nil, err
	}

	var recommendations []Recommendation

	for _, cost := range costs {
		// Heurística: alto custo com baixa frequência de uso
		avgCostPerRecord := cost.TotalCost / float64(cost.RecordCount)
		
		if avgCostPerRecord > 1.0 && cost.RecordCount > 0 {
			potentialSaving := cost.TotalCost * 0.3 // 30% de economia com right-sizing

			rec := Recommendation{
				ID:              fmt.Sprintf("rightsize-%s-%d", cost.ServiceName, time.Now().Unix()),
				Type:            RecommendationRightSizing,
				ServiceName:     cost.ServiceName,
				CurrentCost:     cost.TotalCost,
				PotentialSaving: potentialSaving,
				Confidence:      0.70,
				Priority:        PriorityMedium,
				Description:     fmt.Sprintf("%s may be oversized for current workload", cost.ServiceName),
				ActionSteps: []string{
					"Review CPU and memory utilization",
					"Test with smaller instance type in staging",
					"Gradually migrate to right-sized instances",
				},
				Impact:    fmt.Sprintf("Reduce costs by $%.2f while maintaining performance", potentialSaving),
				RiskLevel: RiskMedium,
			}
			recommendations = append(recommendations, rec)
		}
	}

	return recommendations, nil
}

func (cr *CostRecommender) analyzeStorageOptimization(ctx context.Context, accountID string) ([]Recommendation, error) {
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -30),
		End:   time.Now(),
	}

	costs, err := cr.repo.GetCostByService(ctx, accountID, period)
	if err != nil {
		return nil, err
	}

	var recommendations []Recommendation

	for _, cost := range costs {
		// Identifica serviços de storage
		if isStorageService(cost.ServiceName) && cost.TotalCost > 200 {
			potentialSaving := cost.TotalCost * 0.5 // 50% com storage classes mais baratas

			rec := Recommendation{
				ID:              fmt.Sprintf("storage-%s-%d", cost.ServiceName, time.Now().Unix()),
				Type:            RecommendationStorageClass,
				ServiceName:     cost.ServiceName,
				CurrentCost:     cost.TotalCost,
				PotentialSaving: potentialSaving,
				Confidence:      0.80,
				Priority:        PriorityHigh,
				Description:     "Storage data can be moved to cheaper storage classes",
				ActionSteps: []string{
					"Implement lifecycle policies",
					"Move infrequently accessed data to cold storage",
					"Enable intelligent tiering",
					"Delete old snapshots and backups",
				},
				Impact:    "Significant cost reduction with no performance impact",
				RiskLevel: RiskLow,
			}
			recommendations = append(recommendations, rec)
		}
	}

	return recommendations, nil
}

func (cr *CostRecommender) suggestScheduling(ctx context.Context, accountID string) ([]Recommendation, error) {
	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -7),
		End:   time.Now(),
	}

	costs, err := cr.repo.GetCostByService(ctx, accountID, period)
	if err != nil {
		return nil, err
	}

	var recommendations []Recommendation

	for _, cost := range costs {
		// Sugere scheduling para ambientes não-produção
		if cost.TotalCost > 500 {
			potentialSaving := cost.TotalCost * 0.65 // 65% economia com scheduling (off-hours)

			rec := Recommendation{
				ID:              fmt.Sprintf("schedule-%s-%d", cost.ServiceName, time.Now().Unix()),
				Type:            RecommendationScheduling,
				ServiceName:     cost.ServiceName,
				CurrentCost:     cost.TotalCost,
				PotentialSaving: potentialSaving,
				Confidence:      0.65,
				Priority:        PriorityMedium,
				Description:     "Non-production resources can be scheduled to run only during business hours",
				ActionSteps: []string{
					"Identify dev/test/staging environments",
					"Implement auto-start/stop schedules",
					"Run resources only during business hours (9am-6pm)",
					"Keep production resources running 24/7",
				},
				Impact:    "Save 65% on non-production environments",
				RiskLevel: RiskLow,
			}
			recommendations = append(recommendations, rec)
		}
	}

	return recommendations, nil
}

func isStorageService(serviceName string) bool {
	storageKeywords := []string{"S3", "EBS", "Storage", "Blob", "Disk", "Volume"}
	for _, keyword := range storageKeywords {
		if contains(serviceName, keyword) {
			return true
		}
	}
	return false
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > len(substr))
}

// CalculatePotentialSavings calcula economia total de todas as recomendações
func (cr *CostRecommender) CalculatePotentialSavings(recommendations []Recommendation) float64 {
	total := 0.0
	for _, rec := range recommendations {
		total += rec.PotentialSaving
	}
	return total
}
