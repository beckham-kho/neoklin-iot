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

	"laundry/internal/command"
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

	if cfg.APIKey == "dev-key" {
		log.Warn("API_KEY masih bawaan (dev-key), ganti sebelum dipasang di server")
	}
	if cfg.DevEndpoints {
		log.Warn("DEV_ENDPOINTS aktif: endpoint /dev/... tersedia, matikan di server")
	}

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

	deviceStore := device.NewStore(pool)
	commandStore := command.NewStore(pool)
	commandSvc := command.NewService(commandStore, deviceStore, cfg.CommandTTL, log)

	ingestSvc := ingest.New(deviceStore, commandSvc, log)
	go ingestSvc.Run(ctx)

	client, err := mqttx.Connect(cfg, ingestSvc.OnMessage, log)
	if err != nil {
		return err
	}
	defer client.Disconnect(250)

	dispatcher := command.NewDispatcher(commandStore, mqttx.NewPublisher(client), cfg.ConfirmTimeout, log)
	go dispatcher.Run(ctx)

	go watchdog(ctx, deviceStore, cfg.OfflineAfter, log)

	mux := http.NewServeMux()
	device.NewHandler(deviceStore).Register(mux)
	command.NewHandler(commandSvc, cfg.APIKey, cfg.DevEndpoints).Register(mux)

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
