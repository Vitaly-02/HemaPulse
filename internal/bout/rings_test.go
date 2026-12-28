package bout

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

func testRings(t *testing.T, rings int) tournament {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Клуб", Names: strings.Fields("А Б В Г Д Е Ж З И К Л М"), Seconds: 70, Rings: rings,
		Settings: competition.Settings{Participants: 12, Format: "auto", Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	return tournament{store, t, id, key}
}

func TestRingQueueAndScoreboard(t *testing.T) {
	c := testRings(t, 2)
	view := c.view()
	if len(view.Rings) != 2 || len(view.Rings[0].Queue) != 3 || len(view.Rings[1].Queue) != 3 {
		t.Fatal(view.Rings)
	}
	first := view.Rings[0].Queue[0]
	second := view.Rings[1].Queue[0]
	waiting, called, err := c.Display(c.id, 1)
	if err != nil || waiting.State != nil || waiting.Number != 0 {
		t.Fatal(waiting, err)
	}
	if _, _, err = c.Display(c.id, 3); err == nil {
		t.Fatal("missing station")
	}
	if _, _, err = c.Dispatch(c.id, "", first, nil, 1); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	for _, r := range []int{-1, 3} {
		if _, _, err = c.Dispatch(c.id, c.key, first, nil, r); err == nil {
			t.Fatal("invalid station", r)
		}
	}
	id, assigned, err := c.Dispatch(c.id, c.key, first, nil, 2)
	if err != nil || assigned != 2 {
		t.Fatal(id, assigned, err)
	}
	if _, _, err = c.Dispatch(c.id, c.key, second, nil, 2); err == nil {
		t.Fatal("occupied ring")
	}
	if _, _, err = c.Dispatch(c.id, c.key, first, nil, 1); err == nil {
		t.Fatal("different station on duplicate")
	}
	other, assigned, err := c.Dispatch(c.id, c.key, second, nil, 0)
	if err != nil || assigned != 1 || other == id {
		t.Fatal(other, assigned, err)
	}
	select {
	case <-called.Assignment:
	default:
		t.Fatal("waiting display not notified")
	}
	active, watch, err := c.Display(c.id, 2)
	if err != nil || active.Number != first || active.State.Version != 1 {
		t.Fatal(active, err)
	}
	if _, err = c.Update(id, c.key, Command{Version: 1, Action: "red+"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-watch.Protocol:
	default:
		t.Fatal("missing score update")
	}
	if _, err = c.Update(id, c.key, Command{Version: 2, Action: "finish"}); err != nil {
		t.Fatal(err)
	}
	c.Store, err = Open(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	view = c.view()
	if view.Rings[0].Active != second || view.Rings[1].Last != first || view.Rings[1].Active != 0 {
		t.Fatal(view.Rings)
	}
	last, advance, err := c.Display(c.id, 2)
	if err != nil || !last.State.Finished || last.State.RedScore != 1 {
		t.Fatal(last, err)
	}
	n := view.Rings[1].Queue[0]
	next, _, err := c.Dispatch(c.id, c.key, n, nil, 2)
	if err != nil || id == next {
		t.Fatal(next, err)
	}
	select {
	case <-advance.Assignment:
	default:
		t.Fatal("no next fight update")
	}
	live, _, err := c.Display(c.id, 2)
	if err != nil || live.State.Version != 1 || live.State.RedScore != 0 || live.Number != n {
		t.Fatal(live, err)
	}
	if existing, _, err := c.Dispatch(c.id, c.key, first, nil, 2); err != nil || existing != id {
		t.Fatal(existing, err)
	}
	unchanged, _, _ := c.Display(c.id, 2)
	if unchanged.Number != n {
		t.Fatal(unchanged)
	}
}

func TestCompetingSecretaries(t *testing.T) {
	for _, sameRing := range []bool{false, true} {
		c := testRings(t, 2)
		pairs := c.view().Pools[0].Matches
		a, b := pairs[0], pairs[1]
		if !sameRing {
			for _, candidate := range pairs[1:] {
				if a.Red == candidate.Red || a.Blue == candidate.Red || a.Red == candidate.Blue || a.Blue == candidate.Blue {
					b = candidate
					break
				}
			}
		}
		var wg sync.WaitGroup
		out := make(chan error, 2)
		for i, match := range []Match{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				target := 1 + i
				if sameRing {
					target = 1
				}
				_, _, err := c.Dispatch(c.id, c.key, match.Number, &match.Pair, target)
				out <- err
			}()
		}
		wg.Wait()
		one, two := <-out, <-out
		if (one == nil) == (two == nil) {
			t.Fatal(sameRing, one, two)
		}
		view := c.view()
		held := map[int]bool{}
		for _, r := range view.Rings {
			if r.Active != 0 {
				m := pairs[r.Active-1]
				held[m.Red], held[m.Blue] = true, true
			}
		}
		if len(held) != 2 {
			t.Fatal(view.Rings)
		}
		for _, r := range view.Rings {
			for _, n := range r.Queue {
				m := view.allMatches()[n-1]
				if held[m.Red] || held[m.Blue] {
					t.Fatal("active competitor scheduled", m)
				}
			}
		}
	}
}

func TestLegacyRings(t *testing.T) {
	c := testRings(t, 3)
	for _, n := range []int{1, 2, 3} {
		if _, err := c.OpenMatch(c.id, c.key, n); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(c.dir, "event-"+c.id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	if err = json.Unmarshal(data, &legacy); err != nil {
		t.Fatal(err)
	}
	delete(legacy, "Rings")
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	c.Store, err = Open(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	view := c.view()
	if len(view.Rings) != 3 {
		t.Fatal(view.Rings)
	}
	for i, ring := range view.Rings {
		if ring.Active != i+1 {
			t.Fatal(view.Rings)
		}
	}
}

func TestDispatchSaveFailure(t *testing.T) {
	c := testRings(t, 1)
	c.finish(1, "")
	// Prevent replacing the event manifest after creating the new fight file.
	path := filepath.Join(c.dir, "event-"+c.id+".json")
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := c.OpenMatch(c.id, c.key, 2); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	v := c.view()
	if v.Rings[0].Last != 1 || v.Pools[0].Matches[1].ID != "" {
		t.Fatal(v.Rings)
	}
	files, err := filepath.Glob(filepath.Join(c.dir, "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestRingCounts(t *testing.T) {
	for _, n := range []int{-1, 0, 1, 2, 16, 17} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			input := competition.Entry{Title: "Клуб", Names: strings.Fields("А Б В Г"), Seconds: 60, Rings: n,
				Settings: competition.Settings{Participants: 4, Format: "auto", Seeding: "snake", Quota: "auto"}}
			plan, err := competition.SchedulePools(input)
			if n < 0 || n > 16 {
				if err == nil {
					t.Error(n)
				}
				return
			}
			if err != nil || n > 0 && plan.Rings != n || n == 0 && plan.Rings != 2 {
				t.Error(n, err, plan.Rings)
			}
		})
	}
}

func TestQueueAllRingCounts(t *testing.T) {
	for _, count := range []int{1, 2, 3, 7, 16} {
		c := testRings(t, count)
		complete := 0
		for complete < 30 {
			v := c.view()
			live := map[int]bool{}
			var opened []string
			for _, r := range v.Rings {
				if r.Active != 0 {
					t.Fatal("previous round unfinished")
				}
				if len(r.Queue) == 0 {
					continue
				}
				n := r.Queue[0]
				m := v.allMatches()[n-1]
				if live[m.Red] || live[m.Blue] || m.Finished || m.ID != "" {
					t.Fatal(r, m)
				}
				live[m.Red], live[m.Blue] = true, true
				protocol, got, err := c.Dispatch(c.id, c.key, n, &m.Pair, r.Number)
				if err != nil || got != r.Number {
					t.Fatal(got, err)
				}
				opened = append(opened, protocol)
			}
			if len(opened) == 0 {
				t.Fatal("queue stuck", count, complete)
			}
			for _, fight := range opened {
				if _, err := c.Update(fight, c.key, Command{Version: 1, Action: "finish"}); err != nil {
					t.Fatal(err)
				}
				complete++
			}
		}
		after := c.view()
		if after.Finished != 30 {
			t.Fatal(after.Finished)
		}
		for _, r := range after.Rings {
			if len(r.Queue) != 0 || r.Active != 0 {
				t.Fatal(r)
			}
		}
	}
}
