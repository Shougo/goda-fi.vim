package fi

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// gather gathers the sources of these indexes again (all, for nil). With
// keep, their items stay shown until new ones come.
func (st *state) gather(indexes []int, keep bool) {
	n := len(st.opts.Sources)
	if indexes == nil || len(st.src) != n {
		for _, g := range st.src {
			if g != nil && g.cancel != nil {
				g.cancel()
			}
		}
		st.src = make([]*gathering, n)
		indexes = make([]int, n)
		for i := range indexes {
			indexes[i] = i
		}
	}
	st.ctx.Done = false
	st.dirty = true
	for _, i := range indexes {
		if keep {
			// The trees expanded are gathered again too, their items
			// shown until new ones come.
			for k, n := range st.nodes {
				if k.src == i {
					st.regatherNode(n)
				}
			}
		} else {
			// The children are gathered again as their parents come
			// back (expanded stays).
			st.dropNodes(func(k treeKey) bool { return k.src == i })
		}
		old := st.src[i]
		if old != nil && old.cancel != nil {
			old.cancel()
		}
		st.gatherGen++
		ctx, cancel := context.WithCancel(st.s.base)
		g := &gathering{gen: st.gatherGen, cancel: cancel, at: time.Now()}
		if keep && old != nil {
			g.items, g.stale = old.items, true
		}
		st.src[i] = g
		go st.gatherSource(ctx, i, g.gen, st.gatherArgs(i))
	}
	if len(indexes) == 0 {
		st.checkDone()
		return
	}
	if !keep {
		// The items of the sources gathered again are gone: show it.
		st.scheduleRedraw()
	}
}

func (st *state) gatherArgs(i int) GatherArgs {
	c := st.ctx
	o := st.opts
	return GatherArgs{
		Context:       &c,
		Options:       &o,
		SourceOptions: st.opts.sourceOptions(i),
		SourceParams:  st.opts.sourceParams(i),
		Input:         st.input,
		ContextOf:     st.e.contextOf,
	}
}

// gatherSource runs in a goroutine of its own: what it gathers goes to the
// session with do.
func (st *state) gatherSource(ctx context.Context, i, gen int, a GatherArgs) {
	spec := a.Options.Sources[i]
	src := st.e.b.sources[spec.Name]
	key := a.SourceOptions.MatcherKey
	err := func() (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		if in, ok := src.(SourceIniter); ok {
			if err := in.OnInit(ctx, st.raw, a); err != nil {
				return err
			}
		}
		return src.Gather(ctx, st.raw, a, func(items []Item) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(items) == 0 {
				return nil
			}
			out := make([]Item, len(items))
			first := st.e.newIDs(len(items))
			for j, it := range items {
				it.id = first + uint64(j)
				it.sourceIndex = i
				it.sourceName = spec.Name
				it.level = it.Level
				if it.Kind == "" {
					it.Kind = src.Kind()
				}
				it.matcherKey = it.Word
				if key == "display" && it.Display != "" {
					it.matcherKey = it.Display
				}
				out[j] = it
			}
			st.s.do(func(st *state) {
				if i < len(st.src) && st.src[i] != nil && st.src[i].gen == gen {
					g := st.src[i]
					if g.stale {
						g.items, g.stale = nil, false
					}
					g.items = append(g.items, out...)
					st.dirty = true
					st.autoExpand(out, 0)
					if st.holding[i] {
						st.release(i)
					} else {
						st.scheduleRedraw()
					}
				}
			})
			return nil
		})
	}()
	st.s.do(func(st *state) {
		if i >= len(st.src) || st.src[i] == nil || st.src[i].gen != gen {
			return
		}
		st.src[i].done = true
		if st.src[i].stale {
			// Nothing came for the new input.
			st.src[i].items, st.src[i].stale = nil, false
			st.dirty = true
		}
		if st.holding[i] {
			st.release(i)
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			st.report(fmt.Errorf("source %s: %w", spec.Name, err))
		}
		st.checkDone()
	})
}

// checkDone ends the gathering when every source is done: the last redraw,
// and those waiting for it (sync).
func (st *state) checkDone() {
	for _, g := range st.src {
		if g == nil || !g.done {
			return
		}
	}
	if st.ctx.Done && len(st.waiters) == 0 && st.timer == nil && !st.dirty {
		return
	}
	st.ctx.Done = true
	st.redrawNow()
	for _, w := range st.waiters {
		close(w)
	}
	st.waiters = nil
}

func (st *state) allDone() bool {
	for _, g := range st.src {
		if g == nil || !g.done {
			return false
		}
	}
	return true
}

// checkItems gathers again the sources whose items changed since they
// gathered them (or those of a tree expanded): the trees stay expanded.
func (st *state) checkItems(ctx context.Context) bool {
	updated := false
	for i, g := range st.src {
		if g == nil || !g.done || i >= len(st.opts.Sources) {
			continue
		}
		c, ok := st.e.b.sources[st.opts.Sources[i].Name].(SourceUpdateChecker)
		if !ok {
			continue
		}
		a := st.gatherArgs(i)
		if u, err := c.Updated(ctx, st.h, a, g.at); err == nil && u {
			updated = true
			break
		}
		for k, n := range st.nodes {
			if k.src != i || !n.done {
				continue
			}
			a := st.gatherArgs(i)
			a.SourceOptions.Path = k.path
			if u, err := c.Updated(ctx, st.h, a, n.at); err == nil && u {
				updated = true
				break
			}
		}
		if updated {
			break
		}
	}
	if updated {
		st.gather(allIndexes(len(st.opts.Sources)), true)
	}
	return updated
}
