package fi

import (
	"context"
)

// sessionAPI is the Session of UI actions: they run in the goroutine of the
// session, so it works on the state directly.
type sessionAPI struct {
	st  *state
	ctx context.Context
}

func (a sessionAPI) ItemAction(ctx context.Context, name string, items []Item, params Params) error {
	return a.st.itemAction(ctx, name, items, params)
}

func (a sessionAPI) ItemActionNames(items []Item) []string { return a.st.itemActionNames(items) }

func (a sessionAPI) SetInput(input string) {
	a.st.setInput(input)
	a.st.scheduleRedraw()
}

func (a sessionAPI) Refresh() { a.st.refresh() }

func (a sessionAPI) Quit(ctx context.Context) error { return a.st.quit(ctx) }

func (a sessionAPI) Preview(ctx context.Context, item Item, params Params, pc PreviewContext) (*Previewer, error) {
	k, ok := a.st.e.b.kinds[item.Kind].(KindPreviewer)
	if !ok {
		return nil, nil
	}
	if !boolOr(a.st.opts.sourceOptions(item.sourceIndex).Preview, true) {
		return nil, nil
	}
	return k.Preview(ctx, a.st.h, PreviewArgs{
		Options:        &a.st.opts,
		ActionParams:   params,
		PreviewContext: pc,
		Item:           item,
	})
}

func (a sessionAPI) ItemAt(version int64, row int) (Item, bool) { return a.st.itemAt(version, row) }

func (a sessionAPI) Item(id uint64) (Item, bool) {
	items := a.st.itemsByID([]uint64{id})
	if len(items) == 0 {
		return Item{}, false
	}
	return items[0], true
}

func (a sessionAPI) Selected() []Item { return a.st.selectedItems() }

func (a sessionAPI) ToggleSelect(id uint64) {
	if a.st.selected[id] {
		delete(a.st.selected, id)
	} else {
		a.st.selected[id] = true
	}
}

func (a sessionAPI) ToggleSelectAll() {
	all := len(a.st.items) > 0
	for _, it := range a.st.items {
		if !a.st.selected[it.id] {
			all = false
			break
		}
	}
	a.st.selected = map[uint64]bool{}
	if !all {
		for _, it := range a.st.items {
			a.st.selected[it.id] = true
		}
	}
}

func (a sessionAPI) ClearSelect() { a.st.selected = map[uint64]bool{} }

func (a sessionAPI) ExpandItem(item Item, opts ExpandOptions) { a.st.expandItem(item, opts) }

func (a sessionAPI) CollapseItem(item Item) { a.st.collapseItem(item) }

func (a sessionAPI) UpdateOptions(p Params) error { return a.st.updateOptions(p) }

func (a sessionAPI) CheckItems(ctx context.Context) bool { return a.st.checkItems(ctx) }
