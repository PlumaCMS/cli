package docs

import (
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/text"
)

func TestPlainKeepsBareLinks(t *testing.T) {
	src := []byte("Open <http://localhost:8000/> now.")
	if got := plain(goldmark.DefaultParser().Parse(text.NewReader(src)), src); got != "Open http://localhost:8000/ now." {
		t.Errorf("got %q", got)
	}
}
