#!/usr/bin/env bash
# Run inside Xvfb with an EWMH window manager and the packaged executable.
set -euo pipefail
openbox >/dev/null 2>&1 &
wm=$!
app=""
cleanup() {
    if [[ $? -ne 0 && -n "${RUNNER_TEMP:-}" ]]; then
        xwininfo -root -tree || true
        import -window root "$RUNNER_TEMP/desktop-smoke.png" || true
    fi
    kill "${app:-}" "$wm" 2>/dev/null || true
}
trap cleanup EXIT
timeout 10 bash -c 'until xprop -root _NET_SUPPORTING_WM_CHECK | grep -q "window id"; do sleep 0.1; done'
"$1" &
app=$!
window=$(timeout 40 xdotool search --sync --onlyvisible --name '^PR Attention$' | head -1)
xdotool windowactivate --sync "$window"
# Use client coordinates so the window manager's own title bar cannot pass this test.
origin() {
    xwininfo -id "$window" | awk '/Absolute upper-left [XY]:/ {print $NF}' | xargs
}
# X11 maps the window before GPUI finishes painting and accepting pointer events.
# Wait for the purple inbox icon in the actual client window.
ready=0
for ((attempt=0; attempt<40; attempt++)); do
    ready=$(import -window "$window" -crop 72x60+10+8 +repage miff:- |
        convert miff:- -fx 'b>0.6 && b>r+0.18 && b>g+0.22 ? 1 : 0' -format '%[fx:maxima]' info:)
    [[ "$ready" == 1 ]] && break
    sleep 0.5
done
if [[ "$ready" != 1 ]]; then
    echo "The inbox header did not render" >&2
    exit 1
fi

before=$(origin)
for ((attempt=0; attempt<5; attempt++)); do
    xdotool mousemove --window "$window" 380 32 sleep 0.2 mousedown 1 sleep 0.3 \
        mousemove_relative -- 12 10 sleep 0.3 mousemove_relative -- 70 40 sleep 0.3 mouseup 1
    after=$(origin)
    if [[ "$before" != "$after" ]]; then
        echo "Header drag moved window from $before to $after"
        exit 0
    fi
done
echo "Dragging the rendered inbox header left the window at $before" >&2
exit 1
