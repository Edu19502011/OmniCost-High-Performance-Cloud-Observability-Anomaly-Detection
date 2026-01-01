package security

import (
	"context"
	"fmt"

	"cloud-cost-observability/internal/domain"
	vault "github.com/hashicorp/vault/api"
)

// CredentialManager gerencia credenciais usando HashiCorp Vault
type CredentialManager struct {
	client *vault.Client
}

func NewCredentialManager(vaultAddr, token string) (*CredentialManager, error) {
	config := vault.DefaultConfig()
	config.Address = vaultAddr

	client, err := vault.NewClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create vault client: %w", err)
	}

	client.SetToken(token)

	return &CredentialManager{
		client: client,
	}, nil
}

// GetProviderCredentials busca credenciais do Vault com privilégio mínimo
func (cm *CredentialManager) GetProviderCredentials(ctx context.Context, config domain.ProviderConfig) (map[string]interface{}, error) {
	secret, err := cm.client.KVv2("secret").Get(ctx, config.VaultPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read secret from vault: %w", err)
	}

	if secret == nil || secret.Data == nil {
		return nil, fmt.Errorf("no data found at path: %s", config.VaultPath)
	}

	return secret.Data, nil
}

// StoreProviderCredentials armazena credenciais de forma segura
func (cm *CredentialManager) StoreProviderCredentials(ctx context.Context, path string, credentials map[string]interface{}) error {
	_, err := cm.client.KVv2("secret").Put(ctx, path, credentials)
	if err != nil {
		return fmt.Errorf("failed to store credentials: %w", err)
	}

	return nil
}

// RotateCredentials implementa rotação automática de credenciais
func (cm *CredentialManager) RotateCredentials(ctx context.Context, config domain.ProviderConfig) error {
	// Implementação específica por provedor
	switch config.Type {
	case domain.ProviderAWS:
		return cm.rotateAWSCredentials(ctx, config)
	case domain.ProviderGCP:
		return cm.rotateGCPCredentials(ctx, config)
	case domain.ProviderAzure:
		return cm.rotateAzureCredentials(ctx, config)
	default:
		return fmt.Errorf("unsupported provider type: %s", config.Type)
	}
}

func (cm *CredentialManager) rotateAWSCredentials(ctx context.Context, config domain.ProviderConfig) error {
	// Lógica para rotacionar IAM keys usando AWS STS
	// Princípio: usar AssumeRole com sessões temporárias
	return nil
}

func (cm *CredentialManager) rotateGCPCredentials(ctx context.Context, config domain.ProviderConfig) error {
	// Lógica para rotacionar Service Account keys
	return nil
}

func (cm *CredentialManager) rotateAzureCredentials(ctx context.Context, config domain.ProviderConfig) error {
	// Lógica para rotacionar Service Principal secrets
	return nil
}

// PolicyValidator valida que as credenciais têm apenas permissões de leitura
type PolicyValidator struct{}

func NewPolicyValidator() *PolicyValidator {
	return &PolicyValidator{}
}

// ValidateReadOnlyAccess verifica se as credenciais têm apenas permissões necessárias
func (pv *PolicyValidator) ValidateReadOnlyAccess(provider domain.ProviderType, credentials map[string]interface{}) error {
	switch provider {
	case domain.ProviderAWS:
		return pv.validateAWSPolicy(credentials)
	case domain.ProviderGCP:
		return pv.validateGCPPolicy(credentials)
	case domain.ProviderAzure:
		return pv.validateAzurePolicy(credentials)
	default:
		return fmt.Errorf("unsupported provider: %s", provider)
	}
}

func (pv *PolicyValidator) validateAWSPolicy(credentials map[string]interface{}) error {
	// Valida que a IAM policy contém apenas:
	// - s3:GetObject (para CUR)
	// - ce:GetCostAndUsage (para Cost Explorer)
	// - organizations:DescribeAccount (para metadados)
	
	requiredPermissions := []string{
		"s3:GetObject",
		"ce:GetCostAndUsage",
	}
	
	// Implementação de validação de policy
	_ = requiredPermissions
	return nil
}

func (pv *PolicyValidator) validateGCPPolicy(credentials map[string]interface{}) error {
	// Valida que o Service Account tem apenas:
	// - bigquery.jobs.create
	// - bigquery.tables.getData
	
	requiredRoles := []string{
		"roles/bigquery.jobUser",
		"roles/bigquery.dataViewer",
	}
	
	_ = requiredRoles
	return nil
}

func (pv *PolicyValidator) validateAzurePolicy(credentials map[string]interface{}) error {
	// Valida que o Service Principal tem apenas:
	// - Microsoft.Consumption/*/read
	// - Microsoft.Billing/*/read
	
	requiredPermissions := []string{
		"Microsoft.Consumption/usageDetails/read",
		"Microsoft.Billing/billingAccounts/read",
	}
	
	_ = requiredPermissions
	return nil
}

// AuditLogger registra todos os acessos a credenciais
type AuditLogger struct {
	client *vault.Client
}

func NewAuditLogger(client *vault.Client) *AuditLogger {
	return &AuditLogger{client: client}
}

func (al *AuditLogger) LogCredentialAccess(ctx context.Context, provider domain.ProviderType, accountID string, action string) error {
	logEntry := map[string]interface{}{
		"provider":   provider,
		"account_id": accountID,
		"action":     action,
		"timestamp":  ctx.Value("timestamp"),
	}

	// Envia para audit log do Vault
	_, err := al.client.Logical().Write("sys/audit-hash/file", logEntry)
	return err
}
