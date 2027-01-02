package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	fatReservedSectors = 32
	fatNumFATs         = 2
	rootCluster        = 2
	// FAT32 allows clusters up to 0x0FFFFFF5; stay one below the EOC range.
	fatMaxClusters       = 0x0FFFFFF4
	maxPreferredClusters = 4000000
)

type fatLayout struct {
	spc          uint32
	fatSectors   uint32
	clusters     uint32
	clusterBytes uint64
}

func ceilDiv(a, b uint64) uint64 {
	if a == 0 {
		return 0
	}
	return (a + b - 1) / b
}

func planFAT32(totalSectors uint32) (*fatLayout, error) {
	if totalSectors <= fatReservedSectors+2 {
		return nil, fmt.Errorf("partition too small for FAT32 (%d sectors)", totalSectors)
	}
	var fallback *fatLayout
	for _, spc := range []uint64{1, 2, 4, 8, 16, 32, 64} {
		fat := uint64(1)
		var clusters uint64
		for i := 0; i < 32; i++ {
			usable := uint64(totalSectors) - fatReservedSectors - fatNumFATs*fat
			if usable <= 0 {
				clusters = 0
				break
			}
			clusters = usable / spc
			need := ceilDiv((clusters+2)*4, 512)
			if need == fat {
				break
			}
			fat = need
		}
		usable := uint64(totalSectors) - fatReservedSectors - fatNumFATs*fat
		if usable <= 0 {
			continue
		}
		clusters = usable / spc
		if fat*128 < clusters+2 {
			continue
		}
		if clusters < 65525 || clusters > fatMaxClusters {
			continue
		}
		layout := &fatLayout{
			spc:          uint32(spc),
			fatSectors:   uint32(fat),
			clusters:     uint32(clusters),
			clusterBytes: spc * 512,
		}
		if clusters <= maxPreferredClusters {
			return layout, nil
		}
		// Larger volumes fall back to the largest supported cluster size
		// (32 KiB), keeping the FAT tables as small as possible.
		fallback = layout
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, fmt.Errorf("partition of %d sectors cannot be formatted as FAT32 with a supported cluster size", totalSectors)
}

func put16(b []byte, off int, v uint16) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
}

func put32(b []byte, off int, v uint32) {
	b[off] = byte(v)
	b[off+1] = byte(v >> 8)
	b[off+2] = byte(v >> 16)
	b[off+3] = byte(v >> 24)
}

func writeAtFull(f *os.File, b []byte, off int64) error {
	for len(b) > 0 {
		n, err := f.WriteAt(b, off)
		if err != nil {
			return err
		}
		if n <= 0 {
			return fmt.Errorf("short write at offset %d", off)
		}
		b = b[n:]
		off += int64(n)
	}
	return nil
}

func writeZeros(f *os.File, off, length int64) error {
	chunk := make([]byte, 1<<20)
	for length > 0 {
		n := int64(len(chunk))
		if length < n {
			n = length
		}
		if err := writeAtFull(f, chunk[:n], off); err != nil {
			return err
		}
		off += n
		length -= n
	}
	return nil
}

func writeMBR(f *os.File, startSector uint32, sectors uint32) error {
	mbr := make([]byte, sectorSize)
	pe := mbr[446:462]
	pe[0] = 0x00
	pe[1] = 0xFE
	pe[2] = 0xFF
	pe[3] = 0xFF
	pe[4] = 0x0C
	pe[5] = 0xFE
	pe[6] = 0xFF
	pe[7] = 0xFF
	put32(pe, 8, startSector)
	put32(pe, 12, sectors)
	mbr[510] = 0x55
	mbr[511] = 0xAA
	return writeAtFull(f, mbr, 0)
}

func writePayload(f *os.File, off int64, payload []byte) error {
	sector := make([]byte, sectorSize)
	copy(sector, payload)
	return writeAtFull(f, sector, off)
}

func clearOldPartitionMetadata(f *os.File, totalSectors uint64) error {
	// Clear primary GPT/LBA-1 metadata and the backup GPT area, while the
	// caller subsequently writes the REMOVE_CMD payload into N-2.
	if err := writeZeros(f, 1*sectorSize, 33*512); err != nil {
		return err
	}
	tailSectors := uint64(34)
	if totalSectors <= tailSectors+1 {
		return nil
	}
	return writeZeros(f, int64(totalSectors-tailSectors)*sectorSize, int64(tailSectors)*sectorSize)
}

func shortName(name string) [11]byte {
	up := strings.ToUpper(name)
	base := up
	ext := ""
	if i := strings.LastIndexByte(up, '.'); i >= 0 {
		base = up[:i]
		ext = up[i+1:]
	}
	var out [11]byte
	for i := range out {
		out[i] = ' '
	}
	copy(out[0:8], []byte(base))
	copy(out[8:11], []byte(ext))
	return out
}

func lfnChecksum(short [11]byte) byte {
	var sum byte
	for _, c := range short {
		sum = ((sum & 1) << 7) + (sum >> 1) + c
	}
	return sum
}

func makeLFNEntry(name string, short [11]byte) []byte {
	chars := utf16.Encode([]rune(name))
	e := make([]byte, 32)
	e[0] = 0x41 // last/only LFN entry, sequence 1
	e[11] = 0x0F
	e[13] = lfnChecksum(short)
	offsets := []int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30}
	for i, off := range offsets {
		var v uint16 = 0xFFFF
		if i < len(chars) {
			v = chars[i]
		} else if i == len(chars) {
			v = 0
		}
		put16(e, off, v)
	}
	return e
}

func makeShortEntry(name string, short [11]byte, cluster uint32, size uint32) []byte {
	e := make([]byte, 32)
	copy(e[0:11], short[:])
	e[11] = 0x20 // archive
	put16(e, 20, uint16(cluster>>16))
	put16(e, 26, uint16(cluster))
	put32(e, 28, size)
	return e
}

type fileAlloc struct {
	file     fatFile
	start    uint32
	count    uint32
	clusters []uint32
}

func formatFAT32(f *os.File, partOff int64, totalSectors uint32, label string, files []fatFile, layout *fatLayout) error {
	if len(label) > 11 {
		return fmt.Errorf("label %q is longer than 11 characters", label)
	}
	var label11 [11]byte
	for i := range label11 {
		label11[i] = ' '
	}
	copy(label11[:], []byte(strings.ToUpper(label)))

	spc := layout.spc
	fatSectors := layout.fatSectors
	clusters := layout.clusters
	clusterBytes := layout.clusterBytes
	if clusterBytes == 0 || spc == 0 {
		return fmt.Errorf("invalid FAT32 layout")
	}

	nextCluster := uint32(3)
	allocs := make([]fileAlloc, 0, len(files))
	usedClusters := uint32(1) // root directory cluster 2
	for _, file := range files {
		n := ceilDiv(uint64(len(file.data)), clusterBytes)
		if n > uint64(^uint32(0)) {
			return fmt.Errorf("file %s is too large", file.name)
		}
		count := uint32(n)
		if count == 0 {
			allocs = append(allocs, fileAlloc{file: file})
			continue
		}
		if uint64(nextCluster)+uint64(count) > uint64(clusters)+2 {
			return fmt.Errorf("files do not fit in FAT32 partition")
		}
		a := fileAlloc{file: file, start: nextCluster, count: count}
		for i := uint32(0); i < count; i++ {
			a.clusters = append(a.clusters, a.start+i)
		}
		allocs = append(allocs, a)
		nextCluster += count
		usedClusters += count
	}

	boot := make([]byte, 512)
	boot[0] = 0xEB
	boot[1] = 0x58
	boot[2] = 0x90
	copy(boot[3:11], []byte("MSWIN4.1"))
	put16(boot, 11, sectorSize)
	boot[13] = byte(spc)
	put16(boot, 14, fatReservedSectors)
	boot[16] = fatNumFATs
	put16(boot, 17, 0)
	put16(boot, 19, 0)
	boot[21] = 0xF8
	put16(boot, 22, 0)
	put16(boot, 24, 63)
	put16(boot, 26, 255)
	put32(boot, 28, partStartSector)
	put32(boot, 32, totalSectors)
	put32(boot, 36, fatSectors)
	put16(boot, 40, 0)
	put16(boot, 42, 0)
	put32(boot, 44, rootCluster)
	put16(boot, 48, 1)
	put16(boot, 50, 6)
	boot[64] = 0x80
	boot[66] = 0x29
	put32(boot, 67, 0x54483132)
	copy(boot[71:82], label11[:])
	copy(boot[82:90], []byte("FAT32   "))
	boot[510] = 0x55
	boot[511] = 0xAA

	fsinfo := make([]byte, 512)
	put32(fsinfo, 0, 0x41615252)
	put32(fsinfo, 484, 0x61417272)
	freeClusters := clusters - usedClusters
	put32(fsinfo, 488, freeClusters)
	nextFree := nextCluster
	if nextFree > clusters+1 {
		nextFree = 0xFFFFFFFF
	}
	put32(fsinfo, 492, nextFree)
	fsinfo[510] = 0x55
	fsinfo[511] = 0xAA

	// Clear the FAT32 reserved area first so old filesystem superblocks
	// (for example an old ext4 superblock at offset 1024) cannot confuse
	// libblkid/udev.
	if err := writeZeros(f, partOff, int64(fatReservedSectors)*512); err != nil {
		return err
	}
	// Boot sector and FSInfo (primary + backup).
	if err := writeAtFull(f, boot, partOff); err != nil {
		return err
	}
	if err := writeAtFull(f, fsinfo, partOff+512); err != nil {
		return err
	}
	if err := writeAtFull(f, boot, partOff+6*512); err != nil {
		return err
	}
	if err := writeAtFull(f, fsinfo, partOff+7*512); err != nil {
		return err
	}

	// Zero both FAT tables, then write only the used entries.
	fatBytes := int64(fatSectors) * 512
	for copyIdx := 0; copyIdx < fatNumFATs; copyIdx++ {
		base := partOff + int64(fatReservedSectors)*512 + int64(copyIdx)*fatBytes
		if err := writeZeros(f, base, fatBytes); err != nil {
			return err
		}
	}
	setFAT := func(idx, val uint32) error {
		for copyIdx := 0; copyIdx < fatNumFATs; copyIdx++ {
			base := partOff + int64(fatReservedSectors)*512 + int64(copyIdx)*fatBytes
			byteOff := base + int64(idx)*4
			sectorStart := byteOff &^ int64(sectorSize-1)
			within := int(byteOff - sectorStart)
			buf := make([]byte, sectorSize)
			if _, err := f.ReadAt(buf, sectorStart); err != nil {
				return err
			}
			binary.LittleEndian.PutUint32(buf[within:within+4], val)
			if err := writeAtFull(f, buf, sectorStart); err != nil {
				return err
			}
		}
		return nil
	}
	if err := setFAT(0, 0x0FFFFFF8); err != nil {
		return err
	}
	if err := setFAT(1, 0x0FFFFFFF); err != nil {
		return err
	}
	if err := setFAT(rootCluster, 0x0FFFFFFF); err != nil {
		return err
	}
	for _, a := range allocs {
		for i, c := range a.clusters {
			val := uint32(0x0FFFFFFF)
			if i+1 < len(a.clusters) {
				val = a.clusters[i+1]
			}
			if err := setFAT(c, val); err != nil {
				return err
			}
		}
	}

	// Build root directory entries (volume label + LFN/short pairs).
	rootDir := make([]byte, 0, 512)
	vol := make([]byte, 32)
	copy(vol[0:11], label11[:])
	vol[11] = 0x08
	rootDir = append(rootDir, vol...)
	for _, a := range allocs {
		short := shortName(a.file.name)
		lfn := makeLFNEntry(a.file.name, short)
		shortEnt := makeShortEntry(a.file.name, short, a.start, uint32(len(a.file.data)))
		rootDir = append(rootDir, lfn...)
		rootDir = append(rootDir, shortEnt...)
	}
	if uint64(len(rootDir)) > clusterBytes {
		return fmt.Errorf("root directory entries exceed cluster size")
	}

	dataStart := partOff + int64(fatReservedSectors+fatNumFATs*fatSectors)*512
	clusterOff := func(cluster uint32) int64 {
		return dataStart + int64(cluster-2)*int64(clusterBytes)
	}
	rootBuf := make([]byte, int(clusterBytes))
	copy(rootBuf, rootDir)
	if err := writeAtFull(f, rootBuf, clusterOff(rootCluster)); err != nil {
		return err
	}

	for _, a := range allocs {
		for i, c := range a.clusters {
			chunk := make([]byte, int(clusterBytes))
			start := uint64(i) * clusterBytes
			if start < uint64(len(a.file.data)) {
				copy(chunk, a.file.data[start:])
			}
			if err := writeAtFull(f, chunk, clusterOff(c)); err != nil {
				return err
			}
		}
	}
	return nil
}
