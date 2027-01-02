package api

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	progressThrottleInterval = 250 * time.Millisecond // max 4 updates/sec
	progressStaleTTL         = 10 * time.Minute
	progressMaxEntries       = 200
	wsSendBufferSize         = 32
)

// WSEvent is the JSON frame broadcast to connected WebSocket clients.
type WSEvent struct {
	Type    string `json:"type"`
	TS      int64  `json:"ts"`
	Payload any    `json:"payload"`
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

// WSHub manages loopback WebSocket subscribers and throttles transfer.progress events.
type WSHub struct {
	mu                sync.RWMutex
	clients           map[*wsClient]struct{}
	lastProgressByJob map[string]time.Time
	upgrader          websocket.Upgrader
	onConnect         func(c *wsClient)
	allowedPortFn     func() int
	pumpWG            sync.WaitGroup
	closed            bool
}

// SetAllowedPortFn restricts WebSocket Origin checks to the server's active port when known.
func (h *WSHub) SetAllowedPortFn(fn func() int) {
	h.mu.Lock()
	h.allowedPortFn = fn
	h.mu.Unlock()
}

// SetOnConnect registers an optional callback invoked when a new WS client connects.
func (h *WSHub) SetOnConnect(fn func(c *wsClient)) {
	h.mu.Lock()
	h.onConnect = fn
	h.mu.Unlock()
}

// SendToClient delivers a single JSON event frame to one connected WS client.
func (h *WSHub) SendToClient(c *wsClient, eventType string, payload any) {
	if c == nil {
		return
	}
	frame, err := json.Marshal(WSEvent{Type: eventType, TS: time.Now().UnixMilli(), Payload: payload})
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	if _, ok := h.clients[c]; !ok {
		return
	}
	select {
	case c.send <- frame:
	default:
	}
}

// NewWSHub creates a new event hub restricted to loopback origins.
func NewWSHub() *WSHub {
	h := &WSHub{
		clients:           make(map[*wsClient]struct{}),
		lastProgressByJob: make(map[string]time.Time),
	}
	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return extractBearerToken(r.Header.Get("Authorization")) != "" || r.URL.Query().Get("token") != ""
			}
			h.mu.RLock()
			portFn := h.allowedPortFn
			h.mu.RUnlock()
			expectedPort := 0
			if portFn != nil {
				expectedPort = portFn()
			}
			return isLoopbackOriginForPort(origin, expectedPort)
		},
	}
	return h
}

// ServeWS upgrades an authenticated HTTP request into a WebSocket telemetry stream.
func (h *WSHub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	c := &wsClient{
		conn: conn,
		send: make(chan []byte, wsSendBufferSize),
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = conn.Close()
		return
	}
	h.clients[c] = struct{}{}
	onConn := h.onConnect
	h.pumpWG.Add(2)
	h.mu.Unlock()

	go func() {
		defer h.pumpWG.Done()
		h.writePump(c)
	}()
	if onConn != nil {
		onConn(c)
	}
	defer h.pumpWG.Done()
	h.readPump(c)
}

// Broadcast sends an event to all connected clients, throttling transfer.progress to 4 Hz.
func (h *WSHub) Broadcast(eventType string, payload any) {
	now := time.Now()
	if eventType == "transfer.progress" {
		jobKey := "_global"
		isTerminal := false
		if pm, ok := payload.(map[string]any); ok {
			if jid, ok := pm["job_id"].(string); ok && jid != "" {
				jobKey = jid
			}
			for _, k := range []string{"status", "phase"} {
				if sv, ok := pm[k].(string); ok && (sv == "completed" || sv == "failed" || sv == "cancelled" || sv == "paused" || sv == "deduped") {
					isTerminal = true
					break
				}
			}
		}
		h.mu.Lock()
		if h.lastProgressByJob == nil {
			h.lastProgressByJob = make(map[string]time.Time)
		}
		if isTerminal {
			delete(h.lastProgressByJob, jobKey)
		} else {
			if last, ok := h.lastProgressByJob[jobKey]; ok && now.Sub(last) < progressThrottleInterval {
				h.mu.Unlock()
				return
			}
			if len(h.lastProgressByJob) >= progressMaxEntries {
				for k, ts := range h.lastProgressByJob {
					if now.Sub(ts) > progressStaleTTL {
						delete(h.lastProgressByJob, k)
					}
				}
				if len(h.lastProgressByJob) >= progressMaxEntries {
					var oldestKey string
					var oldestTS time.Time
					for k, ts := range h.lastProgressByJob {
						if oldestKey == "" || ts.Before(oldestTS) {
							oldestKey = k
							oldestTS = ts
						}
					}
					if oldestKey != "" {
						delete(h.lastProgressByJob, oldestKey)
					}
				}
			}
			h.lastProgressByJob[jobKey] = now
		}
		h.mu.Unlock()
	}

	frame, err := json.Marshal(WSEvent{
		Type:    eventType,
		TS:      now.UnixMilli(),
		Payload: payload,
	})
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		select {
		case c.send <- frame:
		default:
			// Drop frame for slow client instead of stalling backend workers.
		}
	}
}

// ClientCount returns the number of currently connected WebSocket subscribers.
func (h *WSHub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// Close terminates all active WebSocket connections cleanly.
func (h *WSHub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	clients := make([]*wsClient, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
		delete(h.clients, c)
	}
	h.mu.Unlock()

	for _, c := range clients {
		close(c.send)
		_ = c.conn.Close()
	}
	done := make(chan struct{})
	go func() { h.pumpWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (h *WSHub) readPump(c *wsClient) {
	defer func() {
		h.mu.Lock()
		if _, ok := h.clients[c]; ok {
			delete(h.clients, c)
			close(c.send)
		}
		h.mu.Unlock()
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(4096)
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (h *WSHub) writePump(c *wsClient) {
	defer func() { _ = c.conn.Close() }()
	for msg := range c.send {
		_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			return
		}
	}
}
