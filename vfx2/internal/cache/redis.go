package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisCache implementa cache distribuído para queries frequentes
type RedisCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisCache(addr string, password string, db int, ttl time.Duration) (*RedisCache, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           db,
		PoolSize:     100,
		MinIdleConns: 10,
		MaxRetries:   3,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return &RedisCache{
		client: client,
		ttl:    ttl,
	}, nil
}

// Get busca valor do cache
func (rc *RedisCache) Get(ctx context.Context, key string, dest interface{}) error {
	val, err := rc.client.Get(ctx, key).Result()
	if err == redis.Nil {
		return ErrCacheMiss
	}
	if err != nil {
		return err
	}

	return json.Unmarshal([]byte(val), dest)
}

// Set armazena valor no cache
func (rc *RedisCache) Set(ctx context.Context, key string, value interface{}) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return rc.client.Set(ctx, key, data, rc.ttl).Err()
}

// SetWithTTL armazena com TTL customizado
func (rc *RedisCache) SetWithTTL(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return rc.client.Set(ctx, key, data, ttl).Err()
}

// Delete remove chave do cache
func (rc *RedisCache) Delete(ctx context.Context, key string) error {
	return rc.client.Del(ctx, key).Err()
}

// InvalidatePattern invalida todas as chaves que correspondem ao padrão
func (rc *RedisCache) InvalidatePattern(ctx context.Context, pattern string) error {
	iter := rc.client.Scan(ctx, 0, pattern, 0).Iterator()
	
	var keys []string
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	
	if err := iter.Err(); err != nil {
		return err
	}

	if len(keys) > 0 {
		return rc.client.Del(ctx, keys...).Err()
	}

	return nil
}

// GetOrSet busca no cache ou executa função e armazena resultado
func (rc *RedisCache) GetOrSet(ctx context.Context, key string, dest interface{}, fn func() (interface{}, error)) error {
	// Tenta buscar do cache
	err := rc.Get(ctx, key, dest)
	if err == nil {
		return nil // Cache hit
	}
	if err != ErrCacheMiss {
		return err
	}

	// Cache miss - executa função
	result, err := fn()
	if err != nil {
		return err
	}

	// Armazena no cache
	if err := rc.Set(ctx, key, result); err != nil {
		// Log error mas não falha
		return nil
	}

	// Copia resultado para dest
	data, _ := json.Marshal(result)
	return json.Unmarshal(data, dest)
}

// Increment incrementa contador atomicamente
func (rc *RedisCache) Increment(ctx context.Context, key string) (int64, error) {
	return rc.client.Incr(ctx, key).Result()
}

// GetMulti busca múltiplas chaves de uma vez
func (rc *RedisCache) GetMulti(ctx context.Context, keys []string) (map[string]interface{}, error) {
	if len(keys) == 0 {
		return make(map[string]interface{}), nil
	}

	pipe := rc.client.Pipeline()
	cmds := make(map[string]*redis.StringCmd)

	for _, key := range keys {
		cmds[key] = pipe.Get(ctx, key)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil, err
	}

	results := make(map[string]interface{})
	for key, cmd := range cmds {
		val, err := cmd.Result()
		if err == nil {
			var data interface{}
			if err := json.Unmarshal([]byte(val), &data); err == nil {
				results[key] = data
			}
		}
	}

	return results, nil
}

// SetMulti armazena múltiplas chaves de uma vez
func (rc *RedisCache) SetMulti(ctx context.Context, items map[string]interface{}) error {
	pipe := rc.client.Pipeline()

	for key, value := range items {
		data, err := json.Marshal(value)
		if err != nil {
			continue
		}
		pipe.Set(ctx, key, data, rc.ttl)
	}

	_, err := pipe.Exec(ctx)
	return err
}

// CacheKey gera chave de cache consistente
func CacheKey(parts ...string) string {
	key := "cost:"
	for i, part := range parts {
		if i > 0 {
			key += ":"
		}
		key += part
	}
	return key
}

var ErrCacheMiss = fmt.Errorf("cache miss")

// Close fecha conexão com Redis
func (rc *RedisCache) Close() error {
	return rc.client.Close()
}

// Stats retorna estatísticas do cache
func (rc *RedisCache) Stats(ctx context.Context) (map[string]interface{}, error) {
	info, err := rc.client.Info(ctx, "stats").Result()
	if err != nil {
		return nil, err
	}

	return map[string]interface{}{
		"info": info,
	}, nil
}
