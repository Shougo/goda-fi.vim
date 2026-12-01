package fi

import (
	"context"
	"log"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Shougo/goda.vim/sdk"
)

// gathering is the gathering of one source.
type gathering struct {
	// at: when it started.
	at     time.Time
	gen    int
	cancel context.CancelFunc
	done   bool
	items  []Item
	// stale: items are those of the gathering before (a volatile source
	// gathering again for a new input), shown until new ones come, so that
	// the UI does not show the source empty in between.
	stale bool
}

// state is a session: the items gathered, the input, the selection, and
// what the UI shows.
type state struct {
	s *session
	e *engine
	// h is the host of what runs in the goroutine of the session (actions,
	// the UI, filters): while it waits for Vim, it runs what is queued
	// (actorHost). raw is the host itself, for the other goroutines (the
	// sources).
	h    sdk.Host
	raw  sdk.Host
	name string

	started bool
	patch   patch
	opts    Options
	ctx     Context
	ui      UI

	src []*gathering
	// input filters; typed is what was typed (input before expandInput).
	input string
	typed string
	// items are the items filtered, as last drawn (or about to be).
	items []Item
	dirty bool

	selected map[uint64]bool

	version   int64
	views     map[int64][]Item
	viewOrder []int64
	visible   bool
	sync      bool
	waiters   []chan struct{}
	timer     *time.Timer
	lastDraw  time.Time
	initCur   bool
	open      bool
	lastOpen  int64
	// holding are the volatile sources gathering for a new input; the UI is
	// not drawn before they answered, or holdUntil.
	holding   map[int]bool
	holdUntil time.Time
	// inflight is the version drawn and not acknowledged yet (UIAcker),
	// since inflightAt; deferred: a redraw waits for it.
	inflight   int64
	inflightAt time.Time
	deferred   bool
	search     string
	errShown   map[string]bool
	gatherGen  int
	// expanded are the tree items expanded (false: collapsed; an item not
	// there is as its IsExpanded says), nodes the gatherings of their
	// children. cursor: the item the cursor goes to at the next view.
	expanded map[treeKey]bool
	nodes    map[treeKey]*treeNode
	cursor   uint64
	// grouped are the trees expanded with isGrouped.
	grouped map[treeKey]bool
	// roots are the root items of the sources (View.Roots), rootIDs
	// their IDs by source and path.
	roots   []Item
	rootIDs map[treeKey]uint64
	// paths are the paths of the sources set by actions (ActionResult.Path),
	// by index: a resume keeps them.
	paths map[int]string
}

// start begins the session with options o (the merged patch p), or resumes
// it. With the option sync, the channel returned is closed once every item
// is there.
func (st *state) start(o Options, p patch, c Context, user patch) (<-chan struct{}, error) {
	resume := boolOr(o.Resume, false) && st.started && st.resumable(o, c, user)
	if resume {
		// The options of the session, with those of this start over.
		u := maps.Clone(user)
		delete(u, "resume")
		p = mergePatch(st.patch, u)
		var err error
		if o, err = st.e.check(p); err != nil {
			return nil, err
		}
	}
	if st.started && st.visible && boolOr(o.uiOptions().Toggle, false) {
		return nil, st.quit(st.s.base)
	}
	if st.ui != nil && st.ui.Name() != o.UI && st.visible {
		_ = st.quit(st.s.base)
	}
	if !resume {
		st.paths = nil
	}
	st.patch, st.opts = p, o
	for i, path := range st.paths {
		st.setSourcePath(i, path)
	}
	st.ui = st.e.b.uis[o.UI]
	c.Name = o.Name
	c.Path = c.Cwd
	if resume {
		c.Input, c.Done, c.MaxItems, c.Path = st.ctx.Input, st.ctx.Done, st.ctx.MaxItems, st.ctx.Path
		c.PathHistories = st.ctx.PathHistories
	}
	if !resume && len(o.Sources) > 0 {
		if p := o.sourceOptions(0).Path; p != "" {
			// That of the sources, as ddu.vim's.
			c.Path = abs(&c, p)
		}
	}
	st.ctx = c
	st.visible = true
	st.open = true
	st.sync = boolOr(o.Sync, false)
	st.search = o.SearchPath
	st.errShown = map[string]bool{}
	switch {
	case o.Input != nil:
		st.typed = *o.Input
		st.input = st.expand(st.typed)
	case !resume:
		st.typed, st.input = "", ""
	}
	st.ctx.Input = st.input
	st.dirty = true

	var wait chan struct{}
	if st.sync {
		wait = make(chan struct{})
		st.waiters = append(st.waiters, wait)
	}
	if !resume || boolOr(o.Refresh, false) || len(st.src) != len(o.Sources) {
		if !resume {
			st.selected = map[uint64]bool{}
			st.initCur = true
			st.expanded = map[treeKey]bool{}
		}
		st.started = true
		st.gather(nil, false)
	} else {
		st.redrawNow()
	}
	st.checkDone()
	if wait == nil {
		return nil, nil
	}
	return wait, nil
}

// resumable says whether the start with o resumes the session, as ddu.vim:
// only when it was done, in the same current directory, with the same
// sources (when the start gives them). Otherwise it starts again: its
// items, and the path of its sources, are of that directory.
func (st *state) resumable(o Options, c Context, user patch) bool {
	if !st.ctx.Done || c.Cwd != st.ctx.Cwd {
		return false
	}
	if _, ok := user["sources"]; ok && !reflect.DeepEqual(o.Sources, st.opts.Sources) {
		return false
	}
	return true
}

// report shows an error in Vim, once per message for a start.
func (st *state) report(err error) {
	msg := "goda-fi: " + err.Error()
	if st.errShown != nil {
		if st.errShown[msg] {
			return
		}
		st.errShown[msg] = true
	}
	log.Print(msg)
	if st.h != nil {
		_ = st.h.Notify(st.s.base, "goda_fi#util#print_error", msg)
	}
}

// expand is the input expanded by Vim, with the option expandInput.
func (st *state) expand(input string) string {
	if !boolOr(st.opts.ExpandInput, false) || input == "" || strings.HasPrefix(input, "<") || st.h == nil {
		// expand() breaks an input that starts with "<" (as ddu.vim).
		return input
	}
	r, err := st.h.Call(st.s.base, "expand", input)
	if s, ok := r.(string); ok && err == nil {
		return s
	}
	return input
}

func (st *state) setInput(typed string) {
	if typed == st.typed {
		return
	}
	st.typed = typed
	input := st.expand(typed)
	if st.typed != typed {
		// Another input came while Vim expanded this one (actorHost): it
		// is newer.
		return
	}
	st.dirty = true
	if input == st.input {
		return
	}
	st.input = input
	st.ctx.Input = input
	var volatile []int
	for i := range st.opts.Sources {
		if boolOr(st.opts.sourceOptions(i).Volatile, false) {
			volatile = append(volatile, i)
		}
	}
	if len(volatile) > 0 {
		st.gather(volatile, true)
		// As ddu.vim: drawn once they answered for the new input (what they
		// gathered for the old one may not match it), within holdMax.
		st.holding = map[int]bool{}
		for _, i := range volatile {
			st.holding[i] = true
		}
		st.holdUntil = time.Now().Add(holdMax)
	}
}

// release ends the wait for the volatile source i (it answered).
func (st *state) release(i int) {
	if !st.holding[i] {
		return
	}
	delete(st.holding, i)
	if len(st.holding) == 0 {
		st.stopTimer()
		st.redrawNow()
	}
}

func (st *state) refresh() {
	if !st.started {
		return
	}
	st.gather(nil, false)
}

// hide stops drawing (the session was pushed, or popped): another session of
// the name has the UI.
func (st *state) hide() {
	st.stopTimer()
	st.holding = nil
	st.visible = false
	st.inflight, st.deferred = 0, false
}

// show draws the UI again (after pop).
func (st *state) show() {
	st.visible = true
	st.open = true
	st.dirty = true
	st.redrawNow()
}

// quit closes the UI; the session stays, to be resumed.
func (st *state) quit(ctx context.Context) error {
	st.stopTimer()
	st.holding = nil
	st.inflight, st.deferred = 0, false
	if !st.visible || st.ui == nil {
		st.visible = false
		return nil
	}
	st.visible = false
	return st.ui.Quit(ctx, st.h, st.currentView())
}

func (st *state) onEvent(ev string, version int64) {
	switch ev {
	case "close":
		if version < st.lastOpen {
			return // closed before it was opened again
		}
		st.visible = false
		st.stopTimer()
		st.inflight, st.deferred = 0, false
	case "drawn":
		if st.inflight == 0 || version < st.inflight {
			return
		}
		st.inflight = 0
		if st.deferred {
			st.stopTimer()
			st.deferred = false
			st.redrawNow()
		}
	}
}

// setSourcePath makes path the path of the source i.
func (st *state) setSourcePath(i int, path string) {
	if i >= len(st.opts.Sources) {
		return
	}
	sources := slices.Clone(st.opts.Sources)
	spec := sources[i]
	so := SourceOptions{}
	if spec.Options != nil {
		so = *spec.Options
	}
	so.Path = path
	spec.Options = &so
	sources[i] = spec
	st.opts.Sources = sources
	if p, err := toPatch(Options{Sources: sources}); err == nil {
		st.patch = maps.Clone(st.patch)
		st.patch["sources"] = p["sources"]
	}
	st.ctx.Path = path
}

// withinLimit: path is the limitPath of the source i, or under it (or it
// has none).
func (st *state) withinLimit(i int, path string) bool {
	so := st.opts.sourceOptions(i)
	if so.LimitPath == "" {
		return true
	}
	limit := filepath.Clean(abs(&st.ctx, so.LimitPath))
	path = filepath.Clean(abs(&st.ctx, path))
	return path == limit || isUnder(path, limit)
}

// updateOptions merges p into the options of the session (the UI action
// updateOptions): what is gathered and drawn next follows them.
func (st *state) updateOptions(p Params) error {
	merged := mergePatch(st.patch, patch(p))
	o, err := st.e.check(merged)
	if err != nil {
		return err
	}
	st.patch, st.opts = merged, o
	for i, path := range st.paths {
		st.setSourcePath(i, path)
	}
	st.ui = st.e.b.uis[o.UI]
	st.dirty = true
	return nil
}

func allIndexes(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}
