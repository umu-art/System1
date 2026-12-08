package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

const (
	// abortTimeout — сколько ждём отмены многочастной загрузки, когда контекст запроса уже отменён.
	abortTimeout = 10 * time.Second
	// partSize — размер части многочастной загрузки, файл меньше уходит одним запросом.
	partSize = 5 << 20
	// partConcurrency — сколько частей одного файла загружается параллельно.
	partConcurrency = 2
)

// Config — подключение к S3-хранилищу содержимого файлов.
type Config struct {
	Endpoint  string
	Region    string
	Bucket    string
	AccessKey string
	SecretKey string
}

// Client хранит содержимое файлов в одном бакете S3.
type Client struct {
	s3       *s3.Client
	transfer *transfermanager.Client
	bucket   string
}

func New(cfg Config) *Client {
	c := s3.New(s3.Options{
		Region:                     cfg.Region,
		BaseEndpoint:               aws.String(cfg.Endpoint),
		UsePathStyle:               true,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	tm := transfermanager.New(c, func(o *transfermanager.Options) {
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.FailTimeout = abortTimeout
		o.PartSizeBytes = partSize
		o.MultipartUploadThreshold = partSize
		o.Concurrency = partConcurrency
	})
	return &Client{s3: c, transfer: tm, bucket: cfg.Bucket}
}

// Key возвращает ключ объекта: общий файл сервиса лежит в service/, файл диалога — в dialogs/<dialogId>/.
func Key(serviceID uuid.UUID, dialogID *uuid.UUID, fileID uuid.UUID) string {
	if dialogID == nil {
		return fmt.Sprintf("%s/service/%s", serviceID, fileID)
	}
	return fmt.Sprintf("%s/dialogs/%s/%s", serviceID, *dialogID, fileID)
}

// Put потоково записывает body в объект key и возвращает число записанных байт, при ошибке части загрузки не остаются.
func (c *Client) Put(ctx context.Context, key string, body io.Reader, contentType string) (int64, error) {
	out, err := c.transfer.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket:      aws.String(c.bucket),
		Key:         aws.String(key),
		Body:        body,
		ContentType: aws.String(contentType),
	})
	if err != nil {
		return 0, fmt.Errorf("put object: %w", err)
	}
	return aws.ToInt64(out.ContentLength), nil
}

// Get открывает объект key на потоковое чтение, закрыть его должен вызывающий.
func (c *Client) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := c.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, fmt.Errorf("get object: %w", err)
	}
	return out.Body, nil
}

func (c *Client) Delete(ctx context.Context, key string) error {
	_, err := c.s3.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	return nil
}

// Ping проверяет, что бакет доступен.
func (c *Client) Ping(ctx context.Context) error {
	if _, err := c.s3.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(c.bucket)}); err != nil {
		return fmt.Errorf("head bucket: %w", err)
	}
	return nil
}
