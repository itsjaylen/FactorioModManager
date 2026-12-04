package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
	"github.com/jaylen/factorio-modpackmanager/internal/portal"
	"github.com/jaylen/factorio-modpackmanager/internal/web"
)

// APIResponse is returned over Wails IPC to the Svelte frontend.
type APIResponse struct {
	Status int    `json:"status"`
	Body   string `json:"body"`
}

// DesktopApp bridges the Wails desktop window to FMM's shared Go HTTP/API layer in-process.
type DesktopApp struct {
	ctx     context.Context
	cfg     *config.Config
	cache   *portal.Cache
	webSrv  *web.Server
	handler http.Handler
}

func newDesktopApp(cfg *config.Config) (*DesktopApp, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	cache, err := portal.OpenCache(cfg.CacheDBPath())
	if err != nil {
		return nil, err
	}
	client := portal.NewClient()
	svc := portal.NewService(client, cache, time.Duration(cfg.CacheTTLHours)*time.Hour)
	mgr := pack.NewManager(cfg, svc)
	srv := web.NewServer(mgr)

	return &DesktopApp{
		cfg:     cfg,
		cache:   cache,
		webSrv:  srv,
		handler: srv.Handler(),
	}, nil
}

func (a *DesktopApp) startup(ctx context.Context) {
	a.ctx = ctx
	a.webSrv.SetJobListener(func(st web.JobState) {
		if a.ctx != nil {
			wailsruntime.EventsEmit(a.ctx, "fmm:job", st)
		}
	})
	a.webSrv.StartAutoSync(ctx)
}

func (a *DesktopApp) shutdown(_ context.Context) {
	a.webSrv.SetJobListener(nil)
	if a.cache != nil {
		_ = a.cache.Close()
	}
}

// APIRequest executes any FMM REST API call directly in-process over Wails IPC
// (zero open TCP ports, zero CORS issues, full POST/DELETE JSON support on all WebViews).
func (a *DesktopApp) APIRequest(method, urlPath, bodyJSON string) APIResponse {
	var bodyReader *bytes.Reader
	if bodyJSON != "" {
		bodyReader = bytes.NewReader([]byte(bodyJSON))
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, urlPath, bodyReader)
	if bodyJSON != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if os.Getenv("FMM_DESKTOP_DEBUG") == "1" {
		fmt.Fprintf(os.Stderr, "[fmm-desktop] IPC %s %s -> %d (%d bytes)\n", method, urlPath, rec.Code, rec.Body.Len())
	}
	return APIResponse{
		Status: rec.Code,
		Body:   rec.Body.String(),
	}
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load FMM config: %v\n", err)
		os.Exit(1)
	}

	// Work around WebKitGTK 4.1 blank/black window bug on Linux Wayland (configurable via desktop.disable_dmabuf_renderer).
	if runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "" && cfg.Desktop.IsDisableDMABUF() {
		if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
			_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
		}
	}

	app, err := newDesktopApp(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize FMM: %v\n", err)
		os.Exit(1)
	}

	debugMode := os.Getenv("FMM_DESKTOP_DEBUG") == "1" || cfg.Desktop.IsDebugInspector()
	logLvl := logger.ERROR
	if debugMode {
		logLvl = logger.DEBUG
	}

	startState := options.Normal
	switch cfg.Desktop.EffectiveStartState() {
	case "maximised":
		startState = options.Maximised
	case "fullscreen":
		startState = options.Fullscreen
	}

	err = wails.Run(&options.App{
		Title:            "FMM — Factorio ModPack Manager",
		Width:            cfg.Desktop.EffectiveWidth(),
		Height:           cfg.Desktop.EffectiveHeight(),
		MinWidth:         0,
		MinHeight:        0,
		MaxWidth:         16384,
		MaxHeight:        16384,
		WindowStartState: startState,
		Frameless:        cfg.Desktop.IsFrameless(),
		LogLevel:         logLvl,
		BackgroundColour: &options.RGBA{R: 34, G: 31, B: 36, A: 255},
		AssetServer: &assetserver.Options{
			Assets:  web.StaticFS(),
			Handler: app.handler,
		},
		OnStartup: app.startup,
		OnDomReady: func(_ context.Context) {
			if cfg.Desktop.IsClearWaylandHints() {
				clearWaylandGeometryHints()
			}
		},
		OnShutdown: app.shutdown,
		Bind: []any{
			app,
		},
		Debug: options.Debug{
			OpenInspectorOnStartup: debugMode,
		},
		Linux: &linux.Options{
			WindowIsTranslucent: false,
			WebviewGpuPolicy:    linux.WebviewGpuPolicyAlways,
			ProgramName:         "fmm-desktop",
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "FMM Desktop error: %v\n", err)
		os.Exit(1)
	}
}
