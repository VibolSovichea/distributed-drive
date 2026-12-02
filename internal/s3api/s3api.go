// Package s3api serves the path-style S3 REST API on its own listener (ADR-05).
package s3api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/VibolSovichea/distributed-drive/internal/logging"
	"github.com/VibolSovichea/distributed-drive/internal/object"
	"github.com/VibolSovichea/distributed-drive/internal/sigv4"
)

type Config struct {
	Buckets object.Service

	Auth Authenticator

	Region string

	Logger *slog.Logger

	Now func() time.Time
}

type Server struct {
	buckets object.Service
	auth    Authenticator
	region  string
	logger  *slog.Logger
	now     func() time.Time
}

func New(cfg Config) (*Server, error) {
	if cfg.Buckets == nil {
		return nil, errors.New("s3api: Config.Buckets is required")
	}
	if cfg.Auth == nil {
		return nil, errors.New("s3api: Config.Auth is required")
	}
	if cfg.Region == "" {
		cfg.Region = sigv4.DefaultRegion
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}

	return &Server{
		buckets: cfg.Buckets,
		auth:    cfg.Auth,
		region:  cfg.Region,
		logger:  cfg.Logger,
		now:     cfg.Now,
	}, nil
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()

	r.Use(s.requestID)
	r.Use(s.logRequest)
	r.Use(s.recoverer)
	r.Use(s.authenticate)

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, notImplemented())
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, newAPIError(http.StatusMethodNotAllowed, "MethodNotAllowed",
			"The specified method is not allowed against this resource."))
	})

	r.Get("/", s.handleListBuckets)
	r.Put("/{bucket}", s.handleCreateBucket)
	r.Head("/{bucket}", s.handleHeadBucket)
	r.Delete("/{bucket}", s.handleDeleteBucket)

	// Object operations and object listing arrive in later phases. Until then
	// the route exists so clients get an S3 error instead of a 404 page.
	r.Get("/{bucket}", s.handleNotImplemented)
	r.Post("/{bucket}", s.handleNotImplemented)
	r.Handle("/{bucket}/*", http.HandlerFunc(s.handleNotImplemented))

	return r
}

func (s *Server) ListenAndServe(ctx context.Context, addr string, shutdownTimeout time.Duration) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("s3 api listening", "addr", addr)

		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("s3api: listen on %s: %w", addr, err)
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	s.logger.Info("s3 api shutting down", logging.Duration("timeout", shutdownTimeout))

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("s3api: shutdown: %w", err)
	}

	return <-errCh
}
