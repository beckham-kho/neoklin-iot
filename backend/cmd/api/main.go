package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"laundry/internal/config"
	"laundry/internal/db"
	"laundry/internal/device"
	"laundry/internal/ingest"
	"laundry/internal/mqttx"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	if err := run(log); err != nil {
		log.Error("backend berhenti karena error", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	log.Info("migrasi database selesai")

	store := device.NewStore(pool)

	svc := ingest.New(store, log)
	go svc.Run(ctx)

	client, err := mqttx.Connect(cfg, svc.OnMessage, log)
	if err != nil {
		return err
	}
	defer client.Disconnect(250)

	go watchdog(ctx, store, cfg.OfflineAfter, log)

	mux := http.NewServeMux()
	device.NewHandler(store).Register(mux)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdownCtx)
	}()

	log.Info("server berjalan", "addr", cfg.HTTPAddr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func watchdog(ctx context.Context, store *device.Store, after time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			names, err := store.MarkStaleOffline(ctx, after)
			if err != nil {
				log.Error("watchdog gagal", "err", err)
				continue
			}
			for _, n := range names {
				log.Warn("mesin ditandai offline (tidak ada status)", "mesin", n, "batas", after.String())
			}
		}
	}
}
