package factorio

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// IsFactorioRunning checks whether a Factorio game process is currently active.
// Uses zero-subprocess /proc scanning on Linux, pgrep on macOS, and tasklist on Windows.
func IsFactorioRunning() (bool, int) {
	switch runtime.GOOS {
	case "linux":
		return isFactorioRunningLinux()
	case "darwin":
		out, err := exec.Command("pgrep", "-x", "factorio").Output()
		if err != nil {
			return false, 0
		}
		fields := strings.Fields(string(out))
		if len(fields) == 0 {
			return false, 0
		}
		pid, _ := strconv.Atoi(fields[0])
		return true, pid
	case "windows":
		out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq factorio.exe", "/NH").Output()
		if err != nil {
			return false, 0
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(strings.ToLower(line), "factorio.exe") {
				fields := strings.Fields(line)
				pid := 0
				if len(fields) >= 2 {
					pid, _ = strconv.Atoi(fields[1])
				}
				return true, pid
			}
		}
		return false, 0
	default:
		return false, 0
	}
}

func isFactorioRunningLinux() (bool, int) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, 0
	}
	myPID := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == myPID {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		name := strings.TrimSpace(string(comm))
		if name == "factorio" || name == "factorio.exe" {
			return true, pid
		}
	}
	return false, 0
}
