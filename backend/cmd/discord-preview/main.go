// Run from backend with go run ./cmd/discord-preview after building the frontend.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"hihu-dashboard/internal/api"
	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
	"hihu-dashboard/internal/streamers"
	"hihu-dashboard/internal/warden"
)

func main() {
	guild := flag.String("gateway-guild", "", "ID server uji untuk gateway lokal")
	flag.Parse()
	for {
		run(*guild)
	}
}

func run(guild string) {
	cfg, err := config.Load()
	if err != nil || cfg.DiscordToken == "" || cfg.Token == "" {
		log.Fatal("Cek konfigurasi dashboard dan bot Discord.")
	}
	if _, err := os.Stat(filepath.Join(cfg.WebDir, "index.html")); err != nil {
		log.Fatal("Jalankan npm run build di frontend terlebih dahulu.")
	}
	al, err := audit.New(cfg.DataDir)
	if err != nil {
		log.Fatal("Log aktivitas tidak tersedia.")
	}
	app := api.New(cfg, nil, nil, nil, al, log.Default())
	settings, err := streamers.OpenSettings(cfg.DataDir)
	if err != nil {
		log.Fatal("Pengaturan streamer tidak tersedia.")
	}
	client := discord.New(cfg.DiscordToken, cfg.DiscordGuildID)
	server := &http.Server{
		Addr:              "127.0.0.1:5189",
		ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: time.Minute,
	}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		log.Fatal("Port panel Discord lokal tidak tersedia.")
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var bot *warden.Bot
	svc := &streamers.Service{Bot: client, Settings: settings}
	if guild == "" {
		check, cancel := context.WithTimeout(ctx, 15*time.Second)
		bot, err = warden.NewREST(check, cfg, svc, log.Default())
		cancel()
	} else {
		store, storeErr := streamers.Open(cfg.DataDir)
		requests, reqErr := streamers.OpenRequests(cfg.DataDir)
		if storeErr != nil || reqErr != nil {
			log.Fatal("Data streamer lokal tidak tersedia.")
		}
		oc := opencloud.New(cfg.APIKey, opencloud.Rates{Read: cfg.ReadPerMin, List: cfg.ListPerMin, Write: cfg.WritePerMin, Remove: cfg.RemovePerMin})
		svc = streamers.NewService(store, requests, settings, cfg, oc, robloxweb.New(), client, al, log.Default())
		bot, err = warden.StartLocal(ctx, cfg, svc, log.Default(), guild)
	}
	if err != nil {
		log.Fatal("Gagal menyiapkan koneksi Apps Discord. Periksa akses ke server uji.")
	}
	app.SetStreamers(svc)
	app.SetWarden(bot)
	if guild != "" {
		go app.WatchGate(ctx)
	}
	server.Handler = app.DiscordPreview()
	go bot.WatchInvites(ctx, al)
	log.Printf("Panel Discord aktif di http://127.0.0.1:5189/discord (gateway lokal: %t)", guild != "")
	if guild == "" || bot.MemberIntentRequested() {
		log.Fatal(server.Serve(listener))
	}
	// Start a fresh IDENTIFY after approval. Resuming the old session keeps old intents.
	go func() {
		if err := server.Serve(listener); err != http.ErrServerClosed {
			log.Fatal("Panel lokal berhenti.")
		}
	}()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		check, cancel := context.WithTimeout(ctx, 10*time.Second)
		enabled, err := client.MembersEnabled(check)
		cancel()
		if err != nil || !enabled {
			continue
		}
		log.Print("Server Members Intent tersedia, menyambungkan ulang gateway lokal.")
		if err := server.Shutdown(context.Background()); err != nil {
			log.Fatal("Gagal menutup panel lama.")
		}
		stop()
		bot.WaitClosed()
		return
	}
}
