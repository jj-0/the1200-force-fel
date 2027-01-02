//go:build linux

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const blkGetSize64 = 0x80081272

type diskTarget struct {
	f       *os.File
	size    int64
	regular bool
	path    string
}

func (d *diskTarget) Close() error {
	return d.f.Close()
}

func openDisk(path string) (*diskTarget, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w (run as root for a block device)", path, err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if st.Mode().IsRegular() {
		return &diskTarget{f: f, size: st.Size(), regular: true, path: path}, nil
	}
	if st.Mode()&os.ModeDevice == 0 {
		f.Close()
		return nil, fmt.Errorf("%s is not a block device or regular image file", path)
	}
	var size uint64
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(blkGetSize64), uintptr(unsafe.Pointer(&size)))
	if errno != 0 {
		f.Close()
		return nil, fmt.Errorf("BLKGETSIZE64 on %s: %v", path, errno)
	}
	return &diskTarget{f: f, size: int64(size), regular: false, path: path}, nil
}
