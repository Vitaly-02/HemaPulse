// Package competition calculates tournament plans independently of HTTP and storage.
package competition

import "errors"

type Settings struct {
	Participants int    `json:"participants"`
	Format       string `json:"format"`
	Seeding      string `json:"seeding"`
	Pools        int    `json:"pools"`
	Quota        string `json:"quota"`
	Value        int    `json:"value"`
}

type Plan struct {
	Format     string `json:"format"`
	PoolSizes  []int  `json:"poolSizes"`
	PoolFights int    `json:"poolFights"`
	Qualified  int    `json:"qualified"`
	Bracket    int    `json:"bracket"`
	Total      int    `json:"total"`
	// Numbers identify positions in the input list after ordering.
	Seeds [][]int `json:"seeds"`
}

// Preview models a club event with a single classification and a bronze match.
func Preview(s Settings) (Plan, error) {
	n := s.Participants
	if n < 4 || n > 119 {
		return Plan{}, errors.New("Для этого шаблона нужно от 4 до 119 участников.")
	}
	if s.Format == "auto" {
		s.Format = "pools"
		if n < 8 {
			s.Format = "round"
		}
	}
	if s.Seeding != "snake" && s.Seeding != "list" {
		return Plan{}, errors.New("Выберите способ посева.")
	}
	p := Plan{Format: s.Format}
	switch s.Format {
	case "round":
		if s.Pools != 0 || s.Quota != "auto" || s.Value != 0 {
			return Plan{}, errors.New("В круговой системе одна группа без отбора.")
		}
		s.Pools = 1
	case "pools":
		if s.Pools == 0 {
			s.Pools = (n + 5) / 6
		}
		if s.Pools < 1 || s.Pools > n/2 {
			return Plan{}, errors.New("В каждом пуле должно быть хотя бы два участника.")
		}
		switch s.Quota {
		case "auto":
			if s.Value != 0 {
				return Plan{}, errors.New("Для автоматической квоты оставьте значение пустым.")
			}
			for _, row := range [][2]int{{9, 6}, {15, 8}, {19, 12}, {29, 16}, {39, 24}, {59, 32}, {79, 48}, {119, 64}} {
				if n <= row[0] {
					p.Qualified = min(n, row[1])
					break
				}
			}
		case "percent":
			if s.Value < 1 || s.Value > 100 {
				return Plan{}, errors.New("Укажите процент от 1 до 100.")
			}
			p.Qualified = (n*s.Value + 99) / 100
		case "count":
			p.Qualified = s.Value
		default:
			return Plan{}, errors.New("Выберите правило выхода.")
		}
		if p.Qualified < 4 || p.Qualified > n {
			return Plan{}, errors.New("Для сетки с бронзой нужны минимум четыре бойца. Квота не может превышать состав.")
		}
		p.Bracket = 1
		for p.Bracket < p.Qualified {
			p.Bracket *= 2
		}
		p.Total = p.Qualified // Single elimination plus a bronze fight.
	default:
		return Plan{}, errors.New("Выберите систему проведения.")
	}

	p.Seeds = make([][]int, s.Pools)
	for i := 0; i < n; i++ {
		group := i % s.Pools
		if s.Seeding == "snake" && (i/s.Pools)%2 == 1 {
			group = s.Pools - 1 - group
		}
		p.Seeds[group] = append(p.Seeds[group], i+1)
	}
	for _, pool := range p.Seeds {
		size := len(pool)
		p.PoolSizes = append(p.PoolSizes, size)
		p.PoolFights += size * (size - 1) / 2
	}
	p.Total += p.PoolFights
	return p, nil
}
