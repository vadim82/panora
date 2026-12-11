function flowKey(snapshot) {
    return {
        current: JSON.stringify([snapshot.instance_id, snapshot.image?.id,
            snapshot.image?.history_id, snapshot.image?.preview_revision || snapshot.flow_revision]),
        flow: snapshot.flow_revision,
    };
}

function sameFlow(a, b) {
    return !!b && a.current === b.current && a.flow === b.flow;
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
        if (sameFlow(flowKey(status), retainedKey))
            return {snapshot: status, key: retainedKey, details: false};
        if (!status.image)
            snapshot = status;
    }
    snapshot ??= await read(true);
    const key = flowKey(snapshot);
    const matched = sameFlow(key, retainedKey);
    const retainMissing = !!snapshot.preview_retry && matched;
    const retryCurrent = snapshot.image?.retry ?? !!snapshot.preview_retry;
    const keep = {
        current: retryCurrent && key.current === retainedKey?.current,
        previous: retainMissing && !!snapshot.flow?.previous_retry,
        next: retainMissing && !!snapshot.flow?.next_retry,
    };
    return {snapshot, key: !snapshot.flow && snapshot.image && !snapshot.preview_retry
        ? null : matched ? retainedKey : key, details: true, keep};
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
