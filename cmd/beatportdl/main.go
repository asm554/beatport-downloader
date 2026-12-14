package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/fatih/color"
	"github.com/vbauerster/mpb/v8"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"unspok3n/beatportdl/config"
	"unspok3n/beatportdl/internal/beatport"
)

const (
	configFilename = "beatportdl-config.yml"
	cacheFilename  = "beatportdl-credentials.json"
	errorFilename  = "beatportdl-err.log"
)

type application struct {
	config      *config.AppConfig
	logFile     *os.File
	logWriter   io.Writer
	ctx         context.Context
	wg          sync.WaitGroup
	downloadSem chan struct{}
	globalSem   chan struct{}
	pbp         *mpb.Progress

	urls             []string
	activeFiles      map[string]struct{}
	activeFilesMutex sync.RWMutex
	statsMutex       sync.Mutex
	downloadedCount  int
	skippedPermCount int
	failedCount      int

	bp   *beatport.Beatport
	bs   *beatport.Beatport
	auth *beatport.Auth
}

func main() {
	cfg, cachePath, err := Setup()
	if err != nil {
		fmt.Println(err.Error())
		Pause()
	}

	ctx, cancel := context.WithCancel(context.Background())

	app := &application{
		config:      cfg,
		downloadSem: make(chan struct{}, cfg.MaxDownloadWorkers),
		globalSem:   make(chan struct{}, cfg.MaxGlobalWorkers),
		ctx:         ctx,
		logWriter:   os.Stdout,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

		<-sigCh

		if len(app.urls) > 0 {
			app.LogInfo("Shutdown signal received. Waiting for download workers to finish")
			cancel()

			<-sigCh
		}

		os.Exit(0)
	}()

	if cfg.WriteErrorLog {
		logFilePath, _, err := FindErrorLogFile()
		if err != nil {
			fmt.Println(err.Error())
			Pause()
		}
		f, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
		if err != nil {
			panic(err)
		}
		app.logFile = f
		defer f.Close()
	}

	auth := beatport.NewAuth(cfg.Username, cfg.Password, cachePath)
	bp := beatport.New(beatport.StoreBeatport, cfg.Proxy, auth)
	bs := beatport.New(beatport.StoreBeatsource, cfg.Proxy, auth)

	if cfg.AccessToken != "" {
		if err := auth.LoadCache(); err != nil || auth.AccessToken() != cfg.AccessToken {
			auth.SetTokenPair(cfg.AccessToken, cfg.RefreshToken, cfg.TokenExpiresAt)
			if err := auth.WriteCache(); err != nil {
				app.LogError("beatport", fmt.Errorf("write token cache: %w", err))
			}
		}
	} else if err := auth.EnsureValidToken(bp); err != nil {
		app.FatalError("beatport", err)
	}

	app.bp = bp
	app.bs = bs
	app.auth = auth

	quitFlag := flag.Bool("q", false, "Quit the main loop after finishing")
	trackListModeFlag := flag.Bool("tracklist", false, "Resolve and download tracks from an Artist - Title list")
	trackListFileFlag := flag.String("tracklist-file", "", "Text file containing Artist - Title lines")
	playlistModeFlag := flag.Bool("playlist", false, "Create or fill a Beatport playlist from a track list")
	playlistURLFlag := flag.String("playlist-url", "", "Download a Beatport playlist from its direct URL")
	playlistIDFlag := flag.Int64("playlist-id", 0, "Fill an existing Beatport playlist ID")
	playlistNameFlag := flag.String("playlist-name", "", "Name for a new private Beatport playlist")
	playlistFileFlag := flag.String("playlist-file", "", "Text file containing Artist - Title lines")
	qualityFlag := flag.String("quality", "", "Override download quality: lossless, high, medium, or medium-hls")

	flag.Parse()
	inputArgs := flag.Args()
	if *qualityFlag != "" {
		switch *qualityFlag {
		case "lossless", "high", "medium", "medium-hls":
			app.config.Quality = *qualityFlag
		default:
			app.FatalError("quality", fmt.Errorf("ungültige Qualität: %s", *qualityFlag))
		}
	}

	if *playlistModeFlag {
		if err := app.playlistWizard(*playlistFileFlag, *playlistNameFlag, *playlistIDFlag); err != nil {
			app.FatalError("playlist", err)
		}
		return
	}
	if *trackListModeFlag {
		if err := app.trackListDownloadWizard(*trackListFileFlag, "Trackliste"); err != nil {
			app.FatalError("tracklist", err)
		}
		return
	}
	if playlistURL := strings.TrimSpace(*playlistURLFlag); playlistURL != "" {
		link, err := app.bp.ParseUrl(playlistURL)
		if err != nil {
			app.FatalError("playlist-url", err)
		}
		if link.Type != beatport.PlaylistLink {
			app.FatalError("playlist-url", fmt.Errorf("URL ist keine Beatport-Playlist"))
		}
		app.urls = append(app.urls, playlistURL)
	}

	for _, arg := range inputArgs {
		if strings.HasSuffix(arg, ".txt") {
			app.parseTextFile(arg)
		} else {
			app.urls = append(app.urls, arg)
		}
	}

	for {
		if len(app.urls) == 0 {
			app.mainPrompt()
		}

		app.pbp = mpb.New(mpb.WithAutoRefresh(), mpb.WithOutput(color.Output))
		app.logWriter = app.pbp
		app.activeFiles = make(map[string]struct{}, len(app.urls))
		app.resetRunStats()

		for _, url := range app.urls {
			app.globalWorker(func() {
				if isYouTubeURL(url) {
					app.handleYouTubeMix(url)
					return
				}
				app.handleUrl(url)
			})
		}

		app.wg.Wait()
		app.pbp.Shutdown()
		app.printRunStats()

		if *quitFlag || ctx.Err() != nil {
			break
		}

		app.urls = []string{}
	}
}
