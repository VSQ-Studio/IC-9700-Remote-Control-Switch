package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed frontend/dist
var assets embed.FS

func main() {
	if hasArg("--mod-level") {
		if err := runModLevelWindow(); err != nil {
			panic(err)
		}
		return
	}
	if hasArg("--preamp") {
		if err := runPreampWindow(); err != nil {
			panic(err)
		}
		return
	}
	if hasArg("--sat") {
		if err := runSatelliteWindow(); err != nil {
			panic(err)
		}
		return
	}
	if err := runMainWindow(); err != nil {
		panic(err)
	}
}

func runMainWindow() error {
	application := NewApp()
	return wails.Run(&options.App{
		Title:            "IC-9700 Remote Audio Control",
		Width:            1180,
		Height:           800,
		MinWidth:         720,
		MinHeight:        480,
		Frameless:        false,
		DisableResize:    false,
		BackgroundColour: &options.RGBA{R: 12, G: 17, B: 24, A: 255},
		OnStartup:        application.startup,
		OnShutdown:       application.shutdown,
		Assets:           assets,
		Bind: []interface{}{
			application,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
}

type SatelliteShell struct {
	ctx context.Context
}

func (s *SatelliteShell) startup(ctx context.Context) {
	s.ctx = ctx
}

func (s *SatelliteShell) Close() {
	if s.ctx != nil {
		runtime.Quit(s.ctx)
	}
}

// SetUIScale resizes the native SAT window frame and its client area together.
func (s *SatelliteShell) SetUIScale(scale int) {
	if scale != 125 {
		scale = 100
	}
	if s.ctx != nil {
		runtime.WindowSetSize(s.ctx, 680*scale/100, 460*scale/100)
	}
}

func runSatelliteWindow() error {
	port, token, theme, scale, err := satelliteArgs()
	if err != nil {
		return err
	}

	shell := &SatelliteShell{}
	handler, err := satelliteAssetHandler(port, token, theme, scale)
	if err != nil {
		return err
	}

	return wails.Run(&options.App{
		Title:         "IC-9700 SAT",
		Width:         680 * scale / 100,
		Height:        460 * scale / 100,
		DisableResize: false,
		StartHidden:   true,
		AssetsHandler: handler,
		OnStartup:     shell.startup,
		OnDomReady: func(ctx context.Context) {
			runtime.WindowSetTitle(ctx, "IC-9700 SAT")
			runtime.WindowCenter(ctx)
			// The helper is created hidden. Only after the SAT page is ready do we
			// briefly promote it to the foreground so the first open is visible
			// without exposing an unpainted/blank window. The user's persistent
			// Always-On-Top choice is controlled from the SAT page afterwards.
			runtime.WindowSetAlwaysOnTop(ctx, true)
			runtime.WindowShow(ctx)
			runtime.WindowSetAlwaysOnTop(ctx, false)
		},
		Bind: []interface{}{
			shell,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
}

type PreampShell struct {
	ctx context.Context
}

func (s *PreampShell) startup(ctx context.Context) {
	s.ctx = ctx
}

func (s *PreampShell) Close() {
	if s.ctx != nil {
		runtime.Quit(s.ctx)
	}
}

func (s *PreampShell) SetUIScale(scale int) {
	if scale != 125 {
		scale = 100
	}
	if s.ctx != nil {
		runtime.WindowSetSize(s.ctx, 720*scale/100, 470*scale/100)
	}
}

func runPreampWindow() error {
	port, token, theme, scale, err := preampArgs()
	if err != nil {
		return err
	}
	shell := &PreampShell{}
	handler, err := preampAssetHandler(port, token, theme, scale)
	if err != nil {
		return err
	}
	return wails.Run(&options.App{
		Title:         "IC-9700 / IC-705 PREAMP",
		Width:         720 * scale / 100,
		Height:        470 * scale / 100,
		DisableResize: false,
		StartHidden:   true,
		AssetsHandler: handler,
		OnStartup:     shell.startup,
		OnDomReady: func(ctx context.Context) {
			runtime.WindowSetTitle(ctx, "IC-9700 / IC-705 PREAMP")
			runtime.WindowCenter(ctx)
			// Match SAT activation: only show after the page is ready, then
			// briefly promote the window so it opens in the foreground.
			runtime.WindowSetAlwaysOnTop(ctx, true)
			runtime.WindowShow(ctx)
			runtime.WindowSetAlwaysOnTop(ctx, false)
		},
		Bind: []interface{}{shell},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
}

type ModLevelShell struct {
	ctx context.Context
}

func (s *ModLevelShell) startup(ctx context.Context) {
	s.ctx = ctx
}

func (s *ModLevelShell) Close() {
	if s.ctx != nil {
		runtime.Quit(s.ctx)
	}
}

func (s *ModLevelShell) SetUIScale(scale int) {
	if scale != 125 {
		scale = 100
	}
	if s.ctx != nil {
		runtime.WindowSetSize(s.ctx, 680*scale/100, 400*scale/100)
	}
}

func runModLevelWindow() error {
	port, token, theme, scale, err := modLevelArgs()
	if err != nil {
		return err
	}
	shell := &ModLevelShell{}
	handler, err := modLevelAssetHandler(port, token, theme, scale)
	if err != nil {
		return err
	}
	return wails.Run(&options.App{
		Title:         "IC-9700 / IC-705 MOD LEVEL",
		Width:         680 * scale / 100,
		Height:        400 * scale / 100,
		DisableResize: false,
		StartHidden:   true,
		AssetsHandler: handler,
		OnStartup:     shell.startup,
		OnDomReady: func(ctx context.Context) {
			runtime.WindowSetTitle(ctx, "IC-9700 / IC-705 MOD LEVEL")
			runtime.WindowCenter(ctx)
			// Match SAT activation: only show after the page is ready, then
			// briefly promote the window so it opens in the foreground.
			runtime.WindowSetAlwaysOnTop(ctx, true)
			runtime.WindowShow(ctx)
			runtime.WindowSetAlwaysOnTop(ctx, false)
		},
		Bind: []interface{}{shell},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
	})
}

func modLevelAssetHandler(port int, token, theme string, scale int) (http.Handler, error) {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("open MOD Level assets: %w", err)
	}
	fileServer := http.FileServer(http.FS(dist))
	configScript := fmt.Sprintf(
		"<script>window.__MOD_LEVEL_CONFIG__={port:%d,token:%s,theme:%s,scale:%d};</script>",
		port, strconv.Quote(token), strconv.Quote(theme), scale,
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" || path == "modlevel.html" {
			data, readErr := fs.ReadFile(dist, "modlevel.html")
			if readErr != nil {
				http.Error(w, readErr.Error(), http.StatusInternalServerError)
				return
			}
			html := strings.Replace(string(data), "</head>", configScript+"</head>", 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(html))
			return
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}

func modLevelArgs() (int, string, string, int, error) {
	fs := flag.NewFlagSet("mod-level", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	_ = fs.Bool("mod-level", false, "run the MOD Level helper window")
	port := fs.Int("rpc-port", 0, "main process MOD Level RPC port")
	token := fs.String("rpc-token", "", "main process MOD Level RPC token")
	theme := fs.String("theme", "day", "UI theme")
	scale := fs.Int("ui-scale", 100, "UI scale (100 or 125)")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return 0, "", "", 100, err
	}
	if *port <= 0 || *port > 65535 {
		return 0, "", "", 100, fmt.Errorf("invalid MOD Level RPC port: %d", *port)
	}
	if *token == "" {
		return 0, "", "", 100, fmt.Errorf("missing MOD Level RPC token")
	}
	if *theme != "dark" {
		*theme = "day"
	}
	if *scale != 125 {
		*scale = 100
	}
	return *port, *token, *theme, *scale, nil
}

func preampAssetHandler(port int, token, theme string, scale int) (http.Handler, error) {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("open embedded preamp assets: %w", err)
	}
	fileServer := http.FileServer(http.FS(dist))
	configScript := fmt.Sprintf(
		"<script>window.__PREAMP_CONFIG__={port:%d,token:%s,theme:%s,scale:%d};</script>",
		port, strconv.Quote(token), strconv.Quote(theme), scale,
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" || path == "preamp.html" {
			data, readErr := fs.ReadFile(dist, "preamp.html")
			if readErr != nil {
				http.Error(w, readErr.Error(), http.StatusInternalServerError)
				return
			}
			html := strings.Replace(string(data), "</head>", configScript+"</head>", 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(html))
			return
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}

func preampArgs() (int, string, string, int, error) {
	fs := flag.NewFlagSet("preamp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	_ = fs.Bool("preamp", false, "run the preamp helper window")
	port := fs.Int("rpc-port", 0, "main process preamp RPC port")
	token := fs.String("rpc-token", "", "main process preamp RPC token")
	theme := fs.String("theme", "day", "UI theme")
	scale := fs.Int("ui-scale", 100, "UI scale (100 or 125)")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return 0, "", "", 100, err
	}
	if *port <= 0 || *port > 65535 {
		return 0, "", "", 100, fmt.Errorf("invalid preamp RPC port: %d", *port)
	}
	if *token == "" {
		return 0, "", "", 100, fmt.Errorf("missing preamp RPC token")
	}
	if *theme != "dark" {
		*theme = "day"
	}
	if *scale != 125 {
		*scale = 100
	}
	return *port, *token, *theme, *scale, nil
}

func satelliteAssetHandler(port int, token, theme string, scale int) (http.Handler, error) {
	dist, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		return nil, fmt.Errorf("open embedded SAT assets: %w", err)
	}
	fileServer := http.FileServer(http.FS(dist))
	configScript := fmt.Sprintf(
		"<script>window.__SAT_CONFIG__={port:%d,token:%s,theme:%s,scale:%d};</script>",
		port, strconv.Quote(token), strconv.Quote(theme), scale,
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" || path == "sat.html" {
			data, readErr := fs.ReadFile(dist, "sat.html")
			if readErr != nil {
				http.Error(w, readErr.Error(), http.StatusInternalServerError)
				return
			}
			html := strings.Replace(string(data), "</head>", configScript+"</head>", 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(html))
			return
		}
		fileServer.ServeHTTP(w, r)
	}), nil
}

func hasArg(name string) bool {
	for _, arg := range os.Args[1:] {
		if arg == name {
			return true
		}
	}
	return false
}

func satelliteArgs() (int, string, string, int, error) {
	fs := flag.NewFlagSet("sat", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	_ = fs.Bool("sat", false, "run the SAT helper window")
	port := fs.Int("rpc-port", 0, "main process SAT RPC port")
	token := fs.String("rpc-token", "", "main process SAT RPC token")
	theme := fs.String("theme", "day", "UI theme")
	scale := fs.Int("ui-scale", 100, "UI scale (100 or 125)")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return 0, "", "", 100, err
	}
	if *port <= 0 || *port > 65535 {
		return 0, "", "", 100, fmt.Errorf("invalid SAT RPC port: %d", *port)
	}
	if *token == "" {
		return 0, "", "", 100, fmt.Errorf("missing SAT RPC token")
	}
	if *theme != "dark" {
		*theme = "day"
	}
	if *scale != 125 {
		*scale = 100
	}
	return *port, *token, *theme, *scale, nil
}

// Keep strconv linked in builds where future platform-specific argument
// handling is added without changing the command-line contract.
var _ = strconv.IntSize
