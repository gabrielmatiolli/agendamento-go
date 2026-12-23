package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// raceConns limita o teste público para não disputar conexões com a agenda.
const raceConns = 8

type Attempt struct {
	Won bool `json:"won"`
	// Ms é quanto tempo depois da largada veio a resposta do banco.
	Ms float64 `json:"ms"`
}

// Race dispara n reservas ao mesmo tempo para um único horário e conta o que o
// banco respondeu a cada uma. Usa a mesma trava e a mesma restrição de reserve.
func (s *Store) Race(ctx context.Context, n int) ([]Attempt, error) {
	var raceID int64
	if err := s.races.QueryRow(ctx, `INSERT INTO races DEFAULT VALUES RETURNING id`).Scan(&raceID); err != nil {
		return nil, err
	}
	defer func() {
		// Limpa mesmo se o visitante fechou a página no meio, e leva junto
		// sobras de um teste interrompido por queda do servidor.
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = s.races.Exec(clean, `DELETE FROM races WHERE id = $1 OR created_at < now() - interval '10 minutes'`, raceID)
	}()

	attempts := make([]Attempt, n)
	failures := make([]error, n)
	begin := make(chan struct{})
	var start time.Time
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			<-begin
			err := pgx.BeginFunc(ctx, s.races, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SELECT id FROM races WHERE id = $1 FOR NO KEY UPDATE`, raceID); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, `
					INSERT INTO race_bookings (race_id, during)
					VALUES ($1, tstzrange('2030-01-01 10:00+00', '2030-01-01 11:00+00'))`, raceID)
				return err
			})
			if err != nil && !isOverlap(err) {
				failures[i] = err
			}
			attempts[i] = Attempt{Won: err == nil, Ms: float64(time.Since(start).Microseconds()) / 1000}
		})
	}
	start = time.Now()
	close(begin)
	wg.Wait()
	return attempts, errors.Join(failures...)
}
