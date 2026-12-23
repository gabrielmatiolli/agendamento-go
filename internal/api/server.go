// Package api expõe a agenda por HTTP e entrega o frontend.
package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"agendamento/internal/agenda"
	"agendamento/internal/store"
)

type Config struct {
	Studio        string
	AdminPassword string
	Location      *time.Location
	BehindProxy   bool
	// ClientIPHeader é o cabeçalho em que o proxy informa o IP do visitante.
	// Só é lido com BehindProxy; vazio equivale a X-Forwarded-For.
	ClientIPHeader string
	Now            func() time.Time // trocado nos testes
	BookingLimit   int              // reservas por IP a cada 10 minutos
	Demo           bool             // libera a visita só para leitura à área do estúdio
}

type Server struct {
	cfg      Config
	store    *store.Store
	hub      *Hub
	logins   *limiter
	visits   *limiter
	bookings *limiter
	races    *limiter
	racing   chan struct{} // vaga única: um teste por vez
}

func New(cfg Config, st *store.Store, hub *Hub, web fs.FS) http.Handler {
	s := &Server{
		cfg: cfg, store: st, hub: hub,
		logins:   newLimiter(8, 5*time.Minute),
		visits:   newLimiter(30, 5*time.Minute),
		bookings: newLimiter(cfg.BookingLimit, 10*time.Minute),
		races:    newLimiter(12, 5*time.Minute),
		racing:   make(chan struct{}, 1),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/catalog", s.catalog)
	mux.HandleFunc("GET /api/availability", s.availability)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("POST /api/bookings", s.book)
	mux.HandleFunc("POST /api/race", s.race)
	mux.HandleFunc("POST /api/admin/login", s.login)
	mux.HandleFunc("POST /api/admin/demo", s.demoLogin)
	mux.HandleFunc("POST /api/admin/logout", s.viewer(s.logout))
	mux.HandleFunc("GET /api/admin/agenda", s.viewer(s.entries))
	mux.HandleFunc("POST /api/admin/blocks", s.admin(s.block))
	mux.HandleFunc("DELETE /api/admin/bookings/{id}", s.admin(s.cancel))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusNotFound, "Endereço não encontrado.")
	})
	mux.Handle("/", spa(web))
	return headers(http.NewCrossOriginProtection().Handler(mux))
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// spa entrega os arquivos do build e devolve index.html para as rotas do React.
func spa(web fs.FS) http.Handler {
	files := http.FileServerFS(web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasPrefix(name, "assets/") {
			if _, err := fs.Stat(web, name); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		if info, err := fs.Stat(web, name); name != "" && err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		if _, err := fs.Stat(web, "index.html"); err != nil {
			http.Error(w, "Frontend não compilado. Rode npm run build na pasta web.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, web, "index.html")
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		http.Error(w, "banco indisponível", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

func (s *Server) catalog(w http.ResponseWriter, r *http.Request) {
	services, err := s.store.Services(r.Context())
	if err != nil {
		internal(w, r, err)
		return
	}
	people, err := s.store.Professionals(r.Context())
	if err != nil {
		internal(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{
		"studio": s.cfg.Studio, "demo": s.cfg.Demo, "timeZone": s.cfg.Location.String(), "today": s.today().Format(time.DateOnly),
		"services": services, "professionals": people,
	})
}

type dayAvailability struct {
	Date  string      `json:"date"`
	Slots []time.Time `json:"slots"` // livres
	Taken []time.Time `json:"taken"` // dentro do expediente, mas ocupados
}

func (s *Server) availability(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	professionalID, err1 := strconv.ParseInt(q.Get("professional"), 10, 64)
	serviceID, err2 := strconv.ParseInt(q.Get("service"), 10, 64)
	days, err3 := strconv.Atoi(q.Get("days"))
	if err1 != nil || err2 != nil || err3 != nil || days < 1 || days > 31 {
		fail(w, http.StatusBadRequest, "Informe service, professional e days (1 a 31).")
		return
	}
	svc, err := s.store.ServiceOf(r.Context(), professionalID, serviceID)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, "Este profissional não atende o serviço escolhido.")
		return
	} else if err != nil {
		internal(w, r, err)
		return
	}
	shifts, err := s.store.Shifts(r.Context(), professionalID)
	if err != nil {
		internal(w, r, err)
		return
	}
	first := s.today()
	busy, err := s.store.Busy(r.Context(), professionalID, agenda.Interval{Start: first, End: first.AddDate(0, 0, days)})
	if err != nil {
		internal(w, r, err)
		return
	}
	out := make([]dayAvailability, days)
	for i := range out {
		day := first.AddDate(0, 0, i)
		free := agenda.Slots(day, shifts, busy, svc.Duration(), s.cfg.Now())
		taken := slices.DeleteFunc(agenda.Slots(day, shifts, nil, svc.Duration(), s.cfg.Now()), func(t time.Time) bool {
			return slices.ContainsFunc(free, t.Equal)
		})
		out[i] = dayAvailability{day.Format(time.DateOnly), free, taken}
	}
	reply(w, http.StatusOK, map[string]any{"days": out})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ServiceID      int64     `json:"serviceId"`
		ProfessionalID int64     `json:"professionalId"`
		Start          time.Time `json:"start"`
		Name           string    `json:"name"`
		Phone          string    `json:"phone"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if n := utf8.RuneCountInString(in.Name); n < 2 || n > 80 {
		fail(w, http.StatusUnprocessableEntity, "Informe seu nome, com 2 a 80 letras.")
		return
	}
	phone, ok := normalizePhone(in.Phone)
	if !ok {
		fail(w, http.StatusUnprocessableEntity, "Informe um telefone com DDD, como (11) 90000-0000.")
		return
	}
	svc, err := s.store.ServiceOf(r.Context(), in.ProfessionalID, in.ServiceID)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusUnprocessableEntity, "Este profissional não atende o serviço escolhido.")
		return
	} else if err != nil {
		internal(w, r, err)
		return
	}
	shifts, err := s.store.Shifts(r.Context(), in.ProfessionalID)
	if err != nil {
		internal(w, r, err)
		return
	}
	// Confere se o início existe na grade; quem decide se está livre é o banco.
	start := in.Start.In(s.cfg.Location)
	offered := agenda.Slots(start, shifts, nil, svc.Duration(), s.cfg.Now())
	if !slices.ContainsFunc(offered, start.Equal) || !start.Before(s.today().AddDate(0, 0, agenda.MaxDaysAhead)) {
		fail(w, http.StatusUnprocessableEntity, "Este horário não está disponível para reserva.")
		return
	}
	if !s.bookings.allow(s.clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Muitas reservas em sequência. Tente de novo em alguns minutos.")
		return
	}
	period := agenda.Interval{Start: start, End: start.Add(svc.Duration())}
	err = s.store.Book(r.Context(), store.NewBooking{
		ProfessionalID: in.ProfessionalID, ServiceID: in.ServiceID,
		Customer: in.Name, Phone: phone, Interval: period,
	})
	switch {
	case errors.Is(err, store.ErrTaken):
		fail(w, http.StatusConflict, "Alguém acabou de reservar este horário. Escolha outro.")
	case err != nil:
		internal(w, r, err)
	default:
		reply(w, http.StatusCreated, map[string]any{"start": period.Start, "end": period.End})
	}
}

const raceSize = 60

// race roda o teste "Tente quebrar". Só existe no modo demonstração.
func (s *Server) race(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Demo {
		fail(w, http.StatusNotFound, "Endereço não encontrado.")
		return
	}
	if !s.races.allow(s.clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Você já testou bastante. Tente de novo em 5 minutos.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	select {
	case s.racing <- struct{}{}:
		defer func() { <-s.racing }()
	case <-ctx.Done():
		fail(w, http.StatusServiceUnavailable, "Há muita gente testando agora. Tente de novo em instantes.")
		return
	}
	attempts, err := s.store.Race(ctx, raceSize)
	if err != nil {
		internal(w, r, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"attempts": attempts})
}

// events mantém a conexão aberta e avisa qual agenda mudou (Server-Sent Events).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	ch, cancel, ok := s.hub.Subscribe()
	if !ok {
		fail(w, http.StatusServiceUnavailable, "Atualização ao vivo indisponível.")
		return
	}
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	fmt.Fprint(w, "retry: 2000\n\n")
	if rc.Flush() != nil {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case id, open := <-ch:
			if !open {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", id)
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		}
		if rc.Flush() != nil {
			return
		}
	}
}

func (s *Server) today() time.Time {
	y, m, d := s.cfg.Now().In(s.cfg.Location).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, s.cfg.Location)
}

// clientIP usa o último endereço do cabeçalho: em X-Forwarded-For, é o escrito
// pelo proxy mais próximo; os anteriores podem ser forjados pelo cliente.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.BehindProxy {
		if v := r.Header.Values(cmp.Or(s.cfg.ClientIPHeader, "X-Forwarded-For")); len(v) > 0 {
			parts := strings.Split(v[len(v)-1], ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func normalizePhone(raw string) (string, bool) {
	digits := strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, raw)
	if len(digits) >= 12 {
		digits = strings.TrimPrefix(digits, "55")
	}
	return digits, len(digits) == 10 || len(digits) == 11
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		fail(w, http.StatusBadRequest, "Dados inválidos.")
		return false
	}
	return true
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("resposta interrompida", "erro", err)
	}
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}

func internal(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() == nil {
		slog.Error("falha na requisição", "rota", r.Pattern, "erro", err)
	}
	fail(w, http.StatusInternalServerError, "Algo falhou do nosso lado. Tente de novo.")
}
