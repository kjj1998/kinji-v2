// Command bot is the Telegram review bot's webhook and the review-alerts consumer Lambda (design.md row 21d). It wires up
// dependencies once per cold start; the update handling lives in internal/bot.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/assistant"
	"github.com/kjj1998/kinji-v2/lambdas/internal/bot"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/openaicompat"
	"github.com/kjj1998/kinji-v2/lambdas/internal/review"
	"github.com/kjj1998/kinji-v2/lambdas/internal/telegram"
)

// Environment variables, set by infra/main/lambda_bot.tf. The *_PARAM ones hold the NAME of
// an SSM parameter, never the secret itself, so secrets stay out of the Lambda config.
const (
	envTokenParam     = "TELEGRAM_TOKEN_PARAM" // /kinji-v2/bot/telegram-token
	envSecretParam    = "WEBHOOK_SECRET_PARAM" // /kinji-v2/bot/webhook-secret
	envDBURLParam     = "DATABASE_URL_PARAM"   // /kinji-v2/bot/database-url
	envLLMBaseURL     = "LLM_BASE_URL"         // e.g. https://api.anthropic.com/v1/ (must end in "/")
	envLLMModel       = "LLM_MODEL"            // e.g. claude-haiku-5-5
	envLLMAPIKeyParam = "LLM_API_KEY_PARAM"    // /kinji-v2/bot/llm-api-key
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// Cold-start setup with a deadline
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	h, err := setup(ctx, logger)
	cancel() // setup is finished: release the timer

	// Logs error and exits when init fails so that messages stay on the queue and are retried
	if err != nil {
		logger.Error("init failed", "err", err)
		os.Exit(1)
	}

	// Starts the lambda
	lambda.Start(h.Invoke)
}

// setup builds the handler and its dependencies. Every error it returns is safe to log: it
// names what failed (an env var, a parameter name) and never includes a secret value.
func setup(ctx context.Context, logger *slog.Logger) (*bot.Handler, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	client := ssm.NewFromConfig(cfg)
	telegramToken, err := loadParam(ctx, client, envTokenParam)
	if err != nil {
		return nil, fmt.Errorf("load telegram token: %w", err)
	}
	webhookSecret, err := loadParam(ctx, client, envSecretParam)
	if err != nil {
		return nil, fmt.Errorf("load webhook secret: %w", err)
	}
	databaseURL, err := loadParam(ctx, client, envDBURLParam)
	if err != nil {
		return nil, fmt.Errorf("load database URL: %w", err)
	}

	// The LLM client for typed questions
	baseURL := os.Getenv(envLLMBaseURL)
	if baseURL == "" {
		return nil, fmt.Errorf("%s is not set", envLLMBaseURL)
	}
	model := os.Getenv(envLLMModel)
	if model == "" {
		return nil, fmt.Errorf("%s is not set", envLLMModel)
	}
	apiKey, err := loadParam(ctx, client, envLLMAPIKeyParam)
	if err != nil {
		return nil, fmt.Errorf("load llm api key: %w", err)
	}
	// A person is waiting: 15 s per try and one retry, inside the bot's 45 s per question.
	chat, err := openaicompat.New(openaicompat.Config{
		BaseURL: baseURL, Model: model, APIKey: apiKey,
		Timeout: 15 * time.Second, MaxRetries: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("create llm client: %w", err)
	}

	pool, err := newPool(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	store := newPgStore(pool)

	service := &review.Service{Store: store}

	return &bot.Handler{
		Service:   service,
		Sender:    telegram.New(telegramToken),
		Links:     store,
		Linker:    store,
		Assistant: &assistant.Assistant{Service: service, Chat: chat, Now: time.Now},
		Turns:     store,
		Secret:    webhookSecret,
		Now:       time.Now,
		Log:       logger,
	}, nil
}

// loadParam reads the SecureString parameter named by the env var envName and returns its
// decrypted value. The value is a secret: never log it or put it in an error.
func loadParam(ctx context.Context, client *ssm.Client, envName string) (string, error) {
	// Get environment variable and return error if not set
	name := os.Getenv(envName)
	if name == "" {
		return "", fmt.Errorf("%s is not set", envName)
	}

	// Get parameter from SSM
	out, err := client.GetParameter(ctx, &ssm.GetParameterInput{
		Name:           aws.String(name),
		WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return "", fmt.Errorf("get parameter %s: %w", name, err)
	}

	// Return error when parameter or parameter value is nil
	if out.Parameter == nil || out.Parameter.Value == nil {
		return "", fmt.Errorf("parameter %s has no value", name)
	}

	// Terraform default value guard
	if *out.Parameter.Value == "placeholder" {
		return "", fmt.Errorf("parameter %s is still the placeholder", name)
	}

	return *out.Parameter.Value, nil
}

// newPool creates a small pgx pool. Each Lambda instance handles one update at a time, so
// two connections are plenty and keep the total number of Neon connections low.
func newPool(ctx context.Context, dbURL string) (*pgxpool.Pool, error) {
	// Parse database url
	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return nil, errors.New("parse database url: invalid")
	}
	cfg.MaxConns = 2

	// Set up pgx pool
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("database config: %w", err)
	}

	// Ping database to check aliveness
	err = pool.Ping(ctx)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	return pool, nil
}
