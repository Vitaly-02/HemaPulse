package competition

import (
	"slices"
	"testing"
)

func TestDrawEveryQuota(t *testing.T) {
	for n := 4; n <= 119; n++ {
		seeds := make([]int, n)
		for i := range seeds {
			seeds[i] = i + 1
		}
		draw := singleElimination(Approval{Seeds: seeds}, 30)
		if len(draw.Fixtures) != n {
			t.Fatal(n, "expected one extra fight for bronze")
		}
		size := 4
		for size < n {
			size *= 2
		}
		if len(draw.Byes) != size-n {
			t.Fatal(n, draw.Byes)
		}
		for _, seed := range draw.Byes {
			if seed > size-n {
				t.Fatal(n, "bye assigned to", seed)
			}
		}
		used := map[int]bool{}
		winners := map[int]int{}
		losers := map[int]int{}
		for i, m := range draw.Fixtures {
			if m.Number != 31+i || m.Bronze != (i == n-2) {
				t.Fatal(n, m)
			}
			resolve := func(slot Slot) int {
				if slot.From == 0 {
					if used[slot.Seed] {
						t.Fatal(n, "duplicate entry", m)
					}
					used[slot.Seed] = true
					return slot.Seed
				}
				if m.Bronze {
					return losers[slot.From]
				}
				return winners[slot.From]
			}
			red, blue := resolve(m.Red), resolve(m.Blue)
			if red < 1 || blue < 1 || red == blue || red > n || blue > n {
				t.Fatal(n, m)
			}
			winners[m.Number] = min(red, blue)
			losers[m.Number] = max(red, blue)
		}
		if len(used) != n || winners[30+n] != 1 || losers[30+n] != 2 || winners[29+n] != 3 || losers[29+n] != 4 {
			t.Fatal(n, winners, losers)
		}
	}
}

func TestSixQualifiers(t *testing.T) {
	draw := singleElimination(Approval{Seeds: []int{1, 2, 3, 4, 5, 6}}, 10)
	if !slices.Equal(draw.Byes, []int{1, 2}) {
		t.Fatal(draw.Byes)
	}
	expected := [][4]int{{4, 5, 0, 0}, {3, 6, 0, 0}, {1, 0, 0, 11}, {2, 0, 0, 12}, {0, 0, 13, 14}, {0, 0, 13, 14}}
	for i, m := range draw.Fixtures {
		if [4]int{m.Red.Seed, m.Blue.Seed, m.Red.From, m.Blue.From} != expected[i] {
			t.Fatal(i, m)
		}
	}
}

func TestApprovalPreservesClassification(t *testing.T) {
	rows := []Standing{{Seed: 1, Place: 1}, {Seed: 5, Place: 2}, {Seed: 3, Place: 2}, {Seed: 4, Place: 4}, {Seed: 2, Place: 4}, {Seed: 6, Place: 6}}
	plan := Plan{Qualified: 4}
	for _, order := range [][]int{{1, 5, 3}, {1, 5, 3, 6}, {1, 5, 5, 2}, {5, 1, 3, 4}, {1, 5, 3, 0}, {1, 5, 3, 7}} {
		if _, err := Approve(rows, plan, Approval{Seeds: order, Decision: "Жребий"}); err == nil {
			t.Fatal(order)
		}
	}
	input := Approval{Seeds: []int{1, 3, 5, 2}, Decision: "  "}
	if _, err := Approve(rows, plan, input); err == nil {
		t.Fatal("missing decision")
	}
	input.Decision = "Жребий"
	draw, err := Approve(rows, plan, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Seeds[0] = 6
	if draw.Seeds[0] != 1 || draw.Fixtures[0].Blue.Seed != 2 {
		t.Fatal(draw)
	}
}
