// HIHU Dashboard backend: a local Go server between the React dashboard and Roblox
// Open Cloud. The Open Cloud API key stays here; the browser only ever sees the
// dashboard token.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"hihu-dashboard/internal/api"
	"hihu-dashboard/internal/audit"
	"hihu-dashboard/internal/backup"
	"hihu-dashboard/internal/config"
	"hihu-dashboard/internal/discord"
	"hihu-dashboard/internal/images"
	"hihu-dashboard/internal/music"
	"hihu-dashboard/internal/opencloud"
	"hihu-dashboard/internal/robloxweb"
	"hihu-dashboard/internal/streamers"
	"hihu-dashboard/internal/warden"
)

func main() {
	logger := log.New(os.Stdout, "", log.LstdFlags)

	cfg, err := config.Load()
	if err != nil {
		logger.Fatalf("config: %v", err)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		logger.Fatalf("data dir: %v", err)
	}

	oc := opencloud.New(cfg.APIKey, opencloud.Rates{Read: cfg.ReadPerMin, List: cfg.ListPerMin, Write: cfg.WritePerMin, Remove: cfg.RemovePerMin})
	al, err := audit.New(cfg.DataDir)
	if err != nil {
		logger.Fatalf("audit log: %v", err)
	}
	bk, err := backup.NewManager(oc, cfg)
	if err != nil {
		logger.Fatalf("backups: %v", err)
	}
	web := robloxweb.New()
	srv := api.New(cfg, oc, web, bk, al, logger)

	// Upload Music: yt-dlp + ffmpeg on this machine, then audio assets of the community group
	if mg, err := music.New(cfg, oc, web); err != nil {
		logger.Printf("music: %v", err)
	} else {
		srv.SetMusic(mg)
		if missing := mg.ToolsMissing(); len(missing) > 0 {
			logger.Printf("music: tool tidak ditemukan di PATH: %v (halaman Upload Music tetap terbuka, proses link dinonaktifkan)", missing)
		}
		logger.Printf("music: file di %s", mg.Dir())
	}

	// Upload Gambar: Image / Decal assets, posted from the browser
	if im, err := images.New(cfg, oc, web); err != nil {
		logger.Printf("images: %v", err)
	} else {
		srv.SetImages(im)
		logger.Printf("images: file di %s", im.Dir())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// streamer registry + Discord bot (runs inside this process, no extra service)
	st, err := streamers.Open(cfg.DataDir)
	if err != nil {
		logger.Fatalf("streamers: %v", err)
	}
	rq, err := streamers.OpenRequests(cfg.DataDir)
	if err != nil {
		logger.Fatalf("streamer requests: %v", err)
	}
	sset, err := streamers.OpenSettings(cfg.DataDir)
	if err != nil {
		logger.Fatalf("streamer settings: %v", err)
	}
	ss := streamers.NewService(st, rq, sset, cfg, oc, web, discord.New(cfg.DiscordToken, cfg.DiscordGuildID), al, logger)
	srv.SetStreamers(ss)
	go ss.Track(ctx)
	// Eclipse Warden: gateway bot (claim channel form + TikTok live announcements)
	if bot, err := warden.Start(ctx, cfg, ss, logger); err != nil {
		logger.Printf("discord bot: %v", err)
	} else if bot == nil {
		logger.Printf("discord bot: not configured (DISCORD_BOT_TOKEN / DISCORD_GUILD_ID)")
	} else {
		srv.SetWarden(bot)
		go srv.WatchGate(ctx)
		go bot.WatchInvites(ctx, al)
	}

	// check the key once at startup (prints its name and universes, never the key itself)
	go func() {
		c, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		k, err := oc.Introspect(c)
		if err != nil {
			logger.Printf("API key check failed: %v", err)
			return
		}
		logger.Printf("API key %q: enabled=%v expired=%v, universes on key: %v", k.Name, k.Enabled, k.Expired, k.UniverseIDs())
	}()

	if cfg.BackupInterval > 0 {
		universes := func() []string {
			if len(cfg.BackupUniverses) > 0 {
				return cfg.BackupUniverses
			}
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return srv.UniverseIDs(c)
		}
		go bk.RunScheduler(ctx, cfg.BackupInterval, universes, logger.Printf)
		logger.Printf("scheduled backups every %s (keep %d per universe)", cfg.BackupInterval, cfg.BackupKeep)
	}

	httpSrv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		httpSrv.Shutdown(sc)
	}()

	logger.Printf("HIHU dashboard API on http://%s  (data: %s, env: %s)", cfg.Listen, cfg.DataDir, cfg.EnvPath)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatalf("listen: %v", err)
	}
}
