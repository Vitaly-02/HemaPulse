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
	Red     string `json:"red"`
	Blue    string `json:"blue"`
	Seconds int    `json:"seconds"`
}

type State struct {
	Setup
	RedScore  int   `json:"redScore"`
	BlueScore int   `json:"blueScore"`
	Remaining int64 `json:"remainingMs"`
	Deadline  int64 `json:"deadlineMs"`
	Finished  bool  `json:"finished"`
	Version   int   `json:"version"`
}

type Command struct {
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
	if c.Version != s.Version {
		return s, ErrConflict
	}
	if s.Finished {
		return s, ErrFinished
	}
	next := s.Snapshot(now)
	switch c.Action {
	case "red+", "red-", "blue+", "blue-":
		points := &next.RedScore
		if strings.HasPrefix(c.Action, "blue") {
			points = &next.BlueScore
		}
		if strings.HasSuffix(c.Action, "+") {
			*points++
		} else if *points > 0 {
			*points--
		} else {
			return s, errors.New("Счёт уже равен нулю.")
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
		next.Deadline = 0
		next.Finished = true
	default:
		return s, errors.New("Неизвестная команда.")
	}
	next.Version++
	return next, nil
}
