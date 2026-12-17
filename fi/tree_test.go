package fi

import "testing"

func TestIsUnder(t *testing.T) {
	for _, c := range []struct {
		path, dir string
		want      bool
	}{
		{"a/b", "a", true},
		{"a/b", "a/", true},
		{`a\b`, "a/", true},
		{"/a", "/", true},
		{`\a`, "/", true},
		{`C:\a`, `C:\`, true},
		{"a/", "", true},
		{"/a", "", true},
		{"a", "a", false},
		{"a//", "a//", false},
		{"a//", "a", false},
		{".//", ".//", false},
		{"//", "//", false},
		{"/", "", false},
		{"", "", false},
		{"ab", "a", false},
		{"a", "/", false},
	} {
		if got := isUnder(c.path, c.dir); got != c.want {
			t.Errorf("isUnder(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}
