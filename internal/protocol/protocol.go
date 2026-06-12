// Package protocol defines the JSON messages exchanged between the controller
// and agents over the WebSocket connection.
package protocol

// Message types.
const (
	TypeRegister   = "register"   // agent -> controller: announce identity + auth
	TypeRegistered = "registered" // controller -> agent: registration accepted
	TypeExec       = "exec"       // controller -> agent: run a command
	TypeResult     = "result"     // agent -> controller: command output
	TypePing       = "ping"       // controller -> agent: keepalive
	TypePong       = "pong"       // agent -> controller: keepalive reply
)

// Message is a single envelope. Only the fields relevant to Type are populated.
type Message struct {
	Type string `json:"type"`

	// register
	Token    string `json:"token,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os,omitempty"`
	Arch     string `json:"arch,omitempty"`
	Kernel   string `json:"kernel,omitempty"`
	Distro   string `json:"distro,omitempty"`

	// exec / result correlation
	CmdID   string `json:"cmd_id,omitempty"`
	Command string `json:"command,omitempty"`

	// result
	ExitCode int    `json:"exit_code,omitempty"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
	Error    string `json:"error,omitempty"`
}
