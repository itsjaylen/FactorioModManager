//go:build noweb

package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
)

const webUIIncluded = false

func newWebCmd() *cobra.Command {
	return nil
}

func printThumbnailCacheStats(_ *config.Config) {}

func clearThumbnailCache(_ *config.Config) (int, int64, error) {
	return 0, 0, fmt.Errorf("thumbnail cache is only available in the AIO build (built with -tags noweb)")
}
