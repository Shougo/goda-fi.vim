package fi

import (
	"slices"
	"testing"
	"time"
)

// The source "select" lists its texts; "choose" gives the call and the
// index (from 1, of all the texts, not of those shown) to Vim, and the UI
// stays (Vim quits it): the options of goda_fi#select().
func TestSelect(t *testing.T) {
	f := newFixture(t)
	f.call(t, "start", map[string]any{
		"name": "select",
		"sources": []any{map[string]any{"name": "select", "params": map[string]any{
			"id": 7, "items": []any{"apple", "banana", "cherry"},
		}}},
		"sourceOptions": map[string]any{"select": map[string]any{"defaultAction": "choose"}},
		"actionOptions": map[string]any{"choose": map[string]any{"quit": false}},
	}, map[string]any{})
	waitView(t, f.ui, done)

	f.call(t, "redraw", "select", map[string]any{"input": "e"})
	v := waitView(t, f.ui, func(v *View) bool { return v.Context.Input == "e" })
	if words(v.Items) != "apple cherry" {
		t.Fatalf("filtered: %q", words(v.Items))
	}
	f.call(t, "uiAction", "select", "itemAction", map[string]any{}, map[string]any{"version": v.Version, "cursor": 2})
	want := "goda_fi#select#_choose[7 3]"
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(f.h.log(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("calls %q, want %q", f.h.log(), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-f.ui.quits:
		t.Error("quit by the action")
	default:
	}
}
