//go:build windows

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	genericRead         = 0x80000000
	genericWrite        = 0x40000000
	fileShareRead       = 0x00000001
	fileShareWrite      = 0x00000002
	openExisting        = 3
	ioctlDiskGetLenInfo = 0x0007405C
	fsctlLockVolume     = 0x00090018
	fsctlDismountVolume = 0x00090020
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procDeviceIoControl = kernel32.NewProc("DeviceIoControl")
)

type diskTarget struct {
	f       *os.File
	size    int64
	regular bool
	path    string
	locks   []syscall.Handle
}

func (d *diskTarget) Close() error {
	var err error
	if d.f != nil {
		err = d.f.Close()
	}
	for _, h := range d.locks {
		syscall.CloseHandle(h)
	}
	d.locks = nil
	return err
}

func parsePhysicalDriveNumber(path string) (int, bool) {
	lower := strings.ToLower(path)
	idx := strings.Index(lower, "physicaldrive")
	if idx < 0 {
		return 0, false
	}
	rest := path[idx+len("physicaldrive"):]
	digits := ""
	for _, c := range rest {
		if c >= '0' && c <= '9' {
			digits += string(c)
		} else {
			break
		}
	}
	if digits == "" {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0, false
	}
	return n, true
}

func lockVolumesForDisk(diskNum int) ([]syscall.Handle, error) {
	r1, _, _ := procGetLogicalDrives.Call()
	mask := uint32(r1)
	var handles []syscall.Handle
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := byte('A' + i)
		n, ok := volumeDiskNumber(letter)
		if !ok || n != diskNum {
			continue
		}
		volPath := fmt.Sprintf(`\\.\%c:`, letter)
		p, err := syscall.UTF16PtrFromString(volPath)
		if err != nil {
			continue
		}
		h, err := syscall.CreateFile(
			p,
			genericRead|genericWrite,
			fileShareRead|fileShareWrite,
			nil,
			openExisting,
			0,
			0,
		)
		if err != nil {
			for _, hh := range handles {
				syscall.CloseHandle(hh)
			}
			return nil, fmt.Errorf("open volume %c: for lock/dismount: %w", letter, err)
		}
		var returned uint32
		lockR, _, lockErr := procDeviceIoControl.Call(
			uintptr(h),
			uintptr(fsctlLockVolume),
			0, 0, 0, 0,
			uintptr(unsafe.Pointer(&returned)),
			0,
		)
		if lockR == 0 {
			// Try dismount without lock as a fallback for volumes that cannot
			// be locked but can still be dismounted.
			dismountR, _, dismountErr := procDeviceIoControl.Call(
				uintptr(h),
				uintptr(fsctlDismountVolume),
				0, 0, 0, 0,
				uintptr(unsafe.Pointer(&returned)),
				0,
			)
			if dismountR == 0 {
				syscall.CloseHandle(h)
				for _, hh := range handles {
					syscall.CloseHandle(hh)
				}
				return nil, fmt.Errorf(
					"could not lock or dismount volume %c: (lock: %v, dismount: %v); close programs using the drive and retry",
					letter, lockErr, dismountErr,
				)
			}
		} else {
			dismountR, _, dismountErr := procDeviceIoControl.Call(
				uintptr(h),
				uintptr(fsctlDismountVolume),
				0, 0, 0, 0,
				uintptr(unsafe.Pointer(&returned)),
				0,
			)
			if dismountR == 0 {
				syscall.CloseHandle(h)
				for _, hh := range handles {
					syscall.CloseHandle(hh)
				}
				return nil, fmt.Errorf("could not dismount volume %c: %v", letter, dismountErr)
			}
		}
		handles = append(handles, h)
	}
	return handles, nil
}

func openDisk(path string) (*diskTarget, error) {
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
		return &diskTarget{f: f, size: st.Size(), regular: true, path: path}, nil
	}

	var locks []syscall.Handle
	if diskNum, ok := parsePhysicalDriveNumber(path); ok {
		var err error
		locks, err = lockVolumesForDisk(diskNum)
		if err != nil {
			return nil, fmt.Errorf("prepare physical disk %d: %w", diskNum, err)
		}
	}

	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		for _, h := range locks {
			syscall.CloseHandle(h)
		}
		return nil, err
	}
	h, err := syscall.CreateFile(
		p,
		genericRead|genericWrite,
		fileShareRead|fileShareWrite,
		nil,
		openExisting,
		0,
		0,
	)
	if err != nil {
		for _, hh := range locks {
			syscall.CloseHandle(hh)
		}
		return nil, fmt.Errorf("CreateFile %s: %w (run as Administrator)", path, err)
	}
	f := os.NewFile(uintptr(h), path)
	var info struct{ Length int64 }
	var returned uint32
	r1, _, e := procDeviceIoControl.Call(
		f.Fd(),
		uintptr(ioctlDiskGetLenInfo),
		0, 0,
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Sizeof(info)),
		uintptr(unsafe.Pointer(&returned)),
		0,
	)
	if r1 == 0 {
		f.Close()
		for _, hh := range locks {
			syscall.CloseHandle(hh)
		}
		return nil, fmt.Errorf("DeviceIoControl(IOCTL_DISK_GET_LENGTH_INFO) on %s: %v", path, e)
	}
	return &diskTarget{f: f, size: info.Length, regular: false, path: path, locks: locks}, nil
}
