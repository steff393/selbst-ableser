package buildinfo

import "testing"

func TestBuilt(t *testing.T) {
	defer func(b string) { built = b }(built)
	for _, c := range []struct{ in, want string }{
		{"2026-12-01T21:30:12", "01.12.2026 21:30"},
		{"", ""},
		{"gestern", ""},
	} {
		built = c.in
		if got := Built(); got != c.want {
			t.Errorf("Built() with %q = %q, want %q", c.in, got, c.want)
		}
	}
}
