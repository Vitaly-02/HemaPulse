package bout

import (
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

func TestClockAndResult(t *testing.T) {
	start := time.Unix(1000, 0)
	s, err := New(Setup{"Красный", "Синий", 60})
	if err != nil {
		t.Fatal(err)
	}
	act := func(action string, ms int) {
		t.Helper()
		s, err = s.Apply(Command{s.Version, action}, start.Add(time.Duration(ms)*time.Millisecond))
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
	if _, err = s.Apply(Command{s.Version, "red-"}, start); !errors.Is(err, ErrFinished) {
		t.Fatal(err)
	}
}

func TestNoInvalidChanges(t *testing.T) {
	for _, setup := range []Setup{{"  ", "Б", 10}, {"А", "Б", 0}, {"А", "Б", 3601}} {
		if _, err := New(setup); err == nil {
			t.Fatal(setup)
		}
	}
	s, _ := New(Setup{"А", "Б", 120})
	for _, action := range []string{"pause", "red-", "blue-", "reset", ""} {
		if next, err := s.Apply(Command{1, action}, time.Now()); err == nil || next != s {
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
	id, key, _, err := store.Create(Setup{"А", "Б", 60})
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
			s, err := store.Update(id, key, Command{1, "red+"})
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
	if _, err := reopened.Update(id, key, Command{1, "blue+"}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	s, err := reopened.Update(id, key, Command{1, "red+"})
	if err != nil || s.RedScore != 1 || s.Version != 2 {
		t.Fatal(s, err)
	}
	if _, err := reopened.Update(id, key, Command{2, "finish"}); err != nil {
		t.Fatal(err)
	}
}

func TestFailedWriteDoesNotPublish(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, key, before, err := store.Create(Setup{"А", "Б", 60})
	if err != nil {
		t.Fatal(err)
	}
	_, changed, _ := store.Read(id)
	if err := os.RemoveAll(store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(id, key, Command{1, "red+"}); err == nil {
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
