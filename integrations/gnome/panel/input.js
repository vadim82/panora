export function readPanelNavigation(event, Clutter) {
    const key = event.get_key_symbol();
    if (key !== Clutter.KEY_Left && key !== Clutter.KEY_Right)
        return null;
    const modifiers = Clutter.ModifierType;
    const shortcuts = modifiers.SHIFT_MASK | modifiers.CONTROL_MASK | modifiers.MOD1_MASK |
        modifiers.MOD4_MASK | modifiers.SUPER_MASK | modifiers.HYPER_MASK | modifiers.META_MASK;
    if (event.get_state() & shortcuts)
        return null;
    if (event.get_flags() & Clutter.EventFlags.FLAG_REPEATED)
        return {action: null};
    return {action: key === Clutter.KEY_Left ? 'previous' : 'next'};
}

export function bindPanelAction(button, Clutter, capture, run) {
    const types = Clutter.EventType;
    const keys = [Clutter.KEY_space, Clutter.KEY_Return, Clutter.KEY_KP_Enter, Clutter.KEY_ISO_Enter];
    const presses = new Map();

    function input(event) {
        switch (event.type()) {
        case types.BUTTON_PRESS:
        case types.BUTTON_RELEASE:
            return event.get_button() === 1 ? 'pointer' : null;
        case types.TOUCH_BEGIN:
        case types.TOUCH_END:
        case types.TOUCH_CANCEL:
            return 'touch';
        case types.KEY_PRESS:
        case types.KEY_RELEASE: {
            const key = event.get_key_symbol();
            return keys.includes(key) ? key : null;
        }
        default:
            return null;
        }
    }

    function samePress(press, event) {
        return press && press.device === event.get_source_device() &&
            (press.slot === undefined || press.slot === event.get_event_sequence().get_slot());
    }

    // A poll can replace the wallpaper or toggle label between press and
    // release. Keyboard and pointer gestures may be active at the same time.
    button.connect('captured-event', (_actor, event) => {
        const type = event.type();
        const id = input(event);
        if (id !== null && [types.BUTTON_PRESS, types.TOUCH_BEGIN, types.KEY_PRESS].includes(type)) {
            if (type !== types.KEY_PRESS || !(event.get_flags() & Clutter.EventFlags.FLAG_REPEATED)) {
                presses.set(id, {request: capture(), device: event.get_source_device(),
                    slot: id === 'touch' ? event.get_event_sequence().get_slot() : undefined});
            }
        } else if (type === types.TOUCH_CANCEL && samePress(presses.get(id), event)) {
            presses.delete(id);
        }
        return Clutter.EVENT_PROPAGATE;
    });
    button.connect('key-focus-out', () => {
        for (const key of keys)
            presses.delete(key);
    });
    button.connect('clicked', () => {
        const event = Clutter.get_current_event();
        if (!event) {
            // Accessibility can activate the button directly without a press.
            run(capture());
            return;
        }
        const id = input(event);
        const press = presses.get(id);
        if ([types.BUTTON_RELEASE, types.TOUCH_END, types.KEY_RELEASE].includes(event.type()) &&
            samePress(press, event)) {
            presses.delete(id);
            run(press.request);
        }
    });
}
