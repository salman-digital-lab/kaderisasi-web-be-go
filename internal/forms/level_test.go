package forms

import "testing"

func TestLevelMet(t *testing.T) {
	level := func(n int32) *int32 { return &n }
	cases := []struct {
		name           string
		minimum, level *int32
		want           bool
	}{
		{"no minimum, no profile level", nil, nil, true},
		{"minimum 0, no profile level", level(0), nil, true},
		{"below minimum", level(6), level(3), false},
		{"at minimum", level(6), level(6), true},
		{"above minimum", level(3), level(10), true},
		{"minimum set, no profile level", level(3), nil, false},
		{"minimum set, level 0", level(3), level(0), false},
	}
	for _, c := range cases {
		if got := LevelMet(c.minimum, c.level); got != c.want {
			t.Errorf("%s: LevelMet = %v, want %v", c.name, got, c.want)
		}
	}
}
