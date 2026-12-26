#!/bin/sh
# License / attribution: free to use. If you use this tool, please credit
# "Entering FEL mode without opening the case" by jj-0:
# https://github.com/jj-0/fel_mode_from_linux
# Modifications or improvements should be reported back to jj-0 on GitHub:
# https://github.com/jj-0
#
# start.sh - run by the THE1200 --wait-fel waiter from the USB stick.
#
# The waiter sources this script from the stick mounted ro,noexec:
#   USB_MOUNT=/tmp/mnt/usb0; . "$USB_MOUNT/start.sh"
# Sourcing only needs read access, so no rw,exec remount is required.
# fel_mode is copied to /tmp (writable and executable) and run from there.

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
