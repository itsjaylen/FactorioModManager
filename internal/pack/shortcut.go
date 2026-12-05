package pack

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ShortcutResult describes a created OS launcher shortcut for a modpack.
type ShortcutResult struct {
	Path     string `json:"path"`
	Target   string `json:"target"` // "applications" or "desktop"
	Platform string `json:"platform"`
}

// resolveFMMCLIExecutable locates the `fmm` CLI binary for launcher shortcuts.
// When called from `fmm-desktop`, prefers a sibling `fmm` binary in the same directory
// or on PATH before falling back to os.Executable().
func resolveFMMCLIExecutable() string {
	exe, err := os.Executable()
	if err == nil && exe != "" {
		base := strings.ToLower(filepath.Base(exe))
		if base == "fmm" || base == "fmm.exe" {
			return exe
		}
		siblingName := "fmm"
		if runtime.GOOS == "windows" {
			siblingName = "fmm.exe"
		}
		sibling := filepath.Join(filepath.Dir(exe), siblingName)
		if st, serr := os.Stat(sibling); serr == nil && !st.IsDir() {
			return sibling
		}
	}
	if p, lerr := exec.LookPath("fmm"); lerr == nil && p != "" {
		return p
	}
	if exe != "" {
		return exe
	}
	return "fmm"
}

// CreatePackShortcut writes an OS-native launcher shortcut that runs `fmm pack launch <id>`.
// target may be "applications" (default on Linux: ~/.local/share/applications) or "desktop" (~/Desktop).
func (m *Manager) CreatePackShortcut(packID, target string) (*ShortcutResult, error) {
	mf, err := m.LoadManifest(packID)
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil, fmt.Errorf("cannot determine home directory: %w", err)
	}
	fmmBin := resolveFMMCLIExecutable()
	t := strings.ToLower(strings.TrimSpace(target))
	if t != "desktop" {
		t = "applications"
	}

	switch runtime.GOOS {
	case "windows":
		desktopDir := filepath.Join(home, "Desktop")
		if err := os.MkdirAll(desktopDir, 0o755); err != nil {
			return nil, err
		}
		fname := fmt.Sprintf("Factorio - %s.bat", sanitizeShortcutFilename(mf.Name))
		outPath := filepath.Join(desktopDir, fname)
		content := fmt.Sprintf("@echo off\r\nstart \"\" \"%s\" pack launch %s\r\n", fmmBin, mf.ID)
		if err := os.WriteFile(outPath, []byte(content), 0o755); err != nil {
			return nil, fmt.Errorf("write Windows shortcut: %w", err)
		}
		return &ShortcutResult{Path: outPath, Target: "desktop", Platform: "windows"}, nil

	case "darwin":
		desktopDir := filepath.Join(home, "Desktop")
		if err := os.MkdirAll(desktopDir, 0o755); err != nil {
			return nil, err
		}
		fname := fmt.Sprintf("Factorio - %s.command", sanitizeShortcutFilename(mf.Name))
		outPath := filepath.Join(desktopDir, fname)
		content := fmt.Sprintf("#!/usr/bin/env bash\nexec %q pack launch %q\n", fmmBin, mf.ID)
		if err := os.WriteFile(outPath, []byte(content), 0o755); err != nil {
			return nil, fmt.Errorf("write macOS shortcut: %w", err)
		}
		return &ShortcutResult{Path: outPath, Target: "desktop", Platform: "darwin"}, nil

	default:
		var outDir string
		if t == "desktop" {
			outDir = filepath.Join(home, "Desktop")
		} else {
			xdgData := os.Getenv("XDG_DATA_HOME")
			if xdgData == "" {
				xdgData = filepath.Join(home, ".local", "share")
			}
			outDir = filepath.Join(xdgData, "applications")
		}
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return nil, fmt.Errorf("create shortcut directory: %w", err)
		}
		iconVal := "applications-games"
		if iconPath, _, _ := m.PackIconPath(mf.ID); iconPath != "" {
			iconVal = iconPath
		}
		outPath := filepath.Join(outDir, fmt.Sprintf("fmm-%s.desktop", mf.ID))
		cleanName := strings.ReplaceAll(strings.ReplaceAll(mf.Name, "\n", " "), "\r", " ")
		execLine := fmt.Sprintf("%q pack launch %s", fmmBin, mf.ID)
		content := strings.Join([]string{
			"[Desktop Entry]",
			"Type=Application",
			"Version=1.0",
			fmt.Sprintf("Name=%s (Factorio)", cleanName),
			fmt.Sprintf("Comment=Launch Factorio modpack %s via FMM", cleanName),
			fmt.Sprintf("Exec=%s", execLine),
			fmt.Sprintf("Icon=%s", iconVal),
			"Terminal=false",
			"Categories=Game;",
			"StartupNotify=true",
			"",
		}, "\n")
		if err := os.WriteFile(outPath, []byte(content), 0o755); err != nil {
			return nil, fmt.Errorf("write .desktop shortcut: %w", err)
		}
		return &ShortcutResult{Path: outPath, Target: t, Platform: "linux"}, nil
	}
}

func sanitizeShortcutFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "modpack"
	}
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "-", "?", "", "\"", "", "<", "", ">", "", "|", "")
	out := strings.TrimSpace(replacer.Replace(name))
	if out == "" {
		return "modpack"
	}
	return out
}
