package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"agendamento/internal/agenda"
	"agendamento/internal/store"
)

const (
	sessionCookie = "agenda_sessao"
	sessionTTL    = 12 * time.Hour
)

type readOnlyKey struct{}

// viewer exige uma sessão válida, inclusive a de demonstração.
func (s *Server) viewer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			fail(w, http.StatusUnauthorized, "Entre para ver a agenda.")
			return
		}
		readOnly, err := s.store.Session(r.Context(), hash(c.Value))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			internal(w, r, err)
			return
		}
		// Sessões de visita deixam de valer se a demonstração for desligada.
		if err != nil || readOnly && !s.cfg.Demo {
			fail(w, http.StatusUnauthorized, "Sua sessão expirou. Entre de novo.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), readOnlyKey{}, readOnly)))
	}
}

// admin exige a sessão do estúdio: a de demonstração não altera nada.
func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return s.viewer(func(w http.ResponseWriter, r *http.Request) {
		if isReadOnly(r) {
			fail(w, http.StatusForbidden, "A demonstração é só para leitura.")
			return
		}
		next(w, r)
	})
}

func isReadOnly(r *http.Request) bool {
	readOnly, ok := r.Context().Value(readOnlyKey{}).(bool)
	return !ok || readOnly // na dúvida, o acesso mais restrito
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.logins.allow(s.clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Muitas tentativas. Aguarde 5 minutos.")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if subtle.ConstantTimeCompare(hash(in.Password), hash(s.cfg.AdminPassword)) != 1 {
		fail(w, http.StatusUnauthorized, "Senha incorreta.")
		return
	}
	s.startSession(w, r, false)
}

// demoLogin abre a visita sem senha. Só existe no modo demonstração.
func (s *Server) demoLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Demo {
		fail(w, http.StatusNotFound, "Endereço não encontrado.")
		return
	}
	if !s.visits.allow(s.clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "Muitos acessos em sequência. Aguarde 5 minutos.")
		return
	}
	s.startSession(w, r, true)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, readOnly bool) {
	// O banco guarda só o hash: quem ler a tabela não consegue usar a sessão.
	token := rand.Text()
	if err := s.store.CreateSession(r.Context(), hash(token), time.Now().Add(sessionTTL), readOnly); err != nil {
		internal(w, r, err)
		return
	}
	s.setCookie(w, token, int(sessionTTL.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.store.DeleteSession(r.Context(), hash(c.Value)); err != nil {
			internal(w, r, err)
			return
		}
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) entries(w http.ResponseWriter, r *http.Request) {
	day, err := time.ParseInLocation(time.DateOnly, r.URL.Query().Get("date"), s.cfg.Location)
	if err != nil {
		fail(w, http.StatusBadRequest, "Data inválida.")
		return
	}
	list, err := s.store.Entries(r.Context(), agenda.Interval{Start: day, End: day.AddDate(0, 0, 1)})
	if err != nil {
		internal(w, r, err)
		return
	}
	readOnly := isReadOnly(r)
	if readOnly {
		// A máscara é aplicada aqui para que o dado real nunca chegue ao navegador.
		for i := range list {
			list[i].Customer = maskName(list[i].Customer)
			list[i].Phone = maskPhone(list[i].Phone)
			list[i].Note = ""
		}
	}
	reply(w, http.StatusOK, map[string]any{"entries": list, "readOnly": readOnly})
}

// maskName mantém só as iniciais: "Marina Duarte" vira "M••• D•••".
func maskName(name string) string {
	words := strings.Fields(name)
	for i, word := range words {
		first, _ := utf8.DecodeRuneInString(word)
		words[i] = string(first) + "•••"
	}
	return strings.Join(words, " ")
}

// maskPhone mantém o DDD e os dois últimos dígitos.
func maskPhone(phone string) string {
	if len(phone) < 10 {
		return ""
	}
	return phone[:2] + strings.Repeat("•", len(phone)-4) + phone[len(phone)-2:]
}

func (s *Server) block(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProfessionalID int64  `json:"professionalId"`
		Date           string `json:"date"`
		Start          string `json:"start"`
		End            string `json:"end"`
		Note           string `json:"note"`
	}
	if !decode(w, r, &in) {
		return
	}
	// As horas chegam no relógio do estúdio, não no do navegador.
	const layout = "2006-01-02 15:04"
	start, err1 := time.ParseInLocation(layout, in.Date+" "+in.Start, s.cfg.Location)
	end, err2 := time.ParseInLocation(layout, in.Date+" "+in.End, s.cfg.Location)
	if err1 != nil || err2 != nil || !start.Before(end) {
		fail(w, http.StatusUnprocessableEntity, "O fim do bloqueio precisa ser depois do início.")
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 120 {
		fail(w, http.StatusUnprocessableEntity, "O motivo pode ter até 120 letras.")
		return
	}
	err := s.store.Block(r.Context(), in.ProfessionalID, agenda.Interval{Start: start, End: end}, in.Note)
	switch {
	case errors.Is(err, store.ErrTaken):
		fail(w, http.StatusConflict, "Já existe reserva ou bloqueio nesse período.")
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusUnprocessableEntity, "Profissional não encontrado.")
	case err != nil:
		internal(w, r, err)
	default:
		w.WriteHeader(http.StatusCreated)
	}
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "Reserva inválida.")
		return
	}
	err = s.store.Cancel(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "Esta reserva já foi cancelada.")
	case err != nil:
		internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/api/admin", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.cfg.BehindProxy,
	})
}

func hash(v string) []byte {
	sum := sha256.Sum256([]byte(v))
	return sum[:]
}
