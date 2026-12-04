//go:build !noweb

package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/web"
)

const webUIIncluded = true

func newWebCmd() *cobra.Command {
	var addr string
	var noOpen bool
	var noThumbCache bool
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Launch the optional built-in localhost Web UI in your browser",
		Long:  "Starts an embedded localhost HTTP server providing a graphical browser UI for managing modpacks, dependency graphs, snapshots, presets, mod-settings.dat, and the Mod Cache Pool.",
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := initApp()
			if err != nil {
				return err
			}
			defer app.Close()

			listenAddr := app.cfg.Web.EffectiveAddr()
			if cmd.Flags().Changed("addr") {
				listenAddr = addr
			}
			openBrowser := app.cfg.Web.IsOpenBrowser()
			if noOpen {
				openBrowser = false
			}
			if noThumbCache {
				f := false
				app.cfg.Web.CacheThumbnails = &f
			}

			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			srv := web.NewServer(app.mgr)
			return srv.ListenAndServe(ctx, listenAddr, openBrowser)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "127.0.0.1:4777", "Local address and port to listen on (overrides web.addr in config)")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Do not automatically open the Web UI in your default browser")
	cmd.Flags().BoolVar(&noThumbCache, "no-thumb-cache", false, "Disable local disk caching of Mod Portal thumbnails for this session")
	return cmd
}

func printThumbnailCacheStats(cfg *config.Config) {
	th := web.NewThumbnailCache(cfg.ThumbnailsDir(), cfg.Web.EffectiveThumbnailCacheBytes()).Stats()
	fmt.Printf("Thumbnail Cache:   %d image(s), %s (enabled: %v, cap: %d MiB, dir: %s)\n",
		th.Count, formatBytes(th.Bytes), cfg.Web.IsCacheThumbnails(), cfg.Web.EffectiveThumbnailCacheMB(), th.Dir)
}

func clearThumbnailCache(cfg *config.Config) (int, int64, error) {
	tc := web.NewThumbnailCache(cfg.ThumbnailsDir(), cfg.Web.EffectiveThumbnailCacheBytes())
	return tc.Clear()
}
