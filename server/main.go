package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/TOsmanov/go-pdf/internal/config"
	handlers "github.com/TOsmanov/go-pdf/internal/http-server"
	logger "github.com/TOsmanov/go-pdf/internal/http-server/middleware"
	"github.com/TOsmanov/go-pdf/internal/lib/utils"
	chi "github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func main() {
	cfg := config.MustLoad()
	log := SetupLogger(cfg.Env)
	if err := cfg.InitTemplates(); err != nil {
		log.Error("error init templates", slog.Any("err", err))
		return
	}

	sem := utils.Semaphore{C: make(chan struct{}, cfg.Limit)}
	log.Info("starting converter service", slog.String("environment", cfg.Env))
	log.Debug("DEBUG messages are enabled")
	log.Info("enabled limit of simultaneously running browser operations", slog.Int("limit", cfg.Limit))

	router := chi.NewRouter()
	router.Use(logger.New(log))
	router.Use(middleware.Recoverer)
	router.Use(middleware.URLFormat)
	router.Post("/pdf", handlers.PDFHandler(log, cfg, &sem))
	router.Post("/docx", handlers.DOCXHandler(log, cfg))
	router.Get("/healthz", handlers.HealthHandler)
	router.Get("/example", handlers.ExampleHandler)
	if cfg.Face.FaceEnable {
		router.Get("/face", handlers.FaceHandler(log, cfg))
	}

	serverCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Addr:         cfg.Address,
		Handler:      router,
		ReadTimeout:  cfg.HTTPServer.Timeout,
		WriteTimeout: cfg.HTTPServer.Timeout,
		IdleTimeout:  cfg.HTTPServer.IdleTimeout,
		BaseContext: func(net.Listener) context.Context {
			return serverCtx
		},
	}

	serveErr := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()
	log.Info("starting server", slog.String("address", srv.Addr))

	select {
	case <-serverCtx.Done():
		log.Info("stopping server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTPServer.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("graceful shutdown failed", slog.Any("error", err))
			if closeErr := srv.Close(); closeErr != nil {
				log.Error("forced server close failed", slog.Any("error", closeErr))
			}
		}
	case err := <-serveErr:
		if err != nil {
			log.Error("failed to serve server", slog.Any("error", err))
		}
	}
	log.Info("server stopped")
}

func SetupLogger(env string) *slog.Logger {
	var log *slog.Logger
	switch env {
	case "local", "docker-debug":
		log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	default:
		log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}
	return log
}
