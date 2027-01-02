//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func readTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func humanSize(bytes uint64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := uint64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	if exp >= len(units) {
		exp = len(units) - 1
	}
	return fmt.Sprintf("%.1f %s", float64(bytes)/float64(div), units[exp])
}

func byLabelMap() map[string]string {
	m := make(map[string]string)
	entries, err := os.ReadDir("/dev/disk/by-label")
	if err != nil {
		return m
	}
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join("/dev/disk/by-label", e.Name()))
		if err != nil {
			continue
		}
		m[filepath.Base(target)] = e.Name()
	}
	return m
}

func udevLabel(sysPartPath string) string {
	devid := readTrim(filepath.Join(sysPartPath, "dev"))
	if devid == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join("/run/udev/data", "b"+devid))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "E:ID_FS_LABEL=") {
			return strings.TrimPrefix(line, "E:ID_FS_LABEL=")
		}
	}
	return ""
}

func readFatLabel(dev string) string {
	f, err := os.Open(dev)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, 512)
	if _, err := f.Read(b); err != nil || len(b) < 512 {
		return ""
	}
	if b[510] != 0x55 || b[511] != 0xAA {
		return ""
	}
	if bytes.Equal(b[82:90], []byte("FAT32   ")) {
		return strings.TrimSpace(string(b[71:82]))
	}
	if bytes.Equal(b[54:62], []byte("FAT16   ")) || bytes.Equal(b[54:62], []byte("FAT12   ")) {
		return strings.TrimSpace(string(b[43:54]))
	}
	return ""
}

func listRemovableDisks() error {
	labels := byLabelMap()
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return err
	}
	type partInfo struct {
		dev   string
		label string
	}
	type diskInfo struct {
		dev   string
		size  uint64
		model string
		parts []partInfo
	}
	var disks []diskInfo
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") ||
			strings.HasPrefix(name, "zram") || strings.HasPrefix(name, "sr") ||
			strings.HasPrefix(name, "fd") || strings.HasPrefix(name, "md") ||
			strings.HasPrefix(name, "dm-") {
			continue
		}
		sysPath := filepath.Join("/sys/block", name)
		resolved, _ := filepath.EvalSymlinks(sysPath)
		removable := readTrim(filepath.Join(sysPath, "removable")) == "1"
		isUSB := strings.Contains(strings.ToLower(resolved), "/usb")
		if !removable && !isUSB {
			continue
		}
		var size uint64
		if s := readTrim(filepath.Join(sysPath, "size")); s != "" {
			if sectors, err := strconv.ParseUint(s, 10, 64); err == nil {
				size = sectors * 512
			}
		}
		if size == 0 {
			continue
		}
		model := strings.TrimSpace(readTrim(filepath.Join(sysPath, "device", "vendor")) + " " + readTrim(filepath.Join(sysPath, "device", "model")))
		if model == "" {
			model = "unknown"
		}
		var parts []partInfo
		partEntries, _ := os.ReadDir(sysPath)
		sort.Slice(partEntries, func(i, j int) bool { return partEntries[i].Name() < partEntries[j].Name() })
		for _, pe := range partEntries {
			pn := pe.Name()
			if pn == name {
				continue
			}
			if _, err := os.Stat(filepath.Join(sysPath, pn, "partition")); err != nil {
				continue
			}
			label := labels[pn]
			if label == "" {
				label = udevLabel(filepath.Join(sysPath, pn))
			}
			if label == "" {
				label = readFatLabel("/dev/" + pn)
			}
			if label == "" {
				label = "(no label)"
			}
			parts = append(parts, partInfo{dev: "/dev/" + pn, label: label})
		}
		disks = append(disks, diskInfo{dev: "/dev/" + name, size: size, model: model, parts: parts})
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].dev < disks[j].dev })
	if len(disks) == 0 {
		fmt.Println("No removable USB disks found.")
		return nil
	}
	fmt.Println("Removable USB disks:")
	for _, d := range disks {
		partText := "(no partitions)"
		if len(d.parts) > 0 {
			var ss []string
			for _, p := range d.parts {
				ss = append(ss, fmt.Sprintf("%s [%s]", p.dev, p.label))
			}
			partText = strings.Join(ss, ", ")
		}
		fmt.Printf("  %-12s %10s  %-28s %s\n", d.dev, humanSize(d.size), d.model, partText)
	}
	return nil
}
