package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kjj1998/kinji-v2/lambdas/internal/db"
	"github.com/kjj1998/kinji-v2/lambdas/internal/token"
)

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) < 2 {
		usage()
		return 2
	}

	switch os.Args[1] {
	case "create":
		fs := flag.NewFlagSet("create", flag.ExitOnError)
		email := fs.String("email", "", "user email (required)")
		name := fs.String("name", "", "user display name (required)")
		tokenName := fs.String("token-name", "", "label for the token, e.g. iphone (required)")

		fs.Parse(os.Args[2:])

		if *email == "" || *name == "" || *tokenName == "" {
			fs.Usage()
			return 2
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		conn, err := connect(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
		defer conn.Close(ctx)
		q := db.New(conn)

		if err := create(ctx, q, *email, *name, *tokenName); err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
	case "revoke":
		fs := flag.NewFlagSet("revoke", flag.ExitOnError)
		id := fs.String("id", "", "token ID (required)")

		fs.Parse(os.Args[2:])

		if *id == "" {
			fs.Usage()
			return 2
		}

		decode, err := uuid.Parse(*id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "invalid token id %q\n", *id)
			return 2
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		conn, err := connect(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
		defer conn.Close(ctx)
		q := db.New(conn)

		if err := revoke(ctx, q, decode); err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
	case "link-telegram":
		fs := flag.NewFlagSet("link-telegram", flag.ExitOnError)
		email := fs.String("email", "", "user email (required)")
		telegramID := fs.String("telegram-id", "", "user Telegram ID (required)")

		fs.Parse(os.Args[2:])

		if *email == "" || *telegramID == "" {
			fs.Usage()
			return 2
		}

		parsedTelegramID, err := strconv.ParseInt(*telegramID, 10, 64)
		if err != nil || parsedTelegramID <= 0 {
			fmt.Fprintf(os.Stderr, "invalid telegram id %q: must be a positive number\n", *telegramID)
			return 2
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		conn, err := connect(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
		defer conn.Close(ctx)
		q := db.New(conn)

		if err := linkTelegram(ctx, q, *email, parsedTelegramID); err != nil {
			fmt.Fprintf(os.Stderr, "mint-token: %v\n", err)
			return 1
		}
	default:
		usage()
		return 2
	}

	return 0
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: mint-token create --email E --name N --token-name T")
	fmt.Fprintln(os.Stderr, "       mint-token revoke --id UUID")
	fmt.Fprintln(os.Stderr, "       mint-token link-telegram --email E --telegram-id N")
}

func connect(ctx context.Context) (*pgx.Conn, error) {
	dbURL := os.Getenv("MINT_TOKEN_DATABASE_URL")
	if dbURL == "" {
		return nil, errors.New("MINT_TOKEN_DATABASE_URL is not set")
	}

	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		return nil, fmt.Errorf("connect db: %w", err)
	}
	return conn, nil
}

func create(ctx context.Context, q *db.Queries, email, name, tokenName string) error {
	email = strings.ToLower(strings.TrimSpace(email))

	userID, err := q.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		userID, err = q.CreateUser(ctx, db.CreateUserParams{Name: name, Email: email})
		if err != nil {
			return fmt.Errorf("create user: %w", err)
		}
		fmt.Fprintf(os.Stderr, "created user %s\n", userID)
	case err != nil:
		return fmt.Errorf("look up user: %w", err)
	default:
		fmt.Fprintf(os.Stderr, "found user %s\n", userID)
	}

	tok := token.Generate()

	row, err := q.CreateAPIToken(ctx, db.CreateAPITokenParams{
		UserID:    userID,
		TokenHash: token.Hash(tok),
		Scope:     "ingest",
		Name:      tokenName,
	})
	if err != nil {
		return fmt.Errorf("create token: %w", err)
	}

	fmt.Fprintf(os.Stderr, "created token %s (%s)\n", row.ID, tokenName)
	fmt.Println(tok)

	return nil
}

func revoke(ctx context.Context, q *db.Queries, id uuid.UUID) error {
	n, err := q.RevokeAPIToken(ctx, id)

	if err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("no active token with id %s", id)
	}

	fmt.Fprintf(os.Stderr, "revoked token %s\n", id)
	return nil
}

func linkTelegram(ctx context.Context, q *db.Queries, email string, telegramID int64) error {
	email = strings.ToLower(strings.TrimSpace(email))

	userID, err := q.GetUserByEmail(ctx, email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("no user with email %s; run create first", email)
	case err != nil:
		return fmt.Errorf("look up user: %w", err)
	default:
		fmt.Fprintf(os.Stderr, "found user %s\n", userID)
	}

	err = q.LinkTelegram(ctx, db.LinkTelegramParams{
		TelegramUserID: telegramID,
		UserID:         userID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			switch pgErr.ConstraintName {
			case "telegram_links_pkey":
				return fmt.Errorf("telegram ID %d is already linked to a user", telegramID)
			case "telegram_links_user_id_key":
				return fmt.Errorf("%s already has a linked Telegram account", email)
			}
		}
		return fmt.Errorf("link telegram: %w", err)
	}

	fmt.Fprintf(os.Stderr, "linked telegram ID %d to user %s\n", telegramID, userID)

	return nil
}
