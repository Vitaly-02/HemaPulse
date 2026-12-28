package bout

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

// The draw is immutable. Only opened matches have a separate fight record.
type eventRecord struct {
	Desks       map[int][32]byte  `json:",omitempty"`
	Rings       []ringSlot        `json:",omitempty"`
	Withdrawals int               `json:",omitempty"`
	Draw        *competition.Draw `json:",omitempty"`
	Schedule    competition.Schedule
	KeyHash     [32]byte
	Fights      map[int]string
}

type event struct {
	called map[int]chan struct{}
	mu     sync.Mutex
	data   eventRecord
}

type Match struct {
	Version   int `json:"version,omitempty"`
	Revisions int `json:"revisions,omitempty"`
	competition.Pair
	Number    int    `json:"number"`
	ID        string `json:"id,omitempty"`
	RedScore  int    `json:"redScore"`
	BlueScore int    `json:"blueScore"`
	Finished  bool   `json:"finished"`
}

type Pool struct {
	Seeds   []int   `json:"seeds"`
	Matches []Match `json:"matches"`
}

type EventView struct {
	Rings     []Ring                 `json:"rings"`
	Revision  int                    `json:"revision"`
	Playoff   *Playoff               `json:"playoff,omitempty"`
	Results   []Place                `json:"results,omitempty"`
	CutTie    bool                   `json:"cutTie"`
	Title     string                 `json:"title"`
	Names     []string               `json:"names"`
	Seconds   int                    `json:"seconds"`
	Qualified int                    `json:"qualified"`
	Pools     []Pool                 `json:"pools"`
	Standings []competition.Standing `json:"standings"`
	Finished  int                    `json:"finished"`
	Total     int                    `json:"total"`
}

func (s *Store) CreateEvent(input competition.Entry) (string, string, error) {
	schedule, err := competition.SchedulePools(input)
	if err != nil {
		return "", "", err
	}
	id, key := newID(), rand.Text()
	data := eventRecord{Rings: make([]ringSlot, schedule.Rings), Schedule: schedule, KeyHash: sha256.Sum256([]byte(key)), Fights: make(map[int]string)}
	if err = s.save("event-"+id, data); err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrStorage, err)
	}
	s.events.LoadOrStore(id, &event{data: data})
	return id, key, nil
}

func (s *Store) eventByID(id string) (*event, error) {
	if !validID.MatchString(id) {
		return nil, os.ErrNotExist
	}
	if found, ok := s.events.Load(id); ok {
		return found.(*event), nil
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "event-"+id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	var data eventRecord
	if err = json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	if err = s.restoreRings(&data); err != nil {
		return nil, err
	}
	found, _ := s.events.LoadOrStore(id, &event{data: data})
	return found.(*event), nil
}

// Match numbers are one-based across all pools. Concurrent opens share a single protocol.
func (s *Store) OpenMatch(id, key string, number int) (string, error) {
	return s.OpenPair(id, key, number, nil)
}

// OpenPair checks the displayed opponents under the same lock as creating the protocol.
// A judge may have changed a prior result since the secretary loaded the draw.
func (s *Store) OpenPair(id, key string, number int, expected *competition.Pair) (string, error) {
	fightID, _, err := s.Dispatch(id, key, number, expected, 0)
	return fightID, err
}

func (s *Store) Dispatch(id, key string, number int, expected *competition.Pair, requested int) (string, int, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return "", 0, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	data := e.data
	if sha256.Sum256([]byte(key)) != data.KeyHash {
		return "", 0, ErrDenied
	}
	pair, err := s.matchPair(&data, number)
	if err != nil {
		return "", 0, err
	}
	if expected != nil && (expected.Red != pair.Red || expected.Blue != pair.Blue) {
		return "", 0, ErrConflict
	}
	if existing, ok := data.Fights[number]; ok {
		for i, slot := range data.Rings {
			if slot.Number == number {
				if requested != 0 && i+1 != requested {
					return "", 0, fmt.Errorf("Встреча уже открыта на ристалище №%d.", i+1)
				}
				return existing, i + 1, nil
			}
		}
		return existing, 0, nil
	}
	ring, err := s.chooseRing(&data, pair, requested)
	if err != nil {
		return "", 0, err
	}
	names := data.Schedule.Names
	setup := Setup{Red: names[pair.Red-1], Blue: names[pair.Blue-1], Seconds: data.Schedule.Seconds, Knockout: number > data.Schedule.Plan.PoolFights}
	fightID, _, err := s.createFight(setup, data.KeyHash)
	if err != nil {
		return "", 0, err
	}
	data.Rings = slices.Clone(data.Rings)
	data.Rings[ring-1] = ringSlot{number, pair.Red, pair.Blue}
	data.Fights[number] = fightID
	if err = s.save("event-"+id, data); err != nil {
		delete(data.Fights, number)
		s.fights.Delete(fightID)
		os.Remove(filepath.Join(s.dir, fightID+".json"))
		return "", 0, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	e.data = data
	if signal := e.called[ring]; signal != nil {
		close(signal)
		delete(e.called, ring)
	}
	return fightID, ring, nil
}

func (s *Store) matchPair(data *eventRecord, number int) (competition.Pair, error) {
	if number > 0 && number <= data.Schedule.Plan.PoolFights {
		index := number - 1
		for _, pool := range data.Schedule.Pools {
			if index < len(pool) {
				return pool[index], nil
			}
			index -= len(pool)
		}
	}
	if data.Draw != nil && number > data.Schedule.Plan.PoolFights && number <= data.Schedule.Plan.Total {
		stage, err := s.playoff(data)
		if err != nil {
			return competition.Pair{}, err
		}
		m := stage.Matches[number-data.Schedule.Plan.PoolFights-1]
		if m.Red == 0 || m.Blue == 0 {
			return competition.Pair{}, errors.New("Сначала завершите обе предыдущие встречи.")
		}
		return m.Pair, nil
	}
	return competition.Pair{}, errors.New("Встречи с таким номером нет в расписании.")
}

func (s *Store) Event(id string) (EventView, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return EventView{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	view, err := s.snapshot(&e.data)
	if err == nil {
		view.ringQueues(e.data.Rings)
	}
	return view, err
}

func (s *Store) snapshot(data *eventRecord) (EventView, error) {
	draw := data.Schedule
	v := EventView{Revision: data.Withdrawals, Title: draw.Title, Names: draw.Names, Seconds: draw.Seconds, Qualified: draw.Plan.Qualified, Total: draw.Plan.PoolFights}
	number := 0
	for i, pairs := range draw.Pools {
		pool := Pool{Seeds: draw.Plan.Seeds[i]}
		for _, pair := range pairs {
			number++
			match, err := s.readMatch(data, pair, number)
			if err != nil {
				return EventView{}, err
			}
			v.Revision += match.Revisions
			if match.Finished {
				v.Finished++
			}
			pool.Matches = append(pool.Matches, match)
		}
		v.Pools = append(v.Pools, pool)
	}
	v.Standings, v.CutTie = poolTable(v, 0, 0, 0)
	if data.Draw != nil {
		stage, err := s.playoff(data)
		if err != nil {
			return EventView{}, err
		}
		v.Playoff = stage
	}
	v.Results = finalPlaces(v)
	return v, nil
}
