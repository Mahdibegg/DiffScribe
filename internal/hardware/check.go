// Package hardware reports non-blocking local model memory warnings.
package hardware

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

const gib = uint64(1024 * 1024 * 1024)

var modelSize = regexp.MustCompile(`(?i)(?:^|[^0-9])([0-9]+)\s*b(?:\b|$)`)

// TotalRAM returns installed system memory in bytes using native OS sources.
func TotalRAM() (uint64, error) {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "MemTotal:") {
				f := strings.Fields(line)
				if len(f) < 2 {
					return 0, fmt.Errorf("invalid MemTotal")
				}
				kb, err := strconv.ParseUint(f[1], 10, 64)
				return kb * 1024, err
			}
		}
		return 0, fmt.Errorf("MemTotal not found")
	case "darwin":
		b, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return 0, err
		}
		return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	case "windows":
		b, err := exec.Command("wmic", "computersystem", "get", "TotalPhysicalMemory", "/value").Output()
		if err != nil {
			return 0, err
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "TotalPhysicalMemory=") {
				return strconv.ParseUint(strings.TrimSpace(strings.SplitN(line, "=", 2)[1]), 10, 64)
			}
		}
		return 0, fmt.Errorf("TotalPhysicalMemory not found")
	default:
		return 0, fmt.Errorf("RAM detection is unsupported on %s", runtime.GOOS)
	}
}

func RequiredRAM(model string) uint64 {
	m := modelSize.FindStringSubmatch(model)
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	switch n {
	case 7:
		return 8 * gib
	case 13:
		return 16 * gib
	case 20:
		return 16 * gib
	case 70:
		return 48 * gib
	default:
		if n <= 0 {
			return 0
		}
		return uint64(n+1) * gib
	}
}

// WarnIfInsufficient writes a red warning to stderr when memory appears low.
// Detection failures and unknown model sizes do not prevent model invocation.
func WarnIfInsufficient(model string) { Warn(os.Stderr, model, TotalRAM) }

// Warn is injectable for callers and tests; detection errors are intentionally ignored.
func Warn(w io.Writer, model string, detect func() (uint64, error)) {
	required := RequiredRAM(model)
	if required == 0 || detect == nil {
		return
	}
	available, err := detect()
	if err != nil || available >= required {
		return
	}
	fmt.Fprintf(w, "\x1b[31mWARNING: model %s may need %d GB RAM; detected %.1f GB. The model will still be invoked.\x1b[0m\n", model, required/gib, float64(available)/float64(gib))
}
