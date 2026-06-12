package main

import (
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"
)

// Audit appends one JSON line per issued command. This is the record of who
// ran what, where, and when — essential when a fleet runs commands as root.
type Audit struct {
	mu sync.Mutex
	f  *os.File
}

type auditEntry struct {
	Time    string `json:"time"`
	User    string `json:"user"`     // Discord user (name#id)
	Target  string `json:"target"`   // "all" or hostname
	Command string `json:"command"`
}

func newAudit(path string) *Audit {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		log.Printf("warning: cannot open audit log %s: %v (logging to stderr)", path, err)
		return &Audit{}
	}
	return &Audit{f: f}
}

func (a *Audit) record(user, target, command string) {
	e := auditEntry{
		Time:    time.Now().UTC().Format(time.RFC3339),
		User:    user,
		Target:  target,
		Command: command,
	}
	line, _ := json.Marshal(e)
	log.Printf("AUDIT %s", line)
	if a.f == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.f.Write(append(line, '\n'))
}
