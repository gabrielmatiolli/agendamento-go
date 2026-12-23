// Package store guarda tudo que fala com o PostgreSQL.
package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"agendamento/internal/agenda"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

var (
	ErrTaken    = errors.New("horário já ocupado")
	ErrNotFound = errors.New("não encontrado")
	ErrNotDemo  = errors.New("DEMO_MODE exige um banco vazio ou criado como demonstração; este tem outros dados")
)

const (
	notifyChannel      = "agenda"
	exclusionViolation = "23P01"
	migrationLock      = 7402611
)

type Service struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	DurationMin int    `json:"durationMin"`
	PriceCents  int    `json:"priceCents"`
}

func (s Service) Duration() time.Duration { return time.Duration(s.DurationMin) * time.Minute }

type Professional struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	ServiceIDs []int64 `json:"serviceIds"`
}

type NewBooking struct {
	ProfessionalID int64
	ServiceID      int64
	Customer       string
	Phone          string
	agenda.Interval
}

// Entry é uma linha da agenda do estúdio: reserva ou bloqueio.
type Entry struct {
	ID             int64     `json:"id"`
	ProfessionalID int64     `json:"professionalId"`
	Service        *string   `json:"service"`
	Customer       string    `json:"customer"`
	Phone          string    `json:"phone"`
	Note           string    `json:"note"`
	Start          time.Time `json:"start"`
	End            time.Time `json:"end"`
}

type Store struct {
	pool  *pgxpool.Pool
	races *pgxpool.Pool // só para o teste público de reservas simultâneas
}

func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	cfg := pool.Config()
	cfg.MaxConns, cfg.MinConns = raceConns, 0
	cfg.MaxConnIdleTime = time.Minute
	races, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool, races}, nil
}

func (s *Store) Close() {
	s.pool.Close()
	s.races.Close()
}

func isOverlap(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == exclusionViolation
}

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Migrate cria as tabelas que faltam. A trava evita corrida entre instâncias.
func (s *Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
}

func (s *Store) Services(ctx context.Context) ([]Service, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, description, duration_min, price_cents FROM services ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Service])
}

func (s *Store) Professionals(ctx context.Context) ([]Professional, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.role,
		       coalesce(array_agg(ps.service_id ORDER BY ps.service_id) FILTER (WHERE ps.service_id IS NOT NULL), '{}')
		FROM professionals p LEFT JOIN professional_services ps ON ps.professional_id = p.id
		GROUP BY p.id ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Professional])
}

// ServiceOf devolve o serviço somente se o profissional o atende.
func (s *Store) ServiceOf(ctx context.Context, professionalID, serviceID int64) (Service, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT s.id, s.name, s.description, s.duration_min, s.price_cents
		FROM services s JOIN professional_services ps ON ps.service_id = s.id
		WHERE ps.professional_id = $1 AND s.id = $2`, professionalID, serviceID)
	if err != nil {
		return Service{}, err
	}
	svc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Service])
	if errors.Is(err, pgx.ErrNoRows) {
		return Service{}, ErrNotFound
	}
	return svc, err
}

func (s *Store) Shifts(ctx context.Context, professionalID int64) ([]agenda.Shift, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT weekday, start_min, end_min FROM working_hours
		WHERE professional_id = $1 ORDER BY weekday, start_min`, professionalID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[agenda.Shift])
}

// Busy lista os períodos ocupados que tocam o intervalo pedido.
func (s *Store) Busy(ctx context.Context, professionalID int64, window agenda.Interval) ([]agenda.Interval, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT lower(during), upper(during) FROM bookings
		WHERE professional_id = $1 AND cancelled_at IS NULL AND during && tstzrange($2, $3)`,
		professionalID, window.Start, window.End)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[agenda.Interval])
}

func (s *Store) Book(ctx context.Context, b NewBooking) error {
	return s.reserve(ctx, b.ProfessionalID, `
		INSERT INTO bookings (professional_id, during, service_id, customer_name, phone)
		VALUES ($1, tstzrange($2, $3), $4, $5, $6)`,
		b.ProfessionalID, b.Start, b.End, b.ServiceID, b.Customer, b.Phone)
}

func (s *Store) Block(ctx context.Context, professionalID int64, period agenda.Interval, note string) error {
	return s.reserve(ctx, professionalID, `
		INSERT INTO bookings (professional_id, during, note) VALUES ($1, tstzrange($2, $3), $4)`,
		professionalID, period.Start, period.End, note)
}

// reserve grava um período na agenda de um profissional.
//
// Quem garante que não há sobreposição é a restrição EXCLUDE. A trava na linha
// do profissional só organiza a fila: sem ela, inserções simultâneas podem
// esperar umas pelas outras e o PostgreSQL encerra uma delas por deadlock.
func (s *Store) reserve(ctx context.Context, professionalID int64, insert string, args ...any) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `SELECT id FROM professionals WHERE id = $1 FOR NO KEY UPDATE`, professionalID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insert, args...); err != nil {
			return err
		}
		return notify(ctx, tx, professionalID)
	})
	if isOverlap(err) {
		return ErrTaken
	}
	return err
}

func (s *Store) Cancel(ctx context.Context, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var professionalID int64
		err := tx.QueryRow(ctx, `
			UPDATE bookings SET cancelled_at = now()
			WHERE id = $1 AND cancelled_at IS NULL RETURNING professional_id`, id).Scan(&professionalID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return notify(ctx, tx, professionalID)
	})
}

func (s *Store) Entries(ctx context.Context, window agenda.Interval) ([]Entry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.professional_id, s.name, b.customer_name, b.phone, b.note, lower(b.during), upper(b.during)
		FROM bookings b LEFT JOIN services s ON s.id = b.service_id
		WHERE b.cancelled_at IS NULL AND b.during && tstzrange($1, $2)
		ORDER BY lower(b.during), b.id`, window.Start, window.End)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Entry])
}

// notify só chega aos ouvintes se a transação for confirmada.
func notify(ctx context.Context, tx pgx.Tx, professionalID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, notifyChannel, fmt.Sprint(professionalID))
	return err
}

// Listen chama fn a cada mudança na agenda, até o contexto ser cancelado ou a
// conexão cair. ready é chamado quando a escuta já está ativa.
func (s *Store) Listen(ctx context.Context, ready func(), fn func(professionalID string)) error {
	pooled, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// Tira a conexão do pool: ela fica dedicada à escuta.
	conn := pooled.Hijack()
	defer conn.Close(context.WithoutCancel(ctx))

	if _, err := conn.Exec(ctx, "LISTEN "+notifyChannel); err != nil {
		return err
	}
	ready()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		fn(n.Payload)
	}
}

func (s *Store) CreateSession(ctx context.Context, tokenHash []byte, expires time.Time, readOnly bool) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO sessions (token_hash, expires_at, read_only) VALUES ($1, $2, $3)`, tokenHash, expires, readOnly)
	return err
}

// Session devolve ErrNotFound se a sessão não existe ou expirou.
func (s *Store) Session(ctx context.Context, tokenHash []byte) (readOnly bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT read_only FROM sessions WHERE token_hash = $1 AND expires_at > now()`, tokenHash).Scan(&readOnly)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	return readOnly, err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash)
	return err
}
