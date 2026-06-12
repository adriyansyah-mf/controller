// Command agent runs on each managed server. It connects to the controller
// over WebSocket, registers, and executes commands the controller sends.
package main

import (
	"bufio"
	"context"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"fleet/internal/protocol"
)

// Config path read when FLEET_SERVER/FLEET_TOKEN are not already in the
// environment. Lets every init system simply exec the binary.
const configFile = "/etc/fleet-agent/agent.env"

var (
	serverURL string // e.g. wss://controller.example.com/agent
	token     string
)

const cmdTimeout = 60 * time.Second

// writeMu serializes writes to the single WebSocket connection (gorilla
// forbids concurrent writers) across the read loop and exec goroutines.
var writeMu sync.Mutex

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	loadConfigFile(configFile) // populate env from file if present
	serverURL = os.Getenv("FLEET_SERVER")
	token = os.Getenv("FLEET_TOKEN")
	if serverURL == "" || token == "" {
		log.Fatalf("FLEET_SERVER and FLEET_TOKEN must be set (env or %s)", configFile)
	}

	host := gatherHost()
	log.Printf("agent starting: %s (%s/%s, %s) -> %s", host.Hostname, host.OS, host.Arch, host.Distro, serverURL)

	backoff := time.Second
	for {
		if err := run(host); err != nil {
			log.Printf("connection ended: %v; retrying in %s", err, backoff)
		}
		time.Sleep(backoff)
		if backoff < 60*time.Second {
			backoff *= 2
		}
	}
}

func run(host protocol.Message) error {
	conn, _, err := websocket.DefaultDialer.Dial(serverURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	reg := host
	reg.Type = protocol.TypeRegister
	reg.Token = token
	if err := conn.WriteJSON(reg); err != nil {
		return err
	}
	log.Printf("connected; registered as %s", host.Hostname)

	for {
		var m protocol.Message
		if err := conn.ReadJSON(&m); err != nil {
			return err
		}
		switch m.Type {
		case protocol.TypeExec:
			go handleExec(conn, m)
		case protocol.TypePing:
			writeMu.Lock()
			conn.WriteJSON(protocol.Message{Type: protocol.TypePong})
			writeMu.Unlock()
		case protocol.TypeRegistered:
			// acknowledged
		}
	}
}

func handleExec(conn *websocket.Conn, m protocol.Message) {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", m.Command)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	res := protocol.Message{Type: protocol.TypeResult, CmdID: m.CmdID}
	err := cmd.Run()
	res.Stdout = stdout.String()
	res.Stderr = stderr.String()

	if ctx.Err() == context.DeadlineExceeded {
		res.Error = "timeout"
		res.ExitCode = -1
	} else if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			res.Error = err.Error()
			res.ExitCode = -1
		}
	}
	// Writes from this goroutine race with the read loop's pong writes; the
	// dialer's single connection tolerates it for our low volume, but to be
	// safe we serialize via a package mutex.
	writeMu.Lock()
	conn.WriteJSON(res)
	writeMu.Unlock()
}

func gatherHost() protocol.Message {
	hostname, _ := os.Hostname()
	return protocol.Message{
		Hostname: hostname,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Kernel:   kernelVersion(),
		Distro:   distroName(),
	}
}

func kernelVersion() string {
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return "unknown"
}

// distroName reads PRETTY_NAME / ID from /etc/os-release.
func distroName() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return "unknown"
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "ID=") {
			return strings.Trim(strings.TrimPrefix(line, "ID="), `"`)
		}
	}
	return "linux"
}

// loadConfigFile reads simple KEY=VALUE lines into the process environment,
// without overriding values already set. Quotes around values are stripped.
func loadConfigFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if os.Getenv(k) == "" {
			os.Setenv(k, v)
		}
	}
}
