package bout

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

type PlayoffMatch struct {
	Match
	Bronze   bool `json:"bronze"`
	RedFrom  int  `json:"redFrom,omitempty"`
	BlueFrom int  `json:"blueFrom,omitempty"`
}

type Playoff struct {
	competition.Approval
	Byes     []int          `json:"byes"`
	Matches  []PlayoffMatch `json:"matches"`
	Finished int            `json:"finished"`
}

type Place struct {
	Seed  int `json:"seed"`
	Place int `json:"place"`
}

// Freeze the draw only after all pool protocols are final. Identical retries are safe.
func (s *Store) ApprovePlayoff(id, key string, input competition.Approval) error {
	e, err := s.eventByID(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sha256.Sum256([]byte(key)) != e.data.KeyHash {
		return ErrDenied
	}
	input.Decision = strings.TrimSpace(input.Decision)
	if existing := e.data.Draw; existing != nil {
		if slices.Equal(input.Seeds, existing.Seeds) && input.Decision == existing.Decision {
			return nil
		}
		return errors.New("Посев уже утверждён. Обновите расписание.")
	}
	if e.data.Schedule.Plan.Qualified == 0 {
		return errors.New("Круговой турнир проводится без плей-офф.")
	}
	view, err := s.snapshot(&e.data)
	if err != nil {
		return err
	}
	if view.Revision != input.Revision {
		return ErrConflict
	}
	if view.Finished != view.Total {
		return errors.New("Сначала завершите все бои в пулах.")
	}
	draw, err := competition.Approve(view.Standings, e.data.Schedule.Plan, input)
	if err != nil {
		return err
	}
	next := e.data
	next.Draw = &draw
	if err = s.save("event-"+id, next); err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	e.data = next
	return nil
}

func (s *Store) readMatch(data *eventRecord, pair competition.Pair, number int) (Match, error) {
	m := Match{Pair: pair, Number: number, ID: data.Fights[number]}
	if m.ID == "" {
		return m, nil
	}
	state, _, err := s.Read(m.ID)
	if err != nil {
		return Match{}, fmt.Errorf("%w: missing match %d: %v", ErrStorage, number, err)
	}
	m.RedScore, m.BlueScore, m.Finished = state.RedScore, state.BlueScore, state.Finished
	m.Version, m.Revisions = state.Version, state.Revisions
	return m, nil
}

// Rebuild dependent slots from the immutable draw and committed results only.
func (s *Store) playoff(data *eventRecord) (*Playoff, error) {
	draw := data.Draw
	stage := &Playoff{Approval: draw.Approval, Byes: draw.Byes}
	winners, losers := map[int]int{}, map[int]int{}
	for _, fixture := range draw.Fixtures {
		source := winners
		if fixture.Bronze {
			source = losers
		}
		resolve := func(slot competition.Slot) int {
			if slot.From != 0 {
				return source[slot.From]
			}
			return slot.Seed
		}
		pair := competition.Pair{Round: fixture.Round, Red: resolve(fixture.Red), Blue: resolve(fixture.Blue)}
		m, err := s.readMatch(data, pair, fixture.Number)
		if err != nil {
			return nil, err
		}
		if m.Finished {
			if m.RedScore == m.BlueScore {
				return nil, fmt.Errorf("%w: draw in playoff match %d", ErrStorage, m.Number)
			}
			winner, loser := m.Red, m.Blue
			if m.BlueScore > m.RedScore {
				winner, loser = loser, winner
			}
			winners[m.Number], losers[m.Number] = winner, loser
			stage.Finished++
		}
		stage.Matches = append(stage.Matches, PlayoffMatch{Match: m, Bronze: fixture.Bronze, RedFrom: fixture.Red.From, BlueFrom: fixture.Blue.From})
	}
	return stage, nil
}

func finalPlaces(v EventView) []Place {
	if v.Finished != v.Total {
		return nil
	}
	if v.Qualified == 0 {
		result := make([]Place, 0, len(v.Standings))
		for _, row := range v.Standings {
			result = append(result, Place{Seed: row.Seed, Place: row.Place})
		}
		return result
	}
	stage := v.Playoff
	if stage == nil || stage.Finished != len(stage.Matches) {
		return nil
	}
	// Medal fights determine 1–4. Within each earlier elimination round use the
	// approved qualification order, independently of the order fights finished.
	lostIn := make(map[int]int)
	podium := make([]int, 4)
	for _, m := range stage.Matches {
		winner, loser := m.Red, m.Blue
		if m.RedScore < m.BlueScore {
			winner, loser = loser, winner
		}
		switch {
		case m.Bronze:
			podium[2], podium[3] = winner, loser
		case m.Round == 2:
			podium[0], podium[1] = winner, loser
		case m.Round > 4:
			lostIn[loser] = m.Round
		}
	}
	result := make([]Place, 0, len(v.Standings))
	for i, seed := range podium {
		result = append(result, Place{Seed: seed, Place: i + 1})
	}
	eliminated := make([]int, 0, len(lostIn))
	for _, seed := range stage.Seeds {
		if lostIn[seed] != 0 {
			eliminated = append(eliminated, seed)
		}
	}
	slices.SortStableFunc(eliminated, func(a, b int) int { return lostIn[a] - lostIn[b] })
	for _, seed := range eliminated {
		result = append(result, Place{Seed: seed, Place: len(result) + 1})
	}
	selected := make(map[int]bool)
	for _, seed := range stage.Seeds {
		selected[seed] = true
	}
	for _, row := range v.Standings {
		if !selected[row.Seed] {
			result = append(result, Place{Seed: row.Seed, Place: max(v.Qualified+1, row.Place)})
		}
	}
	return result
}
