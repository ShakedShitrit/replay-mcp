//go:build windows

package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
)

// fakePlugin serves the ReplayBridge line protocol on a real named pipe.
type fakePlugin struct {
	t     *testing.T
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func startFake(t *testing.T) (*fakePlugin, string) {
	t.Helper()
	pipe := fmt.Sprintf(`\\.\pipe\replaybridge-test-%d`, time.Now().UnixNano())
	ln, err := winio.ListenPipe(pipe, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePlugin{t: t, ln: ln}
	go f.serve()
	t.Cleanup(func() { ln.Close(); f.dropAll() })
	return f, pipe
}

func (f *fakePlugin) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		f.conns = append(f.conns, conn)
		f.mu.Unlock()
		go f.handle(conn)
	}
}

func (f *fakePlugin) dropAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.Close()
	}
	f.conns = nil
}

func (f *fakePlugin) handle(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	var wmu sync.Mutex
	send := func(v any) {
		data, _ := json.Marshal(v)
		wmu.Lock()
		conn.Write(append(data, '\n'))
		wmu.Unlock()
	}
	for sc.Scan() {
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		switch req.Method {
		case "echo":
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": json.RawMessage(req.Params)})
		case "slow":
			// Reply out of order, after an event, to exercise demultiplexing.
			go func(id int64) {
				time.Sleep(50 * time.Millisecond)
				send(map[string]any{"jsonrpc": "2.0", "method": "event", "params": map[string]any{"event": "replay.opened", "data": map[string]any{"id": "X"}}})
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": "slow-done"})
			}(req.ID)
		case "fail":
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": CodeNotInReplay, "message": "no replay is open"}})
		case "hang":
			// never replies
		}
	}
}

func TestCallsEventsAndErrors(t *testing.T) {
	_, pipe := startFake(t)
	c := New(pipe, DialPipe)
	defer c.Close()
	ctx := context.Background()

	var wg sync.WaitGroup
	var slow string
	var slowErr error
	wg.Add(1)
	go func() { defer wg.Done(); slowErr = c.Call(ctx, "slow", nil, &slow) }()

	for i := 0; i < 20; i++ {
		var out map[string]int
		if err := c.Call(ctx, "echo", map[string]int{"n": i}, &out); err != nil || out["n"] != i {
			t.Fatalf("echo %d = %v, %v", i, out, err)
		}
	}
	wg.Wait()
	if slowErr != nil || slow != "slow-done" {
		t.Fatalf("slow = %q, %v", slow, slowErr)
	}

	select {
	case ev := <-c.Events():
		if ev.Event != "replay.opened" {
			t.Errorf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Error("no event delivered")
	}

	var rpcErr *RPCError
	if err := c.Call(ctx, "fail", nil, nil); !errors.As(err, &rpcErr) || rpcErr.Code != CodeNotInReplay {
		t.Errorf("fail = %v, want RPCError code %d", err, CodeNotInReplay)
	}

	tctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := c.Call(tctx, "hang", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("hang = %v, want deadline exceeded", err)
	}
}

func TestReconnectAfterPluginDrop(t *testing.T) {
	f, pipe := startFake(t)
	c := New(pipe, DialPipe)
	defer c.Close()
	ctx := context.Background()

	if err := c.Call(ctx, "echo", map[string]int{"n": 1}, nil); err != nil {
		t.Fatal(err)
	}
	// A pending call must fail promptly when the plugin goes away...
	errc := make(chan error, 1)
	go func() { errc <- c.Call(ctx, "hang", nil, nil) }()
	time.Sleep(50 * time.Millisecond)
	f.dropAll()
	select {
	case err := <-errc:
		if err == nil {
			t.Fatal("pending call succeeded after drop")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending call not failed after drop")
	}
	// ...and the next call reconnects.
	var out map[string]int
	if err := c.Call(ctx, "echo", map[string]int{"n": 2}, &out); err != nil || out["n"] != 2 {
		t.Fatalf("after reconnect: %v, %v", out, err)
	}
}

func TestNotRunning(t *testing.T) {
	c := New(`\\.\pipe\replaybridge-does-not-exist`, DialPipe)
	if err := c.Call(context.Background(), "bridge.ping", nil, nil); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v, want ErrNotRunning", err)
	}
}
