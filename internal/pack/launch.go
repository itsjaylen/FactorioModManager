package pack

import (
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const factorioSteamAppID = "427520"

// LaunchPlan describes the resolved executable, arguments, and extra environment
// variables used to launch Factorio cleanly across Linux (including NixOS), macOS, and Windows.
type LaunchPlan struct {
	Program  string
	Args     []string
	ExtraEnv []string
}

type launchEnv struct {
	goos     string
	goarch   string
	isNixOS  func() bool
	lookPath func(string) (string, error)
	stat     func(string) (os.FileInfo, error)
	evalLink func(string) (string, error)
}

func defaultLaunchEnv() launchEnv {
	return launchEnv{
		goos:   runtime.GOOS,
		goarch: runtime.GOARCH,
		isNixOS: func() bool {
			if runtime.GOOS != "linux" {
				return false
			}
			_, err := os.Stat("/etc/NIXOS")
			return err == nil
		},
		lookPath: exec.LookPath,
		stat:     os.Stat,
		evalLink: filepath.EvalSymlinks,
	}
}

// ResolveLaunchPlan determines the exact command and environment to run Factorio.
//
// Supported launch_wrapper values:
//   - "" or "auto": Smart auto-detection. On NixOS or Linux systems where a Factorio
//     shim script's shebang (e.g. Factorio 2.1's `#!/bin/bash` in bin/x64/factorio) or
//     ELF PT_INTERP is missing, automatically prefers `steam-run`, falls back to the
//     sibling native arch binary (`../x64_/factorio` / `../arm64/factorio`) or `bash`
//     on PATH, or `steam -applaunch 427520` when needed.
//   - "direct" or "none": Run Factorio directly without an FHS/Steam wrapper (still
//     resolving Factorio 2.1's `#!/bin/bash` shim if `/bin/bash` is missing).
//   - "steam": Launch via `steam -applaunch 427520 <args...>`.
//   - Any custom wrapper command, optionally with leading KEY=VAL env vars and/or
//     `%command%` placeholder (e.g. `gamemoderun steam-run`, `LD_PRELOAD=... steam-run`,
//     or `mangohud %command% --fullscreen`).
func ResolveLaunchPlan(bin string, args []string, wrapper string) (*LaunchPlan, error) {
	return resolveLaunchPlan(bin, args, wrapper, defaultLaunchEnv())
}

func resolveLaunchPlan(bin string, args []string, wrapper string, env launchEnv) (*LaunchPlan, error) {
	w := strings.TrimSpace(wrapper)
	lowerW := strings.ToLower(w)

	if lowerW == "steam" {
		return resolveSteamAppLaunch(args, env)
	}

	if strings.TrimSpace(bin) == "" {
		return nil, fmt.Errorf("Factorio binary not found — set factorio_binary in config")
	}
	if _, err := env.stat(bin); err != nil {
		return nil, fmt.Errorf("Factorio binary %q not accessible: %w", bin, err)
	}

	// Custom wrapper string: extract any leading KEY=VAL env vars.
	var customEnv []string
	var customCmd []string
	if lowerW != "" && lowerW != "auto" && lowerW != "direct" && lowerW != "none" {
		tokens := parseCommandTokens(w)
		customEnv, customCmd = splitEnvPrefix(tokens)
	}

	steamInstall := isSteamFactorioInstall(bin, env)

	// Case 1: Explicit custom wrapper command (e.g. "steam-run", "gamemoderun steam-run", "mangohud %command%").
	if len(customCmd) > 0 {
		targetBin := bin
		if env.goos == "linux" && !isNixStorePath(bin, env) && !wrapperProvidesFHS(customCmd) {
			if interp, isScript := readShebangInterpreter(bin); isScript {
				if _, err := env.stat(interp); err != nil {
					if shimTarget := resolveFactorioShimTarget(bin, env); shimTarget != "" {
						targetBin = shimTarget
					}
				}
			}
		}

		cmdTokens := expandWrapperTokens(customCmd, targetBin, args)
		prog := cmdTokens[0]
		if !strings.ContainsRune(prog, filepath.Separator) {
			if p, err := env.lookPath(prog); err == nil {
				prog = p
			}
		}
		plan := &LaunchPlan{
			Program:  prog,
			Args:     cmdTokens[1:],
			ExtraEnv: customEnv,
		}
		if steamInstall && !usesSteamAppLaunch(cmdTokens) {
			plan.ExtraEnv = ensureSteamAppEnv(plan.ExtraEnv)
		}
		return plan, nil
	}

	// Case 2: "direct" / "none" — bypass FHS/Steam auto-wrapping, but still work around
	// missing #!/bin/bash on Factorio 2.1's multi-arch wrapper script.
	if lowerW == "direct" || lowerW == "none" {
		prog, progArgs, err := resolveDirectLinuxBinary(bin, args, env)
		if err != nil {
			return nil, err
		}
		plan := &LaunchPlan{
			Program:  prog,
			Args:     progArgs,
			ExtraEnv: customEnv,
		}
		if steamInstall {
			plan.ExtraEnv = ensureSteamAppEnv(plan.ExtraEnv)
		}
		return plan, nil
	}

	// Case 3: "" or "auto" (including when wrapper only contained leading KEY=VAL env vars).
	if env.goos == "linux" && !isNixStorePath(bin, env) {
		missingShebang := ""
		if interp, isScript := readShebangInterpreter(bin); isScript {
			if _, err := env.stat(interp); err != nil {
				missingShebang = interp
			}
		}

		elfTarget := bin
		if shimTarget := resolveFactorioShimTarget(bin, env); shimTarget != "" {
			elfTarget = shimTarget
		}
		missingELFInterp := ""
		if elfInterp, hasELF := readELFInterpreter(elfTarget); hasELF {
			if _, err := env.stat(elfInterp); err != nil {
				missingELFInterp = elfInterp
			}
		}

		nixOS := env.isNixOS != nil && env.isNixOS()
		if nixOS || missingShebang != "" || missingELFInterp != "" {
			// Priority 1: steam-run provides a complete FHS environment (/bin/bash,
			// /lib64/ld-linux-x86-64.so.2, GL/Vulkan/Wayland/X11/PipeWire/Steam libs).
			if steamRun, err := env.lookPath("steam-run"); err == nil {
				fullArgs := make([]string, 0, len(args)+1)
				fullArgs = append(fullArgs, bin)
				fullArgs = append(fullArgs, args...)
				plan := &LaunchPlan{
					Program:  steamRun,
					Args:     fullArgs,
					ExtraEnv: customEnv,
				}
				if steamInstall {
					plan.ExtraEnv = ensureSteamAppEnv(plan.ExtraEnv)
				}
				return plan, nil
			}

			// Priority 2: No steam-run, but ELF interpreter exists (e.g. NixOS with nix-ld,
			// or minimal Linux without /bin/bash). Resolve Factorio's shim or PATH interpreter.
			if missingELFInterp == "" {
				prog, progArgs, err := resolveDirectLinuxBinary(bin, args, env)
				if err != nil {
					return nil, err
				}
				plan := &LaunchPlan{
					Program:  prog,
					Args:     progArgs,
					ExtraEnv: customEnv,
				}
				if steamInstall {
					plan.ExtraEnv = ensureSteamAppEnv(plan.ExtraEnv)
				}
				return plan, nil
			}

			// Priority 3: ELF interpreter is missing AND steam-run is unavailable.
			// For Steam installs, fall back to `steam -applaunch 427520`.
			if steamInstall {
				if plan, err := resolveSteamAppLaunch(args, env); err == nil {
					plan.ExtraEnv = append(customEnv, plan.ExtraEnv...)
					return plan, nil
				}
			}

			return nil, fmt.Errorf(
				"cannot execute %s: dynamic linker %s is missing (on NixOS, install steam-run or enable programs.nix-ld, or set launch_wrapper = \"steam\")",
				bin, missingELFInterp,
			)
		}
	}

	// Standard direct launch (standard Linux, macOS, Windows, or /nix/store Factorio).
	plan := &LaunchPlan{
		Program:  bin,
		Args:     append([]string{}, args...),
		ExtraEnv: customEnv,
	}
	if steamInstall {
		plan.ExtraEnv = ensureSteamAppEnv(plan.ExtraEnv)
	}
	return plan, nil
}

func resolveDirectLinuxBinary(bin string, args []string, env launchEnv) (string, []string, error) {
	if env.goos == "linux" {
		if interp, isScript := readShebangInterpreter(bin); isScript {
			if _, err := env.stat(interp); err != nil {
				// Factorio 2.1's bin/x64/factorio is a #!/bin/bash shim that only execs ../x64_/factorio or ../arm64/factorio.
				if shimTarget := resolveFactorioShimTarget(bin, env); shimTarget != "" {
					return shimTarget, append([]string{}, args...), nil
				}
				// Generic script fallback: find interpreter basename (e.g. "bash") on PATH.
				if base := filepath.Base(interp); base != "" {
					if found, lerr := env.lookPath(base); lerr == nil {
						fullArgs := make([]string, 0, len(args)+1)
						fullArgs = append(fullArgs, bin)
						fullArgs = append(fullArgs, args...)
						return found, fullArgs, nil
					}
				}
				return "", nil, fmt.Errorf("cannot execute %s: script interpreter %s not found (install steam-run or set factorio_binary to the native binary)", bin, interp)
			}
		}
	}
	return bin, append([]string{}, args...), nil
}

func resolveSteamAppLaunch(args []string, env launchEnv) (*LaunchPlan, error) {
	steamBin, err := env.lookPath("steam")
	if err != nil {
		if env.goos == "darwin" {
			cand := "/Applications/Steam.app/Contents/MacOS/steam_osx"
			if _, serr := env.stat(cand); serr == nil {
				steamBin = cand
				err = nil
			}
		} else if env.goos == "windows" {
			for _, cand := range []string{
				`C:\Program Files (x86)\Steam\steam.exe`,
				`C:\Program Files\Steam\steam.exe`,
			} {
				if _, serr := env.stat(cand); serr == nil {
					steamBin = cand
					err = nil
					break
				}
			}
		}
	}
	if err != nil || steamBin == "" {
		return nil, fmt.Errorf("steam executable not found on PATH (required when launch_wrapper = \"steam\")")
	}
	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "-applaunch", factorioSteamAppID)
	fullArgs = append(fullArgs, args...)
	return &LaunchPlan{
		Program: steamBin,
		Args:    fullArgs,
	}, nil
}

// readShebangInterpreter inspects the first line of a file for `#!<interpreter>`.
func readShebangInterpreter(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	buf := make([]byte, 256)
	n, _ := f.Read(buf)
	if n < 3 || buf[0] != '#' || buf[1] != '!' {
		return "", false
	}
	line := buf[2:n]
	if idx := bytes.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	fields := strings.Fields(strings.TrimRight(string(line), "\r"))
	if len(fields) == 0 {
		return "", false
	}
	return fields[0], true
}

// resolveFactorioShimTarget checks if `bin` is Factorio 2.1+'s `bin/x64/factorio`
// multi-arch bash shim and returns the sibling native binary (`../x64_/factorio` or `../arm64/factorio`).
func resolveFactorioShimTarget(bin string, env launchEnv) string {
	if _, isScript := readShebangInterpreter(bin); !isScript {
		return ""
	}
	dir := filepath.Dir(bin)
	var rels []string
	if env.goarch == "arm64" {
		rels = []string{
			filepath.Join("..", "arm64", "factorio"),
			filepath.Join("..", "x64_", "factorio"),
		}
	} else {
		rels = []string{
			filepath.Join("..", "x64_", "factorio"),
		}
	}
	for _, rel := range rels {
		cand := filepath.Clean(filepath.Join(dir, rel))
		if st, err := env.stat(cand); err == nil && !st.IsDir() {
			if _, stillScript := readShebangInterpreter(cand); !stillScript {
				return cand
			}
		}
	}
	return ""
}

// readELFInterpreter extracts the PT_INTERP dynamic linker path from a Linux ELF binary.
func readELFInterpreter(path string) (string, bool) {
	f, err := elf.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()

	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		if p.Filesz == 0 || p.Filesz > 1024 {
			return "", false
		}
		raw, err := io.ReadAll(io.LimitReader(p.Open(), 1024))
		if err != nil {
			return "", false
		}
		interp := strings.TrimRight(string(raw), "\x00\r\n ")
		if interp != "" {
			return interp, true
		}
	}
	return "", false
}

func isNixStorePath(path string, env launchEnv) bool {
	if strings.HasPrefix(path, "/nix/store/") {
		return true
	}
	if env.evalLink != nil {
		if target, err := env.evalLink(path); err == nil && strings.HasPrefix(target, "/nix/store/") {
			return true
		}
	}
	return false
}

func isSteamFactorioInstall(bin string, env launchEnv) bool {
	lower := strings.ToLower(filepath.ToSlash(bin))
	if strings.Contains(lower, "/steamapps/") || strings.Contains(lower, "/steam/") {
		return true
	}
	dir := filepath.Dir(bin)
	for _, rel := range []string{
		"libsteam_api.so",
		"steam_api64.dll",
		"libsteam_api.dylib",
		filepath.Join("..", "x64_", "libsteam_api.so"),
		filepath.Join("..", "arm64", "libsteam_api.so"),
	} {
		if st, err := env.stat(filepath.Join(dir, rel)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func wrapperProvidesFHS(tokens []string) bool {
	for _, tok := range tokens {
		base := strings.ToLower(filepath.Base(tok))
		switch base {
		case "steam-run", "bwrap", "flatpak-spawn":
			return true
		}
	}
	return false
}

func usesSteamAppLaunch(tokens []string) bool {
	for _, tok := range tokens {
		if tok == "-applaunch" {
			return true
		}
	}
	return false
}

func expandWrapperTokens(wrapperTokens []string, bin string, args []string) []string {
	hasPlaceholder := false
	out := make([]string, 0, len(wrapperTokens)+len(args)+1)
	for _, tok := range wrapperTokens {
		if tok == "%command%" {
			hasPlaceholder = true
			out = append(out, bin)
			out = append(out, args...)
		} else {
			out = append(out, tok)
		}
	}
	if !hasPlaceholder {
		out = append(out, bin)
		out = append(out, args...)
	}
	return out
}

// parseCommandTokens splits a shell-like wrapper string into arguments, supporting
// single quotes, double quotes, and backslash escapes.
func parseCommandTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	inToken := false
	var quote byte
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			inToken = true
			continue
		}
		if quote == '\'' {
			if ch == '\'' {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
			continue
		}
		if quote == '"' {
			if ch == '\\' && i+1 < len(s) {
				escaped = true
			} else if ch == '"' {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
			continue
		}
		switch ch {
		case '\\':
			escaped = true
			inToken = true
		case '\'', '"':
			quote = ch
			inToken = true
		case ' ', '\t', '\n', '\r':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func splitEnvPrefix(tokens []string) (envVars []string, rest []string) {
	idx := 0
	for idx < len(tokens) && isEnvAssignment(tokens[idx]) {
		envVars = append(envVars, tokens[idx])
		idx++
	}
	return envVars, tokens[idx:]
}

func isEnvAssignment(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	name := tok[:eq]
	for i := 0; i < len(name); i++ {
		c := name[i]
		if i == 0 && !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
		if !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func ensureSteamAppEnv(extra []string) []string {
	hasAppID := false
	hasGameID := false
	for _, kv := range extra {
		if strings.HasPrefix(kv, "SteamAppId=") {
			hasAppID = true
		}
		if strings.HasPrefix(kv, "SteamGameId=") {
			hasGameID = true
		}
	}
	out := append([]string{}, extra...)
	if !hasAppID && os.Getenv("SteamAppId") == "" {
		out = append(out, "SteamAppId="+factorioSteamAppID)
	}
	if !hasGameID && os.Getenv("SteamGameId") == "" {
		out = append(out, "SteamGameId="+factorioSteamAppID)
	}
	return out
}

func mergeEnv(base []string, overrides []string) []string {
	if len(overrides) == 0 {
		return base
	}
	out := make([]string, len(base))
	copy(out, base)
	for _, kv := range overrides {
		eq := strings.IndexByte(kv, '=')
		if eq <= 0 {
			continue
		}
		prefix := kv[:eq+1]
		replaced := false
		for i, existing := range out {
			if strings.HasPrefix(existing, prefix) {
				out[i] = kv
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, kv)
		}
	}
	return out
}
