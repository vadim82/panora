import assert from 'node:assert/strict';
import test from 'node:test';
import {cachedPreviewPixels, previewPending, readPanelPreview} from './preview.js';

test('a changed image between the status and Cover Flow reads binds its own thumbnails', async () => {
    const status = id => ({instance_id: 'instance', image: {id, history_id: 'entry-' + id}, flow_revision: 'rev'});
    const read = async (retainedKey, poll, details, expired = false) => {
        const reads = [];
        const result = await readPanelPreview(async preview => {
            reads.push(preview);
            return preview ? details : poll;
        }, retainedKey, expired);
        return {...result, reads};
    };
    const a = status('a'), b = status('b');
    const first = await read(null, a, {...a, flow: {}});
    assert.deepEqual(first.reads, [true]);
    const bDetails = {...b, flow: {}, image: {...b.image, data_uri: 'thumbnail-b'}};
    const moved = await read(first.key, b, bDetails);
    assert.deepEqual(moved.reads, [false, true]);
    assert.equal(moved.snapshot.image.data_uri, 'thumbnail-b');

    const stable = await read(moved.key, b);
    assert.deepEqual(stable.reads, [false]);
    assert.equal(stable.details, false);
    const returned = await read(moved.key, a, {...a, flow: {}});
    assert.deepEqual(returned.reads, [false, true]);

    const unavailable = await read(null, a, a);
    assert.equal(unavailable.key, null);

    const busy = {...bDetails, preview_retry: true};
    const retry = await read(moved.key, b, busy, true);
    assert.deepEqual(retry.reads, [true]);
    assert.equal(retry.details, true);
    assert.equal(retry.keep.current, true);
    assert.equal(retry.snapshot.image.data_uri, 'thumbnail-b');
    assert.equal(retry.key, moved.key);

    const changedWhileBusy = await read(moved.key, a, {...a, flow: {}, preview_retry: true});
    assert.equal(changedWhileBusy.details, true);
    assert.equal(changedWhileBusy.keep.current, false);
    assert.notEqual(changedWhileBusy.key, moved.key);
});

test('a freshly navigated strip retries while its current or next preview is pending', () => {
    const current = {image: {data_uri: 'current'}};
    const ready = {...current, flow: {next: {data_uri: 'next'}}};
    assert.equal(previewPending(current), true);
    assert.equal(previewPending({...ready, image: {id: 'current'}}), true);
    assert.equal(previewPending(ready), false);
    assert.equal(previewPending({...ready, preview_retry: true}), true);
    assert.equal(previewPending({image: null}), false);
    assert.equal(previewPending({...current, uncertain: true}), false);
});

test('decoded pixels follow exact bytes across cards and unused sources are bounded', () => {
    const cache = new Map();
    let reads = 0;
    const decode = uri => cachedPreviewPixels(cache, uri, () => ({read: ++reads}));
    const current = decode('current');
    const next = decode('next');
    decode('previous');
    assert.equal(decode('next'), next);
    assert.equal(decode('current'), current);
    decode('new next');
    decode('another next');
    assert.equal(reads, 5);
    assert.equal(cache.size, 4);
    assert.equal(cache.has('previous'), false);
    assert.throws(() => cachedPreviewPixels(cache, 'invalid', () => { throw new Error('not a PNG'); }));
    assert.equal(cache.has('invalid'), false);
});

test('a busy side never hides a missing center, and neighbor changes preserve only the same center', async () => {
    const a = {instance_id:'s',image:{id:'7',history_id:'h',preview_revision:'a'},flow_revision:'one',flow:{}};
    const first = await readPanelPreview(async () => a, null, true);
    const refresh = (retry, revision, flow) => readPanelPreview(async () => ({
        ...a, image:{...a.image, retry, preview_revision:revision},preview_retry:true,
        flow_revision:flow, flow:{previous_retry:true},
    }),first.key,true);
    assert.deepEqual((await refresh(false,'a','one')).keep,{current:false,previous:true,next:false});
    assert.deepEqual((await refresh(true,'a','two')).keep,{current:true,previous:false,next:false});
    assert.equal((await refresh(true,'b','one')).keep.current,false);
});
