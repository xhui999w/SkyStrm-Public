package api

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func sampleSYSystem() sySystemSample {
	var result sySystemSample
	if stat, err := os.ReadFile("/proc/stat"); err == nil {
		line, _, _ := strings.Cut(string(stat), "\n")
		values := strings.Fields(line)
		if len(values) >= 9 && values[0] == "cpu" {
			result.hasCPU = true
			for i, field := range values[1:9] {
				n, err := strconv.ParseUint(field, 10, 64)
				if err != nil {
					result.hasCPU = false
					break
				}
				result.total += n
				if i == 3 || i == 4 {
					result.idle += n
				}
			}
		}
	}
	if netdev, err := os.ReadFile("/proc/net/dev"); err == nil {
		for _, line := range strings.Split(string(netdev), "\n") {
			name, rest, ok := strings.Cut(line, ":")
			values := strings.Fields(rest)
			if !ok || strings.TrimSpace(name) == "lo" || len(values) < 9 {
				continue
			}
			received, rxErr := strconv.ParseUint(values[0], 10, 64)
			sent, txErr := strconv.ParseUint(values[8], 10, 64)
			if rxErr == nil && txErr == nil {
				result.received += received
				result.sent += sent
				result.hasNetwork = true
			}
		}
	}
	return result
}

func sySystemMemory() *syUsage {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil
	}
	defer file.Close()
	var total, available uint64
	var foundAvailable bool
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		values := strings.Fields(lines.Text())
		if len(values) < 2 {
			continue
		}
		switch values[0] {
		case "MemTotal:":
			total, _ = strconv.ParseUint(values[1], 10, 64)
		case "MemAvailable:":
			var err error
			available, err = strconv.ParseUint(values[1], 10, 64)
			foundAvailable = err == nil
		}
	}
	if !foundAvailable {
		return nil
	}
	return makeSYUsage(total*1024, available*1024)
}

func syDiskUsage(folder string) *syUsage {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(folder, &stat); err != nil || stat.Bsize <= 0 {
		return nil
	}
	blockSize := uint64(stat.Bsize)
	return makeSYUsage(uint64(stat.Blocks)*blockSize, uint64(stat.Bfree)*blockSize)
}
