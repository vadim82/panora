import assert from 'node:assert/strict';
import {execFileSync, spawn, spawnSync} from 'node:child_process';
import {once} from 'node:events';
import {mkdtempSync, openSync, closeSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import test from 'node:test';
import {decoderCommand, readFrameHeader, cropFrame, videoProfile} from './frames.js';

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

test('a slow slideshow decodes its first complete frame before the acknowledgement deadline', async t => {
    const profile = videoProfile(false);
    const [binary, ...args] = decoderCommand(profile);
    // The extension targets Ubuntu 26.04. Older FFmpeg builds lack reset_sar.
    const help = spawnSync(binary, ['-hide_banner', '-h', 'filter=scale'], {encoding: 'utf8'});
    if (process.platform !== 'linux' || !help.stdout?.includes('reset_sar')) {
        t.skip('requires Linux and FFmpeg with scale reset_sar');
        return;
    }
    const dir = mkdtempSync(join(tmpdir(), 'panora-slideshow-'));
    t.after(() => rmSync(dir, {recursive: true, force: true}));
    const clip = join(dir, 'slow.mp4');
    execFileSync(binary, ['-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
        'testsrc2=size=160x90:rate=1/6', '-frames:v', '4', '-an', '-threads', '1', '-c:v', 'libx264', clip]);

    const fd = openSync(clip, 'r');
    const started = performance.now();
    const decoder = spawn(binary, args, {stdio: ['ignore', 'pipe', 'pipe', fd], timeout: 6000, killSignal: 'SIGKILL'});
    closeSync(fd);
    let header = Buffer.alloc(0);
    let frame;
    let bytes = 0;
    let first;
    let errors = '';
    decoder.stderr.on('data', chunk => { errors += chunk; });
    decoder.stdout.on('data', chunk => {
        if (!frame) {
            header = Buffer.concat([header, chunk.subarray(0, 64)]);
            frame = readFrameHeader(header, profile);
        }
        bytes += chunk.length;
        if (!first && frame && bytes >= frame.end) {
            first = performance.now();
            decoder.kill('SIGKILL');
        }
    });
    const [code, signal] = await once(decoder, 'close');
    assert.ok(first, `decoder exited before its first frame: ${signal ?? code} ${errors}`);
    t.diagnostic(`first complete ${frame.width} × ${frame.height} frame in ${Math.round(first - started)} ms`);
    assert.ok(first - started < 3000, 'first frame missed the renderer acknowledgement deadline');
});

test('the rotation-tagged anamorphic fixture renders upright with square pixels', t => {
    const profile = videoProfile(false);
    const [binary, ...args] = decoderCommand(profile);
    const help = spawnSync(binary, ['-hide_banner', '-h', 'filter=scale'], {encoding: 'utf8'});
    if (process.platform !== 'linux' || !help.stdout?.includes('reset_sar')) {
        t.skip('requires Linux and FFmpeg with scale reset_sar');
        return;
    }
    const fd = openSync(new URL('../../../testdata/video/portrait.mp4', import.meta.url), 'r');
    t.after(() => closeSync(fd));
    args.splice(-1, 0, '-frames:v', '1');
    const pixels = execFileSync(binary, args, {stdio: ['ignore', 'pipe', 'pipe', fd], timeout: 3000});
    const frame = readFrameHeader(pixels, profile);
    assert.equal(frame.height, 540);
    assert.ok(Math.abs(frame.width - 540 * 3 / 4) <= 1, `unexpected width ${frame.width}`);
    assert.equal(pixels.length, frame.end);
    const pixelAt = y => frame.offset + (y * frame.width + frame.width / 2) * 3;
    const top = pixelAt(135);
    const bottom = pixelAt(405);
    assert.ok(pixels[top + 2] > pixels[top] && pixels[bottom] > pixels[bottom + 2]);
});
