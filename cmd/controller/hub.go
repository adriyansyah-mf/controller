package main

import (
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"fleet/internal/protocol"
)

// Agent represents one connected server.
type Agent struct {
	Hostname string
	OS       string
	Arch     string
	Kernel   string
	Distro   string
	Addr     string
	JoinedAt time.Time
	LastSeen time.Time

	conn   *websocket.Conn
	writeM sync.Mutex // serialize writes; gorilla forbids concurrent writers
}

func (a *Agent) send(m protocol.Message) error {
	a.writeM.Lock()
	defer a.writeM.Unlock()
	a.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return a.conn.WriteJSON(m)
}

// Hub tracks all connected agents and routes command results back to waiters.
type Hub struct {
	mu      sync.RWMutex
	agents  map[string]*Agent          // keyed by hostname
	waiters map[string]chan protocol.Message // keyed by cmd_id
}

func newHub() *Hub {
	return &Hub{
		agents:  map[string]*Agent{},
		waiters: map[string]chan protocol.Message{},
	}
}

func (h *Hub) add(a *Agent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// If a host with the same name reconnects, drop the stale one.
	if old, ok := h.agents[a.Hostname]; ok {
		old.conn.Close()
	}
	h.agents[a.Hostname] = a
}

func (h *Hub) remove(a *Agent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Only remove if the stored agent is this exact connection.
	if cur, ok := h.agents[a.Hostname]; ok && cur == a {
		delete(h.agents, a.Hostname)
	}
}

func (h *Hub) get(hostname string) (*Agent, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	a, ok := h.agents[hostname]
	return a, ok
}

func (h *Hub) list() []*Agent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*Agent, 0, len(h.agents))
	for _, a := range h.agents {
		out = append(out, a)
	}
	return out
}

func (h *Hub) count() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.agents)
}

// waiter registration: a result for cmdID is delivered to the returned channel.
func (h *Hub) await(cmdID string) chan protocol.Message {
	ch := make(chan protocol.Message, 1)
	h.mu.Lock()
	h.waiters[cmdID] = ch
	h.mu.Unlock()
	return ch
}

func (h *Hub) stopAwait(cmdID string) {
	h.mu.Lock()
	delete(h.waiters, cmdID)
	h.mu.Unlock()
}

// deliver routes an incoming result to its waiter, if any.
func (h *Hub) deliver(m protocol.Message) {
	h.mu.RLock()
	ch, ok := h.waiters[m.CmdID]
	h.mu.RUnlock()
	if ok {
		select {
		case ch <- m:
		default:
		}
	}
}
