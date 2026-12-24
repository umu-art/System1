package main

import (
	"time"

	"system1/platform/s1-owners/service"
)

type Config struct {
	Port        string `env:"PORT" envDefault:"8080"`
	Env         string `env:"S1_ENV" envDefault:"local"`
	LogLevel    string `env:"LOG_LEVEL" envDefault:"info"`
	DatabaseURL string `env:"DATABASE_URL,required"`

	JWTPrivateKey           string        `env:"JWT_PRIVATE_KEY,required"`
	JWTSecret               string        `env:"JWT_SECRET,required"`
	TokenTTL                time.Duration `env:"TOKEN_TTL,required"`
	LoginCodeTTL            time.Duration `env:"LOGIN_CODE_TTL,required"`
	LoginCodeMaxAttempts    int32         `env:"LOGIN_CODE_MAX_ATTEMPTS,required"`
	LoginCodeResendInterval time.Duration `env:"LOGIN_CODE_RESEND_INTERVAL,required"`

	// AllowedEmails — email для регистрации и входа через запятую. Пустой список пускает всех.
	AllowedEmails []string `env:"ALLOWED_EMAILS" envSeparator:","`

	// OAuthProviders — JSON с провайдерами OAuth по имени, неверный JSON не даёт сервису запуститься.
	OAuthProviders   service.OAuthProviders `env:"OAUTH_PROVIDERS,required"`
	OAuthRedirectURI string                 `env:"OAUTH_REDIRECT_URI,required"`
	OAuthCookieTTL   time.Duration          `env:"OAUTH_COOKIE_TTL,required"`

	SMTPHost     string `env:"SMTP_HOST,required"`
	SMTPPort     string `env:"SMTP_PORT,required"`
	SMTPUsername string `env:"SMTP_USERNAME,required"`
	SMTPPassword string `env:"SMTP_PASSWORD,required"`
}
