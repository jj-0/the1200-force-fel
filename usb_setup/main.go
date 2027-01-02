// License / attribution: free to use. If you use this tool, please credit
// "Entering FEL mode without opening the case" by jj-0:
// https://github.com/jj-0/fel_mode_from_linux
// Modifications or improvements should be reported back to jj-0 on GitHub:
// https://github.com/jj-0

package main

import (
	"bufio"
	"embed"
	"flag"
	"fmt"
	"os"
	"strings"
)

//go:embed start.sh fel_mode
var embedded embed.FS

const (
	fatLabel        = "THE1200X"
	sectorSize      = 512
	partStartSector = 2048
	tailGapSectors  = 2
)

var iswSignature = []byte("Intel Raid ISM Cfg Sig. ")

type fatFile struct {
	name string
	data []byte
}

func makeWaitFelCommand(label string) string {
	return fmt.Sprintf(
		`/bin/sh -c "/bin/sh -c 'exec >/dev/console 2>&1;echo WAITFEL_START;while [ ! -b /dev/disk/by-label/%s ];do /bin/sleep 1;done;echo WAITFEL_DEVICE;while :;do for x in $(/bin/ls -l /dev/disk/by-label/%s);do L=$x;done;L=${L##*/};M=;while read a b c;do [ $a = /dev/$L ]&&M=$b;done </proc/mounts;[ x$M != x ]&&break;/bin/sleep 1;done;echo WAITFEL_MOUNT=$M;USB_MOUNT=$M;. $M/start.sh;echo WAITFEL_END=$?' </dev/null >/dev/null 2>&1 &"`,
		label, label,
	)
}

func makePayload(label string) (string, []byte, error) {
	cmd := makeWaitFelCommand(label)
	payload := make([]byte, 0, len(iswSignature)+len(cmd)+32)
	payload = append(payload, iswSignature...)
	payload = append(payload, "\nE:REMOVE_CMD="...)
	payload = append(payload, cmd...)
	payload = append(payload, 0)
	if len(payload) > sectorSize {
		return cmd, nil, fmt.Errorf("REMOVE_CMD payload too long for one sector (%d/%d bytes)", len(payload), sectorSize)
	}
	return cmd, payload, nil
}

func main() {
	yes := flag.Bool("yes", false, "do not ask for confirmation")
	dry := flag.Bool("dry-run", false, "show layout only; do not write")
	clear := flag.Bool("clear", false, "clear the last two ISW sectors without partitioning/formatting")
	list := flag.Bool("list", false, "list removable USB disks with filesystem labels")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: %s [--list] [--yes] [--dry-run] [--clear] <usb-device-or-image>\n", os.Args[0])
		fmt.Fprintln(os.Stderr, "Erases the target, creates one MBR/FAT32 partition labelled THE1200X,")
		fmt.Fprintln(os.Stderr, "copies start.sh and fel_mode, and writes the wait-fel REMOVE_CMD payload.")
		fmt.Fprintln(os.Stderr, "With --clear, only zero the last two whole-disk 512-byte sectors.")
		fmt.Fprintln(os.Stderr, "With --list, show removable USB disks, their labels, and physical disk path.")
	}
	flag.Parse()
	if *list {
		if err := listRemovableDisks(); err != nil {
			fmt.Fprintln(os.Stderr, "list:", err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	startSh, err := embedded.ReadFile("start.sh")
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedded start.sh:", err)
		os.Exit(1)
	}
	felMode, err := embedded.ReadFile("fel_mode")
	if err != nil {
		fmt.Fprintln(os.Stderr, "embedded fel_mode:", err)
		os.Exit(1)
	}

	cmd, payload, err := makePayload(fatLabel)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	target := flag.Arg(0)
	d, err := openDisk(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer d.Close()

	if d.size <= 0 || d.size%sectorSize != 0 {
		fmt.Fprintf(os.Stderr, "error: target size %d is not a positive multiple of %d\n", d.size, sectorSize)
		os.Exit(1)
	}
	totalSectors := uint64(d.size) / sectorSize
	if totalSectors <= uint64(partStartSector+tailGapSectors+1024) {
		fmt.Fprintln(os.Stderr, "error: target is too small")
		os.Exit(1)
	}
	if *clear {
		fmt.Printf("target            : %s\n", target)
		fmt.Printf("size              : %d bytes (%d sectors of %d)\n", d.size, totalSectors, sectorSize)
		fmt.Printf("clear ISW sectors : %d..%d (zeroed; MBR/FAT/files left unchanged)\n", totalSectors-2, totalSectors-1)
		fmt.Printf("WARNING           : this removes the REMOVE_CMD payload from %s\n", target)
		if *dry {
			fmt.Println("dry run; not modifying target")
			return
		}
		if !*yes {
			fmt.Print("Type ERASE to clear the ISW sectors: ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if strings.TrimSpace(line) != "ERASE" {
				fmt.Fprintln(os.Stderr, "aborted")
				os.Exit(1)
			}
		}
		if err := writeZeros(d.f, int64(totalSectors-2)*sectorSize, 2*sectorSize); err != nil {
			fmt.Fprintln(os.Stderr, "clear ISW sectors:", err)
			os.Exit(1)
		}
		if err := d.f.Sync(); err != nil {
			fmt.Fprintln(os.Stderr, "sync:", err)
			os.Exit(1)
		}
		fmt.Println("done")
		return
	}
	partSectors64 := totalSectors - uint64(partStartSector) - uint64(tailGapSectors)
	if partSectors64 > 0xFFFFFFFF {
		fmt.Fprintln(os.Stderr, "error: partition would exceed the 32-bit MBR sector limit")
		os.Exit(1)
	}
	partSectors := uint32(partSectors64)
	files := []fatFile{
		{name: "start.sh", data: startSh},
		{name: "fel_mode", data: felMode},
	}
	layout, err := planFAT32(partSectors)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	fmt.Printf("target            : %s\n", target)
	fmt.Printf("size              : %d bytes (%d sectors of %d)\n", d.size, totalSectors, sectorSize)
	fmt.Printf("MBR partition     : type 0x0c, start sector %d (1 MiB aligned), end sector %d\n", partStartSector, uint64(partStartSector)+partSectors64-1)
	fmt.Printf("partition size    : %d sectors\n", partSectors)
	fmt.Printf("trailing reserved : sectors %d..%d (payload at %d; last sector untouched)\n", totalSectors-2, totalSectors-1, totalSectors-2)
	fmt.Printf("FAT32             : %d sectors/cluster (%d bytes), %d clusters, %d FAT sectors\n", layout.spc, layout.clusterBytes, layout.clusters, layout.fatSectors)
	fmt.Printf("files             : start.sh (%d bytes), fel_mode (%d bytes)\n", len(startSh), len(felMode))
	fmt.Printf("REMOVE_CMD        : %d bytes (%d sector bytes with ISW injection)\n", len(cmd), len(payload))
	fmt.Printf("WARNING           : this erases every partition and file on %s\n", target)

	if *dry {
		fmt.Println("dry run; not modifying target")
		return
	}
	if !*yes {
		fmt.Print("Type ERASE to permanently erase the target: ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(line) != "ERASE" {
			fmt.Fprintln(os.Stderr, "aborted")
			os.Exit(1)
		}
	}

	if err := clearOldPartitionMetadata(d.f, totalSectors); err != nil {
		fmt.Fprintln(os.Stderr, "clear old partition metadata:", err)
		os.Exit(1)
	}
	if err := writeMBR(d.f, partStartSector, partSectors); err != nil {
		fmt.Fprintln(os.Stderr, "write MBR:", err)
		os.Exit(1)
	}
	if err := formatFAT32(d.f, int64(partStartSector)*sectorSize, partSectors, fatLabel, files, layout); err != nil {
		fmt.Fprintln(os.Stderr, "write FAT32:", err)
		os.Exit(1)
	}
	if err := writePayload(d.f, int64(totalSectors-2)*sectorSize, payload); err != nil {
		fmt.Fprintln(os.Stderr, "write REMOVE_CMD payload:", err)
		os.Exit(1)
	}
	if err := d.f.Sync(); err != nil {
		fmt.Fprintln(os.Stderr, "sync:", err)
		os.Exit(1)
	}
	fmt.Println("done")
}
