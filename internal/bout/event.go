package bout

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"sync"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

// The draw is immutable. Only opened matches have a separate fight record.
type eventRecord struct {
	Schedule competition.Schedule
	KeyHash  [32]byte
	Fights   map[int]string
}

type event struct {
	mu   sync.Mutex
	data eventRecord
}

type Match struct {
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
	data := eventRecord{Schedule: schedule, KeyHash: sha256.Sum256([]byte(key)), Fights: make(map[int]string)}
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
	found, _ := s.events.LoadOrStore(id, &event{data: data})
	return found.(*event), nil
}

// Match numbers are one-based across all pools. Concurrent opens share a single protocol.
func (s *Store) OpenMatch(id, key string, number int) (string, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	data := e.data
	if sha256.Sum256([]byte(key)) != data.KeyHash {
		return "", ErrDenied
	}
	if existing, ok := data.Fights[number]; ok {
		return existing, nil
	}
	index := number - 1
	if number < 1 || number > data.Schedule.Plan.PoolFights {
		return "", errors.New("Встречи с таким номером нет в расписании.")
	}
	for _, pool := range data.Schedule.Pools {
		if index >= len(pool) {
			index -= len(pool)
			continue
		}
		pair := pool[index]
		names := data.Schedule.Names
		fightID, _, err := s.createFight(Setup{Red: names[pair.Red-1], Blue: names[pair.Blue-1], Seconds: data.Schedule.Seconds}, data.KeyHash)
		if err != nil {
			return "", err
		}
		data.Fights[number] = fightID
		if err = s.save("event-"+id, data); err != nil {
			delete(data.Fights, number)
			s.fights.Delete(fightID)
			os.Remove(filepath.Join(s.dir, fightID+".json"))
			return "", fmt.Errorf("%w: %v", ErrStorage, err)
		}
		return fightID, nil
	}
	return "", ErrStorage
}

func (s *Store) Event(id string) (EventView, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return EventView{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	draw := e.data.Schedule
	v := EventView{Title: draw.Title, Names: draw.Names, Seconds: draw.Seconds, Qualified: draw.Plan.Qualified, Total: draw.Plan.PoolFights}
	v.Standings = make([]competition.Standing, len(draw.Names))
	for i := range v.Standings {
		v.Standings[i].Seed = i + 1
	}
	number := 0
	for i, pairs := range draw.Pools {
		pool := Pool{Seeds: draw.Plan.Seeds[i]}
		for _, pair := range pairs {
			number++
			match := Match{Pair: pair, Number: number, ID: e.data.Fights[number]}
			if match.ID != "" {
				state, _, err := s.Read(match.ID)
				if err != nil {
					return EventView{}, fmt.Errorf("%w: missing match %d: %v", ErrStorage, number, err)
				}
				match.RedScore, match.BlueScore, match.Finished = state.RedScore, state.BlueScore, state.Finished
				if state.Finished {
					v.Finished++
					v.Standings[pair.Red-1].Add(state.RedScore, state.BlueScore)
					v.Standings[pair.Blue-1].Add(state.BlueScore, state.RedScore)
				}
			}
			pool.Matches = append(pool.Matches, match)
		}
		v.Pools = append(v.Pools, pool)
	}
	v.CutTie = competition.Rank(v.Standings, v.Qualified) && v.Finished == v.Total
	return v, nil
}
