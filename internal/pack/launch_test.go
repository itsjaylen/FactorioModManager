package pack

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func makeFakeSteamFactorioTree(t *testing.T) (shimPath, x64BinPath, arm64BinPath string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Steam", "steamapps", "common", "Factorio")
	x64Dir := filepath.Join(root, "bin", "x64")
	x64RealDir := filepath.Join(root, "bin", "x64_")
	arm64Dir := filepath.Join(root, "bin", "arm64")
	for _, d := range []string{x64Dir, x64RealDir, arm64Dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	shimPath = filepath.Join(x64Dir, "factorio")
	shimContent := "#!/bin/bash\nexec \"$SCRIPT_DIR/../x64_/factorio\" \"$@\"\n"
	if err := os.WriteFile(shimPath, []byte(shimContent), 0o755); err != nil {
		t.Fatalf("write shim: %v", err)
	}
	x64BinPath = filepath.Join(x64RealDir, "factorio")
	if err := os.WriteFile(x64BinPath, []byte("\x7fELFfake-binary"), 0o755); err != nil {
		t.Fatalf("write x64 binary: %v", err)
	}
	arm64BinPath = filepath.Join(arm64Dir, "factorio")
	if err := os.WriteFile(arm64BinPath, []byte("\x7fELFfake-arm64"), 0o755); err != nil {
		t.Fatalf("write arm64 binary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(x64RealDir, "libsteam_api.so"), []byte("steam"), 0o755); err != nil {
		t.Fatalf("write libsteam_api.so: %v", err)
	}
	return shimPath, x64BinPath, arm64BinPath
}

func fakeStat(missing map[string]bool) func(string) (os.FileInfo, error) {
	return func(p string) (os.FileInfo, error) {
		if missing[p] {
			return nil, os.ErrNotExist
		}
		return os.Stat(p)
	}
}

func fakeLookPath(bins map[string]string) func(string) (string, error) {
	return func(name string) (string, error) {
		if p, ok := bins[name]; ok {
			return p, nil
		}
		return "", errors.New("not found: " + name)
	}
}

func TestResolveLaunchPlan_NixOSAutoUsesSteamRun(t *testing.T) {
	t.Setenv("SteamAppId", "")
	t.Setenv("SteamGameId", "")
	shim, _, _ := makeFakeSteamFactorioTree(t)

	env := launchEnv{
		goos:     "linux",
		goarch:   "amd64",
		isNixOS:  func() bool { return true },
		lookPath: fakeLookPath(map[string]string{"steam-run": "/run/current-system/sw/bin/steam-run"}),
		stat:     fakeStat(map[string]bool{"/bin/bash": true}),
		evalLink: func(p string) (string, error) { return p, nil },
	}

	plan, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/tmp/pack/mods"}, "", env)
	if err != nil {
		t.Fatalf("resolveLaunchPlan failed: %v", err)
	}
	if plan.Program != "/run/current-system/sw/bin/steam-run" {
		t.Fatalf("expected steam-run, got %q", plan.Program)
	}
	wantArgs := []string{shim, "--mod-directory", "/tmp/pack/mods"}
	if !reflect.DeepEqual(plan.Args, wantArgs) {
		t.Fatalf("args = %v, want %v", plan.Args, wantArgs)
	}
	if !containsEnv(plan.ExtraEnv, "SteamAppId=427520") || !containsEnv(plan.ExtraEnv, "SteamGameId=427520") {
		t.Fatalf("expected SteamAppId/SteamGameId env vars, got %v", plan.ExtraEnv)
	}
}

func TestResolveLaunchPlan_NixOSWithoutSteamRunResolvesShim(t *testing.T) {
	t.Setenv("SteamAppId", "")
	t.Setenv("SteamGameId", "")
	shim, x64Bin, arm64Bin := makeFakeSteamFactorioTree(t)

	// amd64 -> ../x64_/factorio
	envAMD64 := launchEnv{
		goos:     "linux",
		goarch:   "amd64",
		isNixOS:  func() bool { return true },
		lookPath: fakeLookPath(map[string]string{}),
		stat:     fakeStat(map[string]bool{"/bin/bash": true}),
		evalLink: func(p string) (string, error) { return p, nil },
	}
	plan, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/tmp/mods"}, "", envAMD64)
	if err != nil {
		t.Fatalf("amd64 resolve failed: %v", err)
	}
	if plan.Program != x64Bin {
		t.Fatalf("expected %q, got %q", x64Bin, plan.Program)
	}

	// arm64 -> ../arm64/factorio
	envARM64 := envAMD64
	envARM64.goarch = "arm64"
	planArm, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/tmp/mods"}, "", envARM64)
	if err != nil {
		t.Fatalf("arm64 resolve failed: %v", err)
	}
	if planArm.Program != arm64Bin {
		t.Fatalf("expected %q, got %q", arm64Bin, planArm.Program)
	}
}

func TestResolveLaunchPlan_GenericMissingShebangFallsBackToPathBash(t *testing.T) {
	script := filepath.Join(t.TempDir(), "factorio-custom")
	if err := os.WriteFile(script, []byte("#!/bin/bash\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := launchEnv{
		goos:     "linux",
		goarch:   "amd64",
		isNixOS:  func() bool { return false },
		lookPath: fakeLookPath(map[string]string{"bash": "/nix/store/fake/bin/bash"}),
		stat:     fakeStat(map[string]bool{"/bin/bash": true}),
		evalLink: func(p string) (string, error) { return p, nil },
	}
	plan, err := resolveLaunchPlan(script, []string{"--mod-directory", "/mods"}, "", env)
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if plan.Program != "/nix/store/fake/bin/bash" {
		t.Fatalf("expected PATH bash, got %q", plan.Program)
	}
	wantArgs := []string{script, "--mod-directory", "/mods"}
	if !reflect.DeepEqual(plan.Args, wantArgs) {
		t.Fatalf("args = %v, want %v", plan.Args, wantArgs)
	}
}

func TestResolveLaunchPlan_CustomWrappersAndEnvPrefix(t *testing.T) {
	t.Setenv("SteamAppId", "")
	t.Setenv("SteamGameId", "")
	shim, x64Bin, _ := makeFakeSteamFactorioTree(t)

	env := launchEnv{
		goos:    "linux",
		goarch:  "amd64",
		isNixOS: func() bool { return true },
		lookPath: fakeLookPath(map[string]string{
			"steam-run":   "/run/current-system/sw/bin/steam-run",
			"gamemoderun": "/run/current-system/sw/bin/gamemoderun",
			"mangohud":    "/run/current-system/sw/bin/mangohud",
			"steam":       "/run/current-system/sw/bin/steam",
		}),
		stat:     fakeStat(map[string]bool{"/bin/bash": true}),
		evalLink: func(p string) (string, error) { return p, nil },
	}

	// 1. Env-only wrapper auto-combines with NixOS steam-run!
	p1, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/m"}, "LD_PRELOAD=/nix/store/mimalloc.so", env)
	if err != nil {
		t.Fatalf("env-only wrapper failed: %v", err)
	}
	if p1.Program != "/run/current-system/sw/bin/steam-run" {
		t.Fatalf("expected steam-run, got %q", p1.Program)
	}
	if !containsEnv(p1.ExtraEnv, "LD_PRELOAD=/nix/store/mimalloc.so") {
		t.Fatalf("expected LD_PRELOAD in env, got %v", p1.ExtraEnv)
	}

	// 2. gamemoderun steam-run preserves shim inside steam-run FHS
	p2, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/m"}, "gamemoderun steam-run", env)
	if err != nil {
		t.Fatalf("gamemoderun steam-run failed: %v", err)
	}
	if p2.Program != "/run/current-system/sw/bin/gamemoderun" {
		t.Fatalf("expected gamemoderun, got %q", p2.Program)
	}
	want2 := []string{"steam-run", shim, "--mod-directory", "/m"}
	if !reflect.DeepEqual(p2.Args, want2) {
		t.Fatalf("args = %v, want %v", p2.Args, want2)
	}

	// 3. Non-FHS wrapper with %command% automatically resolves missing-shebang shim to x64_ binary
	p3, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/m"}, "mangohud %command% --fullscreen", env)
	if err != nil {
		t.Fatalf("mangohud %%command%% failed: %v", err)
	}
	want3 := []string{x64Bin, "--mod-directory", "/m", "--fullscreen"}
	if !reflect.DeepEqual(p3.Args, want3) {
		t.Fatalf("args = %v, want %v", p3.Args, want3)
	}

	// 4. Explicit "steam" mode
	p4, err := resolveLaunchPlan("", []string{"--mod-directory", "/m"}, "steam", env)
	if err != nil {
		t.Fatalf("steam mode failed: %v", err)
	}
	if p4.Program != "/run/current-system/sw/bin/steam" {
		t.Fatalf("expected steam, got %q", p4.Program)
	}
	want4 := []string{"-applaunch", "427520", "--mod-directory", "/m"}
	if !reflect.DeepEqual(p4.Args, want4) {
		t.Fatalf("args = %v, want %v", p4.Args, want4)
	}

	// 5. Explicit "direct" mode skips steam-run but still resolves missing #!/bin/bash shim
	p5, err := resolveLaunchPlan(shim, []string{"--mod-directory", "/m"}, "direct", env)
	if err != nil {
		t.Fatalf("direct mode failed: %v", err)
	}
	if p5.Program != x64Bin {
		t.Fatalf("expected %q, got %q", x64Bin, p5.Program)
	}
}

func TestResolveLaunchPlan_NixStoreBinaryNotWrapped(t *testing.T) {
	nixBin := filepath.Join(t.TempDir(), "factorio")
	if err := os.WriteFile(nixBin, []byte("native"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := launchEnv{
		goos:     "linux",
		goarch:   "amd64",
		isNixOS:  func() bool { return true },
		lookPath: fakeLookPath(map[string]string{"steam-run": "/run/current-system/sw/bin/steam-run"}),
		stat:     os.Stat,
		evalLink: func(string) (string, error) { return "/nix/store/abc123-factorio/bin/factorio", nil },
	}
	plan, err := resolveLaunchPlan(nixBin, []string{"--mod-directory", "/m"}, "", env)
	if err != nil {
		t.Fatalf("nix store binary failed: %v", err)
	}
	if plan.Program != nixBin {
		t.Fatalf("expected nix store binary %q directly, got %q", nixBin, plan.Program)
	}
}

func TestParseCommandTokensAndMergeEnv(t *testing.T) {
	toks := parseCommandTokens(`LD_PRELOAD="/my path/lib.so" 'MANGOHUD_CONFIG=fps_only' gamemoderun steam-run`)
	want := []string{"LD_PRELOAD=/my path/lib.so", "MANGOHUD_CONFIG=fps_only", "gamemoderun", "steam-run"}
	if !reflect.DeepEqual(toks, want) {
		t.Fatalf("parseCommandTokens = %#v, want %#v", toks, want)
	}

	merged := mergeEnv([]string{"A=1", "B=2"}, []string{"B=override", "C=3"})
	wantEnv := []string{"A=1", "B=override", "C=3"}
	if !reflect.DeepEqual(merged, wantEnv) {
		t.Fatalf("mergeEnv = %#v, want %#v", merged, wantEnv)
	}
}

func containsEnv(env []string, needle string) bool {
	for _, kv := range env {
		if strings.TrimSpace(kv) == needle {
			return true
		}
	}
	return false
}
