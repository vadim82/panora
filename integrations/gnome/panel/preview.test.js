import assert from 'node:assert/strict';
import test from 'node:test';
import {readPanelPreview} from './preview.js';

test('a changed image between the status and Cover Flow reads binds its own thumbnails', async () => {
    const status = id => ({instance_id: 'instance', image: {id, history_id: 'entry-' + id}, flow_revision: 'rev'});
    const read = async (retainedKey, poll, details) => {
        const reads = [], pending = [];
        const result = await readPanelPreview(async preview => {
            reads.push(preview);
            return preview ? details : poll;
        }, retainedKey, false, snapshot => pending.push(snapshot));
        return {...result, reads, pending};
    };
    const a = status('a'), b = status('b');
    const bDetails = {...b, flow: {}, image: {...b.image, data_uri: 'thumbnail-b'}};
    const moved = await read(null, a, bDetails);
    assert.deepEqual(moved.reads, [false, true]);
    assert.deepEqual(moved.pending, [a]);
    assert.equal(moved.snapshot.image.data_uri, 'thumbnail-b');

    const stable = await read(moved.key, b);
    assert.deepEqual(stable.reads, [false]);
    assert.equal(stable.details, false);
    const returned = await read(moved.key, a, {...a, flow: {}});
    assert.deepEqual(returned.reads, [false, true]);
    assert.deepEqual(returned.pending, [a]);

    const unavailable = await read(null, a, a);
    assert.equal(unavailable.key, null);
});
