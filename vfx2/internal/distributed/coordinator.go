package distributed

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// DistributedCoordinator coordena múltiplas instâncias do serviço
type DistributedCoordinator struct {
	redis      *redis.Client
	instanceID string
	lockTTL    time.Duration
}

func NewDistributedCoordinator(redisClient *redis.Client, instanceID string) *DistributedCoordinator {
	return &DistributedCoordinator{
		redis:      redisClient,
		instanceID: instanceID,
		lockTTL:    30 * time.Second,
	}
}

// AcquireLock tenta adquirir lock distribuído
func (dc *DistributedCoordinator) AcquireLock(ctx context.Context, resource string) (bool, error) {
	lockKey := fmt.Sprintf("lock:%s", resource)
	
	success, err := dc.redis.SetNX(ctx, lockKey, dc.instanceID, dc.lockTTL).Result()
	if err != nil {
		return false, err
	}

	return success, nil
}

// ReleaseLock libera lock distribuído
func (dc *DistributedCoordinator) ReleaseLock(ctx context.Context, resource string) error {
	lockKey := fmt.Sprintf("lock:%s", resource)
	
	// Verifica se o lock pertence a esta instância
	owner, err := dc.redis.Get(ctx, lockKey).Result()
	if err != nil {
		return err
	}

	if owner != dc.instanceID {
		return fmt.Errorf("lock not owned by this instance")
	}

	return dc.redis.Del(ctx, lockKey).Err()
}

// RenewLock renova lock antes de expirar
func (dc *DistributedCoordinator) RenewLock(ctx context.Context, resource string) error {
	lockKey := fmt.Sprintf("lock:%s", resource)
	
	owner, err := dc.redis.Get(ctx, lockKey).Result()
	if err != nil {
		return err
	}

	if owner != dc.instanceID {
		return fmt.Errorf("lock not owned by this instance")
	}

	return dc.redis.Expire(ctx, lockKey, dc.lockTTL).Err()
}

// WithLock executa função com lock distribuído
func (dc *DistributedCoordinator) WithLock(ctx context.Context, resource string, fn func() error) error {
	// Tenta adquirir lock com retry
	maxRetries := 3
	for i := 0; i < maxRetries; i++ {
		acquired, err := dc.AcquireLock(ctx, resource)
		if err != nil {
			return err
		}

		if acquired {
			defer dc.ReleaseLock(ctx, resource)

			// Renova lock periodicamente
			renewCtx, cancel := context.WithCancel(ctx)
			defer cancel()

			go dc.renewLockPeriodically(renewCtx, resource)

			return fn()
		}

		// Aguarda antes de tentar novamente
		time.Sleep(time.Second * time.Duration(i+1))
	}

	return fmt.Errorf("failed to acquire lock after %d retries", maxRetries)
}

func (dc *DistributedCoordinator) renewLockPeriodically(ctx context.Context, resource string) {
	ticker := time.NewTicker(dc.lockTTL / 2)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if err := dc.RenewLock(ctx, resource); err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// LeaderElection implementa eleição de líder
type LeaderElection struct {
	coordinator *DistributedCoordinator
	leaderKey   string
	isLeader    bool
	mu          sync.RWMutex
}

func NewLeaderElection(coordinator *DistributedCoordinator, namespace string) *LeaderElection {
	return &LeaderElection{
		coordinator: coordinator,
		leaderKey:   fmt.Sprintf("leader:%s", namespace),
		isLeader:    false,
	}
}

// Campaign tenta se tornar líder
func (le *LeaderElection) Campaign(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			acquired, err := le.coordinator.AcquireLock(ctx, le.leaderKey)
			if err != nil {
				time.Sleep(time.Second)
				continue
			}

			if acquired {
				le.mu.Lock()
				le.isLeader = true
				le.mu.Unlock()

				// Mantém liderança
				go le.maintainLeadership(ctx)
				return nil
			}

			time.Sleep(5 * time.Second)
		}
	}
}

// IsLeader verifica se esta instância é líder
func (le *LeaderElection) IsLeader() bool {
	le.mu.RLock()
	defer le.mu.RUnlock()
	return le.isLeader
}

// Resign renuncia liderança
func (le *LeaderElection) Resign(ctx context.Context) error {
	le.mu.Lock()
	le.isLeader = false
	le.mu.Unlock()

	return le.coordinator.ReleaseLock(ctx, le.leaderKey)
}

func (le *LeaderElection) maintainLeadership(ctx context.Context) {
	ticker := time.NewTicker(le.coordinator.lockTTL / 2)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if err := le.coordinator.RenewLock(ctx, le.leaderKey); err != nil {
				le.mu.Lock()
				le.isLeader = false
				le.mu.Unlock()
				return
			}
		case <-ctx.Done():
			le.Resign(ctx)
			return
		}
	}
}

// DistributedQueue implementa fila distribuída
type DistributedQueue struct {
	redis     *redis.Client
	queueName string
}

func NewDistributedQueue(redisClient *redis.Client, queueName string) *DistributedQueue {
	return &DistributedQueue{
		redis:     redisClient,
		queueName: queueName,
	}
}

// Enqueue adiciona item na fila
func (dq *DistributedQueue) Enqueue(ctx context.Context, item string) error {
	return dq.redis.RPush(ctx, dq.queueName, item).Err()
}

// Dequeue remove item da fila (blocking)
func (dq *DistributedQueue) Dequeue(ctx context.Context, timeout time.Duration) (string, error) {
	result, err := dq.redis.BLPop(ctx, timeout, dq.queueName).Result()
	if err != nil {
		return "", err
	}

	if len(result) < 2 {
		return "", fmt.Errorf("invalid result")
	}

	return result[1], nil
}

// Size retorna tamanho da fila
func (dq *DistributedQueue) Size(ctx context.Context) (int64, error) {
	return dq.redis.LLen(ctx, dq.queueName).Result()
}

// Clear limpa a fila
func (dq *DistributedQueue) Clear(ctx context.Context) error {
	return dq.redis.Del(ctx, dq.queueName).Err()
}

// ShardManager gerencia sharding de dados
type ShardManager struct {
	shardCount int
	redis      *redis.Client
}

func NewShardManager(shardCount int, redisClient *redis.Client) *ShardManager {
	return &ShardManager{
		shardCount: shardCount,
		redis:      redisClient,
	}
}

// GetShard retorna o shard para uma chave
func (sm *ShardManager) GetShard(key string) int {
	hash := 0
	for _, c := range key {
		hash = hash*31 + int(c)
	}
	return (hash & 0x7FFFFFFF) % sm.shardCount
}

// GetShardKey retorna chave com prefixo de shard
func (sm *ShardManager) GetShardKey(key string) string {
	shard := sm.GetShard(key)
	return fmt.Sprintf("shard:%d:%s", shard, key)
}
