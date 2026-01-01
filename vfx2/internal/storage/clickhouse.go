package storage

import (
	"context"
	"fmt"
	"time"

	"cloud-cost-observability/internal/domain"
	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

type Repository interface {
	BatchInsert(ctx context.Context, records []domain.UsageRecord) error
	GetCostByService(ctx context.Context, accountID string, period domain.TimePeriod) ([]ServiceCost, error)
	GetCostTrend(ctx context.Context, accountID string, days int) ([]DailyCost, error)
}

type ClickHouseRepository struct {
	conn driver.Conn
}

func NewClickHouseRepository(addr string, database string) (*ClickHouseRepository, error) {
	conn, err := clickhouse.Open(&clickhouse.Options{
		Addr: []string{addr},
		Auth: clickhouse.Auth{
			Database: database,
		},
		Settings: clickhouse.Settings{
			"max_execution_time": 60,
		},
		Compression: &clickhouse.Compression{
			Method: clickhouse.CompressionLZ4,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to ClickHouse: %w", err)
	}

	repo := &ClickHouseRepository{conn: conn}
	if err := repo.initSchema(); err != nil {
		return nil, err
	}

	return repo, nil
}

func (r *ClickHouseRepository) initSchema() error {
	ctx := context.Background()

	// Tabela principal com MergeTree otimizado para time-series
	createTableQuery := `
	CREATE TABLE IF NOT EXISTS usage_records (
		id String,
		provider LowCardinality(String),
		account_id String,
		service_name LowCardinality(String),
		resource_id String,
		region LowCardinality(String),
		usage_type String,
		cost Decimal(18, 6),
		currency LowCardinality(String),
		usage_amount Float64,
		usage_unit LowCardinality(String),
		timestamp DateTime,
		tags Map(String, String),
		date Date MATERIALIZED toDate(timestamp)
	) ENGINE = MergeTree()
	PARTITION BY toYYYYMM(date)
	ORDER BY (provider, account_id, service_name, timestamp)
	TTL date + INTERVAL 2 YEAR
	SETTINGS index_granularity = 8192
	`

	if err := r.conn.Exec(ctx, createTableQuery); err != nil {
		return fmt.Errorf("failed to create table: %w", err)
	}

	// Materialized View para agregação de custos por serviço (pré-calculado!)
	createMVQuery := `
	CREATE MATERIALIZED VIEW IF NOT EXISTS mv_daily_service_cost
	ENGINE = SummingMergeTree()
	PARTITION BY toYYYYMM(date)
	ORDER BY (provider, account_id, service_name, date)
	AS SELECT
		provider,
		account_id,
		service_name,
		toDate(timestamp) as date,
		sum(cost) as total_cost,
		count() as record_count
	FROM usage_records
	GROUP BY provider, account_id, service_name, date
	`

	if err := r.conn.Exec(ctx, createMVQuery); err != nil {
		return fmt.Errorf("failed to create materialized view: %w", err)
	}

	// Materialized View para tendências diárias
	createTrendMVQuery := `
	CREATE MATERIALIZED VIEW IF NOT EXISTS mv_daily_cost_trend
	ENGINE = SummingMergeTree()
	PARTITION BY toYYYYMM(date)
	ORDER BY (account_id, date)
	AS SELECT
		account_id,
		toDate(timestamp) as date,
		sum(cost) as total_cost,
		uniqExact(service_name) as service_count
	FROM usage_records
	GROUP BY account_id, date
	`

	return r.conn.Exec(ctx, createTrendMVQuery)
}

// BatchInsert usa batch insert nativo do ClickHouse para performance máxima
func (r *ClickHouseRepository) BatchInsert(ctx context.Context, records []domain.UsageRecord) error {
	if len(records) == 0 {
		return nil
	}

	batch, err := r.conn.PrepareBatch(ctx, "INSERT INTO usage_records")
	if err != nil {
		return fmt.Errorf("failed to prepare batch: %w", err)
	}

	for _, record := range records {
		err := batch.Append(
			record.ID,
			string(record.Provider),
			record.AccountID,
			record.ServiceName,
			record.ResourceID,
			record.Region,
			record.UsageType,
			record.Cost,
			record.Currency,
			record.UsageAmount,
			record.UsageUnit,
			record.Timestamp,
			record.Tags,
		)
		if err != nil {
			return fmt.Errorf("failed to append record: %w", err)
		}
	}

	if err := batch.Send(); err != nil {
		return fmt.Errorf("failed to send batch: %w", err)
	}

	return nil
}

type ServiceCost struct {
	ServiceName string
	TotalCost   float64
	RecordCount uint64
}

// GetCostByService usa a Materialized View pré-calculada (milissegundos!)
func (r *ClickHouseRepository) GetCostByService(ctx context.Context, accountID string, period domain.TimePeriod) ([]ServiceCost, error) {
	query := `
	SELECT 
		service_name,
		sum(total_cost) as total_cost,
		sum(record_count) as record_count
	FROM mv_daily_service_cost
	WHERE account_id = ?
		AND date BETWEEN ? AND ?
	GROUP BY service_name
	ORDER BY total_cost DESC
	LIMIT 100
	`

	rows, err := r.conn.Query(ctx, query, accountID, period.Start, period.End)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []ServiceCost
	for rows.Next() {
		var sc ServiceCost
		if err := rows.Scan(&sc.ServiceName, &sc.TotalCost, &sc.RecordCount); err != nil {
			return nil, err
		}
		results = append(results, sc)
	}

	return results, rows.Err()
}

type DailyCost struct {
	Date         time.Time
	TotalCost    float64
	ServiceCount uint64
}

func (r *ClickHouseRepository) GetCostTrend(ctx context.Context, accountID string, days int) ([]DailyCost, error) {
	query := `
	SELECT 
		date,
		sum(total_cost) as total_cost,
		max(service_count) as service_count
	FROM mv_daily_cost_trend
	WHERE account_id = ?
		AND date >= today() - INTERVAL ? DAY
	GROUP BY date
	ORDER BY date ASC
	`

	rows, err := r.conn.Query(ctx, query, accountID, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []DailyCost
	for rows.Next() {
		var dc DailyCost
		if err := rows.Scan(&dc.Date, &dc.TotalCost, &dc.ServiceCount); err != nil {
			return nil, err
		}
		results = append(results, dc)
	}

	return results, rows.Err()
}
