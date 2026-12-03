package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jaylen/factorio-modpackmanager/internal/config"
	"github.com/jaylen/factorio-modpackmanager/internal/pack"
)

func TestShellCompletionGenerationAndDynamicArgs(t *testing.T) {
	// 1. Verify static shell completion generation for all supported shells.
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		cmd := NewRootCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs([]string{"completion", shell})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("fmm completion %s failed: %v", shell, err)
		}
		if out.Len() < 100 || !strings.Contains(out.String(), "fmm") {
			t.Fatalf("fmm completion %s produced unexpected output (%d bytes)", shell, out.Len())
		}
	}

	// 2. Verify dynamic pack + snapshot + config completions using an isolated temp config.
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	t.Setenv("FMM_CONFIG", cfgPath)

	cfg := &config.Config{
		DataDir:         filepath.Join(tmp, "data"),
		FactorioDataDir: filepath.Join(tmp, "factorio"),
		FactorioVersion: "2.1",
		CacheTTLHours:   24,
		LinkMode:        "auto",
		Concurrency:     2,
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	mgr := pack.NewManager(cfg, nil)
	mf, err := mgr.CreatePack("Space Age Run", "2.1", "", true)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := mgr.CreateSnapshot(mf.ID, "pre-test")
	if err != nil {
		t.Fatal(err)
	}

	// Dynamic pack ID completion: `fmm __complete pack info ""`
	runComplete := func(args ...string) string {
		t.Helper()
		cmd := NewRootCommand()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(append([]string{"__complete"}, args...))
		if err := cmd.Execute(); err != nil {
			t.Fatalf("__complete %v failed: %v", args, err)
		}
		return out.String()
	}

	packOut := runComplete("pack", "info", "")
	if !strings.Contains(packOut, mf.ID+"\t") {
		t.Fatalf("expected pack ID %q in completion output, got:\n%s", mf.ID, packOut)
	}

	snapOut := runComplete("snapshot", "restore", mf.ID, "")
	if !strings.Contains(snapOut, snap.ID+"\t") {
		t.Fatalf("expected snapshot ID %q in completion output, got:\n%s", snap.ID, snapOut)
	}

	cfgKeyOut := runComplete("config", "set", "")
	if !strings.Contains(cfgKeyOut, "link-mode\t") {
		t.Fatalf("expected config key link-mode in completion output, got:\n%s", cfgKeyOut)
	}

	cfgValOut := runComplete("config", "set", "link-mode", "")
	if !strings.Contains(cfgValOut, "reflink\t") {
		t.Fatalf("expected link-mode value reflink in completion output, got:\n%s", cfgValOut)
	}
}
