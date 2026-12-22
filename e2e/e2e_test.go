// Package e2e runs goda-fi in a real Vim and Neovim: the scenario
// testdata/test.vim, with the binary of testbin.
//
// It is a module of its own, with the UIs and the exts (goda-fi-ui-ff.vim,
// goda-fi-ui-filer.vim, goda-fi-ext), which require goda-fi.vim: this one
// replaces it.
package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shougo/goda.vim/sdk/e2etest"
)

// setup builds the binary and returns the environment of the scenario.
func setup(t *testing.T) []string {
	t.Helper()
	return setupBinary(t, "./testbin")
}

// setupBinary builds the binary of pkg and returns the environment of a
// scenario.
func setupBinary(t *testing.T, pkg string) []string {
	t.Helper()
	dir := t.TempDir()
	bin := e2etest.Build(t, "goda-fi", pkg)
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := filepath.Abs("testdata/tree")
	if err != nil {
		t.Fatal(err)
	}
	return append(e2etest.Environ(),
		// The Vim script of goda.vim and of the UIs: the modules this module
		// requires.
		"GODA_VIM_DIR="+e2etest.ModuleDir(t, "github.com/Shougo/goda.vim"),
		"GODA_FI_DIR="+root,
		"GODA_FI_UI_FF_DIR="+e2etest.ModuleDir(t, "github.com/Shougo/goda-fi-ui-ff.vim"),
		"GODA_FI_UI_FILER_DIR="+e2etest.ModuleDir(t, "github.com/Shougo/goda-fi-ui-filer.vim"),
		"GODA_FI_BINARY="+bin,
		"GODA_FI_TREE="+tree,
		"GODA_FI_RESULT="+filepath.Join(dir, "result"),
	)
}

func run(t *testing.T, env []string, name string, args ...string) {
	t.Helper()
	lines := e2etest.Run(t, env, "GODA_FI_RESULT", name, args...)
	if s := strings.Join(lines, "\n"); strings.Contains(s, "[notify]") {
		t.Errorf("%s", s)
	}
}

func script(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("testdata/test.vim")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVim(t *testing.T) {
	vim := e2etest.Editor(t, "GODA_VIM", "vim")
	env := setup(t)
	run(t, env, vim, "-N", "-u", "NONE", "-i", "NONE", "-n", "--not-a-term",
		"-S", script(t))
}

func TestNeovim(t *testing.T) {
	nvim := e2etest.Editor(t, "GODA_NVIM", "nvim")
	env := setup(t)
	run(t, env, nvim, "--headless", "--clean", "-n", "-S", script(t))
}
