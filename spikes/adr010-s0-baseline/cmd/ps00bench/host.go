// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package main

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// hostInfo records the machine a measurement came from. Only the
// designated HW-MIN and HW-REC hosts are hardware profiles (DEC-HARDWARE);
// a run anywhere else is a development check.
func hostInfo() map[string]any {
	h := map[string]any{"goos": runtime.GOOS, "goarch": runtime.GOARCH, "cpus": runtime.NumCPU(), "go": runtime.Version()}
	switch runtime.GOOS {
	case "linux":
		if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "model name") {
					h["cpu"] = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
					break
				}
			}
		}
		if data, err := os.ReadFile("/proc/meminfo"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
					v, _ := strconv.ParseInt(f[1], 10, 64)
					h["mem_bytes"] = v * 1024
				}
			}
		}
		if out, err := exec.Command("uname", "-r").Output(); err == nil {
			h["kernel"] = strings.TrimSpace(string(out))
		}
	case "darwin":
		for key, name := range map[string]string{"cpu": "machdep.cpu.brand_string", "model": "hw.model"} {
			if out, err := exec.Command("sysctl", "-n", name).Output(); err == nil {
				h[key] = strings.TrimSpace(string(out))
			}
		}
		if out, err := exec.Command("sysctl", "-n", "hw.memsize").Output(); err == nil {
			v, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
			h["mem_bytes"] = v
		}
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			h["os_version"] = strings.TrimSpace(string(out))
		}
	}
	return h
}

// maxRSSMiB converts a resident high-water mark from getrusage, which
// Linux reports in KiB and macOS in bytes.
func maxRSSMiB(ru *syscall.Rusage) float64 {
	if runtime.GOOS == "darwin" {
		return float64(ru.Maxrss) / (1 << 20)
	}
	return float64(ru.Maxrss) / (1 << 10)
}

func selfMaxRSSMiB() float64 {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return -1
	}
	return maxRSSMiB(&ru)
}
