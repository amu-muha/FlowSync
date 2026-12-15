package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/config"
	"flowsync/internal/database"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Warn("database not ready at startup; readiness probe will report degraded", "error", err)
	} else {
		defer pool.Close()
	}

	r := newRouter(cfg, pool)

	srv := &http.Server{
		Addr:              ":" + cfg.APIPort,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("starting FlowSync API", "port", cfg.APIPort, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down FlowSync API")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

func newRouter(cfg *config.Config, pool *pgxpool.Pool) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", healthHandler())
		r.Get("/health/live", healthHandler())
		r.Get("/health/ready", readyHandler(cfg, pool))
		r.Get("/health/deep", deepHealthHandler(cfg, pool))
	})

	return r
}

func healthHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":    "ok",
			"service":   "flowsync-api",
			"timestamp": time.Now().UTC(),
		})
	}
}

func readyHandler(cfg *config.Config, pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deps := checkDependencies(r.Context(), cfg, pool)
		status := http.StatusOK
		overall := "ready"
		if deps["postgres"] != "ok" || deps["rabbitmq"] != "ok" {
			status = http.StatusServiceUnavailable
			overall = "not_ready"
		}
		writeJSON(w, status, map[string]any{
			"status":       overall,
			"dependencies": deps,
			"timestamp":    time.Now().UTC(),
		})
	}
}

func deepHealthHandler(cfg *config.Config, pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deps := checkDependencies(r.Context(), cfg, pool)
		status := http.StatusOK
		overall := "healthy"
		if deps["postgres"] != "ok" || deps["rabbitmq"] != "ok" {
			status = http.StatusServiceUnavailable
			overall = "degraded"
		}
		writeJSON(w, status, map[string]any{
			"status":       overall,
			"env":          cfg.AppEnv,
			"dependencies": deps,
			"timestamp":    time.Now().UTC(),
		})
	}
}

func checkDependencies(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool) map[string]string {
	deps := map[string]string{
		"postgres": "unavailable",
		"rabbitmq": "unavailable",
	}

	if pool != nil {
		pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if err := pool.Ping(pingCtx); err == nil {
			deps["postgres"] = "ok"
		}
		cancel()
	}

	conn, err := amqp.DialConfig(cfg.RabbitMQURL, amqp.Config{Dial: amqp.DefaultDial(2 * time.Second)})
	if err == nil {
		deps["rabbitmq"] = "ok"
		_ = conn.Close()
	}

	return deps
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

