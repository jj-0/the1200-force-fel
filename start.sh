#!/bin/sh
# License / attribution: free to use. If you use this tool, please credit
# "Entering FEL mode without opening the case" by jj-0:
# https://github.com/jj-0/fel_mode_from_linux
# Modifications or improvements should be reported back to jj-0 on GitHub:
# https://github.com/jj-0
#
# start.sh - user-editable script run as root when the THE1200X stick is
# reinserted. The wait-fel waiter sources it with USB_MOUNT set to the
# stick's mountpoint:
#   USB_MOUNT=/tmp/mnt/usb0; . "$USB_MOUNT/start.sh"
#
# Modify this script to do whatever you want. You do not need to re-patch
# the stick or change build_usb_exploit.py after editing it. Keep POSIX
# /bin/sh syntax and LF line endings; sourcing works on a ro,noexec mount.
#
# Default action: copy fel_mode to /tmp (writable and executable) and run it.
#
# Tip: with a USB hub that has individual per-port on/off switches, trigger
# this script without physically unplugging the stick by switching its port
# on, off, and on again.

M="${USB_MOUNT:-}"
if [ -z "$M" ]; then
    case "$0" in
        */*) M=${0%/*} ;;
        *) M=. ;;
    esac
fi

rc=1
if [ ! -r "$M/fel_mode" ]; then
    echo "start.sh: $M/fel_mode not found" >&2
elif cp -p "$M/fel_mode" /tmp/fel_mode; then
    echo "start.sh: running /tmp/fel_mode -r"
    /tmp/fel_mode -r
    rc=$?
else
    echo "start.sh: failed to copy fel_mode to /tmp" >&2
fi

case "$0" in
    *start.sh) exit "$rc" ;;
    *) return "$rc" ;;
esac
