export function visibleWindowFrames(windows, applicationTypes) {
    // A configured Wayland toplevel can belong to this workspace before it
    // attaches its first buffer. Only mapped compositor actors cover pixels.
    return windows.filter(w => applicationTypes.has(w.get_window_type()) &&
        w.showing_on_its_workspace() && w.get_compositor_private()?.is_mapped())
        .map(w => w.get_frame_rect());
}

// Window frames and logical monitors share Mutter's stage coordinate space.
function coveredPercent(monitor, windows) {
    const {x, y, width, height} = monitor;
    if (width <= 0 || height <= 0)
        return 0;
    const clipped = [];
    const edges = new Set();
    for (const window of windows) {
        const left = Math.max(x, window.x);
        const top = Math.max(y, window.y);
        const right = Math.min(x + width, window.x + window.width);
        const bottom = Math.min(y + height, window.y + window.height);
        if (left < right && top < bottom) {
            clipped.push({left, top, right, bottom});
            edges.add(left).add(right);
        }
    }
    // Within each vertical strip, merge the intersecting y intervals.
    clipped.sort((a, b) => a.top - b.top);
    const sorted = Array.from(edges).sort((a, b) => a - b);
    let area = 0;
    for (let i = 1; i < sorted.length; i++) {
        const left = sorted[i - 1], right = sorted[i];
        let bottom = y;
        for (const rect of clipped) {
            if (rect.left > left || rect.right < right || rect.bottom <= bottom)
                continue;
            area += (right - left) * (rect.bottom - Math.max(bottom, rect.top));
            bottom = rect.bottom;
        }
    }
    return 100 * area / (width * height);
}

export function shouldPause(monitors, windows, threshold, paused) {
    // Bound work on the Shell thread. Unknown coverage leaves video playing.
    if (!threshold || !monitors.length || windows.length > 256)
        return false;
    const limit = paused ? Math.max(1, threshold - 3) : threshold;
    return monitors.every(monitor => coveredPercent(monitor, windows) >= limit);
}
