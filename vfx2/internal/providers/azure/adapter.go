package azure

import (
	"context"
	"fmt"
	"time"

	"cloud-cost-observability/internal/domain"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/consumption/armconsumption"
)

type AzureProvider struct {
	client       *armconsumption.UsageDetailsClient
	subscriptionID string
}

func NewAzureProvider(ctx context.Context, subscriptionID string) (*AzureProvider, error) {
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create Azure credential: %w", err)
	}

	client, err := armconsumption.NewUsageDetailsClient(cred, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create consumption client: %w", err)
	}

	return &AzureProvider{
		client:         client,
		subscriptionID: subscriptionID,
	}, nil
}

func (p *AzureProvider) GetProviderType() domain.ProviderType {
	return domain.ProviderAzure
}

func (p *AzureProvider) ValidateCredentials(ctx context.Context) error {
	// Tenta listar usage details para validar credenciais
	scope := fmt.Sprintf("/subscriptions/%s", p.subscriptionID)
	pager := p.client.NewListPager(scope, nil)
	_, err := pager.NextPage(ctx)
	return err
}

func (p *AzureProvider) FetchUsageData(ctx context.Context, period domain.TimePeriod) (<-chan domain.UsageRecord, error) {
	recordsChan := make(chan domain.UsageRecord, 100)

	go func() {
		defer close(recordsChan)

		scope := fmt.Sprintf("/subscriptions/%s", p.subscriptionID)
		filter := fmt.Sprintf("properties/usageStart ge '%s' and properties/usageEnd le '%s'",
			period.Start.Format(time.RFC3339),
			period.End.Format(time.RFC3339))

		pager := p.client.NewListPager(scope, &armconsumption.UsageDetailsClientListOptions{
			Filter: &filter,
		})

		for pager.More() {
			page, err := pager.NextPage(ctx)
			if err != nil {
				return
			}

			for _, item := range page.Value {
				normalized, err := p.NormalizeSchema(item)
				if err != nil {
					continue
				}

				select {
				case recordsChan <- *normalized:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return recordsChan, nil
}

func (p *AzureProvider) NormalizeSchema(raw interface{}) (*domain.UsageRecord, error) {
	azureRecord, ok := raw.(*armconsumption.UsageDetail)
	if !ok {
		return nil, fmt.Errorf("invalid record type")
	}

	props := azureRecord.Properties
	
	tags := make(map[string]string)
	if props.Tags != nil {
		for k, v := range props.Tags {
			if v != nil {
				tags[k] = *v
			}
		}
	}

	var cost float64
	if props.Cost != nil {
		cost = *props.Cost
	}

	var usageAmount float64
	if props.Quantity != nil {
		usageAmount = *props.Quantity
	}

	return &domain.UsageRecord{
		ID:          *azureRecord.ID,
		Provider:    domain.ProviderAzure,
		AccountID:   p.subscriptionID,
		ServiceName: getStringValue(props.ConsumedService),
		ResourceID:  getStringValue(props.ResourceID),
		Region:      getStringValue(props.ResourceLocation),
		UsageType:   getStringValue(props.MeterCategory),
		Cost:        cost,
		Currency:    getStringValue(props.BillingCurrency),
		UsageAmount: usageAmount,
		UsageUnit:   getStringValue(props.UnitOfMeasure),
		Timestamp:   *props.Date,
		Tags:        tags,
	}, nil
}

func getStringValue(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}
