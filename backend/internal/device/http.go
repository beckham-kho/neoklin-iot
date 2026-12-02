package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
)

type Handler struct {
	store *Store
}

func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
}

type envelope struct {
	ResultCode string `json:"resultCode"`
	Message    string `json:"message,omitempty"`
	Result     any    `json:"result,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("gagal menulis respons", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, envelope{ResultCode: code, Message: message})
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /devices", h.list)
	mux.HandleFunc("GET /devices/{outlet}/{machine}", h.get)
	mux.HandleFunc("GET /devices/{outlet}/{machine}/events", h.events)
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	if err := h.store.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "5030", "database tidak terjangkau")
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Message: "ok"})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	machines, err := h.store.List(r.Context())
	if err != nil {
		slog.Error("list mesin gagal", "err", err)
		writeError(w, http.StatusInternalServerError, "5000", "kesalahan server")
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Result: machines})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	m, err := h.store.Get(r.Context(), r.PathValue("outlet"), r.PathValue("machine"))
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "4040", "mesin tidak ditemukan")
		return
	}
	if err != nil {
		slog.Error("get mesin gagal", "err", err)
		writeError(w, http.StatusInternalServerError, "5000", "kesalahan server")
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Result: m})
}

func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	outlet, machine := r.PathValue("outlet"), r.PathValue("machine")

	if _, err := h.store.Get(r.Context(), outlet, machine); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "4040", "mesin tidak ditemukan")
			return
		}
		slog.Error("get mesin gagal", "err", err)
		writeError(w, http.StatusInternalServerError, "5000", "kesalahan server")
		return
	}

	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}

	events, err := h.store.Events(r.Context(), outlet, machine, limit)
	if err != nil {
		slog.Error("ambil event gagal", "err", err)
		writeError(w, http.StatusInternalServerError, "5000", "kesalahan server")
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Result: events})
}
