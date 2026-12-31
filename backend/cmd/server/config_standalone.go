package main

import (
	"log/slog"
	"os"
	"strings"

	"github.com/LinearBits/linear-bits/shared/aispend"
	sharedconfig "github.com/LinearBits/linear-bits/shared/config"
	"github.com/LinearBits/linear-bits/shared/logging"
	"github.com/LinearBits/linear-learn/internal/platform/config"
)

type standaloneConfig struct {
	Core                     config.Config
	CoreAPIURL               string
	CoreServiceAudience      string
	InternalServiceJWTSecret string
	LearnInternalSecret      string
	LearnServiceAudience     string
	LearnServiceIssuer       string
	LogFormat                string
	LogLevel                 string
	OpenAIAPIKey             string
	OpenAIModel              string
	ResendAPIKey             string
	ResendWebhookSecret      string
	SMTPFrom                 string
	AppURL                   string
	AIDailyCeilingCents      int64
}

func loadStandaloneConfig() standaloneConfig {
	coreCfg := config.Load()
	coreURL := strings.TrimRight(strings.TrimSpace(sharedconfig.String("CORE_API_URL")), "/")
	if coreURL == "" {
		coreURL = strings.TrimRight(strings.TrimSpace(sharedconfig.String("CORE_PLATFORM_URL")), "/")
	}
	coreAud := strings.TrimSpace(sharedconfig.String("CORE_SERVICE_AUDIENCE"))
	if coreAud == "" {
		coreAud = "linear-core"
	}
	learnSecret := strings.TrimSpace(sharedconfig.String("LEARN_INTERNAL_SERVICE_SECRET"))
	if learnSecret == "" {
		learnSecret = strings.TrimSpace(coreCfg.InternalServiceJWTSecret)
	}
	learnAud := strings.TrimSpace(sharedconfig.String("LEARN_SERVICE_AUDIENCE"))
	if learnAud == "" {
		learnAud = "linear-learn"
	}
	learnIss := strings.TrimSpace(sharedconfig.String("LEARN_SERVICE_ISSUER"))
	if learnIss == "" {
		learnIss = "linear-learn"
	}
	appURL := strings.TrimRight(strings.TrimSpace(coreCfg.AppURL), "/")
	if appURL == "" {
		appURL = strings.TrimRight(strings.TrimSpace(coreCfg.Federation.LearnPublicURL), "/")
	}
	return standaloneConfig{
		Core:                     coreCfg,
		CoreAPIURL:               coreURL,
		CoreServiceAudience:      coreAud,
		InternalServiceJWTSecret: strings.TrimSpace(coreCfg.InternalServiceJWTSecret),
		LearnInternalSecret:      learnSecret,
		LearnServiceAudience:     learnAud,
		LearnServiceIssuer:       learnIss,
		LogFormat:                strings.ToLower(strings.TrimSpace(sharedconfig.String("LOG_FORMAT"))),
		LogLevel:                 strings.ToLower(strings.TrimSpace(sharedconfig.String("LOG_LEVEL"))),
		OpenAIAPIKey:             strings.TrimSpace(sharedconfig.String("OPENAI_API_KEY")),
		OpenAIModel:              strings.TrimSpace(sharedconfig.String("OPENAI_MODEL")),
		ResendAPIKey:             strings.TrimSpace(sharedconfig.String("RESEND_API_KEY")),
		ResendWebhookSecret:      strings.TrimSpace(sharedconfig.String("RESEND_WEBHOOK_SECRET")),
		SMTPFrom:                 strings.TrimSpace(sharedconfig.String("SMTP_FROM")),
		AppURL:                   appURL,
		AIDailyCeilingCents:      aispend.AccountDailyCeilingFromEnv("AI_DAILY_CEILING_CENTS", 0),
	}
}

func newLogger(format, level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	var base slog.Handler = slog.NewJSONHandler(os.Stdout, opts)
	if format == "text" {
		base = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(logging.NewRedactingHandler(logging.NewContextAttrsHandler(base)))
}
