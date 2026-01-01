package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cloud-cost-observability/api/handlers"
	"cloud-cost-observability/internal/alerts"
	"cloud-cost-observability/internal/analytics"
	"cloud-cost-observability/internal/cache"
	"cloud-cost-observability/internal/distributed"
	"cloud-cost-observability/internal/domain"
	"cloud-cost-observability/internal/ingestion"
	"cloud-cost-observability/internal/metrics"
	"cloud-cost-observability/internal/providers/aws"
	"cloud-cost-observability/internal/providers/azure"
	"cloud-cost-observability/internal/providers/gcp"
	"cloud-cost-observability/internal/security"
	"cloud-cost-observability/internal/storage"
	
	"github.com/redis/go-redis/v9"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Inicializa Vault para gerenciamento de credenciais
	vaultAddr := getEnv("VAULT_ADDR", "http://localhost:8200")
	vaultToken := getEnv("VAULT_TOKEN", "")
	
	credManager, err := security.NewCredentialManager(vaultAddr, vaultToken)
	if err != nil {
		log.Fatalf("Failed to initialize credential manager: %v", err)
	}

	// Inicializa ClickHouse
	clickhouseAddr := getEnv("CLICKHOUSE_ADDR", "localhost:9000")
	clickhouseDB := getEnv("CLICKHOUSE_DB", "cost_observability")
	
	repo, err := storage.NewClickHouseRepository(clickhouseAddr, clickhouseDB)
	if err != nil {
		log.Fatalf("Failed to initialize ClickHouse: %v", err)
	}

	// Configura provedores
	providers := make([]domain.CloudProvider, 0)

	// AWS Provider
	if awsEnabled := getEnv("AWS_ENABLED", "false"); awsEnabled == "true" {
		awsConfig := domain.ProviderConfig{
			Type:      domain.ProviderAWS,
			VaultPath: "cloud-providers/aws",
			Region:    getEnv("AWS_REGION", "us-east-1"),
			AccountID: getEnv("AWS_ACCOUNT_ID", ""),
		}

		creds, err := credManager.GetProviderCredentials(ctx, awsConfig)
		if err != nil {
			log.Printf("Failed to get AWS credentials: %v", err)
		} else {
			awsProvider, err := aws.NewAWSProvider(
				ctx,
				creds["bucket_name"].(string),
				creds["report_path"].(string),
				awsConfig.AccountID,
				// Converter creds para aws.Credentials
				// awsCreds,
			)
			if err == nil {
				providers = append(providers, awsProvider)
				log.Println("AWS provider initialized")
			}
		}
	}

	// GCP Provider
	if gcpEnabled := getEnv("GCP_ENABLED", "false"); gcpEnabled == "true" {
		gcpConfig := domain.ProviderConfig{
			Type:      domain.ProviderGCP,
			VaultPath: "cloud-providers/gcp",
		}

		creds, err := credManager.GetProviderCredentials(ctx, gcpConfig)
		if err != nil {
			log.Printf("Failed to get GCP credentials: %v", err)
		} else {
			gcpProvider, err := gcp.NewGCPProvider(
				ctx,
				creds["project_id"].(string),
				creds["dataset_id"].(string),
				creds["table_id"].(string),
			)
			if err == nil {
				providers = append(providers, gcpProvider)
				log.Println("GCP provider initialized")
			}
		}
	}

	// Azure Provider
	if azureEnabled := getEnv("AZURE_ENABLED", "false"); azureEnabled == "true" {
		azureConfig := domain.ProviderConfig{
			Type:      domain.ProviderAzure,
			VaultPath: "cloud-providers/azure",
		}

		creds, err := credManager.GetProviderCredentials(ctx, azureConfig)
		if err != nil {
			log.Printf("Failed to get Azure credentials: %v", err)
		} else {
			azureProvider, err := azure.NewAzureProvider(
				ctx,
				creds["subscription_id"].(string),
			)
			if err == nil {
				providers = append(providers, azureProvider)
				log.Println("Azure provider initialized")
			}
		}
	}

	if len(providers) == 0 {
		log.Fatal("No cloud providers configured")
	}

	// Valida credenciais antes de iniciar
	policyValidator := security.NewPolicyValidator()
	for _, provider := range providers {
		if err := provider.ValidateCredentials(ctx); err != nil {
			log.Printf("Failed to validate %s credentials: %v", provider.GetProviderType(), err)
			continue
		}
		log.Printf("%s credentials validated successfully", provider.GetProviderType())
	}

	// Inicializa Redis para cache e coordenação distribuída
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	redisPassword := getEnv("REDIS_PASSWORD", "")
	
	redisClient := redis.NewClient(&redis.Options{
		Addr:     redisAddr,
		Password: redisPassword,
		DB:       0,
	})
	defer redisClient.Close()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}
	log.Println("Redis connected successfully")

	// Inicializa cache
	redisCache, err := cache.NewRedisCache(redisAddr, redisPassword, 0, 15*time.Minute)
	if err != nil {
		log.Fatalf("Failed to initialize cache: %v", err)
	}
	defer redisCache.Close()

	// Coordenação distribuída
	instanceID := fmt.Sprintf("cost-api-%d", time.Now().Unix())
	coordinator := distributed.NewDistributedCoordinator(redisClient, instanceID)
	leaderElection := distributed.NewLeaderElection(coordinator, "cost-ingestion")

	// Tenta se tornar líder
	go func() {
		if err := leaderElection.Campaign(ctx); err != nil {
			log.Printf("Failed to become leader: %v", err)
		} else {
			log.Println("This instance is now the leader")
		}
	}()

	// Inicializa orquestrador com worker pool
	maxWorkers := 10
	orchestrator := ingestion.NewOrchestrator(providers, repo, maxWorkers)

	// Inicia ingestão agendada (apenas no líder)
	scheduler := ingestion.NewScheduledIngestion(orchestrator)
	go func() {
		for {
			if leaderElection.IsLeader() {
				scheduler.Start(ctx)
			}
			time.Sleep(time.Minute)
		}
	}()

	// Inicializa sistema de alertas
	alertManager := alerts.NewAlertManager()
	
	// Adiciona canais de alerta
	if slackWebhook := getEnv("SLACK_WEBHOOK_URL", ""); slackWebhook != "" {
		alertManager.AddChannel(alerts.NewSlackChannel(slackWebhook, "Cost Observability"))
	}
	
	// Adiciona regras de alerta
	anomalyDetector := analytics.NewAnomalyDetector(repo, 2.5)
	for _, rule := range alerts.CreateDefaultRules(anomalyDetector, "default") {
		alertManager.AddRule(rule)
	}

	// Avalia regras periodicamente
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		
		for range ticker.C {
			if err := alertManager.EvaluateRules(ctx); err != nil {
				log.Printf("Error evaluating alert rules: %v", err)
			}
		}
	}()

	// Inicializa handlers HTTP
	costHandler := handlers.NewCostHandler(repo, redisCache)
	router := setupRouter(costHandler)

	// Inicia servidor HTTP
	port := getEnv("API_PORT", "8080")
	server := &http.Server{
		Addr:         ":" + port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Inicia servidor em goroutine
	go func() {
		log.Printf("Starting HTTP server on port %s", port)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	// Registra métricas de sistema
	metrics.SystemHealth.WithLabelValues("api").Set(1)
	metrics.SystemHealth.WithLabelValues("clickhouse").Set(1)
	metrics.SystemHealth.WithLabelValues("redis").Set(1)

	log.Println("Cost observability system started")
	log.Printf("Monitoring %d cloud providers", len(providers))
	log.Printf("API available at http://localhost:%s", port)
	log.Printf("Metrics available at http://localhost:%s/metrics", port)

	// Graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	<-sigChan
	log.Println("Shutting down gracefully...")
	
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	// Renuncia liderança
	if leaderElection.IsLeader() {
		leaderElection.Resign(shutdownCtx)
	}

	// Para servidor HTTP
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Error shutting down server: %v", err)
	}

	log.Println("Shutdown complete")
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
