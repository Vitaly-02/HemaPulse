// Package bout manages the authoritative score and clock of a single fight.
package bout

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrConflict = errors.New("Протокол изменился. Проверьте текущий счёт.")
	ErrFinished = errors.New("Бой уже завершён.")
)

type Setup struct {
	Knockout bool   `json:"knockout,omitempty"`
	Red      string `json:"red"`
	Blue     string `json:"blue"`
	Seconds  int    `json:"seconds"`
}

type Counters struct {
	Yellow   int `json:"yellow"`
	Red      int `json:"red"`
	Protests int `json:"protests"`
}

type State struct {
	CommandID    string   `json:"commandId,omitempty"`
	InputAt      int64    `json:"inputMs,omitempty"`
	Revisions    int      `json:"revisions,omitempty"`
	RedCounters  Counters `json:"redCounters"`
	BlueCounters Counters `json:"blueCounters"`

	Setup
	RedScore  int   `json:"redScore"`
	BlueScore int   `json:"blueScore"`
	Remaining int64 `json:"remainingMs"`
	Deadline  int64 `json:"deadlineMs"`
	Finished  bool  `json:"finished"`
	Version   int   `json:"version"`
}

type Command struct {
	ID      string `json:"commandId,omitempty"`
	InputAt int64  `json:"inputMs,omitempty"`
	Version int    `json:"version"`
	Action  string `json:"action"`
}

func New(s Setup) (State, error) {
	s.Red = strings.TrimSpace(s.Red)
	s.Blue = strings.TrimSpace(s.Blue)
	if s.Red == "" || s.Blue == "" || utf8.RuneCountInString(s.Red) > 60 || utf8.RuneCountInString(s.Blue) > 60 {
		return State{}, errors.New("Укажите имена обоих бойцов длиной до 60 символов.")
	}
	if s.Seconds < 1 || s.Seconds > 3600 {
		return State{}, errors.New("Укажите длительность от 1 до 3600 секунд.")
	}
	return State{Setup: s, Remaining: int64(s.Seconds) * 1000, Version: 1}, nil
}

// The deadline continues across restarts. An expired timer never decides the result.
func (s State) Snapshot(now time.Time) State {
	if s.Deadline != 0 {
		s.Remaining = max(0, s.Deadline-now.UnixMilli())
		if s.Remaining == 0 {
			s.Deadline = 0
		}
	}
	return s
}

func (s State) Apply(c Command, now time.Time) (State, error) {
	if c.ID != "" && !validID.MatchString(c.ID) {
		return s, errors.New("Проверьте идентификатор команды.")
	}
	if c.Version != s.Version {
		return s, ErrConflict
	}
	if s.Finished {
		return s, ErrFinished
	}
	next := s.Snapshot(now)
	switch c.Action {
	case "time+", "time-":
		const step = 5000
		if c.Action == "time+" {
			next.Remaining += step
		} else {
			if next.Remaining == 0 {
				return s, errors.New("Время уже истекло.")
			}
			next.Remaining = max(0, next.Remaining-step)
		}
		if next.Deadline != 0 {
			if next.Remaining == 0 {
				next.Deadline = 0
			} else {
				next.Deadline = now.UnixMilli() + next.Remaining
			}
		}
	case "start":
		if next.Remaining == 0 || next.Deadline != 0 {
			return s, errors.New("Запуск таймера сейчас недоступен.")
		}
		next.Deadline = now.UnixMilli() + next.Remaining
	case "pause":
		if next.Deadline == 0 {
			return s, errors.New("Таймер уже остановлен.")
		}
		next.Deadline = 0
	case "finish":
		if s.Knockout && next.RedScore == next.BlueScore {
			return s, errors.New("Для плей-офф нужен победитель. Проведите дополнительный обмен.")
		}
		next.Deadline = 0
		next.Finished = true
	default:
		if len(c.Action) < 2 {
			return s, errors.New("Неизвестная команда.")
		}
		field, sign := c.Action[:len(c.Action)-1], c.Action[len(c.Action)-1]
		count := next.counter(field)
		if count == nil || (sign != '+' && sign != '-') {
			return s, errors.New("Неизвестная команда.")
		}
		if sign == '+' {
			*count++
		} else if *count > 0 {
			*count--
		} else {
			return s, errors.New("Значение уже равно нулю.")
		}
	}
	// Timing is optional telemetry only. The client cannot change the official clock.
	next.CommandID = c.ID
	next.InputAt = 0
	if c.InputAt > 0 && c.InputAt <= now.UnixMilli()+250 && c.InputAt >= now.UnixMilli()-30000 {
		next.InputAt = c.InputAt
	}
	next.Version++
	return next, nil
}

func (s *State) counter(field string) *int {
	switch field {
	case "red":
		return &s.RedScore
	case "blue":
		return &s.BlueScore
	case "red.yellow":
		return &s.RedCounters.Yellow
	case "red.red":
		return &s.RedCounters.Red
	case "red.protests":
		return &s.RedCounters.Protests
	case "blue.yellow":
		return &s.BlueCounters.Yellow
	case "blue.red":
		return &s.BlueCounters.Red
	case "blue.protests":
		return &s.BlueCounters.Protests
	default:
		return nil
	}
}
