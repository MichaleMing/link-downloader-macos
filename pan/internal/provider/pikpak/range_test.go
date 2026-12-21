package pikpak

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pandl/internal/engine"
)

func TestPublicOriginal(t *testing.T) {
	data := strings.Repeat("01234567", 256*1024)
	for _, mode := range []string{"partial", "whole", "ranges", "alternate"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
				if r.URL.Path == "/drive/v1/share/file_info" {
					return reply(`{"file_info":{"id":"f","size":2097152,"web_content_link":"https://cdn.example.org/file","medias":[{"is_origin":false,"link":{"url":"https://cdn.example.org/transcode"}},{"is_origin":true,"link":{"url":"https://cdn.example.org/original"}}]}}`)
				}
				if r.URL.Path == "/transcode" {
					t.Error("transcode requested")
				}
				if mode == "ranges" || mode == "alternate" && r.URL.Path == "/original" {
					w := httptest.NewRecorder()
					http.ServeContent(w, r, "d.mp4", time.Time{}, strings.NewReader(data))
					return w.Result()
				}
				if r.Header.Get("Range") != "" {
					res := reply("")
					res.StatusCode = 416
					res.Header.Set("Content-Range", "bytes */2097152")
					return res
				}
				if mode == "whole" {
					res := reply(data)
					res.ContentLength = int64(len(data))
					return res
				}
				res := reply("x")
				res.StatusCode = 206
				res.ContentLength = 1
				res.Header.Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", len(data)))
				return res
			})})
			p.token = "guest"
			source := func(ctx context.Context, refresh bool) (*engine.Source, error) {
				return p.Resolve(ctx, []byte(`{"Share":"test","File":"f","Size":2097152}`), refresh)
			}
			path := filepath.Join(t.TempDir(), "video.pandl")
			if err := os.WriteFile(path, []byte("progress"), 0600); err != nil {
				t.Fatal(err)
			}
			err := engine.New(engine.Options{Client: p.client, Path: path, Conns: 2}, source, engine.State{}).Run(ctx)
			got, _ := os.ReadFile(path)
			if mode == "partial" {
				if !errors.Is(err, limited) || !engine.IsPermanent(err) || string(got) != "progress" {
					t.Fatal("failed to preserve partial", err)
				}
			} else if err != nil || string(got) != data {
				t.Fatal("not the full original", err)
			}
		})
	}
}

func TestRefuseWrongTotal(t *testing.T) {
	p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
		res := reply("x")
		res.StatusCode = 206
		res.ContentLength = 1
		res.Header.Set("Content-Range", "bytes 0-0/10")
		return res
	})})
	s, err := p.source(context.Background(), "https://cdn.example.org/file", 20)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := s.Open(context.Background(), 0, 1)
	if err == nil {
		io.Copy(io.Discard, stream)
		stream.Close()
		t.Fatal("size mismatch accepted")
	}
}
