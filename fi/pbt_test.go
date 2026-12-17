package fi

import (
	"strings"
	"testing"

	"go.ymotongpoo.com/pbt"
)

// pathSep is a run of separators: mostly one, "/" or "\" mixed.
func pathSep() pbt.Gen[string] {
	return pbt.StringOfN(pbt.SampledFrom([]rune(`/\`)), 1, 3)
}

// pathName is a name in a path: ASCII, Japanese, "." or "..".
func pathName() pbt.Gen[string] {
	return pbt.Frequency(
		pbt.W(4, pbt.StringOfN(pbt.SampledFrom([]rune("abC.")), 1, 4)),
		pbt.W(2, pbt.StringOfN(pbt.SampledFrom([]rune("日本語のファイル")), 1, 4)),
		pbt.W(1, pbt.SampledFrom([]string{".", ".."})),
	)
}

// treePath is a TreePath: a root ("/", "C:\", none...), names between
// runs of separators, and separators at the end; or a root alone.
func treePath() pbt.Gen[string] {
	root := pbt.SampledFrom([]string{"", "", "/", `\`, `C:\`, "C:/", "//", `\\`})
	part := pbt.Bind(pathSep(), func(sep string) pbt.Gen[string] {
		return pbt.Map(pathName(), func(name string) string { return name + sep })
	})
	tail := pbt.Frequency(pbt.W(3, pbt.Just("")), pbt.W(1, pathSep()))
	full := pbt.Bind(root, func(r string) pbt.Gen[string] {
		return pbt.Bind(pbt.SliceOfN(part, 0, 5), func(parts []string) pbt.Gen[string] {
			return pbt.Bind(pathName(), func(last string) pbt.Gen[string] {
				return pbt.Map(tail, func(t string) string {
					return r + strings.Join(parts, "") + last + t
				})
			})
		})
	})
	return pbt.Frequency(
		pbt.W(9, full),
		pbt.W(1, pbt.SampledFrom([]string{"/", `\`, `C:\`, "C:/", "//", `C:\\`})),
	)
}

// isRoot: the path is a root, "/" or "C:\", with any separators.
func isRoot(p string) bool {
	if len(p) >= 2 && p[1] == ':' {
		p = p[2:]
	}
	return p != "" && strings.Trim(p, `/\`) == ""
}

// A path with a separator, not a root, is under its parent.
func TestPBTParentPathIsUnder(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		p := treePath().Draw(t, "p")
		t.Assume(strings.ContainsAny(p, `/\`) && !isRoot(p))
		if d := parentPath(p); !isUnder(p, d) {
			t.Fatalf("isUnder(%q, parentPath(%q) = %q) is false", p, p, d)
		}
	})
}

// parentPath is shorter than the path, and repeated it comes to "" or a
// root.
func TestPBTParentPathEnds(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		p := treePath().Draw(t, "p")
		chain := []string{p}
		for q := p; q != "" && !isRoot(q); {
			d := parentPath(q)
			chain = append(chain, d)
			if len(d) >= len(q) {
				t.Fatalf("parentPath(%q) = %q is not shorter: %q", q, d, chain)
			}
			q = d
		}
	})
}

// A child of a directory has it as its parent, as parentOf finds it:
// trimDir of the TreePath of the directory.
func TestPBTParentPathOfChild(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		d := treePath().Draw(t, "d")
		child := d + pathSep().Draw(t, "sep") + pathName().Draw(t, "name")
		if got, want := parentPath(child), trimDir(d); got != want {
			t.Fatalf("parentPath(%q) = %q, want trimDir(%q) = %q", child, got, d, want)
		}
	})
}

// No path is under itself.
func TestPBTIsUnderSelf(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		p := treePath().Draw(t, "p")
		if isUnder(p, p) {
			t.Fatalf("isUnder(%q, %q) is true", p, p)
		}
	})
}

// A path under a directory starts with it, but for the separators at the
// end of the directory: `\a` is under "/".
func TestPBTIsUnderPrefix(t *testing.T) {
	pbt.Check(t, func(t *pbt.T) {
		d := treePath().Draw(t, "d")
		// Often the path is d and more, so that it is under d.
		p := pbt.Frequency(
			pbt.W(3, pbt.Map(treePath(), func(rest string) string {
				return strings.TrimRight(d, `/\`) + rest
			})),
			pbt.W(1, treePath()),
		).Draw(t, "p")
		under := isUnder(p, d)
		t.Classify(under, "under")
		if under && !strings.HasPrefix(p, strings.TrimRight(d, `/\`)) {
			t.Fatalf("isUnder(%q, %q) is true, but the path does not start with it", p, d)
		}
	})
}
