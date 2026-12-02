package app

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"syscall"

	"github.com/VibolSovichea/distributed-drive/internal/api"
	"github.com/VibolSovichea/distributed-drive/internal/auth/credentials"
	"github.com/VibolSovichea/distributed-drive/internal/authflow"
	"github.com/VibolSovichea/distributed-drive/internal/config"
	"github.com/VibolSovichea/distributed-drive/internal/db"
	"github.com/VibolSovichea/distributed-drive/internal/db/migrate"
	"github.com/VibolSovichea/distributed-drive/internal/factory"
	"github.com/VibolSovichea/distributed-drive/internal/logging"
	"github.com/VibolSovichea/distributed-drive/internal/metadata"
	metastoresqlite "github.com/VibolSovichea/distributed-drive/internal/metadata/sqlite"
	"github.com/VibolSovichea/distributed-drive/internal/node"
	"github.com/VibolSovichea/distributed-drive/internal/object"
	"github.com/VibolSovichea/distributed-drive/internal/pool"
	"github.com/VibolSovichea/distributed-drive/internal/s3api"
)

type App struct {
	cfg    config.Config
	logger *slog.Logger

	db    *sql.DB
	store metadata.Store
	api   *api.Server
	s3    *s3api.Server
	nodes node.Service

	migrations int
}

func New(ctx context.Context, cfg config.Config, logger *slog.Logger) (*App, error) {
	if logger == nil {
		logger = slog.Default()
	}

	app := &App{cfg: cfg, logger: logger}

	handle, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return nil, fmt.Errorf("app: open database: %w", err)
	}
	app.db = handle

	app.store = metastoresqlite.New(handle)

	if cfg.Database.MigrateOnOpen {
		applied, err := migrate.New(handle).Up(ctx)
		if err != nil {

			_ = app.Close()
			return nil, fmt.Errorf("app: apply migrations: %w", err)
		}
		app.migrations = applied
	}

	nodeSvc, oauthSvc, err := app.buildStorageServices()
	if err != nil {
		_ = app.Close()
		return nil, err
	}

	srv, err := api.New(api.Config{
		Pools:  pool.NewManager(app.store, nil),
		Nodes:  nodeSvc,
		OAuth:  oauthSvc,
		Store:  app.store,
		Logger: logger,
	})
	if err != nil {
		_ = app.Close()
		return nil, fmt.Errorf("app: build api: %w", err)
	}
	app.api = srv
	app.nodes = nodeSvc

	if cfg.S3.AccessKeyMaster != "" {
		manager, err := credentials.NewManager(app.store, cfg.S3.AccessKeyMaster)
		if err != nil {
			_ = app.Close()
			return nil, fmt.Errorf("app: build the credential manager: %w", err)
		}

		s3srv, err := s3api.New(s3api.Config{
			Buckets: object.NewManager(app.store),
			Auth:    s3api.NewSigV4Authenticator(manager, app.store, cfg.S3.Region, nil),
			Region:  cfg.S3.Region,
			Logger:  logger,
		})
		if err != nil {
			_ = app.Close()
			return nil, fmt.Errorf("app: build the s3 api: %w", err)
		}
		app.s3 = s3srv
	} else {
		logger.Info("s3 api disabled; set DD_S3_ACCESS_KEY_MASTER to enable it")
	}

	return app, nil
}

func (a *App) buildStorageServices() (node.Service, *authflow.Service, error) {
	if !a.cfg.Storage.AnyProviderEnabled() {
		a.logger.Info("no storage provider configured; node routes disabled",
			"hint", "set STORAGE_TOKEN_KEY and STORAGE_GOOGLE_CLIENT_ID to enable Google Drive")
		return nil, nil, nil
	}

	build, err := factory.New(factory.Options{
		GoogleClientID:     a.cfg.Storage.GoogleClientID,
		GoogleClientSecret: a.cfg.Storage.GoogleClientSecret,
		GoogleRedirectURI:  a.cfg.Storage.GoogleRedirectURI,
		TokenKey:           factory.TokenKeyFromSecret(a.cfg.Storage.TokenEncryptionKey),
		TokenDir:           a.cfg.Storage.TokenDir,
		LocalRoot:          a.cfg.Storage.LocalNodeRoot,
		Logger:             a.logger,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("app: build the provider factory: %w", err)
	}

	auth, err := authflow.New(build, authflow.Options{})
	if err != nil {
		return nil, nil, fmt.Errorf("app: build the authorisation flow: %w", err)
	}

	svc := node.New(a.appStore(), build, node.Options{})

	a.logger.Info("storage providers enabled",
		"google", a.cfg.Storage.GoogleEnabled(),
		"local", a.cfg.Storage.LocalNodeRoot != "")

	return svc, auth, nil
}

type appStore struct{ metadata.Store }

func (a *App) appStore() appStore { return appStore{a.store} }

func (a *App) Handler() http.Handler { return a.api.Handler() }

func (a *App) S3Handler() http.Handler {
	if a.s3 == nil {
		return nil
	}
	return a.s3.Handler()
}

func (a *App) Store() metadata.Store { return a.store }

func (a *App) Run(ctx context.Context) error {
	defer func() { _ = a.Close() }()

	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	s3Addr := ""
	if a.s3 != nil {
		s3Addr = a.cfg.S3.Addr
	}

	a.logger.Info("starting distributed-drive",
		"addr", a.cfg.HTTP.Addr,
		"s3Addr", s3Addr,
		"config", a.cfg.String(),
		"database", a.cfg.Database.Path,
		"migrationsApplied", a.migrations,
		"logLevel", a.cfg.Logging.Level,
		"logFormat", a.cfg.Logging.Format,
	)

	servers := []func(context.Context) error{
		func(ctx context.Context) error {
			return a.api.ListenAndServe(ctx, a.cfg.HTTP.Addr, a.cfg.HTTP.ShutdownTimeout)
		},
	}
	if a.s3 != nil {
		servers = append(servers, func(ctx context.Context) error {
			return a.s3.ListenAndServe(ctx, a.cfg.S3.Addr, a.cfg.HTTP.ShutdownTimeout)
		})
	}

	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, len(servers))
	for _, serve := range servers {
		go func(serve func(context.Context) error) { errCh <- serve(childCtx) }(serve)
	}

	var runErr error
	received := 0
	select {
	case err := <-errCh:
		received = 1
		runErr = err
		cancel()
	case <-ctx.Done():
		a.logger.Info("shutdown signal received", logging.Duration("timeout", a.cfg.HTTP.ShutdownTimeout))
		cancel()
	}

	for received < len(servers) {
		err := <-errCh
		received++
		if err != nil && runErr == nil {
			runErr = err
		}
	}

	if runErr != nil {
		return runErr
	}

	a.logger.Info("shutdown complete")

	return nil
}

func (a *App) Close() error {
	if a.store == nil {
		return nil
	}

	if err := a.store.Close(); err != nil {
		return fmt.Errorf("app: close store: %w", err)
	}
	a.store = nil

	return nil
}

func Run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("app: load configuration: %w", err)
	}

	logger := logging.New(logWriter(), cfg.Logging.Level, cfg.Logging.Format)

	application, err := New(ctx, cfg, logger)
	if err != nil {
		logger.Error("startup failed", "error", err)
		return err
	}

	return application.Run(ctx)
}
