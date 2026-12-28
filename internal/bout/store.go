package bout

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

var ErrStorage = errors.New("bout storage")
var ErrDenied = errors.New("Для управления нужен ключ секретаря.")
var validID = regexp.MustCompile("^[0-9a-f]{32}$")

type record struct {
	History []Correction `json:",omitempty"`
	State   State
	KeyHash [32]byte
	Last    Command
}

type fight struct {
	mu      sync.Mutex
	data    record
	changed chan struct{}
}

// Store is for one server process. Each fight has its own lock and wait channel.
type Store struct {
	dir    string
	fights sync.Map
	events sync.Map
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) save(id string, data any) error {
	f, err := os.CreateTemp(s.dir, ".bout-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, id+".json"))
}

func (s *Store) Create(input Setup) (string, string, State, error) {
	key := rand.Text()
	id, state, err := s.createFight(input, sha256.Sum256([]byte(key)))
	if err != nil {
		return "", "", State{}, err
	}
	return id, key, state, nil
}

func newID() string {
	var raw [16]byte
	rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
}

func (s *Store) createFight(input Setup, hash [32]byte) (string, State, error) {
	state, err := New(input)
	if err != nil {
		return "", State{}, err
	}
	id := newID()
	data := record{State: state, KeyHash: hash}
	if err = s.save(id, data); err != nil {
		return "", State{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	s.fights.LoadOrStore(id, &fight{data: data, changed: make(chan struct{})})
	return id, state, nil
}

func (s *Store) lookup(id string) (*fight, error) {
	if !validID.MatchString(id) {
		return nil, os.ErrNotExist
	}
	if found, ok := s.fights.Load(id); ok {
		return found.(*fight), nil
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	var data record
	if err = json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	found, _ := s.fights.LoadOrStore(id, &fight{data: data, changed: make(chan struct{})})
	return found.(*fight), nil
}

func (s *Store) Read(id string) (State, <-chan struct{}, error) {
	f, err := s.lookup(id)
	if err != nil {
		return State{}, nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data.State.Snapshot(time.Now()), f.changed, nil
}

func (s *Store) Update(id, key string, c Command) (State, error) {
	f, err := s.lookup(id)
	if err != nil {
		return State{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if sha256.Sum256([]byte(key)) != f.data.KeyHash {
		return State{}, ErrDenied
	}
	return s.applyLocked(id, f, c)
}

// The caller has verified the protocol key or the current station assignment.
func (s *Store) applyLocked(id string, f *fight, c Command) (State, error) {
	// The same action against the same revision can only be committed once.
	// Timing can change across retries. A different console may legitimately
	// submit the same action, but it must see a conflict instead of a false ACK.
	if c.ID == f.data.Last.ID && c.Action == f.data.Last.Action && c.Version == f.data.Last.Version && c.Version > 0 {
		return f.data.State.Snapshot(time.Now()), nil
	}
	next, err := f.data.State.Apply(c, time.Now())
	if err != nil {
		return State{}, err
	}
	data := f.data
	data.State, data.Last = next, c
	return s.commitFight(id, f, data)
}

// Caller holds the fight lock. Entries and their audit records are saved together.
func (s *Store) commitFight(id string, f *fight, data record) (State, error) {
	if err := s.save(id, data); err != nil {
		return State{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	f.data = data
	close(f.changed)
	f.changed = make(chan struct{})
	return data.State, nil
}
