package fi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"github.com/Shougo/goda.vim/sdk"
)

// scheduleRedraw redraws soon: at once if the last redraw is old enough,
// else when it is.
func (st *state) scheduleRedraw() {
	if !st.visible || st.timer != nil || (st.sync && !st.allDone()) {
		return
	}
	wait := redrawInterval - time.Since(st.lastDraw)
	if wait <= 0 {
		st.redrawNow()
		return
	}
	st.timer = time.AfterFunc(wait, func() {
		st.s.do(func(st *state) {
			st.timer = nil
			st.redrawNow()
		})
	})
}

func (st *state) stopTimer() {
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

// filter filters the items of every source.
func (st *state) filter(ctx context.Context) {
	if !st.dirty {
		return
	}
	st.dirty = false
	o := &st.opts
	c := st.ctx
	total := 0
	// The items of each source filtered first, and all of them in a slice
	// made once: an item is hundreds of bytes, and appending them grew it
	// again and again (10000 items: 14 MB a key typed, 2.7 MB now).
	filtered := make([][]Item, len(st.src))
	n := 0
	for i, g := range st.src {
		if g == nil {
			continue
		}
		total += len(g.items)
		so := o.sourceOptions(i)
		items := g.items
		// As ddu.vim: the items of a volatile source are filtered too.
		items = st.runFilters(ctx, &c, so, so.Matchers, items)
		items = st.runFilters(ctx, &c, so, so.Sorters, items)
		items = st.runFilters(ctx, &c, so, so.Converters, items)
		if max := intOr(so.MaxItems, 10000); len(items) > max {
			items = items[:max]
		}
		filtered[i] = items
		n += len(items)
	}
	all := make([]Item, 0, n)
	for i, g := range st.src {
		if g == nil {
			continue
		}
		so := o.sourceOptions(i)
		items := filtered[i]
		start := len(all)
		all = st.flatten(ctx, &c, so, i, items, all, &total, -1)
		st.applyColumns(ctx, &c, so, all[start:])
	}
	all = st.runFilters(ctx, &c, SourceOptions{}, o.PostFilters, all)
	if boolOr(o.Unique, false) {
		seen := map[string]bool{}
		out := all[:0:0]
		for _, it := range all {
			if !seen[it.Word] {
				seen[it.Word] = true
				out = append(out, it)
			}
		}
		all = out
	}
	st.ctx.MaxItems = total
	st.items = all
}

func (st *state) runFilters(ctx context.Context, c *Context, so SourceOptions, names []string, items []Item) []Item {
	for _, name := range names {
		f := st.e.b.filters[name]
		if f == nil {
			continue
		}
		fo := st.opts.filterOptions(name)
		if len([]rune(st.input)) < intOr(fo.MinInputLength, 0) {
			continue
		}
		out, err := f.Filter(ctx, st.h, FilterArgs{
			Context:       c,
			Options:       &st.opts,
			SourceOptions: so,
			FilterOptions: fo,
			FilterParams:  st.opts.filterParams(name),
			Input:         st.input,
			Items:         items,
		})
		if err != nil {
			st.report(fmt.Errorf("filter %s: %w", name, err))
			continue
		}
		items = out
	}
	return items
}

// view is the state to draw, as a new version.
func (st *state) view() *View {
	st.filter(st.s.base)
	// Versions grow across the sessions of a name (push and pop share
	// the UI).
	st.version = st.e.newVersion()
	st.views[st.version] = st.items
	st.viewOrder = append(st.viewOrder, st.version)
	if len(st.viewOrder) > keptViews {
		delete(st.views, st.viewOrder[0])
		st.viewOrder = st.viewOrder[1:]
	}
	v := &View{
		Version:    st.version,
		Context:    st.ctx,
		Options:    &st.opts,
		UIOptions:  st.opts.uiOptions(),
		UIParams:   st.opts.uiParams(),
		Items:      st.items,
		Selected:   maps.Clone(st.selected),
		InitCursor: st.initCur,
		Open:       st.open,
		Input:      st.typed,
	}
	for _, s := range st.opts.Sources {
		v.Sources = append(v.Sources, s.Name)
	}
	if st.search != "" {
		for _, it := range st.items {
			if itemPath(it) == st.search {
				v.Cursor = it.id
				st.search = ""
				break
			}
		}
	}
	if st.cursor != 0 {
		for _, it := range st.items {
			if it.id == st.cursor {
				v.Cursor = it.id
				st.cursor = 0
				break
			}
		}
	}
	v.Roots = st.rootItems()
	return v
}

// currentView is the view last drawn, without a new version.
func (st *state) currentView() *View {
	v := &View{
		Version:   st.version,
		Context:   st.ctx,
		Options:   &st.opts,
		UIOptions: st.opts.uiOptions(),
		UIParams:  st.opts.uiParams(),
		Items:     st.views[st.version],
		Selected:  maps.Clone(st.selected),
		Input:     st.typed,
	}
	for _, s := range st.opts.Sources {
		v.Sources = append(v.Sources, s.Name)
	}
	return v
}

// itemPath is the path of the action of an item ("path"), if it has one.
func itemPath(it Item) string {
	if m, ok := it.Action.(map[string]any); ok {
		p, _ := m["path"].(string)
		return p
	}
	var a struct {
		Path string `json:"path"`
	}
	if it.Action != nil && sdk.Decode(it.Action, &a) == nil {
		return a.Path
	}
	return ""
}

// redrawNow draws the UI.
func (st *state) redrawNow() {
	st.stopTimer()
	if !st.visible || st.ui == nil || (st.sync && !st.allDone()) {
		return
	}
	if len(st.holding) > 0 {
		if wait := time.Until(st.holdUntil); wait > 0 {
			if st.timer == nil {
				st.timer = time.AfterFunc(wait, func() {
					st.s.do(func(st *state) {
						st.timer = nil
						st.holding = nil
						st.redrawNow()
					})
				})
			}
			return
		}
		st.holding = nil
	}
	acker, acks := st.ui.(UIAcker)
	acks = acks && acker.Acks()
	if acks && st.inflight != 0 {
		// Vim has not drawn the last one yet: draw what there is then.
		if wait := ackTimeout - time.Since(st.inflightAt); wait > 0 {
			st.deferred = true
			st.timer = time.AfterFunc(wait, func() {
				st.s.do(func(st *state) {
					st.timer = nil
					st.inflight = 0
					st.redrawNow()
				})
			})
			return
		}
	}
	st.deferred = false
	v := st.view()
	st.lastDraw = time.Now()
	if acks {
		st.inflight, st.inflightAt = v.Version, st.lastDraw
	}
	if st.open {
		st.lastOpen = v.Version
	}
	st.open = false
	if len(v.Items) > 0 || v.Context.Done {
		st.initCur = false
	}
	err := st.ui.Redraw(st.s.base, st.h, v)
	switch {
	case errors.Is(err, ErrNotDrawn):
		if st.inflight == v.Version {
			st.inflight = 0
		}
	case err != nil:
		st.report(fmt.Errorf("ui %s: %w", st.ui.Name(), err))
	}
}

// flatten appends items (of the source i, filtered) to all, with the
// children of those expanded under them, filtered as they are. level is
// that of the items shown (-1: their own, at the top).
func (st *state) flatten(ctx context.Context, c *Context, so SourceOptions, i int, items, all []Item, total *int, level int) []Item {
	for _, it := range items {
		if level >= 0 {
			it.level = level
		}
		n := st.nodes[keyOf(it)]
		it.expanded = n != nil && st.isExpanded(it)
		var kids []Item
		if it.expanded {
			*total += len(n.items)
			kids = st.filterChildren(ctx, c, so, n.items)
		}
		// isGrouped: a tree, the only item of one, in its line.
		for it.expanded && st.grouped[keyOf(it)] && len(kids) == 1 && kids[0].IsTree {
			kid := kids[0]
			kid.level = it.level
			kid.groupedPath = it.groupedPath + groupName(it)
			kid.groupedFrom = keyOf(it)
			if it.groupedPath != "" {
				kid.groupedFrom = it.groupedFrom
			}
			kid.Word = it.Word + kid.Word
			kn := st.nodes[keyOf(kid)]
			kid.expanded = kn != nil && st.isExpanded(kid)
			kids = nil
			if kid.expanded {
				*total += len(kn.items)
				kids = st.filterChildren(ctx, c, so, kn.items)
			}
			it = kid
		}
		all = append(all, it)
		if it.expanded {
			all = st.flatten(ctx, c, so, i, kids, all, total, it.level+1)
		}
	}
	return all
}

// rootItems are the root items of the sources: their paths.
func (st *state) rootItems() []Item {
	if st.rootIDs == nil {
		st.rootIDs = map[treeKey]uint64{}
	}
	roots := make([]Item, len(st.opts.Sources))
	for i, spec := range st.opts.Sources {
		path := sourcePath(&st.ctx, st.opts.sourceOptions(i))
		k := treeKey{i, path}
		id := st.rootIDs[k]
		if id == 0 {
			id = st.e.newIDs(1)
			st.rootIDs[k] = id
		}
		kind := "base"
		if src := st.e.b.sources[spec.Name]; src != nil {
			kind = src.Kind()
		}
		roots[i] = Item{
			Word: path, Kind: kind, TreePath: path,
			id: id, sourceIndex: i, sourceName: spec.Name, level: -1, expanded: true,
			matcherKey: path,
		}
	}
	st.roots = roots
	return roots
}

// applyColumns makes what the items of a source show from its columns.
func (st *state) applyColumns(ctx context.Context, c *Context, so SourceOptions, items []Item) {
	if len(so.Columns) == 0 || len(items) == 0 {
		return
	}
	type col struct {
		c      Column
		args   ColumnArgs
		length int
	}
	var cols []col
	for _, name := range so.Columns {
		cl := st.e.b.columns[name]
		if cl == nil {
			continue
		}
		a := ColumnArgs{Context: c, Options: &st.opts, ColumnParams: st.opts.columnParams(name), Items: items}
		n, err := cl.Length(ctx, st.h, a)
		if err != nil {
			st.report(fmt.Errorf("column %s: %w", name, err))
			continue
		}
		cols = append(cols, col{cl, a, n})
	}
	for j := range items {
		it := &items[j]
		var display strings.Builder
		var hls []Highlight
		for _, cl := range cols {
			startCol := display.Len() + 1
			t, err := cl.c.Text(ctx, st.h, cl.args, *it, startCol, startCol+cl.length)
			if err != nil {
				st.report(fmt.Errorf("column %s: %w", cl.c.Name(), err))
				continue
			}
			display.WriteString(t.Text)
			hls = append(hls, t.Highlights...)
		}
		it.Display = display.String()
		it.Highlights = hls
	}
}

func (st *state) filterChildren(ctx context.Context, c *Context, so SourceOptions, items []Item) []Item {
	items = st.runFilters(ctx, c, so, so.Matchers, items)
	items = st.runFilters(ctx, c, so, so.Sorters, items)
	return st.runFilters(ctx, c, so, so.Converters, items)
}

// groupName is the name of a tree in the line of a tree under it: "dir/".
func groupName(it Item) string {
	return filepath.Base(strings.TrimRight(it.TreePath, `/\`)) + "/"
}
