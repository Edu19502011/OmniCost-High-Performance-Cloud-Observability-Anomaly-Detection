package domain

import (
	"context"
	"time"
)

// CloudProvider define a interface abstrata para todos os provedores
type CloudProvider interface {
	FetchUsageData(ctx context.Context, period TimePeriod) (<-chan UsageRecord, error)
	NormalizeSchema(raw interface{}) (*UsageRecord, error)
	GetProviderType() ProviderType
	ValidateCredentials(ctx context.Context) error
}

type ProviderType string

const (
	ProviderAWS   ProviderType = "aws"
	ProviderGCP   ProviderType = "gcp"
	ProviderAzure ProviderType = "azure"
)

type TimePeriod struct {
	Start time.Time
	End   time.Time
}

// UsageRecord é o schema normalizado entre todos os provedores
type UsageRecord struct {
	ID            string    `json:"id"`
	Provider      ProviderType `json:"provider"`
	AccountID     string    `json:"account_id"`
	ServiceName   string    `json:"service_name"`
	ResourceID    string    `json:"resource_id"`
	Region        string    `json:"region"`
	UsageType     string    `json:"usage_type"`
	Cost          float64   `json:"cost"`
	Currency      string    `json:"currency"`
	UsageAmount   float64   `json:"usage_amount"`
	UsageUnit     string    `json:"usage_unit"`
	Timestamp     time.Time `json:"timestamp"`
	Tags          map[string]string `json:"tags"`
}

// ProviderConfig armazena credenciais de forma segura
type ProviderConfig struct {
	Type          ProviderType
	VaultPath     string // Caminho no Vault para buscar credenciais
	Region        string
	AccountID     string
	UpdateCycle   time.Duration // Ciclo de atualização específico do provedor
}
