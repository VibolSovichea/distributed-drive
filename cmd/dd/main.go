package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/VibolSovichea/distributed-drive/internal/adm"
	"github.com/VibolSovichea/distributed-drive/internal/auth/credentials"
	"github.com/VibolSovichea/distributed-drive/internal/config"
	"github.com/VibolSovichea/distributed-drive/internal/db"
	"github.com/VibolSovichea/distributed-drive/internal/db/migrate"
	"github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, adm.ErrUsage) {
			fmt.Fprint(os.Stderr, adm.Usage)
		}
		fmt.Fprintf(os.Stderr, "dd: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) < 1 || args[0] != "adm" {
		return adm.ErrUsage
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	if cfg.S3.AccessKeyMaster == "" {
		return errors.New("configuration: DD_S3_ACCESS_KEY_MASTER is required")
	}

	sqlDB, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}

	store := sqlite.New(sqlDB)
	defer func() { _ = store.Close() }()

	if cfg.Database.MigrateOnOpen {
		if _, err := migrate.New(sqlDB).Up(ctx); err != nil {
			return fmt.Errorf("apply migrations: %w", err)
		}
	}

	manager, err := credentials.NewManager(store, cfg.S3.AccessKeyMaster)
	if err != nil {
		return fmt.Errorf("build credential manager: %w", err)
	}

	return adm.Run(ctx, adm.Options{
		Store:       store,
		Credentials: manager,
		Out:         stdout,
	}, args[1:])
}
