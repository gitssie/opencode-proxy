package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	"github.com/opencode-proxy/auth"
	"github.com/opencode-proxy/config"
	"github.com/opencode-proxy/proxy"
	"github.com/opencode-proxy/shared"
)

func main() {
	// ── Configuration ──
	cfg := shared.NewConfig()

	if cfg.ServicePass == "" {
		log.Fatal("PROXY_SERVICE_PASS required")
	}

	// ── Authenticator ──
	authenticator := auth.NewAuthenticator(cfg)

	// ── Config storage (PG primary, filesystem secondary) ──
	var storage shared.ConfigStorage
	secondary := config.NewFileStorage(cfg.ConfigDir)

	if cfg.ConfigDBURL != "" {
		primary, err := config.NewPGStorage(cfg.ConfigDBURL)
		if err != nil {
			log.Printf("config: pg storage unavailable, using file storage only: %v", err)
			storage = secondary
		} else {
			storage = config.NewFallbackStorage(primary, secondary)
		}
	} else {
		storage = secondary
	}

	// ── Config server ──
	cfgServer := config.NewServer(authenticator, storage, cfg.ConfigListen)
	go func() {
		if err := cfgServer.Start(); err != nil {
			log.Printf("config server: %v", err)
		}
	}()

	// ── Proxy listener (TLS or plain TCP) ──
	ln, err := proxy.NewListener(cfg)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("proxy listening on %s → %s", cfg.Listen, cfg.Backend)

	// ── Graceful shutdown ──
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, os.Kill)
	defer stop()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				select {
				case <-ctx.Done():
					return
				default:
					log.Printf("accept: %v", err)
					continue
				}
			}
			go proxy.Handle(conn, cfg, authenticator)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")
	ln.Close()
}
