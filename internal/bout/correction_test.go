package bout

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

type tournament struct {
	*Store
	t       *testing.T
	id, key string
}

func club(t *testing.T, format string) tournament {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	input := competition.Entry{Title: "Клуб", Names: strings.Fields("А Б В Г"), Seconds: 60,
		Settings: competition.Settings{Participants: 4, Format: format, Seeding: "snake", Quota: "auto"}}
	id, key, err := store.CreateEvent(input)
	if err != nil {
		t.Fatal(err)
	}
	return tournament{store, t, id, key}
}

func (c tournament) view() EventView {
	c.t.Helper()
	v, err := c.Event(c.id)
	if err != nil {
		c.t.Fatal(err)
	}
	return v
}

func (c tournament) finish(number int, action string) {
	c.t.Helper()
	id, err := c.OpenMatch(c.id, c.key, number)
	if err != nil {
		c.t.Fatal(err)
	}
	version := 1
	if action != "" {
		if _, err = c.Update(id, c.key, Command{Version: version, Action: action}); err != nil {
			c.t.Fatal(err)
		}
		version++
	}
	if _, err = c.Update(id, c.key, Command{Version: version, Action: "finish"}); err != nil {
		c.t.Fatal(err)
	}
}

func correction(version, red, blue int) ScoreEdit {
	return ScoreEdit{Version: version, Red: &red, Blue: &blue, Reason: "Сверка с бумажным протоколом", Official: "Судья"}
}

func (c tournament) preview(number int, edit ScoreEdit) Review {
	c.t.Helper()
	r, err := c.ReviewScore(c.id, c.key, number, edit)
	if err != nil || r.Saved {
		c.t.Fatal(r, err)
	}
	return r
}

func (c tournament) apply(number int, edit ScoreEdit) {
	c.t.Helper()
	plan := c.preview(number, edit)
	if plan.Confirm == "" || plan.Blocked != "" {
		c.t.Fatal(plan)
	}
	edit.Confirm = plan.Confirm
	result, err := c.ReviewScore(c.id, c.key, number, edit)
	if err != nil || !result.Saved {
		c.t.Fatal(result, err)
	}
}

func TestCorrectedScoreStoredWithAudit(t *testing.T) {
	c := club(t, "round")
	for n := 1; n <= 6; n++ {
		c.finish(n, "")
	}
	original := c.view()
	first := original.Pools[0].Matches[0]
	if len(original.Results) != 4 || original.Results[1].Place != 1 {
		t.Fatal(original.Results)
	}
	edit := correction(first.Version, 0, 3)
	if _, err := c.ReviewScore(c.id, "wrong", 1, edit); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := c.CorrectionLog(c.id, "wrong", 1); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	plan := c.preview(1, edit)
	if len(plan.Changes) == 0 || plan.Confirm == "" || c.view().Results[1].Place != 1 {
		t.Fatal(plan)
	}
	_, ch, err := c.Read(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	altered := edit
	altered.Reason = "Другая причина"
	altered.Confirm = plan.Confirm
	if _, err := c.ReviewScore(c.id, c.key, 1, altered); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	edit.Confirm = plan.Confirm
	var wg sync.WaitGroup
	replies := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := c.ReviewScore(c.id, c.key, 1, edit); replies <- err }()
	}
	wg.Wait()
	close(replies)
	saved := 0
	for err := range replies {
		if err == nil {
			saved++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if saved != 1 {
		t.Fatal(saved)
	}
	select {
	case <-ch:
	default:
		t.Fatal("viewer was not notified")
	}
	c.Store, err = Open(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	v := c.view()
	if v.Results[0].Seed != first.Blue || v.Revision != 1 || v.Finished != 6 || v.Standings[0].Played != 3 {
		t.Fatal(v)
	}
	state, _, err := c.Read(first.ID)
	if err != nil || !state.Finished || state.BlueScore != 3 || state.Version != first.Version+1 || state.Revisions != 1 {
		t.Fatal(state, err)
	}
	if _, err := c.Update(first.ID, c.key, Command{Version: 1, Action: "finish"}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c.apply(1, correction(state.Version, 2, 1))
	log, err := c.CorrectionLog(c.id, c.key, 1)
	if err != nil || len(log) != 2 || log[0].Before != [2]int{0, 0} || log[0].After != [2]int{0, 3} || log[1].Before != log[0].After || log[1].After != [2]int{2, 1} || log[1].At.IsZero() {
		t.Fatal(log, err)
	}
}

func TestInvalidEditAndFailedWrite(t *testing.T) {
	c := club(t, "round")
	id, err := c.OpenMatch(c.id, c.key, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.ReviewScore(c.id, c.key, 1, correction(1, 1, 0)); err == nil {
		t.Fatal("unfinished")
	}
	c.finish(1, "")
	initial, wait, err := c.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []ScoreEdit{correction(2, 0, 0), correction(2, 1, -1), correction(2, 10000, 1),
		{Version: 2, Official: "Судья", Reason: "Решение"},
		{Version: 2, Red: new(int), Blue: ptrScore(2), Official: " ", Reason: "Причина"},
		{Version: 2, Red: ptrScore(2), Blue: new(int), Official: "А", Reason: "  "}} {
		if _, err = c.ReviewScore(c.id, c.key, 1, edit); err == nil {
			t.Fatal(edit)
		}
	}
	edit := correction(2, 1, 0)
	edit.Confirm = c.preview(1, edit).Confirm
	if err = os.Rename(c.dir, filepath.Join(c.t.TempDir(), "moved")); err != nil {
		t.Fatal(err)
	}
	if _, err = c.ReviewScore(c.id, c.key, 1, edit); !errors.Is(err, ErrStorage) {
		t.Fatal(err)
	}
	state, _, _ := c.Read(id)
	log, _ := c.CorrectionLog(c.id, c.key, 1)
	if state != initial || len(log) != 0 {
		t.Fatal(state, log)
	}
	select {
	case <-wait:
		t.Fatal("notification after failed save")
	default:
	}
}

func ptrScore(n int) *int { return &n }

func TestRedrawBeforeFirstProtocol(t *testing.T) {
	c := club(t, "pools")
	for i := 1; i <= 6; i++ {
		c.finish(i, "")
	}
	draw := competition.Approval{Seeds: []int{1, 2, 3, 4}, Decision: "Жребий"}
	if err := c.ApprovePlayoff(c.id, c.key, draw); err != nil {
		t.Fatal(err)
	}
	first := c.view().Pools[0].Matches[0]
	edit := correction(first.Version, 0, 1)
	plan := c.preview(1, edit)
	if !plan.Withdraw || plan.Blocked == "" || plan.Confirm != "" {
		t.Fatal(plan)
	}
	if err := c.WithdrawPlayoff(c.id, "invalid", draw); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if err := c.WithdrawPlayoff(c.id, c.key, draw); err != nil {
		t.Fatal(err)
	}
	c.apply(1, edit)
	v := c.view()
	if v.Revision != 2 || v.Playoff != nil || v.Standings[0].Seed != first.Blue {
		t.Fatal(v)
	}
	draw.Seeds = nil
	for _, row := range v.Standings {
		draw.Seeds = append(draw.Seeds, row.Seed)
	}
	if err := c.ApprovePlayoff(c.id, c.key, draw); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	draw.Revision = v.Revision
	if err := c.ApprovePlayoff(c.id, c.key, draw); err != nil {
		t.Fatal(err)
	}
	if _, err := c.OpenMatch(c.id, c.key, 7); err != nil {
		t.Fatal(err)
	}
	if err := c.WithdrawPlayoff(c.id, c.key, draw); err == nil {
		t.Fatal("open protocol")
	}
	if r := c.preview(1, correction(first.Version+1, 1, 0)); r.Blocked == "" || r.Withdraw {
		t.Fatal(r)
	}
	c.apply(1, correction(first.Version+1, 0, 2))
}

func TestSemiCorrectionProtectsBothMedalFights(t *testing.T) {
	for _, locked := range []int{9, 10} {
		c := club(t, "pools")
		for i := 1; i <= 6; i++ {
			c.finish(i, "")
		}
		if err := c.ApprovePlayoff(c.id, c.key, competition.Approval{Seeds: []int{1, 2, 3, 4}, Decision: "Жребий"}); err != nil {
			t.Fatal(err)
		}
		c.finish(7, "red+")
		c.finish(8, "red+")
		if _, err := c.ReviewScore(c.id, c.key, 7, correction(3, 1, 1)); err == nil {
			t.Fatal("draw")
		}
		oldFinal := c.view().Playoff.Matches[3].Pair
		c.apply(7, correction(3, 0, 1))
		if _, err := c.OpenPair(c.id, c.key, 10, &oldFinal); !errors.Is(err, ErrConflict) {
			t.Fatal("old tab", err)
		}
		stage := c.view().Playoff
		if stage.Matches[2].Red != 1 || stage.Matches[3].Red != 4 {
			t.Fatal(stage)
		}
		change := correction(4, 1, 0)
		review := c.preview(7, change)
		if len(review.Changes) != 2 || review.Blocked != "" {
			t.Fatal(review)
		}
		if _, err := c.OpenMatch(c.id, c.key, locked); err != nil {
			t.Fatal(err)
		}
		change.Confirm = review.Confirm
		r, err := c.ReviewScore(c.id, c.key, 7, change)
		if err != nil || r.Blocked == "" || r.Saved || c.view().Playoff.Matches[3].Red != 4 {
			t.Fatal(r, err)
		}
		c.apply(7, correction(4, 0, 2))
		c.finish(9, "red+")
		c.finish(10, "red+")
		c.apply(10, correction(3, 0, 2))
		after := c.view()
		if after.Results[0].Seed != 2 || after.Results[1].Seed != 4 || after.Results[2].Seed != 1 {
			t.Fatal(after.Results)
		}
	}
}
