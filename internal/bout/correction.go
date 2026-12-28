package bout

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Vitaly-02/HemaPulse/internal/competition"
)

// A score correction never reopens a fight or changes clock and disciplinary data.
type ScoreEdit struct {
	Version  int    `json:"version"`
	Red      *int   `json:"red"`
	Blue     *int   `json:"blue"`
	Official string `json:"official"`
	Reason   string `json:"reason"`
	Confirm  string `json:"confirm,omitempty"`
}

type Correction struct {
	At       time.Time `json:"at"`
	Version  int       `json:"version"`
	Official string    `json:"official"`
	Reason   string    `json:"reason"`
	Before   [2]int    `json:"before"`
	After    [2]int    `json:"after"`
}

type Review struct {
	Changes  []string `json:"changes"`
	Blocked  string   `json:"blocked,omitempty"`
	Withdraw bool     `json:"withdraw,omitempty"`
	Confirm  string   `json:"confirm,omitempty"`
	Saved    bool     `json:"saved"`
}

func (s *Store) CorrectionLog(id, key string, number int) ([]Correction, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sha256.Sum256([]byte(key)) != e.data.KeyHash {
		return nil, ErrDenied
	}
	f, err := s.lookup(e.data.Fights[number])
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.data.History), nil
}

func (edit ScoreEdit) validate(state State) error {
	if !state.Finished {
		return errors.New("Исправление доступно только после завершения боя.")
	}
	if edit.Version != state.Version {
		return ErrConflict
	}
	if edit.Red == nil || edit.Blue == nil || *edit.Red < 0 || *edit.Blue < 0 || *edit.Red > 9999 || *edit.Blue > 9999 {
		return errors.New("Укажите оба значения счёта от 0 до 9999.")
	}
	if *edit.Red == state.RedScore && *edit.Blue == state.BlueScore {
		return errors.New("Новый счёт совпадает с текущим.")
	}
	if state.Knockout && *edit.Red == *edit.Blue {
		return errors.New("В плей-офф нужен победитель.")
	}
	if edit.Official == "" || utf8.RuneCountInString(edit.Official) > 80 {
		return errors.New("Укажите имя судьи длиной до 80 символов.")
	}
	if edit.Reason == "" || utf8.RuneCountInString(edit.Reason) > 300 {
		return errors.New("Укажите причину исправления длиной до 300 символов.")
	}
	return nil
}

// Lock the event before the fight. Snapshot reads also lock the fights, so take
// the target lock only after building the preview, then recheck its version.
func (s *Store) ReviewScore(id, key string, number int, edit ScoreEdit) (Review, error) {
	e, err := s.eventByID(id)
	if err != nil {
		return Review{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	data := &e.data
	if sha256.Sum256([]byte(key)) != data.KeyHash {
		return Review{}, ErrDenied
	}
	fightID := data.Fights[number]
	state, _, err := s.Read(fightID)
	if err != nil {
		return Review{}, err
	}
	edit.Official = strings.TrimSpace(edit.Official)
	edit.Reason = strings.TrimSpace(edit.Reason)
	if err = edit.validate(state); err != nil {
		return Review{}, err
	}

	view, err := s.snapshot(data)
	if err != nil {
		return Review{}, err
	}
	review := reviewImpact(view, data, number, *edit.Red, *edit.Blue)
	if review.Blocked != "" {
		return review, nil
	}
	// Bind confirmation to the displayed consequences, including any new dependent fight.
	confirm := edit.Confirm
	edit.Confirm = ""
	raw, err := json.Marshal([]any{fightID, edit, review, view.Revision, view.Finished})
	if err != nil {
		return Review{}, fmt.Errorf("%w: %v", ErrStorage, err)
	}
	review.Confirm = fmt.Sprintf("%x", sha256.Sum256(raw))
	if confirm == "" {
		return review, nil
	}
	if confirm != review.Confirm {
		return Review{}, ErrConflict
	}

	f, err := s.lookup(fightID)
	if err != nil {
		return Review{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data.State.Version != edit.Version {
		return Review{}, ErrConflict
	}
	next := f.data
	next.State.RedScore, next.State.BlueScore = *edit.Red, *edit.Blue
	next.State.Version++
	next.State.Revisions++
	next.State.InputAt = 0
	next.State.CommandID = ""
	next.Last = Command{}
	change := Correction{At: time.Now().UTC(), Version: next.State.Version, Official: edit.Official, Reason: edit.Reason,
		Before: [2]int{state.RedScore, state.BlueScore}, After: [2]int{*edit.Red, *edit.Blue}}
	next.History = append(slices.Clone(next.History), change)
	if _, err = s.commitFight(fightID, f, next); err != nil {
		return Review{}, err
	}
	review.Saved = true
	review.Confirm = ""
	return review, nil
}

func reviewImpact(view EventView, data *eventRecord, number, red, blue int) Review {
	review := Review{}
	name := func(seed int) string { return view.Names[seed-1] }
	if number <= view.Total {
		rows, cutTie := poolTable(view, number, red, blue)
		prior := make(map[int]int)
		for _, s := range view.Standings {
			prior[s.Seed] = s.Place
		}
		for _, s := range rows {
			if s.Place != prior[s.Seed] {
				review.Changes = append(review.Changes, fmt.Sprintf("%s · место в пулах %d → %d", name(s.Seed), prior[s.Seed], s.Place))
			}
		}
		if len(review.Changes) == 0 {
			review.Changes = append(review.Changes, "Места в пулах сохранятся. Баллы обновятся.")
		}
		if view.Qualified != 0 && view.Finished == view.Total {
			if cutTie {
				review.Changes = append(review.Changes, "На границе отбора равенство мест.")
			}
			if data.Draw == nil {
				review.Changes = append(review.Changes, "Черновик посева будет рассчитан заново.")
			}
		}
		if data.Draw != nil {
			if _, err := competition.Approve(rows, data.Schedule.Plan, data.Draw.Approval); err != nil {
				review.Blocked = "Изменится утверждённый посев. Сначала отзовите посев, затем повторите исправление."
				review.Withdraw = true
				for _, m := range view.Playoff.Matches {
					if m.ID != "" {
						review.Withdraw = false
						review.Blocked = fmt.Sprintf("Изменится посев, но протокол плей-офф №%d уже открыт. Состав сетки зафиксирован.", m.Number)
						break
					}
				}
			} else {
				review.Changes = append(review.Changes, "Утверждённый посев сохраняется.")
			}
		}
		return review
	}
	stage := view.Playoff
	match := stage.Matches[number-view.Total-1]
	if (match.RedScore > match.BlueScore) == (red > blue) {
		review.Changes = []string{"Победитель, состав следующих пар и итоговые места сохранятся."}
		return review
	}
	winner, loser := match.Red, match.Blue
	if blue > red {
		winner, loser = loser, winner
	}
	if match.Round == 2 {
		place := 1
		if match.Bronze {
			place = 3
		}
		review.Changes = []string{fmt.Sprintf("%d-е место · %s", place, name(winner)), fmt.Sprintf("%d-е место · %s", place+1, name(loser))}
	}
	for _, m := range stage.Matches {
		if m.RedFrom != number && m.BlueFrom != number {
			continue
		}
		replacement, old := winner, loser
		if m.Bronze {
			replacement, old = loser, winner
		}
		review.Changes = append(review.Changes, fmt.Sprintf("Бой №%d · %s → %s", m.Number, name(old), name(replacement)))
		if m.ID != "" && review.Blocked == "" {
			review.Blocked = fmt.Sprintf("Протокол встречи №%d уже открыт. Заменить участника этой встречи нельзя.", m.Number)
		}
	}
	return review
}

func poolTable(view EventView, number, red, blue int) ([]competition.Standing, bool) {
	table := make([]competition.Standing, len(view.Names))
	for i := range table {
		table[i].Seed = i + 1
	}
	for _, pool := range view.Pools {
		for _, m := range pool.Matches {
			if !m.Finished {
				continue
			}
			if m.Number == number {
				m.RedScore, m.BlueScore = red, blue
			}
			table[m.Red-1].Add(m.RedScore, m.BlueScore)
			table[m.Blue-1].Add(m.BlueScore, m.RedScore)
		}
	}
	tied := competition.Rank(table, view.Qualified)
	return table, tied && view.Finished == view.Total
}

// Withdrawal is an explicit, separate transition and cannot discard a protocol.
func (s *Store) WithdrawPlayoff(id, key string, approval competition.Approval) error {
	e, err := s.eventByID(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sha256.Sum256([]byte(key)) != e.data.KeyHash {
		return ErrDenied
	}
	draw := e.data.Draw
	if draw == nil || draw.Revision != approval.Revision || !slices.Equal(draw.Seeds, approval.Seeds) || draw.Decision != approval.Decision {
		return ErrConflict
	}
	for _, fixture := range draw.Fixtures {
		if e.data.Fights[fixture.Number] != "" {
			return errors.New("Есть открытый протокол плей-офф. Посев зафиксирован.")
		}
	}
	next := e.data
	next.Withdrawals++
	next.Draw = nil
	if err = s.save("event-"+id, next); err != nil {
		return fmt.Errorf("%w: %v", ErrStorage, err)
	}
	e.data = next
	return nil
}
