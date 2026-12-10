function flowKey(snapshot) {
    return JSON.stringify([snapshot.instance_id, snapshot.image?.id,
        snapshot.image?.history_id, snapshot.flow_revision]);
}

export function previewPending(snapshot) {
    return !!snapshot.image && !snapshot.uncertain &&
        (snapshot.preview_retry || !snapshot.image.data_uri || !snapshot.flow?.next?.data_uri);
}

// Keep thumbnails only for the snapshot that actually returned them. Playback
// can change between the inexpensive poll and the read of the three previews.
export async function readPanelPreview(read, retainedKey, expired) {
    let snapshot;
    if (retainedKey && !expired) {
        const status = await read(false);
        if (flowKey(status) === retainedKey)
            return {snapshot: status, key: retainedKey, details: false};
        if (!status.image)
            snapshot = status;
    }
    snapshot ??= await read(true);
    const key = flowKey(snapshot);
    const retainMissing = !!snapshot.preview_retry && key === retainedKey;
    return {snapshot, key: !retainMissing && snapshot.image && !snapshot.flow ? null : key,
        details: true, retainMissing};
}

export function cachedPreviewPixels(cache, uri, decode) {
    const pixels = cache.get(uri) ?? decode();
    cache.delete(uri);
    cache.set(uri, pixels);
    // Keep the three displayed sources plus the one that just left the strip.
    if (cache.size > 4)
        cache.delete(cache.keys().next().value);
    return pixels;
}
