package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
	"time"

	"laundry/internal/device"
)

var (
	refPattern  = regexp.MustCompile(`^[A-Za-z0-9:_.\-]{1,64}$`)
	codePattern = regexp.MustCompile(`^[A-Z0-9]{1,4}$`)
)

var simActions = map[string]bool{
	"door_open":   true,
	"door_close":  true,
	"unbalance":   true,
	"clear_error": true,
}

type Service struct {
	store   *Store
	devices *device.Store
	ttl     time.Duration
	log     *slog.Logger
}

func NewService(store *Store, devices *device.Store, ttl time.Duration, log *slog.Logger) *Service {
	return &Service{store: store, devices: devices, ttl: ttl, log: log}
}

func invalid(msg string) error  { return &Error{Kind: KindInvalid, Msg: msg} }
func conflict(msg string) error { return &Error{Kind: KindConflict, Msg: msg} }

func buildPayload(req Request) (map[string]any, error) {
	payload := map[string]any{"cmd": req.Cmd}

	switch req.Cmd {
	case "find", "reset":
	case "reserve":
		sec := req.Seconds
		if sec == 0 {
			sec = 30
		}
		if sec < 5 || sec > 600 {
			return nil, invalid("seconds harus 5-600")
		}
		payload["seconds"] = sec
		if req.Code != "" {
			payload["code"] = req.Code
		}
		if req.Ref != "" {
			payload["ref"] = req.Ref
		}
	case "ready", "courtesy":
		if req.Course < 1 || req.Course > 4 {
			return nil, invalid("course harus 1-4")
		}
		if req.Ref == "" {
			return nil, invalid("ref wajib diisi untuk " + req.Cmd)
		}
		payload["course"] = req.Course
		payload["ref"] = req.Ref
		if req.Cmd == "ready" {
			if req.Paid < 0 {
				return nil, invalid("paid tidak boleh negatif")
			}
			payload["paid"] = req.Paid
		}
		if req.Code != "" {
			payload["code"] = req.Code
		}
	case "speed":
		if req.Factor < 1 || req.Factor > 600 {
			return nil, invalid("factor harus 1-600")
		}
		payload["factor"] = req.Factor
	case "sim":
		if !simActions[req.Action] {
			return nil, invalid("action harus salah satu: door_open, door_close, unbalance, clear_error")
		}
		payload["action"] = req.Action
	default:
		return nil, invalid("perintah tidak dikenal: " + req.Cmd)
	}
	return payload, nil
}

func samePayload(stored json.RawMessage, fresh map[string]any) bool {
	var a map[string]any
	if err := json.Unmarshal(stored, &a); err != nil {
		return false
	}
	b := map[string]any{}
	raw, _ := json.Marshal(fresh)
	_ = json.Unmarshal(raw, &b)
	return reflect.DeepEqual(a, b)
}

func (s *Service) Enqueue(ctx context.Context, outlet, machine string, req Request) (Command, bool, error) {
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if req.Code != "" && !codePattern.MatchString(req.Code) {
		return Command{}, false, invalid("code harus 1-4 karakter A-Z atau 0-9")
	}
	if req.Ref != "" && !refPattern.MatchString(req.Ref) {
		return Command{}, false, invalid("ref hanya boleh huruf, angka, dan : _ . - (maksimal 64 karakter)")
	}

	payload, err := buildPayload(req)
	if err != nil {
		return Command{}, false, err
	}

	m, err := s.devices.Get(ctx, outlet, machine)
	if errors.Is(err, device.ErrNotFound) {
		return Command{}, false, &Error{Kind: KindNotFound, Msg: "mesin tidak ditemukan"}
	}
	if err != nil {
		return Command{}, false, err
	}

	if req.Ref != "" {
		existing, found, err := s.store.FindByRef(ctx, req.Cmd, req.Ref)
		if err != nil {
			return Command{}, false, err
		}
		if found {
			return s.asDuplicate(existing, m.DeviceID, payload)
		}
	}

	if !m.Online {
		return Command{}, false, conflict("mesin offline")
	}
	switch req.Cmd {
	case "reserve":
		if !m.Reservable {
			return Command{}, false, conflict(fmt.Sprintf("mesin tidak tersedia (state %s, error %s)", m.State, m.Error))
		}
	case "ready", "courtesy":
		if (m.State != "INITIAL" && m.State != "RESERVED") || m.Error != "ERROR_NO" {
			return Command{}, false, conflict(fmt.Sprintf("mesin tidak siap (state %s, error %s)", m.State, m.Error))
		}
		if m.State == "RESERVED" && req.Code != "" && m.Code != "" && req.Code != m.Code {
			return Command{}, false, conflict(fmt.Sprintf("code %s tidak cocok dengan reservasi %s", req.Code, m.Code))
		}
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return Command{}, false, err
	}
	c, inserted, err := s.store.Insert(ctx, m.ID, req.Cmd, raw, req.Ref, time.Now().Add(s.ttl))
	if err != nil {
		return Command{}, false, err
	}
	if !inserted {
		return s.asDuplicate(c, m.DeviceID, payload)
	}
	s.log.Info("perintah dimasukkan ke antrean", "id", c.ID, "mesin", m.DeviceID, "cmd", c.Cmd)
	return c, false, nil
}

func (s *Service) asDuplicate(existing Command, deviceID string, payload map[string]any) (Command, bool, error) {
	if existing.DeviceID != deviceID {
		return Command{}, false, conflict("ref sudah dipakai untuk mesin lain")
	}
	if !samePayload(existing.Payload, payload) {
		return Command{}, false, conflict("ref sudah dipakai untuk perintah dengan parameter berbeda")
	}
	return existing, true, nil
}

func (s *Service) Get(ctx context.Context, id int64) (Command, error) {
	return s.store.Get(ctx, id)
}

func (s *Service) List(ctx context.Context, outlet, machine string, limit int) ([]Command, error) {
	if _, err := s.devices.Get(ctx, outlet, machine); err != nil {
		if errors.Is(err, device.ErrNotFound) {
			return nil, &Error{Kind: KindNotFound, Msg: "mesin tidak ditemukan"}
		}
		return nil, err
	}
	return s.store.ListByMachine(ctx, outlet, machine, limit)
}

func expects(cmd, action, event string) bool {
	switch cmd {
	case "find":
		return event == "FIND"
	case "speed":
		return event == "SPEED"
	case "reset":
		return event == "INITIAL"
	case "reserve":
		return event == "RESERVED"
	case "ready", "courtesy":
		return event == "READY"
	case "sim":
		switch action {
		case "door_open":
			return event == "ERROR_DE1"
		case "unbalance":
			return event == "ERROR_UE"
		case "door_close", "clear_error":
			return event == "WASHING" || event == "RINSING" || event == "SPINNING"
		}
	}
	return false
}

func (s *Service) OnEvent(ctx context.Context, machineID int64, ev device.Event) {
	switch ev.Event {
	case "CMD_REJECTED":
		cmd, reason, ok := strings.Cut(ev.Detail, ": ")
		if !ok {
			return
		}
		id, err := s.store.ResolveByCmd(ctx, machineID, cmd, StatusRejected, reason)
		s.logResolved(id, StatusRejected, reason, err)
	case "DUPLICATE":
		cmd, _, ok := strings.Cut(ev.Detail, " ref ")
		if !ok {
			return
		}
		note := "mesin sudah pernah menerapkan perintah dengan ref yang sama"
		id, err := s.store.ResolveByCmd(ctx, machineID, cmd, StatusConfirmed, note)
		s.logResolved(id, StatusConfirmed, note, err)
	default:
		id, err := s.store.ConfirmByEvent(ctx, machineID, ev.Event)
		s.logResolved(id, StatusConfirmed, "", err)
	}
}

func (s *Service) logResolved(id int64, status, note string, err error) {
	if err != nil {
		s.log.Error("gagal memperbarui status perintah", "err", err)
		return
	}
	if id == 0 {
		return
	}
	s.log.Info("status perintah", "id", id, "status", status, "catatan", note)
}
