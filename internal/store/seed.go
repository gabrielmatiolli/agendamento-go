package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// demoDays cobre as duas semanas mostradas na página de reserva.
const demoDays = 14

// Clientes inventados que voltam à agenda a cada renovação.
var demoBookings = []struct {
	professional, service string
	hour                  int
	customer, phone       string
}{
	{"Lívia Torres", "Pilates individual", 8, "Marina Duarte", "11900000001"},
	{"Lívia Torres", "Pilates individual", 10, "Otávio Reis", "11900000002"},
	{"Caio Menezes", "Avaliação postural", 9, "Helena Prado", "11900000003"},
	{"Caio Menezes", "Liberação miofascial", 16, "Tomás Vidal", "11900000004"},
	{"Nara Pimentel", "Liberação miofascial", 11, "Bianca Lemos", "11900000005"},
	{"Nara Pimentel", "Liberação miofascial", 14, "Igor Salles", "11900000006"},
}

// PrepareDemo cria o estúdio fictício em um banco vazio e o marca como
// demonstração. Se o banco já tem dados sem essa marca, devolve ErrNotDemo.
func (s *Store) PrepareDemo(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
			return err
		}
		var marked, hasData bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM demo),
			       EXISTS (SELECT 1 FROM professionals) OR EXISTS (SELECT 1 FROM services)`).Scan(&marked, &hasData); err != nil {
			return err
		}
		if marked {
			return nil
		}
		if hasData {
			return ErrNotDemo
		}
		if _, err := tx.Exec(ctx, `INSERT INTO demo DEFAULT VALUES`); err != nil {
			return err
		}

		services := []struct {
			name, desc     string
			minutes, cents int
		}{
			{"Avaliação postural", "Primeira visita: histórico, postura e plano de aulas.", 60, 12000},
			{"Pilates individual", "Aula nos aparelhos, só você e a instrutora.", 60, 9500},
			{"Liberação miofascial", "Sessão manual para soltar tensão muscular.", 45, 11000},
		}
		serviceIDs := make([]int64, len(services))
		for i, v := range services {
			err := tx.QueryRow(ctx, `INSERT INTO services (name, description, duration_min, price_cents) VALUES ($1,$2,$3,$4) RETURNING id`,
				v.name, v.desc, v.minutes, v.cents).Scan(&serviceIDs[i])
			if err != nil {
				return err
			}
		}

		people := []struct {
			name, role string
			services   []int
			shifts     [][2]int
			saturday   bool
		}{
			{"Lívia Torres", "Instrutora de pilates", []int{0, 1}, [][2]int{{7 * 60, 12 * 60}, {14 * 60, 18 * 60}}, true},
			{"Caio Menezes", "Fisioterapeuta", []int{0, 1, 2}, [][2]int{{9 * 60, 13 * 60}, {15 * 60, 20 * 60}}, false},
			{"Nara Pimentel", "Massoterapeuta", []int{2}, [][2]int{{10 * 60, 17 * 60}}, true},
		}
		peopleIDs := make([]int64, len(people))
		for i, p := range people {
			if err := tx.QueryRow(ctx, `INSERT INTO professionals (name, role) VALUES ($1,$2) RETURNING id`, p.name, p.role).Scan(&peopleIDs[i]); err != nil {
				return err
			}
			for _, sv := range p.services {
				if _, err := tx.Exec(ctx, `INSERT INTO professional_services VALUES ($1,$2)`, peopleIDs[i], serviceIDs[sv]); err != nil {
					return err
				}
			}
			for day := time.Monday; day <= time.Friday; day++ {
				for _, sh := range p.shifts {
					if _, err := tx.Exec(ctx, `INSERT INTO working_hours VALUES ($1,$2,$3,$4)`, peopleIDs[i], int(day), sh[0], sh[1]); err != nil {
						return err
					}
				}
			}
			if p.saturday {
				if _, err := tx.Exec(ctx, `INSERT INTO working_hours VALUES ($1,6,480,720)`, peopleIDs[i]); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ResetDemo troca toda a agenda pelos dados de exemplo, uma vez por dia.
// Devolve false se já foi feito hoje ou se o banco não é de demonstração.
func (s *Store) ResetDemo(ctx context.Context, today time.Time) (bool, error) {
	done := false
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// O UPDATE também serve de trava: entre várias instâncias, só uma limpa.
		tag, err := tx.Exec(ctx, `
			UPDATE demo SET last_reset = $1::date WHERE last_reset IS NULL OR last_reset < $1::date`, today.Format(time.DateOnly))
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// Espera reservas em andamento, na mesma fila usada por reserve.
		if _, err := tx.Exec(ctx, `SELECT id FROM professionals ORDER BY id FOR NO KEY UPDATE`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM bookings`); err != nil {
			return err
		}
		y, m, d := today.Date()
		for offset := range demoDays {
			day := time.Date(y, m, d+offset, 0, 0, 0, 0, today.Location())
			if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
				continue
			}
			for i, b := range demoBookings {
				if (i+offset)%3 == 2 {
					continue // deixa os dias diferentes entre si
				}
				start := time.Date(y, m, d+offset, b.hour, 0, 0, 0, today.Location())
				if _, err := tx.Exec(ctx, `
					INSERT INTO bookings (professional_id, service_id, customer_name, phone, during)
					SELECT p.id, s.id, $3, $4, tstzrange($5::timestamptz, $5::timestamptz + s.duration_min * interval '1 minute')
					FROM professionals p, services s WHERE p.name = $1 AND s.name = $2`,
					b.professional, b.service, b.customer, b.phone, start); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, id::text) FROM professionals`, notifyChannel); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done && err == nil, err
}
