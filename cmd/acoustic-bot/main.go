// Command acoustic-bot runs a Host: the API, the web UI and the
// Instances.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/audio"
	"github.com/AckermannM/acoustic-bot/internal/blob"
	"github.com/AckermannM/acoustic-bot/internal/chat"
	"github.com/AckermannM/acoustic-bot/internal/config"
	"github.com/AckermannM/acoustic-bot/internal/downloads"
	"github.com/AckermannM/acoustic-bot/internal/egress"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/fluxer"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/linkjobs"
	"github.com/AckermannM/acoustic-bot/internal/mail"
	"github.com/AckermannM/acoustic-bot/internal/server"
	"github.com/AckermannM/acoustic-bot/internal/sinusbot"
	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/streams"
	"github.com/AckermannM/acoustic-bot/internal/ts3"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
	"github.com/AckermannM/acoustic-bot/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: acoustic-bot [command]

commands:
  serve        run the Host (default)
  healthcheck  exit 0 if the running Host's /api/v1/health is OK
  import       import sinusbot --data <copy> --config <config.ini> [--dry-run]:
               import a SinusBot Library from a copy of its data
               (--check instead checks the copy, read-only)
  export       export --out <folder>: write the Library's audio, a JSON
               manifest and a database dump without secrets into a folder
  version      print the version
`

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	case "import":
		err = runImport(context.Background(), productionImportEnv, os.Args[2:], os.Stdout)
	case "export":
		err = runExport(context.Background(), os.LookupEnv, os.Args[2:], os.Stdout)
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "acoustic-bot:", err)
		if errors.As(err, new(usageError)) {
			if cmd == "export" {
				fmt.Fprint(os.Stderr, exportUsage)
			} else {
				fmt.Fprint(os.Stderr, importUsage)
			}
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func serve() error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(log)

	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close()
	blobs, err := blob.Open(filepath.Join(cfg.DataDir, "blobs"), filepath.Join(cfg.DataDir, "staging"))
	if err != nil {
		return err
	}

	// The chat commands play on the Instances, which pass them their chat,
	// and the Instances open Streams with links and wait for playlist
	// saves: all are set before any Instance connects.
	var commands *chat.Router
	var links *streams.Streamer
	var jobs *linkjobs.Jobs
	streamCache, err := streams.OpenCache(filepath.Join(cfg.DataDir, "stream-cache"))
	if err != nil {
		return err
	}
	library := instance.Library{Store: db, TrackPath: blobs.Path}
	instances := instance.NewManager(instance.Options{
		Platforms: voice.Platforms{
			voice.TeamSpeak3: ts3.Platform{Log: log},
			voice.Fluxer:     fluxer.Platform{Log: log},
		},
		Log:      log,
		Store:    db,
		Fallback: library.Fallback,
		Chat: func(ctx context.Context, id int64, m voice.Message) string {
			return commands.Handle(ctx, id, m)
		},
		OpenStream: func(ctx context.Context, t instance.Track, from time.Duration) (io.ReadCloser, error) {
			return links.Open(ctx, t, from)
		},
		// A Stream is fetched ahead, a pending item saved ahead.
		Upcoming: func(t instance.Track) {
			links.Upcoming(t)
			jobs.Upcoming(t)
		},
		AwaitPending: func(ctx context.Context, t instance.Track) (instance.Track, error) {
			return jobs.AwaitPending(ctx, t)
		},
		// An Instance that gave up, after a ban for example, stays
		// disconnected after a restart too.
		OnGiveUp: func(id int64, _ error) {
			if err := db.SetInstanceConnected(context.Background(), id, false); err != nil {
				log.Error("mark Instance disconnected", "instance", id, "err", err)
			}
		},
	})
	go pruneActivity(ctx, db, log)

	// The Egresses' tunnels, and the proxy yt-dlp reaches them through. It
	// listens on a free loopback port: nothing outside the Host uses it.
	egresses := egress.NewHub(egress.Options{
		Log: log,
		Traffic: func(id, up, down int64) {
			if err := db.AddEgressTraffic(context.Background(), id, up, down, time.Now()); err != nil && !errors.Is(err, store.ErrNotFound) {
				log.Error("record Egress traffic", "egress", id, "err", err)
			}
		},
	})
	defer egresses.Close()
	if err := egresses.ListenProxy(ctx, "127.0.0.1:0"); err != nil {
		return err
	}
	// Whether each optional feature is on (ADR-0004).
	switches := feature.New(db, cfg.Features)
	// While the Egress Feature switch is off, yt-dlp jobs go direct.
	router := egress.NewRouter(egress.RouterOptions{Store: db, Hub: egresses, Features: switches.On, Log: log})

	// yt-dlp updates itself into the data volume; the yt-dlp there comes
	// first on the PATH, ahead of the image's.
	ytdlpUpdater := ytdlp.NewUpdater(ytdlp.Options{
		Dir:      filepath.Join(cfg.DataDir, "yt-dlp"),
		Env:      ytdlp.Python{},
		Store:    db,
		Router:   router.Routes(),
		Features: switches.On,
		Log:      log,
	})
	if err := os.Setenv("PATH", ytdlpUpdater.BinDir()+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		return err
	}
	// Whether the yt-dlp in use runs and can solve YouTube's JS
	// challenges are Host problems the server warns of as it starts, so
	// look before it does.
	ytdlpUpdater.CheckInUse(ctx)
	go ytdlpUpdater.Run(ctx)

	// YouTube cookies, if an Owner gives some, go to every yt-dlp run.
	cookies := ytdlp.Cookies{Path: filepath.Join(cfg.DataDir, "cookies", "youtube.txt")}
	program := ytdlp.Program{Cookies: cookies}

	// Links play as Streams through the requester's Egress, into the
	// Stream cache.
	links = streams.New(streams.Options{
		Router: router.Routes(),
		YTDLP:  program,
		Cache:  streamCache,
		Limits: func(ctx context.Context) (streams.Limits, error) {
			l, err := db.StreamCacheLimits(ctx)
			return streams.Limits{MaxAge: time.Duration(l.MaxAgeDays) * 24 * time.Hour, MaxBytes: int64(l.MaxGB * 1e9)}, err
		},
		PlaylistMax: db.LinkPlaylistMax,
		Log:         log,
	})
	go links.PruneEvery(ctx, time.Hour)
	// Links are saved to the Library through the requester's Egress too;
	// the Stream that plays from the Stream cache.
	downloadDir := filepath.Join(cfg.DataDir, "downloads")
	// What an interrupted download left behind.
	if err := os.RemoveAll(downloadDir); err != nil {
		return err
	}
	saver := downloads.New(downloads.Options{
		Store:  db,
		Blobs:  blobs,
		Probe:  audio.Probe,
		Router: router.Routes(),
		YTDLP:  program,
		Cached: links.Cached,
		Dir:    downloadDir,
		// Switched off, it starts no more downloads.
		Features: switches.On,
		Log:      log,
	})
	// Every link request, from chat or the web, runs as a Link job.
	jobs = linkjobs.New(linkjobs.Options{Streams: links, Saves: saver, Queue: instances, Playable: library.Playable, Log: log})
	commands = chat.New(chat.Options{
		Store:     db,
		SourceURL: cfg.SourceURL,
		PublicURL: cfg.PublicURL,
		Log:       log,
		Player:    instances,
		TrackPath: blobs.Path,
		Jobs:      jobs,
		Features:  switches.On,
		Forced:    cfg.Features,
		Later: func(ctx context.Context, id int64, m voice.Message, text string) {
			if err := instances.Reply(ctx, id, m, text); err != nil {
				log.Warn("couldn't answer in chat", "instance", id, "err", err)
			}
		},
		Whisper: func(ctx context.Context, id int64, to voice.Speaker, text string) error {
			return instances.Reply(ctx, id, voice.Message{From: to, Private: true}, text)
		},
	})
	if err := resumeInstances(ctx, db, instances); err != nil {
		return err
	}

	srv := &http.Server{
		Addr: cfg.Listen,
		Handler: server.New(server.Options{
			Store:       db,
			Instances:   instances,
			Blobs:       blobs,
			Probe:       audio.Probe,
			Cover:       audio.Cover,
			Egresses:    egresses,
			Routes:      router.Routes(),
			EgressCheck: egress.Check,
			Jobs:        jobs,
			Downloads:   saver,
			Cookies:     cookies,
			UI:          web.UI(),
			Version:     version,
			SourceURL:   cfg.SourceURL,
			PublicURL:   cfg.PublicURL,
			SMTP:        cfg.SMTP,
			Mail:        mail.SMTP{},
			// The SinusBot importer saves its reports there.
			ImportReports: filepath.Join(cfg.DataDir, sinusbot.ReportsDir),
			YtDlp:         ytdlpUpdater,
			Features:      cfg.Features,
			// Host problems that start with the Host are warned of here.
			Log: log,
		}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("acoustic-bot started", "version", version, "listen", cfg.Listen, "data_dir", cfg.DataDir)
	feature.LogForced(log, cfg.Features)
	if cfg.PublicURL == "" {
		log.Warn("ACOUSTIC_BOT_PUBLIC_URL is not set: email and the reset links sent in chat are off")
	}

	var serveErr error
	select {
	case serveErr = <-errc:
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// Leave the Voice servers first: an Instance that just vanishes leaves
	// a ghost session, and the restarted Host would meet error 521.
	instances.Shutdown(shutdownCtx)
	if serveErr != nil {
		return serveErr
	}
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// resumeInstances connects the Instances that were connected when the Host
// last stopped.
func resumeInstances(ctx context.Context, db *store.Store, m *instance.Manager) error {
	all, err := db.Instances(ctx)
	if err != nil {
		return fmt.Errorf("list Instances: %w", err)
	}
	for _, in := range all {
		if in.Connected {
			m.Restore(in)
			m.Connect(in.ID, instance.Config(in))
		}
	}
	return nil
}

// activityPruneEvery is how often entries older than the activity log's
// retention, and Egress usage older than 30 days, are deleted.
const activityPruneEvery = time.Hour

// pruneActivity deletes old activity log entries and Egress usage now and
// every activityPruneEvery until ctx ends.
func pruneActivity(ctx context.Context, db *store.Store, log *slog.Logger) {
	tick := time.NewTicker(activityPruneEvery)
	defer tick.Stop()
	for {
		if err := db.PruneActivity(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Error("prune the activity log", "err", err)
		}
		if err := db.PruneEgressUses(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Error("prune the Egress usage log", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func healthcheck() error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return fmt.Errorf("ACOUSTIC_BOT_LISTEN: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := "http://" + net.JoinHostPort("127.0.0.1", port) + "/api/v1/health"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health: %s", res.Status)
	}
	return nil
}
