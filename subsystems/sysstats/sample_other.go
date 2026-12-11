//go:build !darwin && !linux

package sysstats

import "errors"

var errUnsupported = errors.New("sysstats: CPU and memory sampling is not implemented on this platform")

func readCPUTicks() (CPUTicks, error) { return CPUTicks{}, errUnsupported }

func readMemory() (used, total uint64, err error) { return 0, 0, errUnsupported }

func volumeBytes(string) (free, total uint64, err error) { return 0, 0, errUnsupported }
