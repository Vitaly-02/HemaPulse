package bout

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

// A slot retains the last result until another pair is called. No additional write
// is needed on finish; the committed protocol is the sole source of availability.
type ringSlot struct {
	Number    int
	Red, Blue int
}

type Ring struct {
	Number int   `json:"number"`
	Active int   `json:"active,omitempty"`
	Last   int   `json:"last,omitempty"`
	Queue  []int `json:"queue,omitempty"`
}

type Display struct {
	Title  string `json:"title"`
	Ring   int    `json:"ring"`
	Number int    `json:"number"`
	State  *State `json:"state,omitempty"`
}

type DisplayChanges struct {
	Protocol   <-chan struct{}
	Assignment <-chan struct{}
}

func (s *Store) Display(id string, ring int) (Display, DisplayChanges, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return Display{}, DisplayChanges{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if ring < 1 || ring > len(e.data.Rings) {
		return Display{}, DisplayChanges{}, errors.New("У турнира нет такого ристалища.")
	}
	n := e.data.Rings[ring-1].Number
	out := Display{Title: e.data.Schedule.Title, Ring: ring, Number: n}
	if e.called == nil {
		e.called = make(map[int]chan struct{})
	}
	if e.called[ring] == nil {
		e.called[ring] = make(chan struct{})
	}
	changes := DisplayChanges{Assignment: e.called[ring]}
	if n == 0 {
		return out, changes, nil
	}
	state, changed, err := s.Read(e.data.Fights[n])
	if err != nil {
		return Display{}, DisplayChanges{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	out.State = &state
	changes.Protocol = changed
	return out, changes, nil
}

// Old events may already have open protocols. Preserve every active fight, even
// when upgrading an event with more concurrent fights than the new default.
func (s *Store) restoreRings(d *eventRecord) error {
	if len(d.Rings) != 0 {
		return nil
	}
	v, err := s.snapshot(d)
	if err != nil {
		return err
	}
	d.Rings = make([]ringSlot, 0, 2)
	for _, m := range v.allMatches() {
		if m.ID != "" && !m.Finished {
			d.Rings = append(d.Rings, ringSlot{m.Number, m.Red, m.Blue})
		}
	}
	for len(d.Rings) < 2 {
		d.Rings = append(d.Rings, ringSlot{})
	}
	return nil
}

func (s *Store) chooseRing(data *eventRecord, pair competition.Pair, requested int) (int, error) {
	if requested < 0 || requested > len(data.Rings) {
		return 0, errors.New("Выберите ристалище из расписания.")
	}
	free := 0
	for i, slot := range data.Rings {
		if slot.Number != 0 {
			state, _, err := s.Read(data.Fights[slot.Number])
			if err != nil {
				return 0, fmt.Errorf("%w: %v", ErrStorage, err)
			}
			if !state.Finished {
				if slot.Red == pair.Red || slot.Blue == pair.Red || slot.Red == pair.Blue || slot.Blue == pair.Blue {
					return 0, fmt.Errorf("Участник уже вызван на ристалище №%d, бой №%d.", i+1, slot.Number)
				}
				continue
			}
		}
		if free == 0 && (requested == 0 || requested == i+1) {
			free = i + 1
		}
	}
	if free == 0 {
		if requested != 0 {
			return 0, fmt.Errorf("Ристалище №%d занято. Обновите расписание.", requested)
		}
		return 0, errors.New("Все ристалища заняты. Завершите текущий бой.")
	}
	return free, nil
}

func (v EventView) allMatches() []Match {
	matches := make([]Match, 0, v.Total+v.Qualified)
	for _, pool := range v.Pools {
		matches = append(matches, pool.Matches...)
	}
	if v.Playoff != nil {
		for _, m := range v.Playoff.Matches {
			matches = append(matches, m.Match)
		}
	}
	return matches
}

// Suggest up to three waves. Earlier rounds take priority across pools. A fighter
// appears at most once in a wave; no active fighter is called into the next wave.
func (v *EventView) ringQueues(slots []ringSlot) {
	matches := v.allMatches()
	if len(slots) == 0 {
		return
	}
	busy := map[int]bool{}
	for i, slot := range slots {
		ring := Ring{Number: i + 1}
		if slot.Number > 0 {
			if matches[slot.Number-1].Finished {
				ring.Last = slot.Number
			} else {
				ring.Active = slot.Number
				busy[slot.Red], busy[slot.Blue] = true, true
			}
		}
		v.Rings = append(v.Rings, ring)
	}
	ready := make([]Match, 0, len(matches))
	for _, m := range matches {
		if m.Red != 0 && m.Blue != 0 && m.ID == "" && !busy[m.Red] && !busy[m.Blue] {
			ready = append(ready, m)
		}
	}
	if v.Playoff == nil {
		slices.SortStableFunc(ready, func(a, b Match) int { return a.Round - b.Round })
	} else {
		slices.SortStableFunc(ready, func(a, b Match) int { return b.Round - a.Round })
	}
	for wave := 0; wave < 3 && len(ready) > 0; wave++ {
		used := map[int]bool{}
		nextRing := 0
		waiting := ready[:0]
		for _, m := range ready {
			for nextRing < len(v.Rings) && wave == 0 && v.Rings[nextRing].Active != 0 {
				nextRing++
			}
			if nextRing == len(v.Rings) || used[m.Red] || used[m.Blue] {
				waiting = append(waiting, m)
				continue
			}
			v.Rings[nextRing].Queue = append(v.Rings[nextRing].Queue, m.Number)
			used[m.Red], used[m.Blue] = true, true
			nextRing++
		}
		ready = waiting
	}
}

// SetDesk replaces or revokes the write capability for exactly one ring.
func (s *Store) SetDesk(id, key string, ring int, enable bool) (string, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sha256.Sum256([]byte(key)) != e.data.KeyHash {
		return "", ErrDenied
	}
	if ring < 1 || ring > len(e.data.Rings) {
		return "", errors.New("У турнира нет такого ристалища.")
	}
	next := e.data
	next.Desks = maps.Clone(next.Desks)
	var token string
	if enable {
		if next.Desks == nil {
			next.Desks = make(map[int][32]byte)
		}
		token = rand.Text()
		next.Desks[ring] = sha256.Sum256([]byte(token))
	} else {
		delete(next.Desks, ring)
	}
	if err = s.save("event-"+id, next); err != nil {
		return "", fmt.Errorf("%w: %v", ErrStorage, err)
	}
	e.data = next
	return token, nil
}

// A stale console must not change a replacement fight even when its version is identical.
func (s *Store) DeskCommand(id, key string, ring, number int, cmd Command) (State, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return State{}, err
	}
	e.mu.Lock()
	expected, ok := e.data.Desks[ring]
	if !ok || sha256.Sum256([]byte(key)) != expected {
		e.mu.Unlock()
		return State{}, ErrDenied
	}
	if number <= 0 || e.data.Rings[ring-1].Number != number {
		e.mu.Unlock()
		return State{}, ErrConflict
	}
	protocol := e.data.Fights[number]
	f, err := s.lookup(protocol)
	if err != nil {
		e.mu.Unlock()
		return State{}, err
	}
	// Once the protocol is locked it cannot finish or be replaced before commit.
	f.mu.Lock()
	e.mu.Unlock()
	defer f.mu.Unlock()
	return s.applyLocked(protocol, f, cmd)
}
