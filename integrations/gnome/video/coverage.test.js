import assert from 'node:assert/strict';
import test from 'node:test';
import {shouldPause, visibleWindowFrames} from './coverage.js';

const rect = (x, y, width, height) => ({x, y, width, height});
const single = [rect(0, 0, 100, 100)];

test('clips overlapping window frames and tests the least covered logical output', () => {
    const stacked = [rect(0, -80, 160, 80), ...single];
    const windows = [
        rect(-10, -80, 100, 80), rect(70, -90, 90, 100),
        rect(0, -10, 55, 120), rect(40, 0, 35, 100),
    ];
    // Lower monitor: 75% plus the top-right 25 x 10 from the spanning window.
    assert.equal(shouldPause(stacked, windows, 77, false), true);
    assert.equal(shouldPause(stacked, windows, 78, false), false);
    assert.equal(shouldPause([...stacked, rect(-100, 0, 100, 100)], windows, 77, false), false);
    assert.equal(shouldPause([stacked[0]], windows, 100, false), true);
    assert.equal(shouldPause(single, [rect(0, 20, 100, 20), rect(0, 60, 100, 20)], 41, false), false);
});

test('uses three percentage points of hysteresis, floored at one percent', () => {
    const covered = (width, threshold, paused) =>
        shouldPause(single, [rect(0, 0, width, 100)], threshold, paused);
    assert.equal(covered(84, 85, false), false);
    assert.equal(covered(85, 85, false), true);
    assert.equal(covered(82, 85, true), true);
    assert.equal(covered(81.9, 85, true), false);
    assert.equal(covered(1, 2, true), true);
    assert.equal(covered(0.9, 2, true), false);
    assert.equal(covered(100, 0, true), false);
    assert.equal(shouldPause([], [], 85, true), false);
    assert.equal(shouldPause(single, Array(257).fill(single[0]), 85, true), false);
});

test('a configured toplevel only contributes its frame while its actor is mapped', () => {
    const app = {
        get_window_type: () => 'normal',
        showing_on_its_workspace: () => true,
        get_compositor_private: () => ({is_mapped: () => true}),
        get_frame_rect: () => single[0],
    };
    const windows = [
        {...app, get_compositor_private: () => null},
        {...app, get_compositor_private: () => ({is_mapped: () => false})},
        {...app, showing_on_its_workspace: () => false},
        {...app, get_window_type: () => 'desktop'},
        app,
    ];
    assert.deepEqual(visibleWindowFrames(windows, new Set(['normal'])), single);
});
