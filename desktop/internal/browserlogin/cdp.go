package browserlogin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

// local is the only client this package uses for the DevTools endpoint: no proxy
// (the endpoint is loopback), short timeouts.
var local = &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil,
	DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}}

var errConnClosed = errors.New("browserlogin: DevTools connection closed")

type event struct {
	Method    string          `json:"method"`
	SessionID string          `json:"sessionId"`
	Params    json.RawMessage `json:"params"`
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// conn is one DevTools websocket to the browser target.
type conn struct {
	ws      *websocket.Conn
	mu      sync.Mutex
	next    int
	pending map[int]chan reply
	events  chan event
	done    chan struct{}
}

func endpoint(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) }

// getLocal GETs a path on the DevTools HTTP endpoint and decodes JSON (capped at 4 MiB).
func getLocal(ctx context.Context, port int, p string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint(port)+p, nil)
	if err != nil {
		return err
	}
	resp, err := local.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

// debuggerURL reads webSocketDebuggerUrl and accepts it only on this loopback port.
func debuggerURL(ctx context.Context, port int) (string, error) {
	var v struct {
		URL string `json:"webSocketDebuggerUrl"`
	}
	if err := getLocal(ctx, port, "/json/version", &v); err != nil {
		return "", err
	}
	u, err := url.Parse(v.URL)
	if err != nil || u.Scheme != "ws" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") ||
		u.Port() != strconv.Itoa(port) || u.User != nil {
		return "", errNotLocal
	}
	return v.URL, nil
}

var errNotLocal = errors.New("browserlogin: the DevTools endpoint is not on this computer")

// dial waits for the browser's DevTools endpoint on port and connects to it.
func dial(ctx context.Context, port int) (*conn, error) {
	var wsURL string
	for {
		u, err := debuggerURL(ctx, port)
		if errors.Is(err, errNotLocal) {
			return nil, err
		}
		if err == nil {
			wsURL = u
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	cfg, err := websocket.NewConfig(wsURL, endpoint(port)) // origin allowed by --remote-allow-origins
	if err != nil {
		return nil, err
	}
	cfg.Dialer = &net.Dialer{Timeout: 5 * time.Second}
	ws, err := cfg.DialContext(ctx)
	if err != nil {
		return nil, err
	}
	ws.MaxPayloadBytes = 32 << 20
	c := &conn{ws: ws, pending: map[int]chan reply{}, events: make(chan event, 256), done: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *conn) read() {
	defer close(c.done)
	for {
		var raw []byte
		if err := websocket.Message.Receive(c.ws, &raw); err != nil {
			return
		}
		var m struct {
			ID *int `json:"id"`
			reply
			event
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		if m.ID != nil {
			c.mu.Lock()
			ch := c.pending[*m.ID]
			delete(c.pending, *m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m.reply
			}
			continue
		}
		select {
		case c.events <- m.event:
		default: // a slow reader loses events, never blocks replies
		}
	}
}

// call sends one command (to a page session when sessionID is set) and waits for its reply.
func (c *conn) call(ctx context.Context, method string, params any, sessionID string) (json.RawMessage, error) {
	if params == nil {
		params = struct{}{}
	}
	ch := make(chan reply, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	c.pending[id] = ch
	c.mu.Unlock()
	msg := map[string]any{"id": id, "method": method, "params": params}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}
	b, _ := json.Marshal(msg)
	if err := websocket.Message.Send(c.ws, string(b)); err != nil {
		c.forget(id)
		return nil, errConnClosed
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case r := <-ch:
		if r.Error != nil {
			return nil, fmt.Errorf("browserlogin: %s: %s", method, r.Error.Message)
		}
		return r.Result, nil
	case <-c.done:
		return nil, errConnClosed
	case <-ctx.Done():
		c.forget(id)
		return nil, ctx.Err()
	}
}

func (c *conn) forget(id int) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *conn) close() { c.ws.Close() }
