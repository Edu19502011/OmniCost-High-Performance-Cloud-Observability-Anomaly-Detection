module cloud-cost-observability

go 1.21

require (
	github.com/ClickHouse/clickhouse-go/v2 v2.15.0
	github.com/aws/aws-sdk-go-v2 v1.24.0
	github.com/aws/aws-sdk-go-v2/config v1.26.1
	github.com/aws/aws-sdk-go-v2/service/s3 v1.47.5
	github.com/hashicorp/vault/api v1.10.0
	cloud.google.com/go/bigquery v1.57.1
	github.com/Azure/azure-sdk-for-go/sdk/azidentity v1.4.0
	github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/consumption v1.1.0
	github.com/xitongsys/parquet-go v1.6.2
	github.com/xitongsys/parquet-go-source v0.0.0-20220315005136-aec0fe3e777c
	github.com/redis/go-redis/v9 v9.3.0
	github.com/prometheus/client_golang v1.17.0
	github.com/gorilla/mux v1.8.1
	github.com/rs/cors v1.10.1
	go.uber.org/zap v1.26.0
)
