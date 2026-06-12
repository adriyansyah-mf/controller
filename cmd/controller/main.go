package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/bwmarrin/discordgo"
)

// Server wires together the Discord session, the agent hub, and the audit log.
type Server struct {
	cfg   *Config
	hub   *Hub
	audit *Audit
	dg    *discordgo.Session
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	dg, err := discordgo.New("Bot " + cfg.DiscordToken)
	if err != nil {
		log.Fatalf("discord: %v", err)
	}
	dg.Identify.Intents = discordgo.IntentsGuilds

	s := &Server{
		cfg:   cfg,
		hub:   newHub(),
		audit: newAudit(cfg.AuditLog),
		dg:    dg,
	}

	dg.AddHandler(s.onInteraction)
	dg.AddHandler(func(_ *discordgo.Session, r *discordgo.Ready) {
		log.Printf("discord connected as %s#%s", r.User.Username, r.User.Discriminator)
	})

	if err := dg.Open(); err != nil {
		log.Fatalf("discord open: %v", err)
	}
	defer dg.Close()

	if err := s.registerCommands(); err != nil {
		log.Fatalf("register commands: %v", err)
	}
	log.Printf("slash commands registered (guild=%q)", cfg.GuildID)

	// WebSocket endpoint agents connect to.
	mux := http.NewServeMux()
	mux.HandleFunc("/agent", s.handleAgent)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	})

	go func() {
		log.Printf("agent listener on %s (path /agent)", cfg.ListenAddr)
		var err error
		if cfg.TLSCert != "" && cfg.TLSKey != "" {
			err = http.ListenAndServeTLS(cfg.ListenAddr, cfg.TLSCert, cfg.TLSKey, mux)
		} else {
			log.Printf("WARNING: running without TLS; put this behind a TLS proxy (Caddy/Cloudflare Tunnel) for production")
			err = http.ListenAndServe(cfg.ListenAddr, mux)
		}
		if err != nil {
			log.Fatalf("http server: %v", err)
		}
	}()

	log.Printf("controller ready")
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Printf("shutting down")
}
