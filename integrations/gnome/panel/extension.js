import Atk from 'gi://Atk';
import Clutter from 'gi://Clutter';
import Cogl from 'gi://Cogl';
import GdkPixbuf from 'gi://GdkPixbuf';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import St from 'gi://St';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';

const extensionName = 'io.github.vadim82.panora.PanelExtension';
const helperName = 'io.github.vadim82.panora.Panel1';
const path = '/io/github/vadim82/panora/Panel';
const messages = {
    saved: 'Wallpaper saved.', already_saved: 'Already in your Save folder.',
    excluded: 'Excluded from future rotation.', busy: 'Playback is busy.',
    save_folder: 'Choose a writable Save folder in Panora settings.',
    config_conflict: 'Settings changed. Check your Save folder.',
    current_changed: 'Wallpaper changed. Review the current preview.',
    instance_changed: 'Panora restarted. Review the current preview.',
    image_unavailable: 'Full-resolution wallpaper unavailable.',
    unavailable: 'Action unavailable. Review the current controls.',
};

function previewCard(title, width, height, angle) {
    const box = new St.BoxLayout({orientation: Clutter.Orientation.VERTICAL, style_class: 'panora-card'});
    const frame = new St.Widget({width, height, layout_manager: new Clutter.BinLayout(),
        style_class: 'panora-card-image', clip_to_allocation: true});
    const image = new Clutter.Actor({x_expand: true, y_expand: true,
        content_gravity: Clutter.ContentGravity.RESIZE_ASPECT});
    const missing = new St.Icon({icon_name: 'image-missing-symbolic', icon_size: 24,
        x_align: Clutter.ActorAlign.CENTER, y_align: Clutter.ActorAlign.CENTER});
    frame.add_child(image);
    frame.add_child(missing);
    frame.set_pivot_point(0.5, 0.5);
    frame.rotation_angle_y = angle;
    box.add_child(frame);
    box.add_child(new St.Label({text: title, x_align: Clutter.ActorAlign.CENTER}));
    const actor = angle
        ? new St.Button({child: box, style_class: 'panora-card', y_align: Clutter.ActorAlign.CENTER})
        : box;
    if (!angle)
        actor.accessible_role = Atk.Role.IMAGE;
    actor.can_focus = true;
    actor.reactive = true;
    actor.accessible_name = title;
    let displayed;
    return {actor, show(uri) {
        if (uri === displayed)
            return;
        displayed = uri;
        image.content = null;
        if (uri?.startsWith('data:image/png;base64,')) {
            // The helper validates the encoded PNG and caps dimensions at 512.
            const stream = Gio.MemoryInputStream.new_from_bytes(new GLib.Bytes(GLib.base64_decode(uri.slice(22))));
            try {
                const pixels = GdkPixbuf.Pixbuf.new_from_stream(stream, null);
                const texture = St.ImageContent.new_with_preferred_size(pixels.width, pixels.height);
                texture.set_data(global.stage.context.get_backend().get_cogl_context(),
                    pixels.get_pixels(), pixels.has_alpha ? Cogl.PixelFormat.RGBA_8888 : Cogl.PixelFormat.RGB_888,
                    pixels.width, pixels.height, pixels.rowstride);
                image.content = texture;
            } catch { /* Keep the missing preview indicator. */ }
            finally { stream.close(null); }
        }
        missing.visible = !image.content;
        actor.accessible_name = image.content ? title : title + ' — preview unavailable';
    }};
}

class Panel {
    constructor(owner) {
        this.owner = owner;
        this.viewId = 0;
        this.life = new Gio.Cancellable();
        this.button = new PanelMenu.Button(0.5, 'Panora wallpaper controls');
        this.button.add_child(new St.Icon({icon_name: 'panora', style_class: 'system-status-icon'}));
        const content = new St.BoxLayout({orientation: Clutter.Orientation.VERTICAL, style_class: 'panora-popup'});
        this.button.menu.box.add_child(content);
        this.title = new St.Label({text: 'Panora', style_class: 'panora-current', style: 'max-width: 380px;'});
        content.add_child(this.title);
        this.subtitle = new St.Label({style_class: 'panora-subtitle', style: 'max-width: 380px;'});
        content.add_child(this.subtitle);
        const strip = new St.BoxLayout({style_class: 'panora-strip', x_align: Clutter.ActorAlign.CENTER});
        content.add_child(strip);
        this.previous = previewCard('Previous', 80, 62, 22);
        this.current = previewCard('Current', 164, 100, 0);
        this.next = previewCard('Next', 80, 62, -22);
        for (const card of [this.previous, this.current, this.next])
            strip.add_child(card.actor);
        this.previous.actor.connect('clicked', () => this.act('previous'));
        this.next.actor.connect('clicked', () => this.act('next'));
        strip.connect('key-press-event', (_actor, event) => {
            const key = event.get_key_symbol();
            if (key !== Clutter.KEY_Left && key !== Clutter.KEY_Right)
                return Clutter.EVENT_PROPAGATE;
            this.act(key === Clutter.KEY_Left ? 'previous' : 'next');
            return Clutter.EVENT_STOP;
        });
        this.state = new St.Label({style_class: 'panora-subtitle', style: 'max-width: 380px;'});
        content.add_child(this.state);
        const controls = new St.BoxLayout({style_class: 'panora-controls'});
        content.add_child(controls);
        this.toggle = this.actionButton(controls, 'Pause rotation', () => this.snapshot?.paused ? 'resume' : 'pause');
        this.save = this.actionButton(controls, 'Save', () => 'save');
        this.exclude = this.actionButton(controls, 'Exclude', () => 'exclude');
        this.feedback = new St.Label({style_class: 'panora-subtitle', style: 'max-width: 380px;',
            accessible_role: Atk.Role.STATUSBAR});
        content.add_child(this.feedback);
        content.connect('key-press-event', (_actor, event) =>
            global.focus_manager.navigate_from_event(event) ? Clutter.EVENT_STOP : Clutter.EVENT_PROPAGATE);
        this.button.menu.addAction('Open Panora', event => this.openWindow(event));
        this.button.menu.connect('open-state-changed', (_menu, open) => {
            this.endView();
            if (open) {
                this.viewId++;
                this.view = new Gio.Cancellable();
                this.display(null, true);
                this.current.actor.grab_key_focus();
                this.refresh();
            }
        });
        Main.panel.addToStatusArea('panora-panel', this.button);
    }

    actionButton(row, label, action) {
        const button = new St.Button({label, style_class: 'button', can_focus: true});
        const capture = () => ({view: this.view, action: action(), target: {
            instance_id: this.snapshot?.instance_id,
            image: {id: this.snapshot?.image?.id, history_id: this.snapshot?.image?.history_id},
        }});
        // A status poll may replace the displayed image (or toggle label)
        // between pointer/key press and release.
        let pressed, keyHeld = false;
        button.connect('notify::pressed', () => {
            if (button.pressed)
                pressed = capture();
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
            if (request.view === this.view)
                this.act(request.action, request.target);
        });
        row.add_child(button);
        return button;
    }

    endView() {
        if (this.view) {
            this.view.cancel();
            this.call('EndView', '(u)', [this.viewId], '()', 1000, this.life).catch(() => {});
        }
        this.view = null;
        if (this.timer)
            GLib.source_remove(this.timer);
        this.timer = 0;
        this.snapshot = null;
        this.flowKey = null;
        this.feedback.text = '';
        for (const card of [this.previous, this.current, this.next])
            card.show(null);
    }

    async call(method, signature, args, result, timeout, cancel) {
        const reply = await Gio.DBus.session.call(this.owner, path, helperName, method,
            new GLib.Variant(signature, args), GLib.VariantType.new(result),
            Gio.DBusCallFlags.NO_AUTO_START, timeout, cancel);
        return reply.deepUnpack()[0];
    }

    async refresh() {
        const view = this.view;
        if (!view || this.refreshing === view)
            return;
        this.refreshing = view;
        try {
            const read = async previews => JSON.parse(await this.call('Snapshot', '(ub)', [this.viewId, previews], '(s)', 7000, view));
            let snapshot = await read(false);
            if (this.view !== view)
                return;
            const key = JSON.stringify([snapshot.instance_id, snapshot.image?.id,
                snapshot.image?.history_id, snapshot.flow_revision]);
            if (key !== this.flowKey || GLib.get_monotonic_time() >= this.recheck) {
                if (key !== this.flowKey)
                    this.display(snapshot, true);
                if (snapshot.image)
                    snapshot = await read(true);
                if (this.view !== view)
                    return;
                this.flowKey = snapshot.image && !snapshot.flow ? null : key;
                this.recheck = GLib.get_monotonic_time() + 20 * GLib.USEC_PER_SEC;
                this.display(snapshot, true);
            } else {
                this.display(snapshot, false);
            }
        } catch {
            if (this.view === view) {
                this.flowKey = null;
                this.display(null, true);
            }
        } finally {
            if (this.view === view) {
                this.refreshing = null;
                this.timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 2000, () => {
                    this.timer = 0;
                    this.refresh();
                    return GLib.SOURCE_REMOVE;
                });
            }
        }
    }

    display(snapshot, details) {
        this.snapshot = snapshot;
        if (details) {
            this.title.text = snapshot?.image?.title ?? (snapshot ? 'No wallpaper selected' : 'Panora');
            const image = snapshot?.image;
            this.subtitle.text = [image?.source_name ?? image?.origin,
                image?.width && image?.height ? image.width + ' × ' + image.height : ''].filter(Boolean).join(' · ');
            this.subtitle.visible = !!this.subtitle.text;
            this.previous.show(snapshot?.flow?.previous?.data_uri);
            this.current.show(image?.data_uri);
            this.current.actor.accessible_name = [this.title.text,
                image?.data_uri ? 'Current wallpaper' : 'Preview unavailable'].join(' — ');
            this.next.show(snapshot?.flow?.next?.data_uri);
        }
        this.state.text = !snapshot ? 'Panora service unavailable' : this.working || snapshot.busy ? 'Playback action in progress'
            : snapshot.setup_required ? 'Add a wallpaper source in Panora' : snapshot.configuration_invalid ? 'Check Panora settings'
            : snapshot.uncertain ? 'Check the last wallpaper change in Panora' : snapshot.paused ? 'Rotation paused' : 'Rotation running';
        const ready = !!snapshot && !this.working && !snapshot.busy && !snapshot.setup_required;
        const navigate = ready && !snapshot.configuration_invalid;
        const image = ready && !!snapshot.image && !snapshot.uncertain;
        this.enable(this.previous.actor, navigate && snapshot.can_previous);
        this.enable(this.next.actor, navigate);
        this.enable(this.toggle, ready && !snapshot.uncertain);
        this.toggle.label = snapshot?.paused ? 'Resume rotation' : 'Pause rotation';
        this.enable(this.save, image);
        this.enable(this.exclude, image && !snapshot.current_excluded);
        this.feedback.visible = !!this.feedback.text;
    }

    enable(button, enabled) {
        button.reactive = enabled;
        button.can_focus = enabled;
        if (enabled)
            button.remove_style_pseudo_class('insensitive');
        else
            button.add_style_pseudo_class('insensitive');
    }

    async act(action, target = this.snapshot) {
        if (!this.view || !target || this.working)
            return;
        const controls = {previous: this.previous.actor, next: this.next.actor,
            save: this.save, exclude: this.exclude, pause: this.toggle, resume: this.toggle};
        if (!controls[action]?.reactive)
            return;
        const view = this.view;
        this.working = true;
        this.feedback.text = '';
        this.display(this.snapshot, false);
        let outcome;
        try {
            outcome = await this.call('Action', '(ssss)', [action, target.instance_id,
                target.image?.history_id ?? '', target.image?.id ?? ''], '(s)', 29000, this.life);
        } catch { outcome = 'unconfirmed'; }
        this.working = false;
        if (!this.view)
            return;
        if (view === this.view && outcome !== 'applied')
            this.feedback.text = messages[outcome] ?? 'Action unconfirmed. Check Panora before trying again.';
        this.flowKey = null;
        this.display(this.snapshot, false);
        if (this.timer) {
            GLib.source_remove(this.timer);
            this.timer = 0;
        }
        this.refresh();
    }

    async openWindow(event) {
        const context = global.create_app_launch_context(event?.get_time() ?? global.get_current_time(), -1);
        const token = context.get_startup_notify_id(null, []) ?? '';
        try { await this.call('Open', '(s)', [token], '()', 16000, this.life); }
        catch {
            if (token)
                context.launch_failed(token);
            if (!this.life.is_cancelled())
                Main.notify('Panora', 'Could not open the Panora window.');
        }
    }

    destroy() {
        this.endView();
        this.life.cancel();
        this.button.destroy();
    }
}

export default class PanoraPanelExtension extends Extension {
    enable() {
        this.name = Gio.bus_own_name_on_connection(Gio.DBus.session, extensionName,
            Gio.BusNameOwnerFlags.NONE, null, null);
        this.watch = Gio.bus_watch_name_on_connection(Gio.DBus.session, helperName, Gio.BusNameWatcherFlags.NONE,
            (_bus, _name, owner) => {
                this.panel?.destroy();
                this.panel = new Panel(owner);
            }, () => {
                this.panel?.destroy();
                this.panel = null;
            });
    }

    disable() {
        Gio.bus_unwatch_name(this.watch);
        this.panel?.destroy();
        this.panel = null;
        Gio.bus_unown_name(this.name);
    }
}
