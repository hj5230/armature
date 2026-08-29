package telemetry

import (
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hj5230/armature/internal/store"
)

// SampleHost collects lightweight CPU load, memory, and root disk statistics
// without spawning heavy monitoring agents.
func SampleHost() store.HostMetric {
	m := store.HostMetric{
		TS:           time.Now().UTC().Format(time.RFC3339),
		ServiceRSSMB: map[string]float64{},
	}

	// Root filesystem disk usage via POSIX statfs.
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil && st.Blocks > 0 {
		total := float64(st.Blocks) * float64(st.Bsize)
		avail := float64(st.Bavail) * float64(st.Bsize)
		used := total - avail
		m.DiskUsedPct = int(math.Round((used / total) * 100))
		m.DiskAvailGB = math.Round((avail/(1024*1024*1024))*100) / 100
	}

	if runtime.GOOS == "linux" {
		sampleLinux(&m)
	} else if runtime.GOOS == "darwin" {
		sampleDarwin(&m)
	}
	return m
}

func sampleLinux(m *store.HostMetric) {
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		if fields := strings.Fields(string(raw)); len(fields) >= 1 {
			m.CPULoad1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		kv := map[string]int{}
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				k := strings.TrimSuffix(fields[0], ":")
				v, _ := strconv.Atoi(fields[1])
				kv[k] = v / 1024 // kB -> MB
			}
		}
		m.MemTotalMB = kv["MemTotal"]
		m.MemAvailMB = kv["MemAvailable"]
		if m.MemTotalMB >= m.MemAvailMB {
			m.MemUsedMB = m.MemTotalMB - m.MemAvailMB
		}
		if kv["SwapTotal"] >= kv["SwapFree"] {
			m.SwapUsedMB = kv["SwapTotal"] - kv["SwapFree"]
		}
	}
}

func sampleDarwin(m *store.HostMetric) {
	if out, err := exec.Command("sysctl", "-n", "vm.loadavg").Output(); err == nil {
		cleaned := strings.Trim(strings.TrimSpace(string(out)), "{}")
		if fields := strings.Fields(cleaned); len(fields) >= 1 {
			m.CPULoad1, _ = strconv.ParseFloat(fields[0], 64)
		}
	}
	if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
		if b, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil {
			m.MemTotalMB = int(b / (1024 * 1024))
		}
	}
}
