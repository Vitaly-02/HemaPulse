package competition

import (
	"slices"
	"testing"
)

func TestRoundRobin(t *testing.T) {
	for n := 2; n <= 119; n++ {
		seeds := make([]int, n)
		for i := range seeds {
			seeds[i] = i + 1
		}
		pairs := roundRobin(seeds)
		if len(pairs) != n*(n-1)/2 {
			t.Fatal(n, len(pairs))
		}
		seen := map[[2]int]bool{}
		occupied := map[[2]int]bool{}
		for _, p := range pairs {
			key := [2]int{min(p.Red, p.Blue), max(p.Red, p.Blue)}
			if key[0] < 1 || key[0] == key[1] || key[1] > n || seen[key] || p.Round < 1 || p.Round > n-1+n%2 {
				t.Fatal(n, p)
			}
			seen[key] = true
			for _, seed := range []int{p.Red, p.Blue} {
				slot := [2]int{seed, p.Round}
				if occupied[slot] {
					t.Fatal("double booking", n, p)
				}
				occupied[slot] = true
			}
		}
		for i, seed := range seeds {
			if seed != i+1 {
				t.Fatal("draw changed", n)
			}
		}
	}
}

func TestScheduleValidation(t *testing.T) {
	input := Entry{Title: "Кубок клуба", Names: []string{" Анна ", "Илья", "Аня", "Даша"}, Seconds: 60, Settings: Settings{Participants: 4, Format: "auto", Seeding: "snake", Quota: "auto"}}
	schedule, err := SchedulePools(input)
	if err != nil || schedule.Names[0] != "Анна" || len(schedule.Pools[0]) != 6 {
		t.Fatal(schedule, err)
	}
	for _, names := range [][]string{{"А", "Б", "В"}, {"А", "Б", " ", "Г"}, {"А а", "Б", "а  А", "Г"}} {
		input.Names = names
		if _, err := SchedulePools(input); err == nil {
			t.Fatal(names)
		}
	}
}

func TestPoolComparison(t *testing.T) {
	rows := []Standing{
		{Seed: 1},
		{Seed: 2, Played: 4, Wins: 3, For: 7, Against: 6},
		{Seed: 3, Played: 4, Wins: 3, For: 8, Against: 6},
		{Seed: 4, Played: 4, Wins: 3, For: 9, Against: 7},
		{Seed: 5, Played: 6, Wins: 4, For: 30},
		{Seed: 6, Played: 4, Wins: 3, For: 9, Against: 7},
	}
	slices.SortStableFunc(rows, Standing.Compare)
	for i, seed := range []int{4, 6, 3, 2, 5, 1} {
		if rows[i].Seed != seed {
			t.Fatal(rows)
		}
	}
}

func TestCutTie(t *testing.T) {
	rows := []Standing{{Seed: 1, Played: 5, Wins: 3}, {Seed: 2, Played: 5, Wins: 4}, {Seed: 3, Played: 5, Wins: 3}, {Seed: 4, Played: 5, Wins: 2}}
	if !Rank(rows, 2) {
		t.Fatal("unresolved tie at cutoff")
	}
	for i, rank := range []int{1, 2, 2, 4} {
		if rows[i].Place != rank {
			t.Fatal(rows)
		}
	}
	if Rank(rows, 3) || Rank(rows, 0) || Rank(rows, 4) {
		t.Fatal("wrong cutoff", rows)
	}
}
