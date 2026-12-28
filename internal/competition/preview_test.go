package competition

import (
	"slices"
	"testing"
)

func TestPreview(t *testing.T) {
	s := Settings{12, "auto", "snake", 0, "auto", 0}
	p, err := Preview(s)
	if err != nil || p.Total != 38 || p.Qualified != 8 || !slices.Equal(p.Seeds[0], []int{1, 4, 5, 8, 9, 12}) {
		t.Fatalf("club plan: %+v %v", p, err)
	}
	s.Participants = 15
	s.Quota = "percent"
	s.Value = 50
	p, err = Preview(s)
	if err != nil || p.Qualified != 8 || p.Bracket != 8 {
		t.Fatalf("rounding: %+v %v", p, err)
	}
	s.Participants = 14
	p, err = Preview(s)
	if err != nil || p.Qualified != 7 || p.Bracket != 8 {
		t.Fatalf("bye: %+v %v", p, err)
	}
}

func TestAutomatic(t *testing.T) {
	for n := 4; n <= 119; n++ {
		p, err := Preview(Settings{n, "auto", "snake", 0, "auto", 0})
		if err != nil {
			t.Fatal(n, err)
		}
		if n < 8 && (p.Total != n*(n-1)/2 || p.Bracket != 0) {
			t.Fatal(n, p)
		}
		seen := make(map[int]bool)
		for _, pool := range p.Seeds {
			if len(pool) < 4 || len(pool) > 7 {
				t.Fatal(n, p)
			}
			for _, seed := range pool {
				if seen[seed] {
					t.Fatal(n, seed)
				}
				seen[seed] = true
			}
		}
		if len(seen) != n {
			t.Fatal(n, p)
		}
	}
}
