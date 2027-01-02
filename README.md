# THE1200 Force FEL

## License and attribution

This tool is free to use, modify, and share. If you use it, please credit:

> “Entering FEL mode without opening the case” by jj-0 —
> https://github.com/jj-0/fel_mode_from_linux

If you make modifications or improvements, please report them back to jj-0 on
GitHub (https://github.com/jj-0), for example via an issue or a pull request,
so they can be shared with others.

Suggested GitHub-friendly wording:

> Based on “Entering FEL mode without opening the case” by
> [@jj-0](https://github.com/jj-0) — https://github.com/jj-0/fel_mode_from_linux

Tools to make a THE1200 (Allwinner H6) enter Allwinner FEL mode from a normal
running system by inserting, then unplugging and then reinserting a specially
crafted USB stick.

Tested on **firmware v1.0.5 for THE1200** on the THEA1200, with its stock
Linux 3.10.65 aarch64 kernel and stock BusyBox/manhattan/udev userland. The
machine was verified in FEL with `sunxi-fel version` reporting
`AWUSBFEX soc=00001728(H6)`.

## Important warnings

- **Keep the last two disk sectors unused.** The ISW signature is written to
  the second-to-last 512-byte sector of the whole disk. Leave the final two
  sectors outside every partition, and preferably leave a larger gap (for
  example 1 MiB) at the end of the stick. Do not let any partition extend to
  the end of the disk; otherwise writing the payload can overwrite filesystem
  data or metadata. Use MBR/DOS rather than GPT, since GPT stores backup
  metadata in those final sectors.
- **Treat the stick as a live root exploit.** If this stick is inserted and
  removed on another device whose udev/libblkid stack has the same
  vulnerability, that device will also execute `REMOVE_CMD` as root and,
  once the `THE1200X` partition is mounted, source and run `start.sh`. This can
  have unintended consequences, including arbitrary root commands, system
  changes, or an unexpected reboot/FEL on that device. Only use it on hardware
  you own or are authorized to test. Before using the stick as ordinary
  storage elsewhere, restore or zero the ISW sector so the payload is no
  longer present.

## Contents

- `build_usb_exploit.py` - patches an existing FAT32 USB stick with an
  ISW/udev `REMOVE_CMD` payload. It changes only the second-to-last 512-byte
  sector of the whole disk; the partition table and FAT filesystem are left
  intact.
- `start.sh` - user-editable script placed on the USB stick. The waiter
  sources it as root with `USB_MOUNT` set to the stick's mountpoint; edit it
  to do whatever you want. The default copies `fel_mode` to `/tmp` and runs it.
- `setup_usb_stick.py` - destructive helper that sets up a whole USB stick
  from scratch: one FAT32 partition, `start.sh` and `fel_mode` copied into it,
  and the wait-fel ISW payload written at the end of the disk.
- `usb_setup/` - Go source for static whole-disk setup executables for Linux
  x86_64, ARMv7, AArch64, and Windows x86_64, with `--list`, `--clear`, and
  embedded `start.sh`/`fel_mode`.
- `fel_mode.c` - small ARM Linux helper that detects the Allwinner SoC, writes
  the FEL magic (`0x5AA5A55A`) to the EFEX flag register, verifies the
  readback, and triggers a watchdog reset.
- `devmem_ko.h` - embedded AArch64 `devmem.ko` used by `fel_mode` on H6 when
  `/dev/mem` is not available.
- `devmem_mod/` - source and Makefile for the embedded `devmem.ko` module.
- `RELEASE_NOTES.md` - release history.
- `dist/` - local release archives and prebuilt binaries (gitignored).

## Customize `start.sh`

`start.sh` is the customization point. When the stick is reinserted, the
wait-fel waiter sources it as root with `USB_MOUNT` set to the mounted
partition. Edit `start.sh` on the stick to do whatever you want — run
arbitrary commands, copy or execute other tools, or replace the default
`fel_mode` action completely. Changing `start.sh` does **not** require
re-patching the stick with `build_usb_exploit.py`.

The supplied default `start.sh` copies `fel_mode` to `/tmp/fel_mode` and runs
`/tmp/fel_mode -r`; keep, modify, or remove that as needed. Use LF line endings
and POSIX `/bin/sh` syntax because the script is sourced from a `ro,noexec`
mount.

### Tip: switched USB hub

If you use a customised `start.sh`, an easy way to trigger it repeatedly is to
connect a USB hub with individual on/off switches per port and put the stick
in one of those switched ports. Activating the payload is then as simple as
switching that port on, off, and on again — simulating the unplug/reinsert
cycle without physically handling the stick. Use a hub whose switch actually
cuts power and data to the port.

## How it works

1. `libblkid`'s `isw_raid_member` prober builds `VERSION` from an
   unterminated ISW signature in the disk's second-to-last 512-byte sector.
2. The crafted value begins with a newline and `E:REMOVE_CMD=...`, so eudev
   stores an additional `REMOVE_CMD` property in its udev database.
3. On whole-disk removal, `/lib/udev/rules.d/50-udev-default.rules` executes
   `REMOVE_CMD` as root.
4. In the default wait-fel mode, that command waits for the stick to be
   reinserted and auto-mounted by `manhattan`. It resolves the mounted partition by following
   `/dev/disk/by-label/<label>` and matching that device in `/proc/mounts`, so
   it does not depend on `/tmp/mnt/usb0` or `/tmp/mnt/usb1` and works with
   multiple partitions. It sets    `USB_MOUNT` to the mountpoint, sources
   `start.sh` from the stick, and lets `start.sh` copy `fel_mode` to
   `/tmp/fel_mode` and run `/tmp/fel_mode -r`. The generated inner command
   avoids double quotes because udev's argv parser is not shell-quote aware.

Wait-fel is the default mode for THEA1200. It handles two relevant device
quirks: the stock BusyBox has no `setsid` applet, and the stick is already
mounted read-only/noexec by `manhattan` when reinserted. No `/etc` files or
init scripts are modified; all custom actions are managed by editing
`start.sh` on the stick.

### Why source `start.sh` instead of executing it?

`manhattan` mounts the reinserted stick read-only and `noexec`. Executing
`start.sh` directly would require `mount -o remount,rw,exec` first, which
makes the stick writable again and adds another failure point. Sourcing
(`. "$M/start.sh"`) only needs read access to the script, so it works on the
existing `ro,noexec` mount with no remount at all. `start.sh` then copies
`fel_mode` to `/tmp` (tmpfs, writable and executable) with `cp -p` so the
execute bit is preserved, and runs `/tmp/fel_mode -r` from there. Sourcing is
therefore the preferred method.

## Requirements

- Linux host with `python3`, `lsblk`, and `blockdev`.
- An existing USB stick with a DOS/MBR partition table and a FAT32 partition
  labelled `THE1200X` (or another label passed with `--label`).
  `build_usb_exploit.py` does **not** partition or format a stick. Multiple
  partitions are supported; ensure the label is unique and the last two
  whole-disk sectors are not part of any partition.
- Root privileges for writing the block device.
- `start.sh` and `fel_mode` copied into the root of the FAT32 partition.
- For verification on the host: `lsusb` and optionally `sunxi-fel`.

## Create a fresh stick with the ready-made executable

The ready-made static executables are the primary method. They create the MBR
table, one FAT32 partition labelled `THE1200X`, copy the embedded `start.sh`
and `fel_mode`, and write the wait-fel ISW payload at the second-to-last
whole-disk sector. The partition uses all remaining space after the 1 MiB
aligned start except the final two sectors.

```text
the1200-usb-setup-linux-amd64
the1200-usb-setup-linux-armv7
the1200-usb-setup-linux-aarch64
the1200-usb-setup-windows-amd64.exe
```

### Linux example

```sh
# List removable USB disks and their labels:
./the1200-usb-setup-linux-amd64 --list

# Preview the layout without writing:
./the1200-usb-setup-linux-amd64 --dry-run /dev/sdX

# Erase and set up (prompts for confirmation):
sudo ./the1200-usb-setup-linux-amd64 /dev/sdX

# Non-interactive:
sudo ./the1200-usb-setup-linux-amd64 --yes /dev/sdX

# Later: remove only the ISW/REMOVE_CMD trigger, leaving MBR/FAT/files intact:
sudo ./the1200-usb-setup-linux-amd64 --clear /dev/sdX
```

### Windows example

Run an elevated (Administrator) Command Prompt or PowerShell. The tool tries
to lock and dismount mounted volumes on the target disk first. If that fails,
close programs using the drive or remove its drive letter/offline it with Disk
Management, `diskpart`, or `mountvol`.

```bat
:: List removable USB disks and volume labels:
the1200-usb-setup-windows-amd64.exe --list

:: Preview the layout without writing:
the1200-usb-setup-windows-amd64.exe --dry-run \\.\PhysicalDrive2

:: Erase and set up (prompts for confirmation):
the1200-usb-setup-windows-amd64.exe \\.\PhysicalDrive2

:: Non-interactive:
the1200-usb-setup-windows-amd64.exe --yes \\.\PhysicalDrive2

:: Later: remove only the ISW/REMOVE_CMD trigger:
the1200-usb-setup-windows-amd64.exe --clear --yes \\.\PhysicalDrive2
```

`--list` shows removable USB physical disks and filesystem labels; `--clear`
zeros only the last two whole-disk sectors, removing the ISW/REMOVE_CMD
trigger without touching the MBR/FAT/files. See `usb_setup/README.md` for
build instructions.

### Python alternative (`setup_usb_stick.py`)

`setup_usb_stick.py` is the older Python implementation and is kept as a
fallback. **It also erases all data on the target device.** It creates a
DOS/MBR partition table with one FAT32 partition (type 0x0c), leaves a 1 MiB
gap at the start and end, copies `start.sh` and `fel_mode`, and writes the
wait-fel payload.

```sh
python3 setup_usb_stick.py --dry-run /dev/sdX
sudo python3 setup_usb_stick.py /dev/sdX
sudo python3 setup_usb_stick.py --yes /dev/sdX
```

It requires the target to be the **whole disk**, plus `lsblk`, `blockdev`,
`sfdisk`, `mkfs.vfat`/`mkfs.fat`, `mount`, and `umount`; `wipefs`, `partprobe`,
and `udevadm` are used when available.

Remember the [Important warnings](#important-warnings): the last two sectors
must remain unused and the finished stick is a live root exploit on any other
device with the same vulnerable udev/libblkid stack.

## Patch an existing FAT32 stick with `build_usb_exploit.py`

Use this only if you already have a formatted FAT32 stick/image and want to
patch it without reformatting; for a fresh stick, use the ready-made
executable above.

1. Copy `start.sh` and `fel_mode` from the release archive (or build
   `fel_mode`, below) to the root of the FAT32 partition labelled `THE1200X`.
2. Unmount all partitions of the stick on the host:

   ```sh
   lsblk /dev/sdX
   sudo umount /dev/sdX1
   ```

   Make sure desktop auto-mount does not remount it while the script runs.

3. Dry-run, then write the payload to the **whole disk** (not a partition):

   ```sh
   sudo python3 build_usb_exploit.py --dry-run /dev/sdX
   sudo python3 build_usb_exploit.py /dev/sdX
   ```

   The script also accepts a partition such as `/dev/sdX1` and resolves its
   parent whole disk, or an existing image file.

4. Safely eject the stick.

## Trigger FEL on the THEA1200

1. Boot the THEA1200 normally with the crafted stick inserted.
2. Unplug the stick, then plug it back in.
3. Wait a few seconds. The stick is auto-mounted by `manhattan`; the waiter
   sources `start.sh`, which copies `fel_mode` to `/tmp/fel_mode` and runs it
   with `-r`. No `exec` remount is needed.

Serial console output on success looks like:

```text
WAITFEL_START
WAITFEL_DEVICE
WAITFEL_MOUNT=/tmp/mnt/usb0
start.sh: running /tmp/fel_mode -r
Loaded embedded devmem.ko for H6
Detected SoC ID from device tree: 0x1728
SoC: H6 (sun50i)
FEL flag register: 0x07000108
Writing FEL magic 0x5AA5A55A...
Read back:     0x5AA5A55A
Success! FEL magic value written correctly.
Triggering watchdog reset...
rtc[2] value = 0x5aa5a55a
eraly jump fel
```

On the host:

```sh
lsusb | grep 1f3a:efe8
sunxi-fel version
```

The second command should report `AWUSBFEX soc=00001728(H6)`.

## `build_usb_exploit.py` options

```text
target       Existing whole disk, partition, or image file
--label      Filesystem label to wait for (default: THE1200X)
--wait-fel   Explicit wait-fel mode (default; kept for compatibility)
--dry-run    Show what would be written; do not write
--force      Skip mounted/FAT/label safety checks
--FEL        Legacy direct mode: write/read SUNXI_EFEX_FLAG + reboot to REMOVE_CMD
--soc        SoC register for --FEL: a20, a33, h3, h5, or h6 (default: h6)
```

Wait-fel is the default mode. The older `--FEL` direct mode expects
`/sbin/devmem` and `/sbin/reboot` to exist already; on the stock THEA1200
`/dev/mem` is unavailable without loading the module, which is why the tested
flow uses `start.sh`, `fel_mode`, and its embedded `devmem.ko`.

No `/etc` files or init scripts are installed or modified. Edit `start.sh`
on the stick to do whatever you want; this requires no changes to
`build_usb_exploit.py` and no re-patching.

## `start.sh`

`start.sh` lives in the root of the FAT32 partition next to `fel_mode`.
Edit this file freely to customize what happens after reinsertion; the
default FEL logic is only a starting point. The wait-fel waiter runs:

```sh
USB_MOUNT=<manhattan mountpoint>; . "$USB_MOUNT/start.sh"
```

Because it is sourced, `start.sh` must be POSIX `/bin/sh` compatible and
receives the mountpoint in `USB_MOUNT`. It copies `fel_mode` from the stick to
`/tmp/fel_mode` with `cp -p` (preserving the execute bit) and runs
`/tmp/fel_mode -r`. When started directly (for example
`/tmp/mnt/usb0/start.sh`), it derives the directory from `$0`; direct
execution from the stick still requires the stick to be executable, so the
wait-fel path uses sourcing.

## `fel_mode` usage

Run as root on the target:

```sh
./fel_mode -c    # detect SoC and load embedded devmem.ko if needed; no reset
./fel_mode -r    # write FEL magic, verify, trigger watchdog reset
./fel_mode       # write FEL magic and verify, but do not reset
./fel_mode -h    # help and supported SoCs
```

Supported SoCs: A20, A33/R16, H3/H2+, H5, and H6. H6 is the tested target.
On H6, if `/dev/mem` is absent, `fel_mode` writes its embedded `devmem.ko` to
`/tmp/.devmem.ko` and loads it via `/sbin/insmod`.

## Building

`fel_mode` is a static 32-bit ARM executable. It was built with Linaro GCC
4.9.3:

```sh
arm-linux-gnueabihf-gcc -std=gnu99 -static -Os -s -o fel_mode fel_mode.c
```

The `devmem_ko.h` header is included in the repository and is required by
`fel_mode.c`. Rebuilding `devmem.ko` requires the matching THEA1200 kernel
headers and an AArch64 Linaro GCC 4.9.3 toolchain; see `devmem_mod/`.
The prebuilt `fel_mode` SHA-256 is
`0bf9ad159ec1ec927e5310957689fe7d2a933c9e25c4420ad7acf3fe138d9175`.

## Release

Release `v1.3.0` is published at
https://github.com/jj-0/the1200-force-fel and tagged in this repository.
Prebuilt binaries and source archives are in `dist/` and attached to the
GitHub release:

- `the1200-usb-setup-linux-amd64`, `-armv7`, `-aarch64`
- `the1200-usb-setup-windows-amd64.exe`
- `setup_usb_stick.py` (whole-disk stick setup tool)
- `start.sh` (POSIX shell script for the USB stick)
- `fel_mode` (static ARM32)
- `devmem.ko` (AArch64, H6 stock 3.10.65 kernel)
- source tarball and zip plus `SHA256SUMS`

The `start.sh` sourcing flow and label-based mountpoint lookup have been
verified live on THEA1200 firmware v1.0.5.
