package command

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
)

type Handler struct {
	svc    *Service
	apiKey string
	dev    bool
}

func NewHandler(svc *Service, apiKey string, dev bool) *Handler {
	return &Handler{svc: svc, apiKey: apiKey, dev: dev}
}

type envelope struct {
	ResultCode string `json:"resultCode"`
	Message    string `json:"message,omitempty"`
	Result     any    `json:"result,omitempty"`
}

type enqueueResult struct {
	Command   Command `json:"command"`
	Duplicate bool    `json:"duplicate"`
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

func (h *Handler) fail(w http.ResponseWriter, err error) {
	var ce *Error
	if errors.As(err, &ce) {
		switch ce.Kind {
		case KindInvalid:
			writeError(w, http.StatusBadRequest, "4000", ce.Msg)
		case KindNotFound:
			writeError(w, http.StatusNotFound, "4040", ce.Msg)
		case KindConflict:
			writeError(w, http.StatusConflict, "4090", ce.Msg)
		}
		return
	}
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "4040", err.Error())
		return
	}
	slog.Error("kesalahan server", "err", err)
	writeError(w, http.StatusInternalServerError, "5000", "kesalahan server")
}

func (h *Handler) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.apiKey != "" {
			got := r.Header.Get("X-API-Key")
			if subtle.ConstantTimeCompare([]byte(got), []byte(h.apiKey)) != 1 {
				writeError(w, http.StatusUnauthorized, "4010", "API key tidak valid")
				return
			}
		}
		next(w, r)
	}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /devices/{outlet}/{machine}/find", h.auth(h.enqueue("find")))
	mux.HandleFunc("POST /devices/{outlet}/{machine}/reset", h.auth(h.enqueue("reset")))
	mux.HandleFunc("GET /devices/{outlet}/{machine}/commands", h.auth(h.list))
	mux.HandleFunc("GET /commands/{id}", h.auth(h.get))

	if h.dev {
		for _, cmd := range []string{"reserve", "ready", "courtesy", "speed", "sim"} {
			mux.HandleFunc("POST /dev/devices/{outlet}/{machine}/"+cmd, h.auth(h.enqueue(cmd)))
		}
	}
}

func (h *Handler) enqueue(cmd string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req Request
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "4000", "body JSON tidak valid: "+err.Error())
			return
		}
		req.Cmd = cmd

		c, dup, err := h.svc.Enqueue(r.Context(), r.PathValue("outlet"), r.PathValue("machine"), req)
		if err != nil {
			h.fail(w, err)
			return
		}

		status := http.StatusAccepted
		if dup {
			status = http.StatusOK
		}
		writeJSON(w, status, envelope{ResultCode: "0000", Result: enqueueResult{Command: c, Duplicate: dup}})
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 200 {
		limit = 200
	}

	list, err := h.svc.List(r.Context(), r.PathValue("outlet"), r.PathValue("machine"), limit)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Result: list})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "4000", "id harus berupa angka")
		return
	}
	c, err := h.svc.Get(r.Context(), id)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envelope{ResultCode: "0000", Result: c})
}
