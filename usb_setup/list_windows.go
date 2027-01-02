//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"syscall"
	"unsafe"
)

var (
	procGetLogicalDrives      = kernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW         = kernel32.NewProc("GetDriveTypeW")
	procGetVolumeInformationW = kernel32.NewProc("GetVolumeInformationW")
)

func volumeLabel(root string) string {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	var name [261]uint16
	var serial, maxComp, flags uint32
	r1, _, _ := procGetVolumeInformationW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&name[0])),
		uintptr(len(name)),
		uintptr(unsafe.Pointer(&serial)),
		uintptr(unsafe.Pointer(&maxComp)),
		uintptr(unsafe.Pointer(&flags)),
		0,
		0,
	)
	if r1 == 0 {
		return ""
	}
	return syscall.UTF16ToString(name[:])
}

func volumeDiskNumber(drive byte) (int, bool) {
	path := fmt.Sprintf(`\\.\%c:`, drive)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	h, err := syscall.CreateFile(p, genericRead, fileShareRead|fileShareWrite, nil, openExisting, 0, 0)
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	var buf [512]byte
	var returned uint32
	r1, _, _ := procDeviceIoControl.Call(
		uintptr(h),
		uintptr(0x00560000), // IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS
		0, 0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&returned)),
		0,
	)
	if r1 == 0 {
		return 0, false
	}
	if binary.LittleEndian.Uint32(buf[0:4]) == 0 {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(buf[8:12])), true
}

func listRemovableDisks() error {
	r1, _, _ := procGetLogicalDrives.Call()
	mask := uint32(r1)
	type entry struct {
		letter byte
		label  string
	}
	byDisk := make(map[int][]entry)
	var unknown []entry
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := byte('A' + i)
		root := fmt.Sprintf(`%c:\`, letter)
		p, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dt, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(p)))
		if dt != 2 { // DRIVE_REMOVABLE
			continue
		}
		label := volumeLabel(root)
		if label == "" {
			label = "(no label)"
		}
		ent := entry{letter: letter, label: label}
		if disk, ok := volumeDiskNumber(letter); ok {
			byDisk[disk] = append(byDisk[disk], ent)
		} else {
			unknown = append(unknown, ent)
		}
	}
	if len(byDisk) == 0 && len(unknown) == 0 {
		fmt.Println("No removable USB disks found.")
		return nil
	}
	fmt.Println("Removable USB disks:")
	var diskNums []int
	for d := range byDisk {
		diskNums = append(diskNums, d)
	}
	sortInts(diskNums)
	for _, d := range diskNums {
		var labels []string
		for _, e := range byDisk[d] {
			labels = append(labels, fmt.Sprintf("%c: [%s]", e.letter, e.label))
		}
		fmt.Printf("  \\\\.\\PhysicalDrive%d  %s\n", d, joinStrings(labels, ", "))
	}
	for _, e := range unknown {
		fmt.Printf("  (unknown disk)  %c: [%s]\n", e.letter, e.label)
	}
	return nil
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func joinStrings(a []string, sep string) string {
	if len(a) == 0 {
		return ""
	}
	out := a[0]
	for _, s := range a[1:] {
		out += sep + s
	}
	return out
}
