function flowKey(snapshot) {
    return JSON.stringify([snapshot.instance_id, snapshot.image?.id,
        snapshot.image?.history_id, snapshot.flow_revision]);
}

// Keep thumbnails only for the snapshot that actually returned them. Playback
// can change between the inexpensive poll and the read of the three previews.
export async function readPanelPreview(read, retainedKey, expired, showPending) {
    const status = await read(false);
    const changed = flowKey(status) !== retainedKey;
    if (!changed && !expired)
        return {snapshot: status, key: retainedKey, details: false};
    if (changed)
        showPending(status);
    const snapshot = status.image ? await read(true) : status;
    const key = snapshot.image && !snapshot.flow ? null : flowKey(snapshot);
    return {snapshot, key, details: true};
}
