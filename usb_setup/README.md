# the1200-usb-setup

Static Go binaries that prepare a USB stick for the THE1200 wait-fel flow.

## What it writes

- New DOS/MBR partition table with one FAT32 partition (type `0x0c`), label
  `THE1200X`, starting at LBA 2048 (1 MiB aligned).
- The partition uses all remaining space except the final two whole-disk
  512-byte sectors:
  - partition ends at `N-3`
  - the ISW/REMOVE_CMD payload is written at `N-2`
  - sector `N-1` is left untouched
- Root files: `start.sh` and `fel_mode` (both embedded in each executable).
- `start.sh` copies `fel_mode` to `/tmp/fel_mode` and runs it with `-r` to
  enter FEL after the `THE1200X` partition is reinserted/mounted.

## Options

```text
--list       list removable USB disks with physical disk path and labels
--clear      zero only the final two whole-disk 512-byte sectors (ISW payload)
--dry-run    show layout/plan without writing
--yes        skip the interactive ERASE confirmation
```

`--clear` leaves the MBR, FAT32 filesystem, and files intact; it only removes
the ISW/REMOVE_CMD trigger so the stick will not run `start.sh` on removal.

## Linux usage

```sh
./the1200-usb-setup-linux-amd64 --list
sudo ./the1200-usb-setup-linux-amd64 /dev/sdX
sudo ./the1200-usb-setup-linux-amd64 --yes /dev/sdX
sudo ./the1200-usb-setup-linux-amd64 --clear /dev/sdX
./the1200-usb-setup-linux-amd64 --dry-run /dev/sdX
```

## Windows usage

Run an elevated Command Prompt/PowerShell. The tool attempts to lock and
dismount mounted volumes on the target physical disk before opening the raw
disk, so a mounted drive letter (for example `D:`) should be handled
automatically. If locking/dismounting fails, close programs using the drive or
remove its drive letter/offline it first, then:

```bat
the1200-usb-setup-windows-amd64.exe --list
the1200-usb-setup-windows-amd64.exe --yes \\.\PhysicalDrive2
the1200-usb-setup-windows-amd64.exe --clear --yes \\.\PhysicalDrive2
```

Windows raw-disk writes are sector-aligned; FAT entry updates use aligned
read-modify-write and root directories are written as complete clusters.

## Build

From this directory:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o the1200-usb-setup-linux-amd64 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -trimpath -ldflags '-s -w' -o the1200-usb-setup-linux-armv7 .
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o the1200-usb-setup-linux-aarch64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o the1200-usb-setup-windows-amd64.exe .
```

`fel_mode` and `start.sh` are embedded with `//go:embed`; refresh the copies in
this directory before rebuilding if those files change. `fel_mode` is supplied
in the release `prebuilt/fel_mode` asset rather than tracked in the source tree
(copy it into this directory before running `go build`).

## License and attribution

Free to use. If you use this tool, please credit “Entering FEL mode without
opening the case” by jj-0 — https://github.com/jj-0/fel_mode_from_linux.
Modifications or improvements should be reported back to jj-0 on GitHub
(https://github.com/jj-0).
