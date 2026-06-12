package main

import (
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"fleet/internal/protocol"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// Agents are not browsers; no Origin to check.
	CheckOrigin: func(r *http.Request) bool { return true },
}

// handleAgent upgrades the connection, authenticates the agent, then pumps
// results into the hub until the connection drops.
func (s *Server) handleAgent(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	// First frame must be a valid register message within a short window.
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var reg protocol.Message
	if err := conn.ReadJSON(&reg); err != nil || reg.Type != protocol.TypeRegister {
		conn.Close()
		return
	}
	if reg.Token != s.cfg.AgentToken {
		log.Printf("rejected agent %s: bad token", reg.Hostname)
		conn.Close()
		return
	}

	addr := r.Header.Get("X-Forwarded-For")
	if addr == "" {
		addr = r.RemoteAddr
	}

	a := &Agent{
		Hostname: reg.Hostname,
		OS:       reg.OS,
		Arch:     reg.Arch,
		Kernel:   reg.Kernel,
		Distro:   reg.Distro,
		Addr:     addr,
		JoinedAt: time.Now(),
		LastSeen: time.Now(),
		conn:     conn,
	}
	s.hub.add(a)
	_ = a.send(protocol.Message{Type: protocol.TypeRegistered})
	log.Printf("agent online: %s (%s/%s, %s)", a.Hostname, a.OS, a.Arch, a.Distro)

	defer func() {
		s.hub.remove(a)
		conn.Close()
		log.Printf("agent offline: %s", a.Hostname)
	}()

	// Keepalive: ping every 30s; agent replies with pong which refreshes the
	// read deadline below.
	conn.SetReadDeadline(time.Now().Add(90 * time.Second))
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			if err := a.send(protocol.Message{Type: protocol.TypePing}); err != nil {
				return
			}
		}
	}()

	for {
		var m protocol.Message
		if err := conn.ReadJSON(&m); err != nil {
			return
		}
		a.LastSeen = time.Now()
		conn.SetReadDeadline(time.Now().Add(90 * time.Second))

		switch m.Type {
		case protocol.TypeResult:
			s.hub.deliver(m)
		case protocol.TypePong:
			// deadline already refreshed
		}
	}
}
