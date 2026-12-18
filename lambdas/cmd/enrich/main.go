// Command enrich is the SQS consumer Lambda. It wires up dependencies once per cold start;
// the batch handling lives in internal/enrich.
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
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kjj1998/kinji-v2/lambdas/internal/enrich"
	"github.com/kjj1998/kinji-v2/lambdas/internal/llm/openaicompat"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
)

// Environment variables, set by infra/main/lambda_enrich.tf. The *_PARAM ones hold the NAME
// of an SSM parameter, never the secret itself, so secrets stay out of the Lambda config.
const (
	envLLMBaseURL     = "LLM_BASE_URL"            // e.g. https://api.anthropic.com/v1/ (must end in "/")
	envLLMModel       = "LLM_MODEL"               // e.g. claude-haiku-5-5
	envLLMAPIKeyParam = "LLM_API_KEY_PARAM"       // /kinji-v2/enrich/llm-api-key
	envDBURLParam     = "DATABASE_URL_PARAM"      // /kinji-v2/enrich/database-url
	envAlertsQueueURL = "REVIEW_ALERTS_QUEUE_URL" // the kinji-v2-review-alerts queue (row 22)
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
	lambda.Start(h.Handle)
}

// setup builds the handler and its dependencies. Every error it returns is safe to log: it
// names what failed (an env var, a parameter name) and never includes a secret value.
func setup(ctx context.Context, logger *slog.Logger) (*enrich.Handler, error) {
	// Loads the region and execution role's credentials from the environment
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	baseURL := os.Getenv(envLLMBaseURL)
	model := os.Getenv(envLLMModel)
	alertsQueueURL := os.Getenv(envAlertsQueueURL)

	if baseURL == "" {
		return nil, fmt.Errorf("%s is not set", envLLMBaseURL)
	}
	if model == "" {
		return nil, fmt.Errorf("%s is not set", envLLMModel)
	}
	if alertsQueueURL == "" {
		return nil, fmt.Errorf("%s is not set", envAlertsQueueURL)
	}

	ssmClient := ssm.NewFromConfig(cfg)

	// Load api key from SSM
	apiKey, err := loadParam(ctx, ssmClient, envLLMAPIKeyParam)
	if err != nil {
		return nil, fmt.Errorf("load llm api key: %w", err)
	}
	// load database url from SSM
	dbURL, err := loadParam(ctx, ssmClient, envDBURLParam)
	if err != nil {
		return nil, fmt.Errorf("load database url: %w", err)
	}

	// Set up the LLM client
	extractor, err := openaicompat.New(openaicompat.Config{
		BaseURL: baseURL, Model: model, APIKey: apiKey,
		MaxRetries: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("create llm client: %w", err)
	}

	alertsQueue := &queue.SqsQueue{Client: sqs.NewFromConfig(cfg), Url: alertsQueueURL}

	// Set up the database pool
	pool, err := newPool(ctx, dbURL)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	return &enrich.Handler{
		Store:     newPgStore(pool),
		Extractor: extractor,
		Log:       logger,
		Alerts:    alertsQueue,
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

// newPool creates a small pgx pool. Each Lambda instance handles one batch at a time and
// processes its records one by one, so two connections are plenty and keep the total number
// of Neon connections low.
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
