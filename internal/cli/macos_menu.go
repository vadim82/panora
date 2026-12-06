package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

func macOSMenuPath(executable string) string {
	directory := filepath.Dir(executable)
	contents := filepath.Dir(directory)
	if filepath.Base(executable) != "panora" || filepath.Base(directory) != "MacOS" ||
		filepath.Base(contents) != "Contents" || filepath.Ext(filepath.Dir(contents)) != ".app" {
		return ""
	}
	return filepath.Join(contents, "Helpers", "Panora Menu.app", "Contents", "MacOS", "panora-menu")
}

func installedMacOSMenu(socket string, log io.Writer) func(context.Context, string) {
	executable, err := os.Executable()
	if err != nil {
		return nil
	}
	return installedDesktopMenu(macOSMenuPath(executable), socket, log)
}
