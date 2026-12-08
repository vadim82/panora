import assert from 'node:assert/strict';
import {execFileSync, spawn, spawnSync} from 'node:child_process';
import {once} from 'node:events';
import {mkdtempSync, openSync, closeSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import test from 'node:test';
import {decoderCommand, readFrameHeader, cropFrame, videoProfile} from './frames.js';

const [ffmpeg] = decoderCommand(videoProfile(false));
// The extension targets Ubuntu 26.04. Older FFmpeg builds lack reset_sar.
const scaleHelp = spawnSync(ffmpeg, ['-hide_banner', '-h', 'filter=scale'], {encoding: 'utf8'});
const needsDecoder = {
    skip: process.platform !== 'linux' || !scaleHelp.stdout?.includes('reset_sar')
        ? 'requires Linux and FFmpeg with scale reset_sar' : false,
};

function decodeOneFrame(clip, profile) {
    const [binary, ...args] = decoderCommand(profile);
    args.splice(-1, 0, '-frames:v', '1');
    const fd = openSync(clip, 'r');
    try {
        const pixels = execFileSync(binary, args, {stdio: ['ignore', 'pipe', 'pipe', fd],
            maxBuffer: profile.width * profile.height * 3 + 64, timeout: 3000});
        const frame = readFrameHeader(pixels, profile);
        assert.equal(pixels.length, frame.end);
        return {frame, pixels};
    } finally {
        closeSync(fd);
    }
}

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

test('a slow slideshow decodes its first complete frame before the acknowledgement deadline', needsDecoder, async t => {
    const profile = videoProfile(false);
    const [binary, ...args] = decoderCommand(profile);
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

test('both profiles fit source detail to even pixels within their caps', needsDecoder, t => {
    const dir = mkdtempSync(join(tmpdir(), 'panora-profile-'));
    t.after(() => rmSync(dir, {recursive: true, force: true}));
    for (const [source, standard, high, sar = '1'] of [
        ['320x180', [320, 180], [320, 180]],
        ['960x540', [960, 540], [960, 540]],
        ['1280x720', [960, 540], [1280, 720]],
        ['1920x1080', [960, 540], [1280, 720]],
        ['640x800', [432, 540], [576, 720]],
        // For odd axes the nearest even dimension is at most one pixel away.
        ['5x3', [6, 4], [6, 4]],
        // Grow both axes together when an accurate frame would be less than two pixels tall or wide.
        ['99x1', [198, 2], [198, 2]],
        ['64x64', [2, 128], [2, 128], '1/64'],
        // Even a two-pixel short axis cannot represent this aspect inside either profile.
        ['1000x1', [960, 2], [1280, 2]],
    ]) {
        const clip = join(dir, `${source}.mp4`);
        execFileSync(ffmpeg, ['-nostdin', '-v', 'error', '-f', 'lavfi', '-i',
            `testsrc=size=${source}:rate=1`, '-frames:v', '1', '-an', '-threads', '1',
            '-vf', `setsar=${sar}`, '-pix_fmt', 'yuv444p', '-c:v', 'libx264', clip]);
        for (const [higherQuality, expected] of [[false, standard], [true, high]]) {
            const {frame} = decodeOneFrame(clip, videoProfile(higherQuality));
            assert.deepEqual([frame.width, frame.height], expected, source);
        }
    }
});

test('rotation-tagged anamorphic fixtures render upright at their square-pixel aspect', needsDecoder, () => {
    for (const [name, height] of [['portrait', 240], ['fractional-wide', 102]]) {
        const clip = new URL(`../../../testdata/video/${name}.mp4`, import.meta.url);
        for (const higherQuality of [false, true]) {
            const {frame, pixels} = decodeOneFrame(clip, videoProfile(higherQuality));
            assert.deepEqual([frame.width, frame.height], [180, height], name);
            const pixelAt = y => frame.offset + (Math.floor(y) * frame.width + frame.width / 2) * 3;
            const top = pixelAt(height / 4);
            const bottom = pixelAt(height * 3 / 4);
            assert.ok(pixels[top + 2] > pixels[top] && pixels[bottom] > pixels[bottom + 2], name);
        }
    }
});
