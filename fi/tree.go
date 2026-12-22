package fi

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Shougo/goda.vim/sdk"
)

// treeKey is a tree item: its source and its TreePath.
type treeKey struct {
	src  int
	path string
}

// treeNode is the gathering of the children of a tree item.
type treeNode struct {
	// parent is the item expanded.
	parent Item
	// stale: items are those of the gathering before, shown until new
	// ones come.
	stale  bool
	at     time.Time
	gen    int
	cancel context.CancelFunc
	done   bool
	items  []Item
	// depth is how many levels under it are expanded with it (negative:
	// all), inTree: the cursor goes to its first child.
	depth  int
	inTree bool
}

func keyOf(it Item) treeKey { return treeKey{it.sourceIndex, it.TreePath} }

// isExpanded: the tree item shows its children (asked for, or IsExpanded).
func (st *state) isExpanded(it Item) bool {
	if !it.IsTree || it.TreePath == "" {
		return false
	}
	if e, ok := st.expanded[keyOf(it)]; ok {
		return e
	}
	return it.IsExpanded
}

// autoExpand gathers the children of the tree items that came and are
// expanded (asked for before a regather, IsExpanded, or depth levels under
// one expanded: negative for all, but the hidden ones).
func (st *state) autoExpand(items []Item, depth int) {
	for _, it := range items {
		if !it.IsTree || it.TreePath == "" {
			continue
		}
		k := keyOf(it)
		e, asked := st.expanded[k]
		switch {
		case asked && !e:
			continue
		case asked || it.IsExpanded:
		case depth != 0 && !strings.HasPrefix(filepath.Base(it.TreePath), "."):
			st.expanded[k] = true
		default:
			continue
		}
		if st.nodes[k] == nil {
			st.gatherChildren(it, deeper(depth), false)
		}
	}
}

// deeper is the depth of the trees one level down.
func deeper(depth int) int {
	switch {
	case depth > 0:
		return depth - 1
	case depth < 0:
		return -1
	}
	return 0
}

// expandItem expands a tree item: its children are gathered (again, if
// they were).
func (st *state) expandItem(it Item, opts ExpandOptions) {
	if !it.IsTree || it.TreePath == "" {
		return
	}
	k := keyOf(it)
	st.expanded[k] = true
	if st.grouped == nil {
		st.grouped = map[treeKey]bool{}
	}
	// Grouped or not, as this expand says, down the tree.
	for g := range st.grouped {
		if g.src == k.src && isUnder(g.path, k.path) {
			delete(st.grouped, g)
		}
	}
	st.grouped[k] = opts.Grouped
	st.dropNodes(func(x treeKey) bool { return x == k })
	st.gatherChildren(it, opts.MaxLevel, opts.InTree)
	st.dirty = true
}

// collapseItem collapses a tree item, or its parent when it is not
// expanded; the cursor goes to it. The trees under it stay expanded for
// the next time.
func (st *state) collapseItem(it Item) {
	if !st.isExpanded(it) {
		parent, ok := st.parentOf(it)
		if !ok {
			return
		}
		it = parent
	}
	k := keyOf(it)
	if it.groupedPath != "" {
		// Shown in the line of the trees above it: they are collapsed.
		k = it.groupedFrom
	}
	st.expanded[k] = false
	st.dropNodes(func(x treeKey) bool { return x == k || x.src == k.src && isUnder(x.path, k.path) })
	st.cursor = it.id
	st.dirty = true
	st.redrawNow()
}

// parentOf is the tree item shown whose child it is.
func (st *state) parentOf(it Item) (Item, bool) {
	if it.TreePath == "" || it.level == 0 {
		return Item{}, false
	}
	dir := parentPath(it.TreePath)
	for _, p := range st.items {
		if p.sourceIndex == it.sourceIndex && p.IsTree && p.expanded &&
			trimDir(p.TreePath) == dir {
			return p, true
		}
	}
	return Item{}, false
}

// parentPath is the directory of path, with its separators ("/" or "\"),
// as TreePath has them (filepath.Dir would make them those of the system).
// It is as trimDir makes it: "a" for "a//b", "/" for "/a".
func parentPath(path string) string {
	path = strings.TrimRight(path, `/\`)
	i := strings.LastIndexAny(path, `/\`)
	if i < 0 {
		return ""
	}
	return trimDir(path[:i+1])
}

// trimDir is the directory path without the separators at its end, but
// for a root: "/" for "/" and "//", "C:" for "C:\".
func trimDir(path string) string {
	if t := strings.TrimRight(path, `/\`); t != "" || path == "" {
		return t
	}
	return path[:1]
}

// isUnder: path is in the directory dir, or deeper, with any separators
// at their ends ("a//" is not under "a"). Every path but "" and the roots
// is under "", the parent of a name alone (parentPath("a/") is "").
func isUnder(path, dir string) bool {
	path = strings.TrimRight(path, `/\`)
	if dir == "" {
		return path != ""
	}
	dir = strings.TrimRight(dir, `/\`)
	return len(path) > len(dir)+1 && strings.HasPrefix(path, dir) && strings.ContainsRune(`/\`, rune(path[len(dir)]))
}

// dropNodes stops and forgets the gatherings of children of these items.
func (st *state) dropNodes(match func(treeKey) bool) {
	for k, n := range st.nodes {
		if match(k) {
			if n.cancel != nil {
				n.cancel()
			}
			delete(st.nodes, k)
		}
	}
}

// gatherChildren gathers the children of the tree item parent in a
// goroutine: its source with the path TreePath.
func (st *state) gatherChildren(parent Item, depth int, inTree bool) {
	if st.nodes == nil {
		st.nodes = map[treeKey]*treeNode{}
	}
	k := keyOf(parent)
	st.gatherGen++
	ctx, cancel := context.WithCancel(st.s.base)
	n := &treeNode{parent: parent, gen: st.gatherGen, cancel: cancel, depth: depth, inTree: inTree, at: time.Now()}
	st.nodes[k] = n
	i := parent.sourceIndex
	if i >= len(st.opts.Sources) {
		return
	}
	a := st.gatherArgs(i)
	a.SourceOptions.Path = parent.TreePath
	p := parent
	a.Parent = &p
	name := st.opts.Sources[i].Name
	src := st.e.b.sources[name]
	raw := st.raw
	// Of this gathering: not once another took its place.
	current := func(st *state) *treeNode {
		if now := st.nodes[k]; now != nil && now.gen == n.gen {
			return now
		}
		return nil
	}
	children := st.childItems(parent, src, a.SourceOptions.MatcherKey)
	go func() {
		err := gatherGuarded(ctx, src, raw, a, func(items []Item) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(items) == 0 {
				return nil
			}
			out := children(items)
			st.s.do(func(st *state) {
				if n := current(st); n != nil {
					n.add(out)
					st.dirty = true
					st.scheduleRedraw()
				}
			})
			return nil
		})
		st.s.do(func(st *state) {
			if n := current(st); n != nil {
				st.childrenGathered(n, name, err)
			}
		})
	}()
}

// gatherGuarded is src.Gather, a panic of it being an error.
func gatherGuarded(ctx context.Context, src Source, h sdk.Host, a GatherArgs, emit func([]Item) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return src.Gather(ctx, h, a, emit)
}

// add adds items to those of n, or in the place of the stale ones.
func (n *treeNode) add(items []Item) {
	if n.stale {
		n.items, n.stale = nil, false
	}
	n.items = append(n.items, items...)
}

// childItems returns the function that makes the children of parent of
// what src gave (in the goroutine of the gathering: it does not use st).
func (st *state) childItems(parent Item, src Source, matcherKey string) func([]Item) []Item {
	e, i, level := st.e, parent.sourceIndex, parent.level+1
	name := st.opts.Sources[i].Name
	return func(items []Item) []Item {
		out := make([]Item, len(items))
		first := e.newIDs(len(items))
		for j, it := range items {
			it.id = first + uint64(j)
			it.sourceIndex = i
			it.sourceName = name
			it.level = level
			if it.Kind == "" {
				it.Kind = src.Kind()
			}
			it.matcherKey = it.Word
			if matcherKey == "display" && it.Display != "" {
				it.matcherKey = it.Display
			}
			out[j] = it
		}
		return out
	}
}

// childrenGathered: the gathering of the children of n from the source name
// ended, with err.
func (st *state) childrenGathered(n *treeNode, name string, err error) {
	n.done = true
	if n.stale {
		n.items, n.stale = nil, false
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		st.report(fmt.Errorf("source %s: %w", name, err))
	}
	st.autoExpand(n.items, n.depth)
	if st.grouped[keyOf(n.parent)] && len(n.items) == 1 && n.items[0].IsTree && n.items[0].TreePath != "" {
		// Its only item: shown in its line, expanded too.
		ck := keyOf(n.items[0])
		if e, asked := st.expanded[ck]; !asked || e {
			st.expanded[ck] = true
			st.grouped[ck] = true
			if st.nodes[ck] == nil {
				st.gatherChildren(n.items[0], deeper(n.depth), false)
			}
		}
	}
	if n.inTree && len(n.items) > 0 {
		// The first child shown (sorted, filtered).
		st.filter(st.s.base)
		for j, it := range st.items {
			if it.id == n.parent.id && j+1 < len(st.items) && st.items[j+1].level > it.level {
				st.cursor = st.items[j+1].id
			}
		}
	}
	st.dirty = true
	st.redrawNow()
}

// regatherNode gathers the items of a tree again, those it has shown until
// new ones come.
func (st *state) regatherNode(old *treeNode) {
	items := old.items
	if old.cancel != nil {
		old.cancel()
	}
	st.gatherChildren(old.parent, old.depth, false)
	if n := st.nodes[keyOf(old.parent)]; n != nil {
		n.items, n.stale = items, true
	}
}
