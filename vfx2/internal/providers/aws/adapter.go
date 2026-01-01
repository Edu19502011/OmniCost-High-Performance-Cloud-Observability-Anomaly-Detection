package aws

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"cloud-cost-observability/internal/domain"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/xitongsys/parquet-go-source/local"
	"github.com/xitongsys/parquet-go/reader"
)

type AWSProvider struct {
	s3Client    *s3.Client
	bucketName  string
	reportPath  string
	accountID   string
	credentials aws.Credentials
}

func NewAWSProvider(ctx context.Context, bucketName, reportPath, accountID string, creds aws.Credentials) (*AWSProvider, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithCredentialsProvider(
		aws.CredentialsProviderFunc(func(ctx context.Context) (aws.Credentials, error) {
			return creds, nil
		}),
	))
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	return &AWSProvider{
		s3Client:    s3.NewFromConfig(cfg),
		bucketName:  bucketName,
		reportPath:  reportPath,
		accountID:   accountID,
		credentials: creds,
	}, nil
}

func (p *AWSProvider) GetProviderType() domain.ProviderType {
	return domain.ProviderAWS
}

func (p *AWSProvider) ValidateCredentials(ctx context.Context) error {
	_, err := p.s3Client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(p.bucketName),
	})
	return err
}

// FetchUsageData implementa stream processing para não estourar memória
func (p *AWSProvider) FetchUsageData(ctx context.Context, period domain.TimePeriod) (<-chan domain.UsageRecord, error) {
	recordsChan := make(chan domain.UsageRecord, 100)

	go func() {
		defer close(recordsChan)

		// Lista objetos no S3 (CUR files)
		listOutput, err := p.s3Client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
			Bucket: aws.String(p.bucketName),
			Prefix: aws.String(p.reportPath),
		})
		if err != nil {
			return
		}

		// Processa cada arquivo Parquet em stream
		for _, obj := range listOutput.Contents {
			if err := p.processParquetFile(ctx, *obj.Key, recordsChan); err != nil {
				continue // Log error mas continua processando
			}
		}
	}()

	return recordsChan, nil
}

func (p *AWSProvider) processParquetFile(ctx context.Context, key string, output chan<- domain.UsageRecord) error {
	// Download do S3
	result, err := p.s3Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(p.bucketName),
		Key:    aws.String(key),
	})
	if err != nil {
		return err
	}
	defer result.Body.Close()

	// Salva temporariamente para leitura do Parquet
	tmpFile := fmt.Sprintf("/tmp/cur_%d.parquet", time.Now().Unix())
	fr, err := local.NewLocalFileReader(tmpFile)
	if err != nil {
		return err
	}
	defer fr.Close()

	// Stream processing do Parquet
	pr, err := reader.NewParquetReader(fr, new(AWSCURRecord), 4)
	if err != nil {
		return err
	}
	defer pr.ReadStop()

	// Lê em batches para controlar memória
	batchSize := int64(1000)
	for {
		records := make([]AWSCURRecord, batchSize)
		num, err := pr.Read(&records)
		if err == io.EOF || num == 0 {
			break
		}

		for i := 0; i < int(num); i++ {
			normalized, err := p.NormalizeSchema(records[i])
			if err != nil {
				continue
			}
			
			select {
			case output <- *normalized:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}

	return nil
}

// AWSCURRecord representa o schema do Cost and Usage Report
type AWSCURRecord struct {
	LineItemUsageAccountId   string  `parquet:"name=line_item_usage_account_id, type=BYTE_ARRAY, convertedtype=UTF8"`
	LineItemProductCode      string  `parquet:"name=line_item_product_code, type=BYTE_ARRAY, convertedtype=UTF8"`
	LineItemResourceId       string  `parquet:"name=line_item_resource_id, type=BYTE_ARRAY, convertedtype=UTF8"`
	ProductRegion            string  `parquet:"name=product_region, type=BYTE_ARRAY, convertedtype=UTF8"`
	LineItemUsageType        string  `parquet:"name=line_item_usage_type, type=BYTE_ARRAY, convertedtype=UTF8"`
	LineItemBlendedCost      float64 `parquet:"name=line_item_blended_cost, type=DOUBLE"`
	LineItemUsageAmount      float64 `parquet:"name=line_item_usage_amount, type=DOUBLE"`
	LineItemUsageStartDate   string  `parquet:"name=line_item_usage_start_date, type=BYTE_ARRAY, convertedtype=UTF8"`
	ResourceTags             string  `parquet:"name=resource_tags, type=BYTE_ARRAY, convertedtype=UTF8"`
}

func (p *AWSProvider) NormalizeSchema(raw interface{}) (*domain.UsageRecord, error) {
	awsRecord, ok := raw.(AWSCURRecord)
	if !ok {
		return nil, fmt.Errorf("invalid record type")
	}

	timestamp, _ := time.Parse(time.RFC3339, awsRecord.LineItemUsageStartDate)
	
	var tags map[string]string
	json.Unmarshal([]byte(awsRecord.ResourceTags), &tags)

	return &domain.UsageRecord{
		ID:          fmt.Sprintf("aws-%s-%d", awsRecord.LineItemResourceId, timestamp.Unix()),
		Provider:    domain.ProviderAWS,
		AccountID:   awsRecord.LineItemUsageAccountId,
		ServiceName: awsRecord.LineItemProductCode,
		ResourceID:  awsRecord.LineItemResourceId,
		Region:      awsRecord.ProductRegion,
		UsageType:   awsRecord.LineItemUsageType,
		Cost:        awsRecord.LineItemBlendedCost,
		Currency:    "USD",
		UsageAmount: awsRecord.LineItemUsageAmount,
		Timestamp:   timestamp,
		Tags:        tags,
	}, nil
}
