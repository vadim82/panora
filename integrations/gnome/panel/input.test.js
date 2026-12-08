import assert from 'node:assert/strict';
import test from 'node:test';
import {bindPanelAction} from './input.js';

const Clutter = {EventType: {BUTTON_PRESS: 1, TOUCH_BEGIN: 2, ENTER: 3, LEAVE: 4}, KEY_Return: 5};

test('a press stays bound to the reviewed wallpaper through pointer crossing and key repeats', () => {
    let image = 'first';
    const events = {}, applied = [];
    const button = {connect(name, callback) { events[name] = callback; }};
    bindPanelAction(button, Clutter, () => image, target => applied.push(target));
    const pointer = type => events['captured-event'](button, {type: () => type, get_button: () => 1});
    const key = () => events['key-press-event'](button, {get_key_symbol: () => Clutter.KEY_Return});

    pointer(Clutter.EventType.BUTTON_PRESS);
    pointer(Clutter.EventType.LEAVE);
    image = 'second';
    pointer(Clutter.EventType.ENTER);
    events.clicked();
    key();
    image = 'third';
    key();
    events.clicked();
    pointer(Clutter.EventType.TOUCH_BEGIN);
    image = 'fourth';
    events.clicked();
    assert.deepEqual(applied, ['first', 'second', 'third']);
});
