package version

import "testing"

func TestResolve(t *testing.T) {
	cases := []struct{ name, ld, bi, want string }{
		{"ldflags wins", "1.2.3", "v9.9.9", "1.2.3"},
		{"ldflags v stripped", "v1.2.3", "", "1.2.3"},
		{"buildinfo fallback", "", "v0.4.0-alpha.1", "0.4.0-alpha.1"},
		{"devel ignored", "", "(devel)", Dev},
		{"nothing", "", "", Dev},
		{"whitespace", "  ", "", Dev},
	}
	for _, c := range cases {
		if got := resolve(c.ld, c.bi); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
