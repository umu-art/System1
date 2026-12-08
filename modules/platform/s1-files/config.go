package main

import "time"

type Config struct {
	Port        string `env:"PORT" envDefault:"8080"`
	Env         string `env:"S1_ENV" envDefault:"local"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	DatabaseURL string `env:"DATABASE_URL,required"`
	DialogsURL  string `env:"DIALOGS_URL,required"`
	OwnersURL   string `env:"OWNERS_URL,required"`
	S3Endpoint  string `env:"S3_ENDPOINT,required"`
	S3Region    string `env:"S3_REGION,required"`
	S3Bucket    string `env:"S3_BUCKET,required"`
	S3AccessKey string `env:"S3_ACCESS_KEY,required"`
	S3SecretKey string `env:"S3_SECRET_KEY,required"`

	// StreamTimeout ограничивает передачу содержимого одного файла.
	StreamTimeout time.Duration `env:"STREAM_TIMEOUT,required"`
	// MaxUploads — сколько файлов одновременно загружается в S3.
	MaxUploads int `env:"MAX_UPLOADS,required"`
	// UploadQueueTimeout — сколько загрузка ждёт свободного места, прежде чем сервис ответит 500.
	UploadQueueTimeout time.Duration `env:"UPLOAD_QUEUE_TIMEOUT,required"`
}
