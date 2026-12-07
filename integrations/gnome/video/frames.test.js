import assert from 'node:assert/strict';
import test from 'node:test';
import {readFrameHeader, cropFrame, videoProfile} from './frames.js';

test('accepts complete RGB headers and keeps partial headers pending', () => {
    const standard = videoProfile(false);
    assert.equal(readFrameHeader(Buffer.from('P6\n960 54'), standard), null);
    const header = Buffer.from('P6\n960 540\n255\n');
    assert.deepEqual(readFrameHeader(header, standard), {
        width: 960, height: 540, offset: header.length, end: header.length + 960 * 540 * 3,
    });
    const high = Buffer.from('P6\n1280 720\n255\n');
    assert.throws(() => readFrameHeader(high, standard), /profile/);
    assert.equal(readFrameHeader(high, videoProfile(true)).width, 1280);
    assert.throws(() => readFrameHeader(Buffer.alloc(64), standard), /header/);
});

test('crops a shared landscape frame per output without distortion', () => {
    assert.deepEqual(cropFrame(960, 540, 1920, 1080), {x: 0, y: 0, width: 1920, height: 1080});
    assert.deepEqual(cropFrame(960, 540, 540, 1080), {x: -690, y: 0, width: 1920, height: 1080});
});
