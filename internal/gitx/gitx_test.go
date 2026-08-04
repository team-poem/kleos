package gitx

import "testing"

func TestNormalizeRemote(t *testing.T) {
	cases := []struct{ in, want string }{
		{"git@github.com:team-poem/kleos.git", "github.com/team-poem/kleos"},
		{"https://github.com/team-poem/kleos.git", "github.com/team-poem/kleos"},
		{"https://user@gitlab.com/a/b/", "gitlab.com/a/b"},
		{"ssh://git@github.com:22/org/repo.git", "github.com/org/repo"},
		{"not a url", ""},
	}
	for _, c := range cases {
		if got := NormalizeRemote(c.in); got != c.want {
			t.Errorf("NormalizeRemote(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
