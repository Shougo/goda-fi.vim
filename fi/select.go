package fi

import (
	"context"

	"github.com/Shougo/goda.vim/sdk"
)

// The source and the kind "select", of every configuration: the items of
// goda_fi#select() (vim.ui.select() of Neovim), to choose one.

// selectSource gathers the items in its params: {id, items: [text]}.
type selectSource struct{}

type selectParams struct {
	// ID of the call of goda_fi#select(); Items, the texts to choose from.
	ID    int64    `json:"id"`
	Items []string `json:"items"`
}

// SelectTarget is the action of an item of the kind "select": the call of
// goda_fi#select() and the index of the item (from 1).
type SelectTarget struct {
	ID    int64 `json:"id"`
	Index int   `json:"index"`
}

func (selectSource) Name() string { return "select" }
func (selectSource) Kind() string { return "select" }

func (selectSource) Gather(_ context.Context, _ sdk.Host, a GatherArgs, emit func([]Item) error) error {
	var p selectParams
	if err := Decode(a.SourceParams, &p); err != nil {
		return err
	}
	items := make([]Item, len(p.Items))
	for i, w := range p.Items {
		items[i] = Item{Word: w, Action: SelectTarget{ID: p.ID, Index: i + 1}}
	}
	return emit(items)
}

// selectKind gives the item chosen to goda_fi#select(): "choose", its
// default.
type selectKind struct{}

func (selectKind) Name() string { return "select" }

func (selectKind) Actions() map[string]Action {
	return map[string]Action{
		"choose": {
			Description: "Give the item to the function that asked to choose one.",
			Run: func(ctx context.Context, h sdk.Host, a ActionArgs) (ActionResult, error) {
				if len(a.Items) == 0 {
					return ActionResult{}, nil
				}
				var t SelectTarget
				if err := sdk.Decode(a.Items[0].Action, &t); err != nil {
					return ActionResult{}, err
				}
				// The session quits, then the callback runs.
				_, err := h.Call(ctx, "goda_fi#select#_choose", t.ID, t.Index)
				return ActionResult{}, err
			},
		},
	}
}
