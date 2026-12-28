package competition

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

type Entry struct {
	Rings    int      `json:"rings"`
	Title    string   `json:"title"`
	Names    []string `json:"names"`
	Seconds  int      `json:"seconds"`
	Settings Settings `json:"settings"`
}

type Pair struct {
	Round int `json:"round"`
	Red   int `json:"red"`
	Blue  int `json:"blue"`
}

type Schedule struct {
	Entry
	Plan  Plan     `json:"plan"`
	Pools [][]Pair `json:"pools"`
}

func SchedulePools(entry Entry) (Schedule, error) {
	if entry.Rings == 0 {
		entry.Rings = 2
	}
	if entry.Rings < 1 || entry.Rings > 16 {
		return Schedule{}, errors.New("Количество ристалищ — от 1 до 16.")
	}
	entry.Title = strings.TrimSpace(entry.Title)
	if entry.Title == "" || utf8.RuneCountInString(entry.Title) > 100 {
		return Schedule{}, errors.New("Укажите название турнира длиной до 100 символов.")
	}
	if entry.Seconds < 1 || entry.Seconds > 3600 {
		return Schedule{}, errors.New("Укажите время боя от 1 до 3600 секунд.")
	}
	plan, err := Preview(entry.Settings)
	if err != nil {
		return Schedule{}, err
	}
	if len(entry.Names) != entry.Settings.Participants {
		return Schedule{}, fmt.Errorf("Для этого плана нужно %d имён. Сейчас в списке %d.", entry.Settings.Participants, len(entry.Names))
	}
	entry.Names = slices.Clone(entry.Names)
	seen := map[string]bool{}
	for i, name := range entry.Names {
		name = strings.TrimSpace(name)
		if name == "" || utf8.RuneCountInString(name) > 60 {
			return Schedule{}, fmt.Errorf("Участник №%d: укажите имя длиной до 60 символов.", i+1)
		}
		normalized := strings.ToLower(strings.Join(strings.Fields(name), " "))
		if seen[normalized] {
			return Schedule{}, fmt.Errorf("Имя «%s» повторяется. Добавьте клуб или инициалы.", name)
		}
		seen[normalized] = true
		entry.Names[i] = name
	}
	result := Schedule{Entry: entry, Plan: plan}
	for _, pool := range plan.Seeds {
		result.Pools = append(result.Pools, roundRobin(pool))
	}
	return result, nil
}

// Rotate all but the first seed. Zero is a rest position in an odd pool.
func roundRobin(seeds []int) []Pair {
	ring := slices.Clone(seeds)
	if len(ring)%2 != 0 {
		ring = append(ring, 0)
	}
	n := len(ring)
	pairs := make([]Pair, 0, len(seeds)*(len(seeds)-1)/2)
	for round := 1; round < n; round++ {
		for i := 0; i < n/2; i++ {
			a, b := ring[i], ring[n-1-i]
			if a == 0 || b == 0 {
				continue
			}
			if i == 0 && round%2 == 0 {
				a, b = b, a
			}
			pairs = append(pairs, Pair{Round: round, Red: a, Blue: b})
		}
		last := ring[n-1]
		copy(ring[2:], ring[1:n-1])
		ring[1] = last
	}
	return pairs
}

type Standing struct {
	Place int `json:"place"`

	Seed    int `json:"seed"`
	Played  int `json:"played"`
	Wins    int `json:"wins"`
	Draws   int `json:"draws"`
	For     int `json:"for"`
	Against int `json:"against"`
}

func (s Standing) Difference() int { return s.For - s.Against }

func (s Standing) Compare(other Standing) int {
	// Compare exact win fractions. Unplayed entries go last.
	if s.Played == 0 || other.Played == 0 {
		return min(other.Played, 1) - min(s.Played, 1)
	}
	if delta := other.Wins*s.Played - s.Wins*other.Played; delta != 0 {
		return delta
	}
	if delta := other.Difference() - s.Difference(); delta != 0 {
		return delta
	}
	return other.For - s.For
}

func (s *Standing) Add(scored, conceded int) {
	s.Played++
	s.For += scored
	s.Against += conceded
	if scored > conceded {
		s.Wins++
	} else if scored == conceded {
		s.Draws++
	}
}

// Rank leaves an exact tie unresolved, even if it straddles the cut.
func Rank(rows []Standing, quota int) bool {
	slices.SortStableFunc(rows, Standing.Compare)
	for i := range rows {
		rows[i].Place = i + 1
		if i > 0 && rows[i].Compare(rows[i-1]) == 0 {
			rows[i].Place = rows[i-1].Place
		}
	}
	return quota > 0 && quota < len(rows) && rows[quota-1].Place == rows[quota].Place
}
