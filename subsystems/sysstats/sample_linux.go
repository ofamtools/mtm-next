//go:build linux

package sysstats

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// readCPUTicks parses the aggregate "cpu" line of /proc/stat. Idle time is
// idle plus iowait; guest time is already counted in user and nice.
func readCPUTicks() (CPUTicks, error) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return CPUTicks{}, err
	}
	return parseProcStat(raw)
}

func parseProcStat(raw []byte) (CPUTicks, error) {
	line, _, _ := bytes.Cut(raw, []byte{'\n'})
	fields := strings.Fields(string(line))
	if len(fields) < 5 || fields[0] != "cpu" {
		return CPUTicks{}, errors.New("sysstats: no aggregate cpu line in /proc/stat")
	}
	var total, idle uint64
	// user nice system idle iowait irq softirq steal (guest columns excluded).
	for i, f := range fields[1:min(len(fields), 9)] {
		v, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return CPUTicks{}, err
		}
		total += v
		if i == 3 || i == 4 {
			idle += v
		}
	}
	return CPUTicks{Busy: total - idle, Total: total}, nil
}

// readMemory reports used = MemTotal - MemAvailable from /proc/meminfo.
func readMemory() (used, total uint64, err error) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	return parseMeminfo(raw)
}

func parseMeminfo(raw []byte) (used, total uint64, err error) {
	var available uint64
	var haveTotal, haveAvail bool
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		kb, perr := strconv.ParseUint(fields[0], 10, 64)
		if perr != nil {
			continue
		}
		switch key {
		case "MemTotal":
			total, haveTotal = kb*1024, true
		case "MemAvailable":
			available, haveAvail = kb*1024, true
		}
	}
	if !haveTotal || !haveAvail {
		return 0, 0, errors.New("sysstats: MemTotal or MemAvailable missing from /proc/meminfo")
	}
	return total - min(available, total), total, nil
}

// volumeBytes reports the bytes available to an unprivileged user (Bavail)
// and the volume size of the filesystem holding path.
func volumeBytes(path string) (free, total uint64, err error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return 0, 0, err
	}
	bsize := uint64(fs.Bsize)
	return uint64(fs.Bavail) * bsize, uint64(fs.Blocks) * bsize, nil
}
