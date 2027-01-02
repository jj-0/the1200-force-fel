# Release v1.3.0

Force the THEA1200 (Allwinner H6) into FEL mode from a normal Linux boot using
a crafted USB stick.

## Changes in v1.3.0

- Added Go-based static `the1200-usb-setup` tools for Linux x86_64, ARMv7,
  AArch64, and Windows x86_64.
- The tools create a new DOS/MBR partition table with one FAT32 partition
  (type `0x0c`) labelled `THE1200X`, starting at LBA 2048 and using all
  remaining space except the final two whole-disk sectors.
- The tools embed `start.sh` and `fel_mode`, copy them into the FAT32 root,
  and write the wait-fel ISW `REMOVE_CMD` payload at sector `N-2` (sector
  `N-1` untouched).
- `--list` lists removable USB physical disks with filesystem labels;
  `--clear` zeros only the final two sectors to remove the ISW/REMOVE_CMD
  trigger while leaving MBR/FAT/files intact; `--dry-run` and `--yes` are
  supported.
- Windows build locks/dismounts mounted volumes before raw writes and uses
  sector-aligned FAT updates to avoid `ERROR_INVALID_PARAMETER`.

## Changes in v1.2.0

- Added `setup_usb_stick.py`: a destructive whole-disk helper that creates a
  DOS/MBR partition table with a single FAT32 partition, leaves 1 MiB free at
  the start and end, copies `start.sh` and `fel_mode`, and writes the
  wait-fel ISW/REMOVE_CMD payload to the second-to-last sector. Verified on a
  128 MiB loop device (partition layout, payload, and copied files).

## Changes in v1.1.0

- `build_usb_exploit.py` now defaults to wait-fel; the old
  `/etc/init.d` install/hook path was removed. Customization belongs in
  `start.sh` on the stick.
- The waiter resolves the mountpoint by filesystem label via `/proc/mounts`
  rather than assuming `/tmp/mnt/usb0` or `/tmp/mnt/usb1`, supporting multiple
  partitions.
- Fixed udev argv quoting in the generated `REMOVE_CMD`.
- Added warnings about keeping the last two sectors unused and about the
  stick acting as a live root exploit on other vulnerable devices.
- Added a tip for per-port switched USB hubs as a convenient trigger.

## Highlights

- `setup_usb_stick.py`: creates a ready-to-use single-partition FAT32 stick
  with 1 MiB end gaps, `start.sh` + `fel_mode`, and the wait-fel payload,
  without needing to prepare an existing partition first.
- `build_usb_exploit.py`: default wait-fel mode writes the ISW/udev
  `REMOVE_CMD` payload to the second-to-last 512-byte sector of an existing
  FAT32 stick without modifying the partition table or filesystem. No `/etc`
  files or init scripts are installed or modified.
- Waits for `manhattan` to auto-mount the reinserted stick, resolves the
  mountpoint by matching `/dev/disk/by-label/<label>` in `/proc/mounts`
  (instead of assuming `/tmp/mnt/usb0`/`usb1`), then **sources** `start.sh`
  from the stick. No `mount -o remount,rw,exec` is needed; the stick remains
  read-only/noexec.
- `start.sh`: user-editable POSIX shell script sourced as root with
  `USB_MOUNT` set to the stick's mountpoint. Edit it to do whatever you want;
  no stick re-patching is needed. The default copies `fel_mode` to
  `/tmp/fel_mode` using `cp -p` to preserve the execute bit and runs
  `/tmp/fel_mode -r`.
- `fel_mode`: detects Allwinner SoCs, embeds `devmem.ko` for H6 kernels without
  `/dev/mem`, writes and verifies the FEL magic, and resets via watchdog.
- Verified end-to-end on **THEA1200 firmware v1.0.5**, including physical
  unplug/reinsert with the final flow (label-based mount resolution, sourcing
  `start.sh`, and copying `fel_mode` to `/tmp`); host sees `1f3a:efe8` and
  `sunxi-fel version` reports `AWUSBFEX soc=00001728(H6)`.
- Published at https://github.com/jj-0/the1200-force-fel with prebuilt
  binaries, source archives, and `SHA256SUMS` attached to the release.

## Notes

- Important warnings:
  - Keep the last two 512-byte sectors of the whole disk unused (preferably
    leave a larger unallocated gap, e.g. 1 MiB, at the end) and use MBR/DOS,
    not GPT. The ISW payload occupies the second-to-last sector; if a
    partition covers it, filesystem data can be corrupted.
  - The crafted stick is a live root exploit. Inserting and removing it on
    another device with the same vulnerable udev/libblkid stack and
    `REMOVE_CMD` rule can execute `REMOVE_CMD` and then `start.sh` as root
    there. Use only on authorized hardware and restore/zero the ISW sector
    before using the stick as ordinary storage elsewhere.
- Tip: with a customised `start.sh`, a USB hub with individual per-port on/off
  switches is an easy trigger: switch the stick's port on, off, and on again
  to simulate unplug/reinsert without physically removing the stick.
- License / attribution: free to use. If you use this tool, please credit
  “Entering FEL mode without opening the case” by jj-0
  (https://github.com/jj-0/fel_mode_from_linux). Modifications or improvements
  should be reported back to jj-0 on GitHub (https://github.com/jj-0).
- Wait-fel is the default and tested THEA1200 mode. The older `--FEL` direct
  mode requires an existing `/sbin/devmem` and is not needed on stock
  THEA1200.
- `fel_mode` is static ARM32 and was built with Linaro GCC 4.9.3.
- Prebuilt assets in `dist/`:
  - `fel_mode` (SHA-256 `0bf9ad159ec1ec927e5310957689fe7d2a933c9e25c4420ad7acf3fe138d9175`)
  - `devmem.ko` (SHA-256 `aadb7ea256ead514c21e6e9ee4bb4a5ccf425ddd6dd437105e76f790acae4898`)
  - source archives and `SHA256SUMS`
