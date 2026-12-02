//go:build !windows

package steampath

import (
	"path/filepath"

	"github.com/adrg/xdg"
)

func getLibraryfoldersVDFPath() (string, error) {
	return filepath.Join(xdg.DataHome, "Steam", "steamapps", "libraryfolders.vdf"), nil
}
