// Package agenda reúne as regras de horário. Não conhece banco nem HTTP.
package agenda

import "time"

const (
	// SlotStep é o intervalo entre os inícios oferecidos ao cliente.
	SlotStep = 30 * time.Minute
	// MinLead é a antecedência mínima para reservar.
	MinLead = time.Hour
	// MaxDaysAhead limita até quando a agenda fica aberta.
	MaxDaysAhead = 60
)

// Shift é um turno de trabalho, em minutos contados desde a meia-noite.
type Shift struct {
	Weekday  time.Weekday
	StartMin int
	EndMin   int
}

// Interval é um período fechado no início e aberto no fim: [Start, End).
type Interval struct {
	Start time.Time
	End   time.Time
}

func (a Interval) Overlaps(b Interval) bool {
	return a.Start.Before(b.End) && b.Start.Before(a.End)
}

// Slots devolve os inícios livres de um dia para um serviço com a duração dada.
// O fuso usado é o de day.
func Slots(day time.Time, shifts []Shift, busy []Interval, duration time.Duration, now time.Time) []time.Time {
	slots := []time.Time{}
	if duration <= 0 {
		return slots
	}
	earliest := now.Add(MinLead)
	y, m, d := day.Date()
	at := func(min int) time.Time { return time.Date(y, m, d, 0, min, 0, 0, day.Location()) }

	for _, sh := range shifts {
		if sh.Weekday != day.Weekday() {
			continue
		}
		end := at(sh.EndMin)
		for start := at(sh.StartMin); !start.Add(duration).After(end); start = start.Add(SlotStep) {
			slot := Interval{start, start.Add(duration)}
			if start.Before(earliest) || overlapsAny(slot, busy) {
				continue
			}
			slots = append(slots, start)
		}
	}
	return slots
}

func overlapsAny(slot Interval, busy []Interval) bool {
	for _, b := range busy {
		if slot.Overlaps(b) {
			return true
		}
	}
	return false
}
