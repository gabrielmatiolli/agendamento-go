package agenda

import (
	"slices"
	"testing"
	"time"
)

func TestSlots(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	monday := time.Date(2027, 1, 4, 0, 0, 0, 0, loc)
	at := func(h, m int) time.Time { return time.Date(2027, 1, 4, h, m, 0, 0, loc) }
	shifts := []Shift{{time.Monday, 8 * 60, 10 * 60}, {time.Monday, 14 * 60, 15 * 60}}
	yesterday := monday.AddDate(0, 0, -1)

	tests := []struct {
		name     string
		day      time.Time
		busy     []Interval
		duration time.Duration
		now      time.Time
		want     []string
	}{
		{"dia livre respeita os dois turnos", monday, nil, time.Hour, yesterday, []string{"08:00", "08:30", "09:00", "14:00"}},
		{"reserva remove todos os inícios que a invadem", monday, []Interval{{at(8, 30), at(9, 0)}}, time.Hour, yesterday, []string{"09:00", "14:00"}},
		{"horários encostados não conflitam", monday, []Interval{{at(9, 0), at(10, 0)}}, time.Hour, yesterday, []string{"08:00", "14:00"}},
		{"serviço de 45 minutos não passa do fim do turno", monday, nil, 45 * time.Minute, yesterday, []string{"08:00", "08:30", "09:00", "14:00"}},
		{"antecedência mínima", monday, nil, time.Hour, at(8, 0), []string{"09:00", "14:00"}},
		{"dia sem expediente", monday.AddDate(0, 0, 1), nil, time.Hour, yesterday, nil},
		{"serviço maior que o turno", monday, nil, 3 * time.Hour, yesterday, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, s := range Slots(tt.day, shifts, tt.busy, tt.duration, tt.now) {
				got = append(got, s.Format("15:04"))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("obtido %v, esperado %v", got, tt.want)
			}
		})
	}
}
