package competition

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Seeds reference the original roster, ordered by position in the playoff draw.
type Approval struct {
	Revision int    `json:"revision"`
	Seeds    []int  `json:"seeds"`
	Decision string `json:"decision"`
}

type Slot struct {
	Seed int `json:"seed,omitempty"`
	From int `json:"from,omitempty"`
}

type Fixture struct {
	Number int  `json:"number"`
	Round  int  `json:"round"`
	Bronze bool `json:"bronze,omitempty"`
	Red    Slot `json:"red"`
	Blue   Slot `json:"blue"`
}

type Draw struct {
	Approval
	Byes     []int     `json:"byes,omitempty"`
	Fixtures []Fixture `json:"fixtures"`
}

// Only competitors sharing an actual classification place may be reordered.
func Approve(rows []Standing, plan Plan, input Approval) (Draw, error) {
	n := plan.Qualified
	if n < 4 || n > len(rows) || len(input.Seeds) != n {
		return Draw{}, errors.New("Проверьте число участников плей-офф.")
	}
	places := make([]int, len(rows)+1)
	for _, s := range rows {
		places[s.Seed] = s.Place
	}
	tied := false
	for i, seed := range input.Seeds {
		if seed < 1 || seed > len(rows) || places[seed] != rows[i].Place {
			return Draw{}, errors.New("Проверьте состав и порядок посева. Менять местами можно только участников с одинаковым местом.")
		}
		places[seed] = 0
		if i+1 < len(rows) && rows[i].Place == rows[i+1].Place {
			tied = true
		}
	}
	input.Decision = strings.TrimSpace(input.Decision)
	if tied && input.Decision == "" {
		return Draw{}, errors.New("Укажите основание решения при равенстве мест.")
	}
	if utf8.RuneCountInString(input.Decision) > 300 {
		return Draw{}, errors.New("Сократите основание решения до 300 символов.")
	}
	input.Seeds = slices.Clone(input.Seeds)
	return singleElimination(input, plan.PoolFights), nil
}

// Mirror the seed order at each doubling, keeping seeds 1 and 2 in opposite halves.
// An empty opponent advances the higher seed without a fight or a recorded win.
func singleElimination(input Approval, offset int) Draw {
	draw := Draw{Approval: input}
	order := []int{1, 2}
	for len(order) < len(input.Seeds) {
		expanded := make([]int, 0, 2*len(order))
		for _, rank := range order {
			expanded = append(expanded, rank, 2*len(order)+1-rank)
		}
		order = expanded
	}
	slots := make([]Slot, len(order))
	for i, rank := range order {
		if rank <= len(input.Seeds) {
			slots[i].Seed = input.Seeds[rank-1]
		}
	}
	number := offset
	for len(slots) > 1 {
		next := make([]Slot, 0, len(slots)/2)
		for i := 0; i < len(slots); i += 2 {
			red, blue := slots[i], slots[i+1]
			if blue == (Slot{}) {
				draw.Byes = append(draw.Byes, red.Seed)
				next = append(next, red)
				continue
			}
			if len(slots) == 2 {
				number++
				draw.Fixtures = append(draw.Fixtures, Fixture{Number: number, Round: 2, Bronze: true, Red: red, Blue: blue})
			}
			number++
			draw.Fixtures = append(draw.Fixtures, Fixture{Number: number, Round: len(slots), Red: red, Blue: blue})
			next = append(next, Slot{From: number})
		}
		slots = next
	}
	return draw
}
