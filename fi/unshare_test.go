package fi

import (
	"reflect"
	"testing"
)

type sharedParams struct {
	Args []string          `json:"args"`
	Max  *int              `json:"max"`
	Envs map[string]string `json:"envs"`
	Sub  struct {
		Names []string `json:"names"`
	} `json:"sub"`
	Untagged []string
}

func newSharedParams() sharedParams {
	p := sharedParams{Args: []string{"a", "b"}, Max: new(1), Envs: map[string]string{"A": "1"}, Untagged: []string{"u"}}
	p.Sub.Names = []string{"n"}
	return p
}

// Decode over a copy of the params of a source leaves those as they are.
func TestDecodeUnshared(t *testing.T) {
	base := newSharedParams()
	p := base
	if err := Decode(Params{"args": []string{"x"}, "max": 2, "envs": map[string]any{"B": "2"},
		"sub": map[string]any{"names": []string{"y"}}, "Untagged": []string{"v"}}, &p); err != nil {
		t.Fatal(err)
	}
	if want := newSharedParams(); !reflect.DeepEqual(base, want) {
		t.Errorf("the base became %+v (max %d)", base, *base.Max)
	}
	if !reflect.DeepEqual(p.Args, []string{"x"}) || *p.Max != 2 || len(p.Envs) != 2 || p.Sub.Names[0] != "y" || p.Untagged[0] != "v" {
		t.Errorf("%+v", p)
	}
}
