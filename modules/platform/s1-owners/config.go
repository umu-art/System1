package main

import "time"

type Config struct {
	Port        string `env:"PORT" envDefault:"8080"`
	Env         string `env:"S1_ENV" envDefault:"local"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	DatabaseURL string `env:"DATABASE_URL,required"`

	JWTSecret               string        `env:"JWT_SECRET,required"`
	TokenTTL                time.Duration `env:"TOKEN_TTL,required"`
	LoginCodeTTL            time.Duration `env:"LOGIN_CODE_TTL,required"`
	LoginCodeMaxAttempts    int32         `env:"LOGIN_CODE_MAX_ATTEMPTS,required"`
	LoginCodeResendInterval time.Duration `env:"LOGIN_CODE_RESEND_INTERVAL,required"`

	SMTPHost     string `env:"SMTP_HOST,required"`
	SMTPPort     string `env:"SMTP_PORT,required"`
	SMTPUsername string `env:"SMTP_USERNAME,required"`
	SMTPPassword string `env:"SMTP_PASSWORD,required"`
	MailFrom     string `env:"MAIL_FROM,required"`
}
