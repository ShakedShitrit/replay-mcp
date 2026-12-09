// Package bridge is the client for the ReplayBridge BakkesMod plugin: JSON-RPC
// 2.0 over a Windows named pipe, one message per line.
package bridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// Error codes the plugin returns (besides standard JSON-RPC ones).
const (
	CodeNotInReplay = 1
	CodeBusy        = 2
	CodeTimeout     = 3
	CodeUnavailable = 4
)

// RPCError is an error reply from the plugin.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("ReplayBridge: %s (code %d)", e.Message, e.Code)
}

// ErrNotRunning means the pipe isn't there: Rocket League or the plugin isn't running.
var ErrNotRunning = errors.New("ReplayBridge is not reachable: start Rocket League with BakkesMod and make sure the ReplayBridge plugin is loaded (`plugin load replaybridge` in the F6 console)")

// Event is a notification pushed by the plugin, e.g. replay.opened.
type Event struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// Dialer opens the pipe; replaced in tests.
type Dialer func(ctx context.Context, pipe string) (net.Conn, error)

// Client is safe for concurrent use. It connects lazily and reconnects after failures.
type Client struct {
	pipe string
	dial Dialer

	mu      sync.Mutex
	conn    net.Conn
	nextID  int64
	pending map[int64]chan reply

	events chan Event
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
	err    error
}

// New returns a client for the given pipe path.
func New(pipe string, dial Dialer) *Client {
	return &Client{pipe: pipe, dial: dial, pending: map[int64]chan reply{}, events: make(chan Event, 16384)}
}

// Events delivers plugin notifications. Events are dropped if nobody reads them.
func (c *Client) Events() <-chan Event { return c.events }

// Call invokes method with params and decodes the result into out (if non-nil).
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	if params == nil {
		params = struct{}{}
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	if err := c.connectLocked(ctx); err != nil {
		c.mu.Unlock()
		return err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err == nil {
		data = append(data, '\n')
		_, err = c.conn.Write(data)
	}
	if err != nil {
		delete(c.pending, id)
		c.dropLocked(err)
		c.mu.Unlock()
		return fmt.Errorf("send %s: %w", method, err)
	}
	c.mu.Unlock()

	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if r.Error != nil {
			return r.Error
		}
		if out != nil {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

// Close disconnects; the next Call reconnects.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(errors.New("client closed"))
	return nil
}

func (c *Client) connectLocked(ctx context.Context) error {
	if c.conn != nil {
		return nil
	}
	dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := c.dial(dctx, c.pipe)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrNotRunning, err)
	}
	c.conn = conn
	go c.readLoop(conn)
	return nil
}

// dropLocked closes the connection and fails every pending call.
func (c *Client) dropLocked(cause error) {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	for id, ch := range c.pending {
		ch <- reply{err: fmt.Errorf("connection to ReplayBridge lost: %w", cause)}
		delete(c.pending, id)
	}
}

func (c *Client) readLoop(conn net.Conn) {
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64*1024), 64<<20)
	for sc.Scan() {
		var msg struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			reply
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			continue
		}
		if msg.ID == nil {
			if msg.Method == "event" {
				var ev Event
				if json.Unmarshal(msg.Params, &ev) == nil {
					select {
					case c.events <- ev:
					default:
					}
				}
			}
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[*msg.ID]
		delete(c.pending, *msg.ID)
		c.mu.Unlock()
		if ok {
			ch <- reply{Result: msg.Result, Error: msg.Error}
		}
	}
	err := sc.Err()
	if err == nil {
		err = io.EOF
	}
	c.mu.Lock()
	if c.conn == conn {
		c.dropLocked(err)
	}
	c.mu.Unlock()
}
