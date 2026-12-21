package torrent

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSmartPeerRoute(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	path := filepath.Join(t.TempDir(), "config.json")
	save := func(on bool) {
		if err := os.WriteFile(path, []byte(fmt.Sprintf(`{"bt_smart":%t,"bt_ports":"%d"}`, on, port)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save(false)
	d := newSmart(path)
	defer d.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	const peer = "192.0.2.11:5070"
	if _, err := d.Dial(ctx, peer); err == nil {
		t.Fatal("disabled dial")
	}
	save(true)
	d.reload(path)
	if _, err := d.Dial(ctx, "127.0.0.1:80"); err == nil {
		t.Fatal("loopback forwarded")
	}
	go func() {
		c, e := ln.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		var req [10]byte
		if _, e = io.ReadFull(c, req[:3]); e != nil || req[0] != 5 {
			return
		}
		c.Write([]byte{5, 0})
		if _, e = io.ReadFull(c, req[:]); e != nil || req[1] != 1 || req[7] != 11 {
			return
		}
		c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 1, 42})
		io.Copy(io.Discard, c)
	}()
	c, e := d.Dial(ctx, peer)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	var b [1]byte
	if c.RemoteAddr().String() != peer {
		t.Fatal("remote address lost")
	}
	if _, e := io.ReadFull(c, b[:]); e != nil || b[0] != 42 {
		t.Fatal("proxy transfer", e)
	}
	save(false)
	d.reload(path)
	if _, e = c.Read(b[:]); e == nil || d.pick() != nil {
		t.Fatal("disabled connection remained")
	}
}
func TestRouteRotation(t *testing.T) {
	d := newSmart("")
	defer d.stop()
	d.update([]string{"1080", "33210"})
	d.routes[1].received.Add(800000)
	d.update([]string{"1080", "33210"})
	counts := map[string]int{}
	for i := 0; i < 16; i++ {
		counts[d.pick().port]++
	}
	if counts["1080"] == 0 || counts["33210"] <= counts["1080"] {
		t.Fatal(counts)
	}
}
