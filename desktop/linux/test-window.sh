#!/usr/bin/env bash
# Run inside Xvfb with an EWMH window manager and the packaged executable.
set -euo pipefail
openbox >/dev/null 2>&1 &
wm=$!
app=""
trap 'kill "${app:-}" "$wm" 2>/dev/null || true' EXIT
timeout 10 bash -c 'until xprop -root _NET_SUPPORTING_WM_CHECK | grep -q "window id"; do sleep 0.1; done'
"$1" &
app=$!
window=$(timeout 40 xdotool search --sync --onlyvisible --name '^PR Attention$' | head -1)
xdotool windowactivate --sync "$window"
# Use client coordinates so the window manager's own title bar cannot pass this test.
origin() {
    xwininfo -id "$window" | awk '/Absolute upper-left [XY]:/ {print $NF}' | xargs
}
before=$(origin)
xdotool mousemove --window "$window" 380 32 mousedown 1 sleep 0.2 \
    mousemove_relative -- 12 10 sleep 0.2 mousemove_relative -- 70 40 sleep 0.2 mouseup 1
after=$(origin)
if [[ "$before" == "$after" ]]; then
    echo "Dragging the inbox header left the window at $before" >&2
    exit 1
fi
echo "Header drag moved window from $before to $after"
