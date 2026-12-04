package ingest

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"laundry/internal/device"
)

type rawMessage struct {
	outlet  string
	machine string
	channel string
	payload []byte
}

type CommandResolver interface {
	OnEvent(ctx context.Context, machineID int64, ev device.Event)
}

type Service struct {
	store    *device.Store
	resolver CommandResolver
	log      *slog.Logger
	msgs     chan rawMessage
}

func New(store *device.Store, resolver CommandResolver, log *slog.Logger) *Service {
	return &Service{store: store, resolver: resolver, log: log, msgs: make(chan rawMessage, 1024)}
}

func (s *Service) OnMessage(_ mqtt.Client, m mqtt.Message) {
	parts := strings.Split(m.Topic(), "/")
	if len(parts) != 4 || parts[0] != "laundry" || parts[1] == "" || parts[2] == "" {
		return
	}
	if len(m.Payload()) == 0 {
		return
	}
	payload := append([]byte(nil), m.Payload()...)
	s.msgs <- rawMessage{outlet: parts[1], machine: parts[2], channel: parts[3], payload: payload}
}

func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-s.msgs:
			s.handle(ctx, m)
		}
	}
}

func (s *Service) handle(ctx context.Context, m rawMessage) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	switch m.channel {
	case "status":
		s.handleStatus(ctx, m)
	case "event":
		s.handleEvent(ctx, m)
	}
}

func (s *Service) handleStatus(ctx context.Context, m rawMessage) {
	var st device.Status
	if err := json.Unmarshal(m.payload, &st); err != nil {
		s.log.Warn("status tidak valid", "outlet", m.outlet, "machine", m.machine, "err", err)
		return
	}

	if !st.Online {
		changed, err := s.store.SetOffline(ctx, m.outlet, m.machine)
		if err != nil {
			s.log.Error("set offline gagal", "err", err)
			return
		}
		if changed {
			s.log.Info("mesin offline", "outlet", m.outlet, "machine", m.machine)
		}
		return
	}

	if st.State == "" {
		s.log.Warn("status tanpa state", "outlet", m.outlet, "machine", m.machine)
		return
	}

	_, prev, err := s.store.ApplyStatus(ctx, m.outlet, m.machine, st)
	if err != nil {
		s.log.Error("simpan status gagal", "outlet", m.outlet, "machine", m.machine, "err", err)
		return
	}
	if prev != st.State {
		s.log.Info("state berubah", "outlet", m.outlet, "machine", m.machine, "dari", prev, "ke", st.State, "code", st.Code)
	}
}

func (s *Service) handleEvent(ctx context.Context, m rawMessage) {
	var ev device.Event
	if err := json.Unmarshal(m.payload, &ev); err != nil || ev.Event == "" {
		s.log.Warn("event tidak valid", "outlet", m.outlet, "machine", m.machine, "err", err)
		return
	}
	if ev.Type == "" {
		ev.Type = "S"
	}

	machineID, inserted, err := s.store.InsertEvent(ctx, m.outlet, m.machine, ev)
	if err != nil {
		s.log.Error("simpan event gagal", "err", err)
		return
	}
	if inserted {
		s.log.Info("event", "outlet", m.outlet, "machine", m.machine, "event", ev.Event, "type", ev.Type, "detail", ev.Detail)
		if s.resolver != nil {
			s.resolver.OnEvent(ctx, machineID, ev)
		}
	} else {
		s.log.Debug("event duplikat diabaikan", "event", ev.Event)
	}
}
