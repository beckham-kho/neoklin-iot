package command

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

const maxAttempts = 5

type Publisher interface {
	Publish(topic string, payload []byte) error
	Connected() bool
}

type Dispatcher struct {
	store          *Store
	pub            Publisher
	confirmTimeout time.Duration
	log            *slog.Logger
}

func NewDispatcher(store *Store, pub Publisher, confirmTimeout time.Duration, log *slog.Logger) *Dispatcher {
	return &Dispatcher{store: store, pub: pub, confirmTimeout: confirmTimeout, log: log}
}

func (d *Dispatcher) Run(ctx context.Context) {
	fast := time.NewTicker(500 * time.Millisecond)
	slow := time.NewTicker(2 * time.Second)
	defer fast.Stop()
	defer slow.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-fast.C:
			d.dispatch(ctx)
		case <-slow.C:
			d.sweep(ctx)
		}
	}
}

func (d *Dispatcher) dispatch(ctx context.Context) {
	if !d.pub.Connected() {
		return
	}

	items, err := d.store.Claim(ctx, 10)
	if err != nil {
		d.log.Error("gagal mengambil antrean perintah", "err", err)
		return
	}

	for i, it := range items {
		topic := fmt.Sprintf("laundry/%s/%s/command", it.Outlet, it.Machine)
		if err := d.pub.Publish(topic, it.Payload); err != nil {
			d.log.Warn("kirim perintah gagal", "id", it.ID, "percobaan", it.Attempts, "err", err)
			if rerr := d.store.RecordFailure(ctx, it.ID, err.Error(), maxAttempts); rerr != nil {
				d.log.Error("gagal mencatat kegagalan", "err", rerr)
			}
			for _, rest := range items[i+1:] {
				if rerr := d.store.Release(ctx, rest.ID); rerr != nil {
					d.log.Error("gagal melepas perintah", "err", rerr)
				}
			}
			return
		}
		if err := d.store.MarkSent(ctx, it.ID); err != nil {
			d.log.Error("gagal menandai terkirim", "id", it.ID, "err", err)
			continue
		}
		d.log.Info("perintah terkirim", "id", it.ID, "topic", topic)
	}
}

func (d *Dispatcher) sweep(ctx context.Context) {
	expired, requeued, unconfirmed, err := d.store.Sweep(ctx, d.confirmTimeout)
	if err != nil {
		d.log.Error("sweep perintah gagal", "err", err)
		return
	}
	if expired > 0 {
		d.log.Warn("perintah kedaluwarsa sebelum terkirim", "jumlah", expired)
	}
	if requeued > 0 {
		d.log.Warn("perintah macet dikembalikan ke antrean", "jumlah", requeued)
	}
	if unconfirmed > 0 {
		d.log.Warn("perintah terkirim tetapi tidak dikonfirmasi mesin", "jumlah", unconfirmed)
	}
}
