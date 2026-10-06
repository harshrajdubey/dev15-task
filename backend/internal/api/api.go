package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"mallops/internal/model"
	"mallops/internal/service"
)

func New(svc *service.Service) http.Handler {
	mux := http.NewServeMux()
	h := &handler{svc: svc}
	mux.HandleFunc("GET /api/v1/health", h.health)
	mux.HandleFunc("GET /api/v1/session", h.session)
	mux.HandleFunc("GET /api/v1/days", h.days)
	mux.HandleFunc("POST /api/v1/day/load", h.load)
	mux.HandleFunc("POST /api/v1/day/events", h.eventsIn)
	mux.HandleFunc("GET /api/v1/day/{day_id}/summary", h.summary)
	mux.HandleFunc("GET /api/v1/day/{day_id}/events", h.eventsOut)
	mux.HandleFunc("GET /api/v1/day/{day_id}/series", h.series)
	return withCORS(recoverMW(logMW(mux)))
}

type handler struct {
	svc *service.Service
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) session(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Session())
}

func (h *handler) days(w http.ResponseWriter, _ *http.Request) {
	rows, err := h.svc.History()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

type loadBody struct {
	DayID  string        `json:"day_id"`
	Items  []model.Item  `json:"items"`
	Events []model.Event `json:"events"`
}

func (h *handler) load(w http.ResponseWriter, r *http.Request) {
	var body loadBody
	if err := decode(w, r, 32<<20, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_body", "could not read the day payload", nil)
		return
	}
	n, err := h.svc.Load(body.DayID, body.Items, body.Events)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"day_id":      body.DayID,
		"status":      "ready",
		"event_count": n,
	})
}

func (h *handler) eventsIn(w http.ResponseWriter, r *http.Request) {
	var ev model.Event
	if err := decode(w, r, 1<<20, &ev); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_body", "could not read the event", nil)
		return
	}
	resp, err := h.svc.Ingest(ev)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *handler) summary(w http.ResponseWriter, r *http.Request) {
	sum, err := h.svc.Summary(r.PathValue("day_id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (h *handler) eventsOut(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	unlimited := !q.Has("limit")
	limit := 50
	offset := 0
	if q.Has("limit") {
		limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if q.Has("offset") {
		offset, _ = strconv.Atoi(q.Get("offset"))
	}
	page, err := h.svc.Events(r.PathValue("day_id"), q.Get("order"), limit, offset, unlimited)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *handler) series(w http.ResponseWriter, r *http.Request) {
	maxPoints := 240
	if raw := r.URL.Query().Get("max"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 1 {
			maxPoints = n
		}
	}
	if maxPoints > 2000 {
		maxPoints = 2000
	}
	ser, err := h.svc.Series(r.PathValue("day_id"), maxPoints)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ser)
}

func decode(w http.ResponseWriter, r *http.Request, max int64, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	return dec.Decode(dst)
}

func fail(w http.ResponseWriter, err error) {
	var order *service.OrderError
	switch {
	case errors.As(err, &order):
		writeErr(w, http.StatusConflict, "out_of_order", "event seq is not the next one", map[string]any{
			"expected": order.Expected,
		})
	case errors.Is(err, service.ErrNoDay):
		writeErr(w, http.StatusBadRequest, "no_day", "load a day before sending events", nil)
	case errors.Is(err, service.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "no such day", nil)
	case errors.Is(err, service.ErrBadInput):
		writeErr(w, http.StatusBadRequest, "bad_input", err.Error(), nil)
	default:
		log.Printf("request failed: %v", err)
		writeErr(w, http.StatusInternalServerError, "internal", "something went wrong on the floor", nil)
	}
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string, extra map[string]any) {
	body := map[string]any{
		"error":   errCode,
		"message": msg,
	}
	for k, v := range extra {
		body[k] = v
	}
	writeJSON(w, code, body)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Event posts are the hot path; logging each one drowns everything else.
		if !(r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/events")) {
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v", rec)
				writeErr(w, http.StatusInternalServerError, "internal", "something went wrong on the floor", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
