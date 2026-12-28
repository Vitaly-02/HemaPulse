package bout

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClockAndResult(t *testing.T) {
	start := time.Unix(1000, 0)
	s, err := New(Setup{Red: "Красный", Blue: "Синий", Seconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	act := func(action string, ms int) {
		t.Helper()
		s, err = s.Apply(Command{Version: s.Version, Action: action}, start.Add(time.Duration(ms)*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
	}
	act("start", 0)
	act("red+", 200)
	act("pause", 750)
	if s.Remaining != 59250 || s.Deadline != 0 {
		t.Fatal(s)
	}
	act("start", 10000)
	act("blue+", 12000)
	act("blue-", 13000)
	expired := s.Snapshot(start.Add(70 * time.Second))
	if expired.Remaining != 0 || expired.Deadline != 0 || expired.Finished {
		t.Fatal(expired)
	}
	act("finish", 71000)
	if !s.Finished || s.RedScore != 1 || s.BlueScore != 0 {
		t.Fatal(s)
	}
	if _, err = s.Apply(Command{Version: s.Version, Action: "red-"}, start); !errors.Is(err, ErrFinished) {
		t.Fatal(err)
	}
}

func TestNoInvalidChanges(t *testing.T) {
	for _, setup := range []Setup{{Red: "  ", Blue: "Б", Seconds: 10}, {Red: "А", Blue: "Б", Seconds: 0}, {Red: "А", Blue: "Б", Seconds: 3601}} {
		if _, err := New(setup); err == nil {
			t.Fatal(setup)
		}
	}
	s, _ := New(Setup{Red: "А", Blue: "Б", Seconds: 120})
	for _, action := range []string{"pause", "red-", "blue-", "reset", ""} {
		if next, err := s.Apply(Command{Version: 1, Action: action}, time.Now()); err == nil || next != s {
			t.Fatal(action, next)
		}
	}
}

func TestConcurrentScoreAndRecovery(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(Setup{Red: "А", Blue: "Б", Seconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	_, a, err := store.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	_, b, _ := store.Read(id)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := store.Update(id, key, Command{Version: 1, Action: "red+"})
			if err != nil || s.RedScore != 1 || s.Version != 2 {
				t.Errorf("%+v %v", s, err)
			}
		}()
	}
	wg.Wait()
	for _, watch := range []<-chan struct{}{a, b} {
		select {
		case <-watch:
		default:
			t.Fatal("viewer missed change")
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Update(id, key, Command{Version: 1, Action: "blue+"}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	s, err := reopened.Update(id, key, Command{Version: 1, Action: "red+"})
	if err != nil || s.RedScore != 1 || s.Version != 2 {
		t.Fatal(s, err)
	}
	if _, err := reopened.Update(id, key, Command{Version: 2, Action: "finish"}); err != nil {
		t.Fatal(err)
	}
}

func TestFailedWriteDoesNotPublish(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, before, err := store.Create(Setup{Red: "А", Blue: "Б", Seconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	_, changed, _ := store.Read(id)
	if err := os.RemoveAll(store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(id, key, Command{Version: 1, Action: "red+"}); err == nil {
		t.Fatal("expected write error")
	}
	after, _, _ := store.Read(id)
	if after != before {
		t.Fatal(after)
	}
	select {
	case <-changed:
		t.Fatal("uncommitted data published")
	default:
	}
}

func TestAdjustClock(t *testing.T) {
	now := time.Unix(100, 0)
	s, _ := New(Setup{Red: "А", Blue: "Б", Seconds: 10})
	for _, step := range []struct {
		ms                  int
		action              string
		remaining, deadline int64
	}{
		{0, "time+", 15000, 0},
		{0, "start", 15000, 115000},
		{1250, "time-", 8750, 110000},
		{1500, "time+", 13500, 115000},
		{2000, "pause", 13000, 0},
		{3000, "time-", 8000, 0},
		{4000, "start", 8000, 112000},
		{9000, "time-", 0, 0},
		{9500, "time+", 5000, 0},
		{10000, "start", 5000, 115000},
		{16000, "time+", 5000, 0},
	} {
		next, err := s.Apply(Command{Version: s.Version, Action: step.action}, now.Add(time.Duration(step.ms)*time.Millisecond))
		if err != nil || next.Remaining != step.remaining || next.Deadline != step.deadline || next.Finished {
			t.Fatalf("%+v => %+v %v", step, next, err)
		}
		s = next
	}
}

func TestIndependentCounters(t *testing.T) {
	initial, _ := New(Setup{Red: "А", Blue: "Б", Seconds: 60})
	for _, side := range []string{"red", "blue"} {
		for _, field := range []string{"yellow", "red", "protests"} {
			name := side + "." + field
			s := initial
			for _, sign := range []string{"+", "+", "-", "-"} {
				next, err := s.Apply(Command{Version: s.Version, Action: name + sign}, time.Now())
				if err != nil {
					t.Fatal(name, err)
				}
				expected := s
				if sign == "+" {
					*expected.counter(name)++
				} else {
					*expected.counter(name)--
				}
				expected.Version++
				if next != expected {
					t.Fatal(name, next)
				}
				s = next
			}
			if next, err := s.Apply(Command{Version: s.Version, Action: name + "-"}, time.Now()); err == nil || next != s {
				t.Fatal(name, next)
			}
		}
	}
}

func TestCountersSavedWithResult(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, key, state, err := store.Create(Setup{Red: "А", Blue: "Б", Seconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"time-", "red.yellow+", "red.yellow+", "red.red+", "blue.protests+", "finish"} {
		state, err = store.Update(id, key, Command{Version: state.Version, Action: action})
		if err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	saved, _, err := reopened.Read(id)
	if err != nil || saved != state || saved.RedCounters != (Counters{Yellow: 2, Red: 1}) || saved.BlueCounters != (Counters{Protests: 1}) || saved.Remaining != 85000 || saved.RedScore != 0 || saved.BlueScore != 0 {
		t.Fatal(saved, err)
	}
	for _, action := range []string{"time+", "blue.protests-", "red.red-"} {
		if _, err := reopened.Update(id, key, Command{Version: saved.Version, Action: action}); !errors.Is(err, ErrFinished) {
			t.Fatal(action, err)
		}
	}
}

func TestInputTimingIsOptionalAndDoesNotControlTimerOrRetries(t *testing.T) {
	now := time.Unix(500, 0)
	original, err := New(Setup{Red: "А", Blue: "Б", Seconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	for _, delay := range []int64{-99999, 0, 45, 30001} {
		stamp := now.UnixMilli() - delay
		next, err := original.Apply(Command{Action: "start", Version: 1, InputAt: stamp}, now)
		if err != nil || next.Deadline != now.Add(time.Minute).UnixMilli() || next.Remaining != 60000 {
			t.Fatal(next, err)
		}
		if delay > 30000 || delay < -250 {
			stamp = 0
		}
		if next.InputAt != stamp {
			t.Fatal(delay, next.InputAt)
		}
		if reset, err := next.Apply(Command{Action: "red+", Version: 2}, now); err != nil || reset.InputAt != 0 {
			t.Fatal(reset, err)
		}
	}
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(original.Setup)
	if err != nil {
		t.Fatal(err)
	}
	command := Command{Version: 1, Action: "red+", InputAt: time.Now().UnixMilli() - 50}
	saved, err := store.Update(id, key, command)
	if err != nil || saved.InputAt != command.InputAt {
		t.Fatal(saved, err)
	}
	command.InputAt++
	retry, err := store.Update(id, key, command)
	if err != nil || retry != saved || retry.RedScore != 1 {
		t.Fatal(retry, err)
	}
}

func TestOneAcknowledgementPerCommandIdentity(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(Setup{Red: "А", Blue: "Б", Seconds: 90})
	if err != nil {
		t.Fatal(err)
	}
	original := Command{Version: 1, Action: "red+", ID: strings.Repeat("a", 32)}
	invalid := original
	invalid.ID = "wrong"
	if _, err = store.Update(id, key, invalid); err == nil {
		t.Fatal("invalid id")
	}
	first, err := store.Update(id, key, original)
	if err != nil || first.CommandID != original.ID || first.RedScore != 1 {
		t.Fatal(first, err)
	}
	restarted, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := restarted.Update(id, key, original)
	if err != nil || repeated != first {
		t.Fatal(repeated, err)
	}
	other := original
	other.ID = strings.Repeat("b", 32)
	for _, cmd := range []Command{other, {Version: 1, Action: "red+"}, {Version: 1, Action: "blue+", ID: original.ID}} {
		if _, err = restarted.Update(id, key, cmd); !errors.Is(err, ErrConflict) {
			t.Fatal(cmd, err)
		}
	}
	other.Version = first.Version
	next, err := restarted.Update(id, key, other)
	if err != nil || next.RedScore != 2 || next.CommandID != other.ID {
		t.Fatal(next, err)
	}
	if _, err = restarted.Update(id, key, original); !errors.Is(err, ErrConflict) {
		t.Fatal("delayed command", err)
	}
}

func TestTwoConsolesSameActionSameRevision(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, _, err := store.Create(Setup{Red: "А", Blue: "Б", Seconds: 120})
	if err != nil {
		t.Fatal(err)
	}
	var ok, stale int
	type result struct {
		State
		err error
		id  string
	}
	completed := make(chan result, 16)
	for i := 0; i < 16; i++ {
		uid := newID()
		go func() {
			state, err := store.Update(id, key, Command{Action: "blue+", Version: 1, ID: uid})
			completed <- result{state, err, uid}
		}()
	}
	for range 16 {
		r := <-completed
		switch {
		case r.err == nil && r.CommandID == r.id && r.BlueScore == 1:
			ok++
		case errors.Is(r.err, ErrConflict):
			stale++
		default:
			t.Fatal(r)
		}
	}
	if ok != 1 || stale != 15 {
		t.Fatal(ok, stale)
	}
}
