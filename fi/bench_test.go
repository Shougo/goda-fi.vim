package fi

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Shougo/goda.vim/sdk"
)

// limitedSubstring is a matcher as goda-fi-ext's matchersubstring: at most
// limit items, the slice made once.
type limitedSubstring struct{ limit int }

func (limitedSubstring) Name() string { return "limited" }
func (m limitedSubstring) Filter(_ context.Context, _ sdk.Host, a FilterArgs) ([]Item, error) {
	if a.Input == "" {
		return a.Items, nil
	}
	out := make([]Item, 0, min(len(a.Items), m.limit))
	for _, it := range a.Items {
		if strings.Contains(it.MatcherKey(), a.Input) {
			out = append(out, it)
			if len(out) >= m.limit {
				break
			}
		}
	}
	return out, nil
}

// BenchmarkRedrawInput is what a key typed in the filter does: the input
// changed, the n items gathered already matched again, and the view
// drawn. "limited" matches as goda-fi-ext's matchersubstring (1000 items
// at most); "none" has no matcher: the work of the engine alone, for the
// items up to maxItems (10000).
func BenchmarkRedrawInput(b *testing.B) {
	for _, matcher := range []string{"limited", "none"} {
		for _, n := range []int{1000, 10000, 100000} {
			b.Run(fmt.Sprintf("%s/%d", matcher, n), func(b *testing.B) {
				benchRedrawInput(b, n, matcher)
			})
		}
	}
}

func benchRedrawInput(b *testing.B, n int, matcher string) {
	batch := make([]string, n)
	for i := range batch {
		batch[i] = fmt.Sprintf("src/pkg%d/sub%d/file_%d.go", i%97, i%13, i)
	}
	ui := newTestUI()
	bld := New().AddUI(ui).AddKind(&wordKind{}).AddFilter(limitedSubstring{1000}).
		AddSource(&listSource{name: "list", batches: [][]string{batch}})
	var matchers []string
	if matcher != "none" {
		matchers = []string{matcher}
	}
	bld.PatchGlobal(Options{
		UI:            "test",
		SourceOptions: map[string]SourceOptions{"_": {Matchers: matchers}},
		KindOptions:   map[string]KindOptions{"word": {DefaultAction: "echo"}},
	})
	p, err := bld.Plugin()
	if err != nil {
		b.Fatal(err)
	}
	f := &fixture{e: p.(*engine), h: &fakeHost{}, ui: ui}
	b.Cleanup(func() {
		f.e.mu.Lock()
		defer f.e.mu.Unlock()
		for _, s := range f.e.sessions {
			s.close()
		}
	})
	f.call(b, "start", map[string]any{"name": "b", "sources": []any{"list"}}, map[string]any{})
	waitView(b, ui, done)
	// Inputs one after another, as typed and erased.
	inputs := []string{"f", "fi", "fil", "file", "file_", "file_9", "file_", "file", "fil", "fi"}
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		in := inputs[i%len(inputs)]
		i++
		f.call(b, "redraw", "b", map[string]any{"input": in})
		waitView(b, ui, func(v *View) bool { return v.Context.Input == in && v.Context.Done })
	}
}
