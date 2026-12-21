package torrent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anacrolix/torrent/dialer"
)

// This is an extra dialer in anacrolix's peer race. Built-in TCP and
// uTP dialers still participate. No changes to system routing or trackers.
type smartDialer struct {
	mu     sync.Mutex
	routes []*route
	live   map[*smartConn]bool
	seq    int
	cancel context.CancelFunc
	done   chan struct{}
}
type route struct {
	port     string
	ctx      context.Context
	cancel   context.CancelFunc
	received atomic.Int64
	score    int64
}
type smartConn struct {
	net.Conn
	peer  *net.TCPAddr
	owner *smartDialer
	via   *route
	once  sync.Once
}

func (c *smartConn) RemoteAddr() net.Addr { return c.peer }
func (c *smartConn) Read(p []byte) (int, error) {
	n, e := c.Conn.Read(p)
	c.via.received.Add(int64(n))
	return n, e
}
func (c *smartConn) Close() error {
	var err error
	c.once.Do(func() {
		c.owner.mu.Lock()
		delete(c.owner.live, c)
		c.owner.mu.Unlock()
		err = c.Conn.Close()
	})
	return err
}
func newSmart(path string) *smartDialer {
	ctx, cancel := context.WithCancel(context.Background())
	d := &smartDialer{live: make(map[*smartConn]bool), cancel: cancel, done: make(chan struct{})}
	d.reload(path)
	go func() {
		defer close(d.done)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				d.update(nil)
				return
			case <-tick.C:
				d.reload(path)
			}
		}
	}()
	return d
}
func (d *smartDialer) stop() { d.cancel(); <-d.done }
func (d *smartDialer) reload(path string) {
	var cfg struct {
		Enabled bool   `json:"bt_smart"`
		Ports   string `json:"bt_ports"`
	}
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &cfg) != nil || !cfg.Enabled {
		d.update(nil)
		return
	}
	parts := strings.Split(cfg.Ports, ",")
	if len(parts) > 4 {
		d.update(nil)
		return
	}
	seen := map[string]bool{}
	var ports []string
	for _, s := range parts {
		v, e := strconv.ParseUint(strings.TrimSpace(s), 10, 16)
		if e != nil || v == 0 {
			d.update(nil)
			return
		}
		port := strconv.Itoa(int(v))
		if !seen[port] {
			ports = append(ports, port)
			seen[port] = true
		}
	}
	d.update(ports)
}
func (d *smartDialer) update(ports []string) {
	d.mu.Lock()
	old := map[string]*route{}
	for _, r := range d.routes {
		old[r.port] = r
	}
	active := map[*route]int64{}
	for c := range d.live {
		active[c.via]++
	}
	d.routes = nil
	for _, port := range ports {
		r := old[port]
		if r == nil {
			ctx, cancel := context.WithCancel(context.Background())
			r = &route{port: port, ctx: ctx, cancel: cancel}
		}
		// Recent traffic dominates, live connections break near ties.
		r.score = r.score*3/4 + r.received.Swap(0) + 4096*active[r]
		d.routes = append(d.routes, r)
		delete(old, port)
	}
	for _, r := range old {
		r.cancel()
	}
	var closeList []*smartConn
	for c := range d.live {
		if c.via.ctx.Err() != nil {
			closeList = append(closeList, c)
		}
	}
	d.mu.Unlock()
	for _, c := range closeList {
		c.Close()
	}
}
func (d *smartDialer) pick() *route {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.routes) == 0 {
		return nil
	}
	d.seq++
	// Resample each port on every fourth attempt to recover from slow routes.
	best := d.routes[(d.seq/4)%len(d.routes)]
	if d.seq%4 != 0 {
		for _, r := range d.routes {
			if r.score > best.score {
				best = r
			}
		}
	}
	return best
}

var skipRoute = errors.New("no extra BT route")

func (d *smartDialer) DialerNetwork() string { return "tcp" }
func (d *smartDialer) Dial(ctx context.Context, addr string) (net.Conn, error) {
	r := d.pick()
	if r == nil {
		return nil, skipRoute
	}
	ap, e := netip.ParseAddrPort(addr)
	ip := ap.Addr().Unmap()
	if e != nil || ap.Port() == 0 || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return nil, skipRoute
	}
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(r.ctx, cancel)
	defer stop()
	conn, err := dialer.NewSocks5("127.0.0.1:"+r.port, nil).Dial(check, addr)
	if err != nil {
		return nil, err
	}
	// SOCKS exposes the loopback endpoint. The peer table needs the actual peer.
	c := &smartConn{Conn: conn, owner: d, via: r, peer: net.TCPAddrFromAddrPort(ap)}
	d.mu.Lock()
	if r.ctx.Err() != nil || check.Err() != nil {
		d.mu.Unlock()
		conn.Close()
		return nil, skipRoute
	}
	d.live[c] = true
	d.mu.Unlock()
	return c, nil
}
