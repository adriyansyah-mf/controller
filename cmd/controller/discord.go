package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"fleet/internal/protocol"
)

var commands = []*discordgo.ApplicationCommand{
	{
		Name:        "servers",
		Description: "List all connected servers",
	},
	{
		Name:        "run",
		Description: "Run a shell command on one server or all of them",
		Options: []*discordgo.ApplicationCommandOption{
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "target",
				Description: `"all" or a specific hostname`,
				Required:    true,
			},
			{
				Type:        discordgo.ApplicationCommandOptionString,
				Name:        "command",
				Description: "Command to execute (run via sh -c)",
				Required:    true,
			},
		},
	},
}

// registerCommands installs slash commands. Guild-scoped commands appear
// instantly; global ones can take up to an hour to propagate.
func (s *Server) registerCommands() error {
	appID := s.dg.State.User.ID
	for _, c := range commands {
		if _, err := s.dg.ApplicationCommandCreate(appID, s.cfg.GuildID, c); err != nil {
			return fmt.Errorf("register %q: %w", c.Name, err)
		}
	}
	return nil
}

func (s *Server) onInteraction(dg *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type != discordgo.InteractionApplicationCommand {
		return
	}

	user := i.User
	if user == nil && i.Member != nil {
		user = i.Member.User
	}
	if user == nil || !s.cfg.AllowedUsers[user.ID] {
		reply(dg, i, "⛔ You are not authorized to use this bot.", true)
		return
	}

	switch i.ApplicationCommandData().Name {
	case "servers":
		s.cmdServers(dg, i)
	case "run":
		s.cmdRun(dg, i, user)
	}
}

func (s *Server) cmdServers(dg *discordgo.Session, i *discordgo.InteractionCreate) {
	agents := s.hub.list()
	if len(agents) == 0 {
		reply(dg, i, "No servers connected.", true)
		return
	}
	sort.Slice(agents, func(a, b int) bool { return agents[a].Hostname < agents[b].Hostname })

	var b strings.Builder
	fmt.Fprintf(&b, "**%d server(s) connected:**\n```\n", len(agents))
	fmt.Fprintf(&b, "%-22s %-12s %-8s %-18s %s\n", "HOSTNAME", "DISTRO", "ARCH", "UPTIME", "ADDRESS")
	for _, a := range agents {
		fmt.Fprintf(&b, "%-22s %-12s %-8s %-18s %s\n",
			trunc(a.Hostname, 22), trunc(a.Distro, 12), a.Arch,
			time.Since(a.JoinedAt).Round(time.Second).String(), a.Addr)
	}
	b.WriteString("```")
	reply(dg, i, b.String(), true)
}

func (s *Server) cmdRun(dg *discordgo.Session, i *discordgo.InteractionCreate, user *discordgo.User) {
	opts := i.ApplicationCommandData().Options
	target := opts[0].StringValue()
	command := opts[1].StringValue()

	// Resolve targets.
	var targets []*Agent
	if target == "all" {
		targets = s.hub.list()
	} else if a, ok := s.hub.get(target); ok {
		targets = []*Agent{a}
	}

	if len(targets) == 0 {
		reply(dg, i, fmt.Sprintf("No matching server for target %q.", target), true)
		return
	}

	s.audit.record(fmt.Sprintf("%s#%s", user.Username, user.ID), target, command)

	// Acknowledge now; results are gathered asynchronously.
	dg.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	})

	results := s.dispatch(targets, command)

	body := formatResults(command, results)
	edit := &discordgo.WebhookEdit{}
	if len(body) > 1900 {
		// Too long for a message; attach as a file instead.
		short := fmt.Sprintf("Ran on %d server(s). Output attached.", len(targets))
		edit.Content = &short
		edit.Files = []*discordgo.File{{
			Name:        "output.txt",
			ContentType: "text/plain",
			Reader:      bytes.NewReader([]byte(body)),
		}}
	} else {
		edit.Content = &body
	}
	if _, err := dg.InteractionResponseEdit(i.Interaction, edit); err != nil {
		log.Printf("failed to edit response: %v", err)
	}
}

type runResult struct {
	Hostname string
	ExitCode int
	Output   string
	Err      string
}

// dispatch sends the command to every target and collects results, bounded by
// the configured timeout. Agents that don't answer in time are marked timeout.
func (s *Server) dispatch(targets []*Agent, command string) []runResult {
	deadline := time.After(time.Duration(s.cfg.CmdTimeout) * time.Second)

	type pending struct {
		agent *Agent
		ch    chan protocol.Message
		cmdID string
	}
	var pend []pending
	for _, a := range targets {
		cmdID := newCmdID()
		ch := s.hub.await(cmdID)
		if err := a.send(protocol.Message{Type: protocol.TypeExec, CmdID: cmdID, Command: command}); err != nil {
			s.hub.stopAwait(cmdID)
			continue
		}
		pend = append(pend, pending{agent: a, ch: ch, cmdID: cmdID})
	}

	results := make([]runResult, 0, len(pend))
	for _, p := range pend {
		select {
		case m := <-p.ch:
			out := m.Stdout
			if m.Stderr != "" {
				if out != "" {
					out += "\n"
				}
				out += m.Stderr
			}
			results = append(results, runResult{
				Hostname: p.agent.Hostname,
				ExitCode: m.ExitCode,
				Output:   strings.TrimRight(out, "\n"),
				Err:      m.Error,
			})
		case <-deadline:
			results = append(results, runResult{Hostname: p.agent.Hostname, ExitCode: -1, Err: "timeout"})
		}
		s.hub.stopAwait(p.cmdID)
	}

	sort.Slice(results, func(a, b int) bool { return results[a].Hostname < results[b].Hostname })
	return results
}

func formatResults(command string, results []runResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**$ %s**\n", command)
	for _, r := range results {
		status := fmt.Sprintf("exit %d", r.ExitCode)
		if r.Err != "" {
			status = r.Err
		}
		fmt.Fprintf(&b, "\n=== %s (%s) ===\n", r.Hostname, status)
		out := r.Output
		if out == "" {
			out = "(no output)"
		}
		fmt.Fprintf(&b, "```\n%s\n```", trunc(out, 1500))
	}
	return b.String()
}

func reply(dg *discordgo.Session, i *discordgo.InteractionCreate, content string, ephemeral bool) {
	resp := &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: content},
	}
	if ephemeral {
		resp.Data.Flags = discordgo.MessageFlagsEphemeral
	}
	dg.InteractionRespond(i.Interaction, resp)
}

func newCmdID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 3 {
		return s[:n]
	}
	return s[:n-3] + "..."
}
