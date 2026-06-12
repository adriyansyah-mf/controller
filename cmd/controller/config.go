package main

import (
	"fmt"
	"os"
	"strings"
)

// Config holds controller settings, all sourced from environment variables.
type Config struct {
	DiscordToken string          // bot token
	GuildID      string          // optional: register commands to one guild (instant); empty = global
	AllowedUsers map[string]bool // Discord user IDs permitted to issue commands
	AgentToken   string          // shared secret agents must present to register
	ListenAddr   string          // e.g. ":8443"
	TLSCert      string          // optional path to TLS cert (enables wss)
	TLSKey       string          // optional path to TLS key
	AuditLog     string          // path to append-only audit log
	CmdTimeout   int             // seconds to wait for agent results
}

func loadConfig() (*Config, error) {
	c := &Config{
		DiscordToken: os.Getenv("DISCORD_TOKEN"),
		GuildID:      os.Getenv("DISCORD_GUILD_ID"),
		AgentToken:   os.Getenv("AGENT_TOKEN"),
		ListenAddr:   envDefault("LISTEN_ADDR", ":8443"),
		TLSCert:      os.Getenv("TLS_CERT"),
		TLSKey:       os.Getenv("TLS_KEY"),
		AuditLog:     envDefault("AUDIT_LOG", "audit.log"),
		CmdTimeout:   20,
	}

	c.AllowedUsers = map[string]bool{}
	for _, id := range strings.Split(os.Getenv("ALLOWED_USER_IDS"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			c.AllowedUsers[id] = true
		}
	}

	if c.DiscordToken == "" {
		return nil, fmt.Errorf("DISCORD_TOKEN is required")
	}
	if c.AgentToken == "" {
		return nil, fmt.Errorf("AGENT_TOKEN is required")
	}
	if len(c.AllowedUsers) == 0 {
		return nil, fmt.Errorf("ALLOWED_USER_IDS is required (comma-separated Discord user IDs)")
	}
	return c, nil
}

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
