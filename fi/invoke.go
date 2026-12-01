package fi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
)

func (st *state) itemAt(version int64, row int) (Item, bool) {
	items, ok := st.views[version]
	if !ok {
		items = st.views[st.version]
	}
	if row < 1 || row > len(items) {
		return Item{}, false
	}
	return items[row-1], true
}

// itemsByID are the items of these IDs, in that order.
func (st *state) itemsByID(list []uint64) []Item {
	if len(list) == 0 {
		return nil
	}
	want := map[uint64]int{}
	for i, id := range list {
		want[id] = i
	}
	out := make([]Item, len(list))
	found := make([]bool, len(list))
	for _, g := range st.src {
		if g == nil {
			continue
		}
		for _, it := range g.items {
			if i, ok := want[it.id]; ok {
				out[i], found[i] = it, true
			}
		}
	}
	for _, n := range st.nodes {
		for _, it := range n.items {
			if i, ok := want[it.id]; ok {
				out[i], found[i] = it, true
			}
		}
	}
	for _, it := range st.roots {
		if i, ok := want[it.id]; ok {
			out[i], found[i] = it, true
		}
	}
	// A converter may have changed them: those shown first.
	for _, it := range st.items {
		if i, ok := want[it.id]; ok {
			out[i], found[i] = it, true
		}
	}
	res := out[:0]
	for i, it := range out {
		if found[i] {
			res = append(res, it)
		}
	}
	return res
}

func (st *state) selectedItems() []Item {
	var out []Item
	for _, it := range st.items {
		if st.selected[it.id] {
			out = append(out, it)
		}
	}
	return out
}

// actions are the item actions of items, and what they are run with.
type actionSet struct {
	kind    string
	source  int
	actions map[string]Action
	// aliases from KindOptions.Actions
	aliases map[string]string
	def     string
}

func (st *state) actionsOf(items []Item) (*actionSet, error) {
	if len(items) == 0 {
		return nil, errors.New("no items")
	}
	kind, src := items[0].Kind, items[0].sourceIndex
	for _, it := range items[1:] {
		if it.Kind != kind {
			return nil, fmt.Errorf("items of different kinds: %s and %s", kind, it.Kind)
		}
		if it.sourceName != items[0].sourceName {
			return nil, fmt.Errorf("items of different sources: %s and %s", items[0].sourceName, it.sourceName)
		}
	}
	k := st.e.b.kinds[kind]
	if k == nil {
		return nil, fmt.Errorf("unknown kind %q", kind)
	}
	// As ddu.vim: those of the kind, then its custom ones, then those of
	// the source and its custom ones (of the configuration).
	set := &actionSet{kind: kind, source: src, actions: map[string]Action{}}
	maps.Copy(set.actions, k.Actions())
	maps.Copy(set.actions, st.e.b.customActions["kind"][kind])
	srcName := items[0].sourceName
	if s, ok := st.e.b.sources[srcName].(SourceActioner); ok {
		maps.Copy(set.actions, s.Actions())
	}
	maps.Copy(set.actions, st.e.b.customActions["source"][srcName])
	ko := st.opts.kindOptions(kind)
	set.aliases = maps.Clone(st.e.b.actionAliases)
	if set.aliases == nil {
		set.aliases = map[string]string{}
	}
	maps.Copy(set.aliases, ko.Actions)
	set.def = ko.DefaultAction
	if src < len(st.opts.Sources) {
		if d := st.opts.sourceOptions(src).DefaultAction; d != "" {
			set.def = d
		}
	}
	return set, nil
}

// names are the names of the actions, sorted, as the option actions allows.
func (a *actionSet) names(allowed []string) []string {
	var out []string
	for n := range a.actions {
		out = append(out, n)
	}
	for n, to := range a.aliases {
		if _, ok := a.actions[to]; ok {
			out = append(out, n)
		}
	}
	if allowed != nil {
		out = slices.DeleteFunc(out, func(n string) bool { return !slices.Contains(allowed, n) })
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (st *state) itemActionNames(items []Item) []string {
	set, err := st.actionsOf(items)
	if err != nil {
		return []string{}
	}
	return set.names(st.opts.Actions)
}

// itemAction runs the item action name on items, then what its result asks
// for.
func (st *state) itemAction(ctx context.Context, name string, items []Item, params Params) error {
	if len(items) == 0 {
		return nil
	}
	set, err := st.actionsOf(items)
	if err != nil {
		return err
	}
	if name == "" || name == "default" {
		name = set.def
		if d := st.opts.uiOptions().DefaultAction; d != "" {
			name = d
		}
		if name == "" {
			return fmt.Errorf("no default action for kind %q", set.kind)
		}
	}
	if st.opts.Actions != nil && !slices.Contains(st.opts.Actions, name) {
		return fmt.Errorf("action %q is not allowed", name)
	}
	actual := name
	if to, ok := set.aliases[name]; ok {
		actual = to
	}
	act, ok := set.actions[actual]
	if !ok {
		return fmt.Errorf("unknown action %q of kind %q", name, set.kind)
	}
	uo := st.opts.uiOptions()
	quit := boolOr(st.opts.actionOptions(name).Quit, true) && !boolOr(uo.Persist, false)
	if quit {
		if err := st.quit(ctx); err != nil {
			return err
		}
	}
	res, err := act.Run(ctx, st.h, ActionArgs{
		Context:       &st.ctx,
		Options:       &st.opts,
		SourceOptions: st.opts.sourceOptions(set.source),
		SourceParams:  st.opts.sourceParams(set.source),
		KindOptions:   st.opts.kindOptions(set.kind),
		KindParams:    st.opts.kindParams(set.kind),
		ActionParams:  st.opts.actionParams(name, params),
		Items:         items,
	})
	if err != nil {
		return fmt.Errorf("action %s: %w", name, err)
	}
	if res.SearchPath != "" {
		st.search = res.SearchPath
	}
	if res.Path != "" && set.source < len(st.opts.Sources) && st.withinLimit(set.source, res.Path) {
		if st.paths == nil {
			st.paths = map[int]string{}
		}
		st.paths[set.source] = res.Path
		if prev := sourcePath(&st.ctx, st.opts.sourceOptions(set.source)); prev != "" && prev != res.Path {
			st.ctx.PathHistories = append(slices.Clone(st.ctx.PathHistories), prev)
		}
		st.setSourcePath(set.source, res.Path)
		st.typed, st.input, st.ctx.Input = "", "", ""
		st.dirty = true
	}
	if quit && res.Flags&Persist != 0 {
		st.visible = true
		st.open = true
	}
	switch {
	case res.Flags&RefreshItems != 0 && res.Path == "":
		// The same places: what is shown stays until the new items come
		// (a file pasted, deleted...).
		st.gather(allIndexes(len(st.opts.Sources)), true)
	case res.Flags&RefreshItems != 0:
		st.gather(nil, false)
	case res.Flags&(Redraw|Persist) != 0 || !quit || res.SearchPath != "":
		st.dirty = true
		st.redrawNow()
	}
	return nil
}

// uiAction runs the UI action name.
func (st *state) uiAction(ctx context.Context, name string, params Params, pos actionPos) error {
	if st.ui == nil {
		return errors.New("no ui")
	}
	act := st.uiActionOf(name)
	if act == nil {
		return fmt.Errorf("unknown action %q of ui %s", name, st.ui.Name())
	}
	a := UIActionArgs{
		View:         st.currentView(),
		ActionParams: mergeParams(params),
		Cursor:       pos.Cursor,
		Version:      pos.Version,
		Session:      sessionAPI{st, ctx},
	}
	if pos.ID != 0 {
		if items := st.itemsByID([]uint64{pos.ID}); len(items) > 0 {
			a.Item = &items[0]
		}
	} else if it, ok := st.itemAt(pos.Version, pos.Cursor); ok && pos.Cursor > 0 {
		a.Item = &it
	}
	flags, err := act(ctx, st.h, a)
	if err != nil {
		return err
	}
	switch {
	case flags&RefreshItems != 0:
		st.gather(nil, false)
	case flags&Redraw != 0:
		st.dirty = true
		st.redrawNow()
	}
	return nil
}

// uiActionOf is the UI action name: of the configuration
// (Builder.AddUIAction), or of the UI, in this order (as ddu.vim).
func (st *state) uiActionOf(name string) UIAction {
	ui := st.ui.Name()
	if act := st.e.b.customUIActions[ui][name]; act != nil {
		return act
	}
	return st.ui.Actions()[name]
}
