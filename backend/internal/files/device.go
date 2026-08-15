package files

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// DeviceStatus is the live resource snapshot for the Pi, used by the
// dashboard and the storage-threshold warnings.
type DeviceStatus struct {
	// CPU is the 1-minute load average; on a Pi this roughly tracks
	// utilization (a load of 1.0 means one fully busy core).
	CPU float64 `json:"cpu"`
	// Memory used/total in bytes.
	MemoryUsed  int64 `json:"memoryUsed"`
	MemoryTotal int64 `json:"memoryTotal"`
	// Drives mirrors the files store's drives with live free space.
	Drives []DriveStatus `json:"drives"`
	// Thresholds at which the UI warns (warn) or blocks uploads (critical),
	// expressed as a fraction of total drive space used (0.8 = 80%).
	WarnPercent     int `json:"warnPercent"`
	CriticalPercent int `json:"criticalPercent"`
}

type DriveStatus struct {
	ID        int     `json:"id"`
	Path      string  `json:"path"`
	Online    bool    `json:"online"`
	Total     int64   `json:"total"`
	Free      int64   `json:"free"`
	Used      int64   `json:"used"`
	UsedRatio float64 `json:"usedRatio"`
}

// loadAverage1 reads the 1-minute load average from /proc/loadavg.
func loadAverage1() float64 {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	value, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return value
}

// memoryUsed reads used/total memory from /proc/meminfo.
func memoryUsed() (used, total int64) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer file.Close()

	values := map[string]int64{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		values[strings.TrimSuffix(fields[0], ":")] = value
	}
	totalKB := values["MemTotal"]
	freeKB := values["MemFree"] + values["Buffers"] + values["Cached"]
	usedKB := totalKB - freeKB
	if usedKB < 0 {
		usedKB = 0
	}
	return usedKB * 1024, totalKB * 1024
}

// diskUsage returns total/free bytes for a path via statfs, with a fallback
// to a second statfs call when the first fails (e.g. a drive went offline).
func diskUsage(path string) (total, free int64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0
	}
	// statfs can report zero when the mount is stale; probe the parent.
	if stat.Blocks == 0 {
		if err := syscall.Statfs(strings.TrimRight(path, "/")+"/..", &stat); err != nil {
			return 0, 0
		}
	}
	total = int64(stat.Blocks) * int64(stat.Bsize)
	free = int64(stat.Bavail) * int64(stat.Bsize)
	return total, free
}

// DeviceStatus reports live CPU, memory, per-drive disk usage, and the
// storage thresholds the UI uses for warnings and upload blocking.
func (s *Store) DeviceStatus() DeviceStatus {
	memoryUsed, memoryTotal := memoryUsed()
	status := DeviceStatus{
		CPU:             loadAverage1(),
		MemoryUsed:      memoryUsed,
		MemoryTotal:     memoryTotal,
		WarnPercent:     s.StorageWarnPercent(),
		CriticalPercent: s.StorageCriticalPercent(),
	}
	for _, drive := range s.drives {
		total, free := diskUsage(drive.Path)
		used := total - free
		if used < 0 {
			used = 0
		}
		ratio := 0.0
		if total > 0 {
			ratio = float64(used) / float64(total)
		}
		status.Drives = append(status.Drives, DriveStatus{
			ID:        drive.ID,
			Path:      drive.Path,
			Online:    drive.Online,
			Total:     total,
			Free:      free,
			Used:      used,
			UsedRatio: ratio,
		})
	}
	return status
}
