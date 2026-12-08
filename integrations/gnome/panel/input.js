export function bindPanelAction(button, Clutter, capture, run) {
    // A status poll may replace the displayed image (or toggle label)
    // between pointer/key press and release.
    let pressed, keyHeld = false;
    button.connect('captured-event', (_actor, event) => {
        // A held pointer can leave and re-enter the button. Only a new
        // physical press can select a new action target.
        const type = event.type();
        if ((type === Clutter.EventType.BUTTON_PRESS && event.get_button() === 1) ||
            type === Clutter.EventType.TOUCH_BEGIN)
            pressed = capture();
        return Clutter.EVENT_PROPAGATE;
    });
    button.connect('key-press-event', (_actor, event) => {
        if (!keyHeld && [Clutter.KEY_space, Clutter.KEY_Return, Clutter.KEY_KP_Enter,
            Clutter.KEY_ISO_Enter].includes(event.get_key_symbol())) {
            pressed = capture();
            keyHeld = true;
        }
        return Clutter.EVENT_PROPAGATE;
    });
    button.connect('key-focus-out', () => {
        if (keyHeld)
            pressed = null;
        keyHeld = false;
    });
    button.connect('clicked', () => {
        const request = pressed ?? capture();
        pressed = null;
        keyHeld = false;
        run(request);
    });
}
