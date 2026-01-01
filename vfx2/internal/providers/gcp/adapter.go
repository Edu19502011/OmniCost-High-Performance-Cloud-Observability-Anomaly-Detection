package gcp

import (
	"context"
	"fmt"
	"time"

	"cloud-cost-observability/internal/domain"
	"cloud.google.com/go/bigquery"
	"google.golang.org/api/iterator"
)

type GCPProvider struct {
	client      *bigquery.Client
	projectID   string
	datasetID   string
	tableID     string
}

func NewGCPProvider(ctx context.Context, projectID, datasetID, tableID string) (*GCPProvider, error) {
	client, err := bigquery.NewClient(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("failed to create BigQuery client: %w", err)
	}

	return &GCPProvider{
		client:    client,
		projectID: projectID,
		datasetID: datasetID,
		tableID:   tableID,
	}, nil
}

func (p *GCPProvider) GetProviderType() domain.ProviderType {
	return domain.ProviderGCP
}

func (p *GCPProvider) ValidateCredentials(ctx context.Context) error {
	_, err := p.client.Dataset(p.datasetID).Table(p.tableID).Metadata(ctx)
	return err
}

// FetchUsageData usa streaming do BigQuery para processar grandes volumes
func (p *GCPProvider) FetchUsageData(ctx context.Context, period domain.TimePeriod) (<-chan domain.UsageRecord, error) {
	recordsChan := make(chan domain.UsageRecord, 100)

	go func() {
		defer close(recordsChan)

		query := p.client.Query(fmt.Sprintf(`
			SELECT
				billing_account_id,
				service.description as service_name,
				project.id as project_id,
				location.region,
				sku.description as sku_description,
				cost,
				currency,
				usage.amount as usage_amount,
				usage.unit as usage_unit,
				usage_start_time,
				labels
			FROM %s.%s.%s
			WHERE usage_start_time BETWEEN @start AND @end
			ORDER BY usage_start_time DESC
		`, p.projectID, p.datasetID, p.tableID))

		query.Parameters = []bigquery.QueryParameter{
			{Name: "start", Value: period.Start},
			{Name: "end", Value: period.End},
		}

		// Stream results para não carregar tudo na memória
		it, err := query.Read(ctx)
		if err != nil {
			return
		}

		for {
			var row GCPBillingRecord
			err := it.Next(&row)
			if err == iterator.Done {
				break
			}
			if err != nil {
				continue
			}

			normalized, err := p.NormalizeSchema(row)
			if err != nil {
				continue
			}

			select {
			case recordsChan <- *normalized:
			case <-ctx.Done():
				return
			}
		}
	}()

	return recordsChan, nil
}

type GCPBillingRecord struct {
	BillingAccountID string
	ServiceName      string
	ProjectID        string
	Region           string
	SKUDescription   string
	Cost             float64
	Currency         string
	UsageAmount      float64
	UsageUnit        string
	UsageStartTime   time.Time
	Labels           []bigquery.Value
}

func (p *GCPProvider) NormalizeSchema(raw interface{}) (*domain.UsageRecord, error) {
	gcpRecord, ok := raw.(GCPBillingRecord)
	if !ok {
		return nil, fmt.Errorf("invalid record type")
	}

	tags := make(map[string]string)
	for _, label := range gcpRecord.Labels {
		if labelMap, ok := label.(map[string]interface{}); ok {
			if key, ok := labelMap["key"].(string); ok {
				if value, ok := labelMap["value"].(string); ok {
					tags[key] = value
				}
			}
		}
	}

	return &domain.UsageRecord{
		ID:          fmt.Sprintf("gcp-%s-%d", gcpRecord.ProjectID, gcpRecord.UsageStartTime.Unix()),
		Provider:    domain.ProviderGCP,
		AccountID:   gcpRecord.BillingAccountID,
		ServiceName: gcpRecord.ServiceName,
		ResourceID:  gcpRecord.ProjectID,
		Region:      gcpRecord.Region,
		UsageType:   gcpRecord.SKUDescription,
		Cost:        gcpRecord.Cost,
		Currency:    gcpRecord.Currency,
		UsageAmount: gcpRecord.UsageAmount,
		UsageUnit:   gcpRecord.UsageUnit,
		Timestamp:   gcpRecord.UsageStartTime,
		Tags:        tags,
	}, nil
}
