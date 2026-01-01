package ingestion

import (
	"context"
	"fmt"
	"sync"
	"time"

	"cloud-cost-observability/internal/domain"
	"cloud-cost-observability/internal/storage"
)

// Orchestrator gerencia workers independentes para cada provedor
type Orchestrator struct {
	providers   []domain.CloudProvider
	storage     storage.Repository
	workerPool  *WorkerPool
	rateLimiter *RateLimiter
}

func NewOrchestrator(providers []domain.CloudProvider, storage storage.Repository, maxWorkers int) *Orchestrator {
	return &Orchestrator{
		providers:   providers,
		storage:     storage,
		workerPool:  NewWorkerPool(maxWorkers),
		rateLimiter: NewRateLimiter(),
	}
}

// Start inicia o processo de ingestão assíncrona
func (o *Orchestrator) Start(ctx context.Context) error {
	var wg sync.WaitGroup

	for _, provider := range o.providers {
		wg.Add(1)
		
		// Cada provedor roda em seu próprio worker
		go func(p domain.CloudProvider) {
			defer wg.Done()
			o.ingestProvider(ctx, p)
		}(provider)
	}

	wg.Wait()
	return nil
}

func (o *Orchestrator) ingestProvider(ctx context.Context, provider domain.CloudProvider) {
	// Respeita o rate limit específico do provedor
	limiter := o.rateLimiter.GetLimiter(provider.GetProviderType())
	
	if err := limiter.Wait(ctx); err != nil {
		return
	}

	period := domain.TimePeriod{
		Start: time.Now().AddDate(0, 0, -1), // Último dia
		End:   time.Now(),
	}

	recordsChan, err := provider.FetchUsageData(ctx, period)
	if err != nil {
		return
	}

	// Processa records em batches para otimizar inserção no ClickHouse
	batch := make([]domain.UsageRecord, 0, 1000)
	
	for record := range recordsChan {
		batch = append(batch, record)

		if len(batch) >= 1000 {
			if err := o.storage.BatchInsert(ctx, batch); err != nil {
				// Log error mas continua
			}
			batch = batch[:0] // Reset batch
		}
	}

	// Insere registros restantes
	if len(batch) > 0 {
		o.storage.BatchInsert(ctx, batch)
	}
}

// WorkerPool controla concorrência
type WorkerPool struct {
	maxWorkers int
	semaphore  chan struct{}
}

func NewWorkerPool(maxWorkers int) *WorkerPool {
	return &WorkerPool{
		maxWorkers: maxWorkers,
		semaphore:  make(chan struct{}, maxWorkers),
	}
}

func (wp *WorkerPool) Acquire() {
	wp.semaphore <- struct{}{}
}

func (wp *WorkerPool) Release() {
	<-wp.semaphore
}

// RateLimiter gerencia rate limits por provedor
type RateLimiter struct {
	limiters map[domain.ProviderType]*ProviderLimiter
	mu       sync.RWMutex
}

type ProviderLimiter struct {
	tokens    chan struct{}
	refillRate time.Duration
}

func NewRateLimiter() *RateLimiter {
	rl := &RateLimiter{
		limiters: make(map[domain.ProviderType]*ProviderLimiter),
	}

	// Configura rate limits específicos por provedor
	rl.limiters[domain.ProviderAWS] = &ProviderLimiter{
		tokens:     make(chan struct{}, 100), // 100 requests
		refillRate: time.Second,              // por segundo
	}
	rl.limiters[domain.ProviderGCP] = &ProviderLimiter{
		tokens:     make(chan struct{}, 300),
		refillRate: time.Minute, // GCP tem limites por minuto
	}
	rl.limiters[domain.ProviderAzure] = &ProviderLimiter{
		tokens:     make(chan struct{}, 200),
		refillRate: time.Second,
	}

	// Inicia refill automático
	for _, limiter := range rl.limiters {
		go limiter.refill()
	}

	return rl
}

func (rl *RateLimiter) GetLimiter(provider domain.ProviderType) *ProviderLimiter {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.limiters[provider]
}

func (pl *ProviderLimiter) Wait(ctx context.Context) error {
	select {
	case pl.tokens <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (pl *ProviderLimiter) refill() {
	ticker := time.NewTicker(pl.refillRate)
	defer ticker.Stop()

	for range ticker.C {
		// Drena tokens para refill
		for len(pl.tokens) > 0 {
			<-pl.tokens
		}
	}
}

// ScheduledIngestion gerencia ciclos de atualização por provedor
type ScheduledIngestion struct {
	orchestrator *Orchestrator
	schedules    map[domain.ProviderType]time.Duration
}

func NewScheduledIngestion(orchestrator *Orchestrator) *ScheduledIngestion {
	return &ScheduledIngestion{
		orchestrator: orchestrator,
		schedules: map[domain.ProviderType]time.Duration{
			domain.ProviderAWS:   24 * time.Hour, // AWS CUR atualiza diariamente
			domain.ProviderGCP:   6 * time.Hour,  // GCP pode ser mais frequente
			domain.ProviderAzure: 12 * time.Hour, // Azure atualiza 2x ao dia
		},
	}
}

func (si *ScheduledIngestion) Start(ctx context.Context) {
	for providerType, interval := range si.schedules {
		go si.scheduleProvider(ctx, providerType, interval)
	}
}

func (si *ScheduledIngestion) scheduleProvider(ctx context.Context, providerType domain.ProviderType, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			fmt.Printf("Starting scheduled ingestion for %s\n", providerType)
			si.orchestrator.Start(ctx)
		case <-ctx.Done():
			return
		}
	}
}
