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
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"flowsync/internal/auth"
	"flowsync/internal/config"
	"flowsync/internal/database"
	"flowsync/internal/database/db"
	"flowsync/internal/event"
	appmw "flowsync/internal/middleware"
	"flowsync/internal/notification"
	"flowsync/internal/order"
	"flowsync/internal/product"
	"flowsync/internal/rabbitmq"
	"flowsync/internal/webhook"
	ws "flowsync/internal/websocket"
	"flowsync/internal/worker"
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

	wsHub := ws.NewHub(logger)
	mq, err := rabbitmq.Connect(cfg.RabbitMQURL)
	if err != nil {
		logger.Warn("rabbitmq not ready at startup; websocket fanout bridge disabled", "error", err)
	} else {
		defer func() { _ = mq.Close() }()
		go func() {
			if err := ws.StartFanoutBridge(ctx, mq, wsHub, logger); err != nil && ctx.Err() == nil {
				logger.Error("websocket fanout bridge stopped", "error", err)
			}
		}()
	}

	r := newRouter(cfg, pool, wsHub)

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

func newRouter(cfg *config.Config, pool *pgxpool.Pool, wsHub *ws.Hub) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	if wsHub == nil {
		wsHub = ws.NewHub(nil)
	}

	var queries db.Querier
	if pool != nil {
		queries = db.New(pool)
	}
	authSvc := auth.NewService(queries, cfg.JWTSecret, cfg.JWTAccessTTL, cfg.JWTRefreshTTL)
	authHandler := auth.NewHandler(authSvc, func(req *http.Request) (uuid.UUID, bool) {
		claims, ok := appmw.UserFromContext(req.Context())
		if !ok {
			return uuid.Nil, false
		}
		return claims.UserID, true
	})

	productSvc := product.NewService(pool, queries)
	productHandler := product.NewHandler(productSvc)

	orderSvc := order.NewService(pool, queries)
	orderHandler := order.NewHandler(orderSvc, func(req *http.Request) (uuid.UUID, string, bool) {
		claims, ok := appmw.UserFromContext(req.Context())
		if !ok {
			return uuid.Nil, "", false
		}
		return claims.UserID, claims.Role, true
	})

	notifHandler := notification.NewHandler(queries, func(req *http.Request) (uuid.UUID, bool) {
		claims, ok := appmw.UserFromContext(req.Context())
		if !ok {
			return uuid.Nil, false
		}
		return claims.UserID, true
	})

	webhookSvc := webhook.NewService(webhook.NewPGXStore(pool), queries, cfg.PaymentWebhookSecret)
	webhookHandler := webhook.NewHandler(webhookSvc)

	eventHandler := event.NewHandler(event.NewPGXStore(pool), queries)
	analyticsHandler := event.NewAnalyticsHandler(queries)
	workerHandler := worker.NewHandler(queries, cfg.WorkerHeartbeatInterval)

	r.Get("/ws", ws.ServeWS(authSvc, wsHub))

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/ws", ws.ServeWS(authSvc, wsHub))
		r.Get("/health", healthHandler())
		r.Get("/health/live", healthHandler())
		r.Get("/health/ready", readyHandler(cfg, pool))
		r.Get("/health/deep", deepHealthHandler(cfg, pool))

		r.Route("/auth", func(r chi.Router) {
			r.Post("/register", authHandler.Register)
			r.Post("/login", authHandler.Login)
			r.Post("/refresh", authHandler.Refresh)

			r.Group(func(r chi.Router) {
				r.Use(appmw.Authenticate(authSvc))
				r.Post("/logout", authHandler.Logout)
				r.Get("/me", authHandler.Me)
			})
		})

		r.Route("/products", func(r chi.Router) {
			r.Get("/", productHandler.List)
			r.Get("/{id}", productHandler.Get)

			r.Group(func(r chi.Router) {
				r.Use(appmw.Authenticate(authSvc))
				r.With(appmw.RequireRole(auth.RoleAdmin, auth.RoleManager)).Post("/", productHandler.Create)
				r.With(appmw.RequireRole(auth.RoleAdmin, auth.RoleManager)).Put("/{id}", productHandler.Update)
				r.With(appmw.RequireRole(auth.RoleAdmin)).Delete("/{id}", productHandler.Deactivate)
			})
		})

		r.Route("/orders", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.With(appmw.RequireRole(auth.RoleCustomer)).Post("/", orderHandler.PlaceOrder)
			r.With(appmw.RequireRole(auth.RoleAdmin, auth.RoleManager)).Get("/", orderHandler.ListOrders)
			r.With(appmw.RequireRole(auth.RoleCustomer)).Get("/my-orders", orderHandler.ListMyOrders)
			r.Get("/{id}", orderHandler.GetOrder)
			r.Post("/{id}/cancel", orderHandler.CancelOrder)
			r.Get("/{id}/events", orderHandler.GetOrderEvents)
		})

		r.Route("/notifications", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.Get("/", notifHandler.List)
			r.Get("/unread-count", notifHandler.UnreadCount)
			r.Patch("/{id}/read", notifHandler.MarkRead)
			r.Patch("/read-all", notifHandler.MarkAllRead)
		})

		r.Route("/webhooks", func(r chi.Router) {
			r.Post("/payment", webhookHandler.ReceivePayment)

			r.Group(func(r chi.Router) {
				r.Use(appmw.Authenticate(authSvc))
				r.Use(appmw.RequireRole(auth.RoleAdmin))
				r.Get("/events", webhookHandler.ListEvents)
				r.Get("/events/{id}", webhookHandler.GetEvent)
			})
		})

		r.Route("/events", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.Use(appmw.RequireRole(auth.RoleAdmin))
			r.Get("/", eventHandler.ListEvents)
			r.Get("/failed", eventHandler.ListFailedEvents)
			r.Get("/statistics", eventHandler.Statistics)
			r.Get("/{id}", eventHandler.GetEvent)
			r.Post("/{id}/retry", eventHandler.RetryEvent)
		})

		r.Route("/workers", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.Use(appmw.RequireRole(auth.RoleAdmin))
			r.Get("/", workerHandler.List)
			r.Get("/health", workerHandler.Health)
			r.Get("/statistics", workerHandler.Statistics)
			r.Get("/{id}", workerHandler.Get)
		})

		r.Route("/dead-letters", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.Use(appmw.RequireRole(auth.RoleAdmin))
			r.Get("/", eventHandler.ListDeadLetters)
			r.Get("/{id}", eventHandler.GetDeadLetter)
			r.Post("/{id}/replay", eventHandler.ReplayDeadLetter)
			r.Delete("/{id}", eventHandler.DeleteDeadLetter)
		})

		r.Route("/analytics", func(r chi.Router) {
			r.Use(appmw.Authenticate(authSvc))
			r.With(appmw.RequireRole(auth.RoleAdmin, auth.RoleManager)).Get("/orders", analyticsHandler.Orders)
			r.With(appmw.RequireRole(auth.RoleAdmin)).Get("/events", analyticsHandler.Events)
			r.With(appmw.RequireRole(auth.RoleAdmin)).Get("/workers", analyticsHandler.Workers)
			r.With(appmw.RequireRole(auth.RoleAdmin)).Get("/failures", analyticsHandler.Failures)
		})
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

