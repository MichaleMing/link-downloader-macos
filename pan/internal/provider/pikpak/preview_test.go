package pikpak

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// The child listing can appear before its root and alongside a breadcrumb.
const landing = `<script id="__NUXT_DATA__">[{},{"share_status":2,"files":3,"next_page_token":0},"OK",[4],{"id":5,"parent_id":6,"name":7,"kind":8},"sub","root","Subfolder","drive#folder",{"share_status":2,"files":10},[11],{"id":6,"name":12},"Root",{"share_status":2,"file_num":14,"files":15,"title":12},1,[16],{"id":6,"name":12,"kind":8}]</script>`
const nested = `<script id="__NUXT_DATA__">[{},{"share_status":2,"files":3,"next_page_token":0},"OK",[4,4],{"id":5,"parent_id":6,"name":7,"kind":8,"size":9},"file","sub","note.txt","drive#file","24"]</script>`

func TestPublicTree(t *testing.T) {
	ctx := context.Background()
	n := 0
	child := strings.Replace(nested, `"sub"`, `"other"`, 1)
	p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		n++
		switch r.URL.Path {
		case "/s/share":
			return reply(landing)
		case "/s/share/sub":
			return reply(child)
		}
		t.Error("unexpected folder request")
		return reply("")
	})})
	s, err := p.preview(ctx, "share", "")
	if err != nil {
		t.Fatal(err)
	}
	roots, err := s.List(ctx, "")
	if err != nil || len(roots) != 1 {
		t.Fatal(roots, err)
	}
	kids, err := s.List(ctx, roots[0].ID)
	if err != nil || len(kids) != 1 || kids[0].Path != "Root/Subfolder" || n != 1 {
		t.Fatal(kids, err, n)
	}
	if _, err = s.List(ctx, "unknown"); err == nil || n != 1 {
		t.Fatal("unknown child fetched")
	}
	if _, err = s.List(ctx, "sub"); err == nil {
		t.Fatal("used another folder's contents")
	}
	child = nested
	for i := 0; i < 2; i++ {
		rows, err := s.List(ctx, "sub")
		if err != nil || len(rows) != 1 || rows[0].Path != "Root/Subfolder/note.txt" || rows[0].Size != 24 || n != 3 {
			t.Fatal(rows, err, n)
		}
		if _, err = s.TaskSource(rows[0]); err == nil {
			t.Fatal("preview download enabled")
		}
	}
}

func TestEmptyPublicFolder(t *testing.T) {
	p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		return reply(strings.Replace(nested, "[4,4]", "[]", 1))
	})})
	s, err := p.preview(context.Background(), "share", "sub")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := s.List(context.Background(), "")
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
