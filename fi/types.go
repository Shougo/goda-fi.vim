// Package fi is the fuzzy finder engine of goda-fi.vim, the successor of
// ddu.vim.
//
// Its extensions are plain Go values that the user's configuration links into
// one binary (see Builder), as in ddu.vim:
//
//   - Source: gathers items, as they come (a stream).
//   - Filter: a matcher, sorter or converter, by the list it is put in
//     (SourceOptions.Matchers, Sorters, Converters).
//   - Kind: the actions on items (open a file, ...), and their previews.
//   - UI: shows the items and takes the user's actions (ui/ff).
//
// Items are gathered, filtered and shown by one session per name (the "name"
// option): everything that changes it (items arriving, the input, actions)
// goes through one goroutine, in order, and every redraw of a UI carries a
// version number, so that nothing is drawn from an older state.
package fi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
)

// PluginName is the name the Vim side addresses: goda#request('fi', ...).
const PluginName = "fi"

// Item is one candidate. The JSON names are those of ddu.vim, which is what
// the Vim side sees (goda_fi#ui#get_item()).
type Item struct {
	// Word is what is matched and shown, unless Display is set.
	Word    string `json:"word"`
	Display string `json:"display,omitempty"`
	// Action is the data of the kind: what its actions work on (a path,
	// a buffer number, ...). It reaches the kind as the source made it.
	Action any `json:"action,omitempty"`
	// Kind of the item; the source's Kind() when empty.
	Kind       string      `json:"kind,omitempty"`
	Highlights []Highlight `json:"highlights,omitempty"`
	// Info are lines shown under the item.
	Info   []Info  `json:"info,omitempty"`
	Status *Status `json:"status,omitempty"`
	// Data belongs to the source; it stays in the plugin process.
	Data any `json:"-"`

	// A tree, as ddu.vim's: IsTree items (directories) can be expanded,
	// which gathers their source again with SourceOptions.Path TreePath
	// (GatherArgs.Parent is the item); the children go under them, one
	// level deeper. IsExpanded: expanded from the start. Level: the
	// level of an item of the top (0).
	TreePath   string `json:"treePath,omitempty"`
	IsTree     bool   `json:"isTree,omitempty"`
	IsExpanded bool   `json:"isExpanded,omitempty"`
	Level      int    `json:"level,omitempty"`

	// Set by the engine.
	id          uint64
	sourceIndex int
	sourceName  string
	matcherKey  string
	level       int
	expanded    bool
	// groupedPath: the trees this one is shown in (isGrouped, "a/b/"),
	// groupedFrom the first of them.
	groupedPath string
	groupedFrom treeKey
}

// Highlight highlights Width bytes from the byte column Col (1-based, as in
// ddu.vim) of the text of an item (Display, or Word).
type Highlight struct {
	Name    string `json:"name"`
	HlGroup string `json:"hl_group"`
	Col     int    `json:"col"`
	Width   int    `json:"width"`
}

// Info is a line shown under an item.
type Info struct {
	Text    string `json:"text"`
	HlGroup string `json:"hl_group,omitempty"`
}

// Status of the item: of a file, its size and time.
type Status struct {
	Size int64 `json:"size,omitempty"`
	Time int64 `json:"time,omitempty"`
}

// Text is what the UI shows: Display, or Word.
func (i *Item) Text() string {
	if i.Display != "" {
		return i.Display
	}
	return i.Word
}

// SourceName is the name of the source that gathered the item.
func (i *Item) SourceName() string { return i.sourceName }

// SourceIndex is the index in Options.Sources of the source that gathered
// the item.
func (i *Item) SourceIndex() int { return i.sourceIndex }

// MatcherKey is what matchers compare: the attribute of the item named by
// SourceOptions.MatcherKey (default Word).
func (i *Item) MatcherKey() string {
	if i.matcherKey == "" {
		return i.Word
	}
	return i.matcherKey
}

// ID identifies the item in its session (a regather makes new ones).
func (i *Item) ID() uint64 { return i.id }

// TreeLevel is the level of the item in the tree as shown: 0 at the top,
// one more under an item expanded.
func (i *Item) TreeLevel() int { return i.level }

// Expanded reports whether the item (a tree) shows its children.
func (i *Item) Expanded() bool { return i.expanded }

// GroupedPath is what goes before the name of a tree shown in the line of
// the trees it is the only item of (expandItem isGrouped): "a/b/" for
// "a/b/c/"; "" for the others.
func (i *Item) GroupedPath() string { return i.groupedPath }

// Context is where a session runs, as ddu.vim's context.
type Context struct {
	// Name of the session (Options.Name).
	Name string `json:"name"`
	// Where it was started from: the buffer, the window, the directory.
	BufName string `json:"bufName"`
	BufNr   int    `json:"bufNr"`
	WinID   int    `json:"winId"`
	Cwd     string `json:"cwd"`
	// Mode of Vim when it was started ("n", "i", "c", ...).
	Mode string `json:"mode"`
	// Input is the text filtering the items.
	Input string `json:"input"`
	// Done: every source has gathered all its items.
	Done bool `json:"done"`
	// MaxItems is how many items were gathered.
	MaxItems int `json:"maxItems"`
	// Path is the path of the sources (SourceOptions.Path), when they have
	// one.
	Path string `json:"path"`
	// PathHistories are the paths actions left (narrow), the last last.
	PathHistories []string `json:"pathHistories"`
}

// ActionFlags say what follows an action.
type ActionFlags int

const (
	// None: the UI is closed (unless the action option quit is false or
	// the UI option persist is set).
	None ActionFlags = 0
	// RefreshItems: the items are gathered again.
	RefreshItems ActionFlags = 1 << 0
	// Redraw: the UI is drawn again.
	Redraw ActionFlags = 1 << 1
	// Persist: the UI stays open.
	Persist ActionFlags = 1 << 2
	// RestoreCursor: the cursor goes back to the window it was in.
	RestoreCursor ActionFlags = 1 << 3
)

// ActionResult is what an action returns.
type ActionResult struct {
	Flags ActionFlags
	// SearchPath: the UI puts the cursor on the item of this path.
	SearchPath string
	// Path: the path of the source of the items (SourceOptions.Path) is
	// this one from now on, and the input is cleared (as the action
	// narrow of ddu-kind-file does); with RefreshItems, its items are
	// gathered there.
	Path string
}

// StrWidth is the width of s in the cells of the screen: 2 for the wide
// characters of East Asia, 1 for the others (as ddu-column-filename's).
func StrWidth(s string) int {
	w := 0
	for _, r := range s {
		w++
		if isWide(r) {
			w++
		}
	}
	return w
}

func isWide(r rune) bool {
	for _, x := range wideRanges {
		if x[0] <= r && r <= x[1] {
			return true
		}
	}
	return false
}

var wideRanges = [][2]rune{
	{0x1100, 0x115f}, {0x2329, 0x232a}, {0x2e80, 0x303e}, {0x3040, 0x3247},
	{0x3250, 0x4dbf}, {0x4e00, 0xa4c6}, {0xa960, 0xa97c}, {0xac00, 0xd7a3},
	{0xf900, 0xfaff}, {0xfe10, 0xfe19}, {0xfe30, 0xfe6b}, {0xff01, 0xff60},
	{0xffe0, 0xffe6}, {0x1f300, 0x1f64f}, {0x1f900, 0x1f9ff}, {0x20000, 0x3fffd},
}

// Previewer is what a kind shows of an item in a preview window, as in
// ddu.vim: Kind is "buffer" (a file or a buffer), "nofile" (Contents) or
// "terminal" (Cmds run in a terminal).
type Previewer struct {
	Kind string `json:"kind"`
	// buffer
	Path        string `json:"path,omitempty"`
	Expr        any    `json:"expr,omitempty"`
	UseExisting bool   `json:"useExisting,omitempty"`
	// nofile
	Contents []string `json:"contents,omitempty"`
	// terminal
	Cmds []string `json:"cmds,omitempty"`
	Cwd  string   `json:"cwd,omitempty"`
	// buffer and nofile
	LineNr   int    `json:"lineNr,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	Syntax   string `json:"syntax,omitempty"`
	Filetype string `json:"filetype,omitempty"`
}

// PreviewContext is where the preview goes.
type PreviewContext struct {
	Row        int    `json:"row"`
	Col        int    `json:"col"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	IsFloating bool   `json:"isFloating"`
	Split      string `json:"split"`
}

// Params are the parameters of an extension, by name, as the configuration
// gives them. An extension decodes them into its own struct with Decode.
type Params map[string]any

// Decode decodes v (Params, or any value of generic JSON shape) into dst, a
// pointer to a struct holding the defaults: the keys of v replace the fields
// of the same JSON name. Unknown keys are an error. What the fields of dst
// point to (the slices, say) may be shared with other params: it is copied,
// not changed.
func Decode(v any, dst any) error {
	if v == nil {
		return nil
	}
	if p, ok := v.(Params); ok && len(p) == 0 {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if d := reflect.ValueOf(dst); d.Kind() == reflect.Pointer && !d.IsNil() {
		unshare(d.Elem())
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid params: %w", err)
	}
	return nil
}
