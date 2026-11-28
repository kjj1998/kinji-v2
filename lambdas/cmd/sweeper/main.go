// Command sweeper is the scheduled Lambda that re-queues capture events stuck in 'pending'.
// It wires up dependencies once per cold start; the sweep itself lives in internal/sweeper.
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
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/queue"
	"github.com/kjj1998/kinji-v2/lambdas/internal/sweeper"
)

// Environment variables, set by infra/main/lambda_sweeper.tf.
const (
	envQueueURL   = "ENRICH_QUEUE_URL"   // the queue to send to (same one ingest sends to)
	envDBURLParam = "DATABASE_URL_PARAM" // SSM NAME of the URL: /kinji-v2/sweeper/database-url
)

// The SQS sender must keep satisfying the sweeper's Queue interface. The check lives here,
// where the implementation is chosen, not in internal/queue: that keeps internal/queue free
// of imports from the Lambdas that use it.
var _ sweeper.Queue = (*queue.SqsQueue)(nil)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// Cold-start setup with 8 seconds deadline and cancel()n straight after
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	h, err := setup(ctx, logger)
	cancel()

	// Log error and exit when init fail
	if err != nil {
		logger.Error("init failed", "err", err)
		os.Exit(1)
	}

	lambda.Start(h.Handle)
}

// setup builds the handler and its dependencies. Every error it returns is safe to log.
func setup(ctx context.Context, logger *slog.Logger) (*sweeper.Handler, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}

	// Get queue URL from environment variable
	queueURL := os.Getenv(envQueueURL)
	if queueURL == "" {
		return nil, fmt.Errorf("%s is not set", envQueueURL)
	}

	// Get database URL from SSM
	dbURL, err := loadParam(ctx, ssm.NewFromConfig(cfg), envDBURLParam)
	if err != nil {
		return nil, fmt.Errorf("load database url: %w", err)
	}

	// Set up the database pool
	pool, err := newPool(ctx, dbURL)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	return &sweeper.Handler{
		Store: db.New(pool),
		Queue: &queue.SqsQueue{Client: sqs.NewFromConfig(cfg), Url: queueURL},
		Log:   logger,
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

// newPool creates a pgx pool. The sweeper runs one query per run, so one connection is
// enough; Neon's free plan has few connections to spare.
func newPool(ctx context.Context, dbURL string) (*pgxpool.Pool, error) {
	// Parse database url
	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		return nil, errors.New("parse database url: invalid")
	}
	cfg.MaxConns = 1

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
