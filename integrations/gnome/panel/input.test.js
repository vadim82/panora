import assert from 'node:assert/strict';
import test from 'node:test';
import {bindPanelAction} from './input.js';

const types = {BUTTON_PRESS: 1, BUTTON_RELEASE: 2, TOUCH_BEGIN: 3, TOUCH_END: 4, TOUCH_CANCEL: 5,
    ENTER: 6, LEAVE: 7, KEY_PRESS: 8, KEY_RELEASE: 9};
const space = 10;

function fixture() {
    const handlers = {}, applied = [];
    let image = 'first', event = null;
    const Clutter = {EventType: types, EventFlags: {FLAG_REPEATED: 4}, KEY_space: space, get_current_event: () => event};
    const button = {connect(name, callback) { handlers[name] = callback; }};
    bindPanelAction(button, Clutter, () => image, target => applied.push(target));
    return {
        applied,
        select(next) { image = next; },
        send(type, {device = 'seat', slot = 0, click = false, repeated = false} = {}) {
            event = {type: () => type, get_button: () => 1, get_key_symbol: () => space,
                get_flags: () => repeated ? 4 : 0, get_source_device: () => device, get_event_sequence: () => ({get_slot: () => slot})};
            handlers['captured-event'](button, event);
            if (click)
                handlers.clicked();
            event = null;
        },
        activate() { handlers.clicked(); },
    };
}

test('a press stays bound through pointer crossing and key repeats', () => {
    const f = fixture();
    f.send(types.BUTTON_PRESS);
    f.send(types.LEAVE);
    f.select('second');
    f.send(types.ENTER);
    f.send(types.BUTTON_RELEASE, {click: true});
    f.send(types.KEY_PRESS);
    f.select('third');
    f.send(types.KEY_PRESS, {repeated: true});
    f.send(types.KEY_RELEASE, {click: true});
    assert.deepEqual(f.applied, ['first', 'second']);
});

test('overlapping keyboard and pointer presses retain independent targets in either release order', () => {
    for (const keyFirst of [true, false]) {
        const f = fixture();
        f.send(types.KEY_PRESS);
        f.select('second');
        f.send(types.BUTTON_PRESS);
        f.select('third');
        for (const type of keyFirst ? [types.KEY_RELEASE, types.BUTTON_RELEASE] : [types.BUTTON_RELEASE, types.KEY_RELEASE])
            f.send(type, {click: true});
        assert.deepEqual(f.applied, keyFirst ? ['first', 'second'] : ['second', 'first']);
    }
});

test('unmatched hardware releases never dispatch against the newly visible wallpaper', () => {
    const f = fixture();
    f.send(types.TOUCH_BEGIN, {slot: 1});
    f.select('second');
    f.send(types.TOUCH_BEGIN, {slot: 2});
    f.select('third');
    f.send(types.TOUCH_END, {slot: 1, click: true});
    f.send(types.TOUCH_END, {device: 'other', slot: 2, click: true});
    f.send(types.TOUCH_END, {slot: 2, click: true});
    f.send(types.TOUCH_END, {slot: 2, click: true});
    f.send(types.KEY_RELEASE, {click: true});
    f.activate();
    assert.deepEqual(f.applied, ['second', 'third']);
});
