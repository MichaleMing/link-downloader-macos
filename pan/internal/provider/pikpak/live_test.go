package pikpak

import (
	"context"
	"net/http"
	"os"
	"pandl/internal/share"
	"testing"
)

// Opt in with a public test share ID. This never downloads media.
func TestLive(t *testing.T) {
	id := os.Getenv("PIK_TEST_ID")
	if id == "" {
		t.Skip("PIK_TEST_ID not set")
	}
	ctx := context.Background()
	p := New(http.DefaultClient)
	s, err := p.Open(ctx, share.Link{ID: id}, "")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := s.List(ctx, "")
	if err != nil || len(entries) == 0 {
		t.Fatal("empty root", err)
	}
	t.Log("root", len(entries), "note", s.DownloadNote())
	if entries[0].IsDir {
		entries, err = s.List(ctx, entries[0].ID)
		if err != nil || len(entries) == 0 {
			t.Fatal("empty directory", err)
		}
		t.Log("children", len(entries))
	}
	if s.DownloadNote() != "" {
		if _, err = s.TaskSource(entries[0]); err == nil {
			t.Fatal("preview allowed a download")
		}
		return
	}
	if !entries[0].IsDir {
		raw, err := s.TaskSource(entries[0])
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Resolve(ctx, raw, false)
		if err != nil {
			t.Fatal(err)
		}
		t.Log("original URL available")
	}
}
