import Atk from 'gi://Atk';
import Clutter from 'gi://Clutter';
import Cogl from 'gi://Cogl';
import GdkPixbuf from 'gi://GdkPixbuf';
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import GObject from 'gi://GObject';
import Graphene from 'gi://Graphene';
import St from 'gi://St';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import {cachedPreviewPixels, previewPending, readPanelPreview} from './preview.js';
import {bindPanelAction, readPanelNavigation} from './input.js';

const extensionName = 'io.github.vadim82.panora.PanelExtension';
const helperName = 'io.github.vadim82.panora.Panel1';
const path = '/io/github/vadim82/panora/Panel';
const timeFormat = new Intl.DateTimeFormat(undefined, {hour: 'numeric', minute: '2-digit'});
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

const PreviewStrip = GObject.registerClass(class PanoraPreviewStrip extends St.Widget {
    vfunc_get_focus_chain() {
        return this.get_children().filter(child => child.visible).sort((left, right) => left.x - right.x);
    }
});

function previewCard(sources, title, width, height, side = 0) {
    const frame = new St.Widget({width, height, layout_manager: new Clutter.FixedLayout(),
        style_class: 'panora-card-image', clip_to_allocation: true});
    const image = new Clutter.Actor({width, height,
        content_gravity: Clutter.ContentGravity.RESIZE_FILL});
    frame.add_child(image);
    const missing = side ? null : new St.Label({width, style_class: 'panora-preview-message'});
    if (missing) {
        missing.set_position(0, (height - 20) / 2);
        frame.add_child(missing);
    }
    const actor = side ? new St.Button({child: frame, width, height, style_class: 'panora-card'}) : frame;
    if (side) {
        const cx = width / 2, cy = height / 2;
        const depth = -side * 0.52 / width;
        const flatten = 0.8;
        // Use the same short perspective projection as the Omarchy panel.
        const transform = new Graphene.Matrix();
        transform.init_from_float([
            flatten + cx * depth, cy * depth, 0, depth,
            0, 1, 0, 0,
            0, 0, 1, 0,
            cx * (1 - flatten - cx * depth), -cy * cx * depth, 0, 1 - cx * depth,
        ]);
        frame.set_transform(transform);
        const arrow = new St.Icon({
            icon_name: side < 0 ? 'go-previous-symbolic' : 'go-next-symbolic',
            icon_size: 16, style_class: 'panora-arrow',
        });
        arrow.set_position(side < 0 ? 14 : width - 38, (height - 24) / 2);
        frame.add_child(arrow);
    } else {
        actor.accessible_role = Atk.Role.IMAGE;
    }
    actor.can_focus = true;
    actor.reactive = true;
    actor.accessible_name = title;
    let displayed;
    return {actor, get ready() { return !!image.content; }, show(uri, placeholder = '') {
        if (missing) {
            missing.text = placeholder;
            missing.visible = !!placeholder && !image.content;
        }
        if (uri === displayed)
            return;
        displayed = uri;
        image.content = null;
        if (uri?.startsWith('data:image/png;base64,')) {
            // The helper validates the encoded PNG and caps dimensions at 512.
            try {
                const source = cachedPreviewPixels(sources, uri, () => {
                    const stream = Gio.MemoryInputStream.new_from_bytes(new GLib.Bytes(GLib.base64_decode(uri.slice(22))));
                    try { return GdkPixbuf.Pixbuf.new_from_stream(stream, null); }
                    finally { stream.close(null); }
                });
                const w = Math.max(1, Math.min(source.width, Math.round(source.height * width / height)));
                const h = Math.max(1, Math.min(source.height, Math.round(source.width * height / width)));
                const pixels = source.new_subpixbuf(Math.floor((source.width - w) / 2),
                    Math.floor((source.height - h) / 2), w, h);
                const texture = St.ImageContent.new_with_preferred_size(pixels.width, pixels.height);
                texture.set_data(global.stage.context.get_backend().get_cogl_context(),
                    pixels.get_pixels(), pixels.has_alpha ? Cogl.PixelFormat.RGBA_8888 : Cogl.PixelFormat.RGB_888,
                    pixels.width, pixels.height, pixels.rowstride);
                image.content = texture;
            } catch { /* Use the unavailable state for an unreadable preview. */ }
        }
        if (missing) {
            missing.text = placeholder || (uri ? 'Preview unavailable' : '');
            missing.visible = !!missing.text && !image.content;
        }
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
        const strip = new PreviewStrip({width: 348, height: 132, layout_manager: new Clutter.FixedLayout(),
            x_align: Clutter.ActorAlign.CENTER});
        content.add_child(strip);
        this.previewSources = new Map();
        this.previous = previewCard(this.previewSources, 'Previous wallpaper', 130, 90, -1);
        this.current = previewCard(this.previewSources, 'Current wallpaper', 216, 124);
        this.next = previewCard(this.previewSources, 'Next wallpaper', 130, 90, 1);
        this.previous.actor.set_position(0, 21);
        this.current.actor.set_position(66, 4);
        this.next.actor.set_position(218, 21);
        for (const card of [this.previous, this.current, this.next])
            strip.add_child(card.actor);
        strip.set_child_above_sibling(this.current.actor, null);
        this.previous.actor.connect('clicked', () => this.act('previous'));
        this.next.actor.connect('clicked', () => this.act('next'));
        // PanelMenu handles directional focus on its menu actor. Intercept
        // preview arrows in capture, before Shell or a card consumes the key.
        this.button.menu.actor.connect('captured-event', (menu, event) => {
            if (!this.view || event.type() !== Clutter.EventType.KEY_PRESS)
                return Clutter.EVENT_PROPAGATE;
            const focus = global.stage.get_key_focus();
            if (!focus || (focus !== menu && !strip.contains(focus)))
                return Clutter.EVENT_PROPAGATE;
            const navigation = readPanelNavigation(event, Clutter);
            if (!navigation)
                return Clutter.EVENT_PROPAGATE;
            if (navigation.action)
                this.act(navigation.action);
            return Clutter.EVENT_STOP;
        });
        this.title = new St.Label({text: 'Panora', style_class: 'panora-current', x_align: Clutter.ActorAlign.CENTER});
        content.add_child(this.title);
        this.subtitle = new St.Label({style_class: 'panora-subtitle', x_align: Clutter.ActorAlign.CENTER});
        content.add_child(this.subtitle);
        const controls = new St.BoxLayout({style_class: 'panora-controls', x_align: Clutter.ActorAlign.CENTER});
        content.add_child(controls);
        this.toggle = this.actionButton(controls, 'media-playback-pause', 'Pause rotation',
            () => this.snapshot?.paused ? 'resume' : 'pause');
        this.save = this.actionButton(controls, 'document-save', 'Save wallpaper', () => 'save');
        this.exclude = this.actionButton(controls, 'action-unavailable', 'Exclude wallpaper', () => 'exclude');
        this.state = new St.Label({style_class: 'panora-subtitle', x_align: Clutter.ActorAlign.CENTER});
        content.add_child(this.state);
        this.feedback = new St.Label({style_class: 'panora-subtitle', x_align: Clutter.ActorAlign.CENTER,
            accessible_role: Atk.Role.STATUSBAR});
        content.add_child(this.feedback);
        const open = new St.Button({label: 'Open Panora', style_class: 'button panora-open',
            can_focus: true, x_align: Clutter.ActorAlign.CENTER});
        open.connect('clicked', () => {
            this.openWindow(Clutter.get_current_event());
            this.button.menu.close();
        });
        content.add_child(open);
        // The menu manager takes its modal grab first. Focus the current card
        // afterward and let Shell handle normal focus traversal and dismissal.
        Main.panel.addToStatusArea('panora-panel', this.button);
        this.button.menu.connect('open-state-changed', (_menu, open) => {
            this.endView();
            if (open) {
                this.viewId++;
                this.view = new Gio.Cancellable();
                this.loading = true;
                this.previewRetries = 2;
                this.display(null, true);
                this.current.actor.grab_key_focus();
                this.refresh();
            }
        });
    }

    actionButton(row, iconName, label, action) {
        const icon = new St.Icon({icon_name: iconName + '-symbolic', icon_size: 16});
        const button = new St.Button({child: icon, style_class: 'button panora-action',
            accessible_name: label, can_focus: true, track_hover: true});
        for (const signal of ['notify::hover', 'key-focus-in', 'key-focus-out'])
            button.connect(signal, () => this.updateState());
        const capture = () => ({view: this.view, action: action(), target: {
            instance_id: this.snapshot?.instance_id,
            image: {id: this.snapshot?.image?.id, history_id: this.snapshot?.image?.history_id},
        }});
        bindPanelAction(button, Clutter, capture, request => {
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
        this.loading = false;
        this.actionReview = null;
        this.flowKey = null;
        this.previewRetries = 0;
        this.refreshAfterAction = false;
        this.feedback.text = '';
        for (const card of [this.previous, this.current, this.next])
            card.show(null);
        this.previewSources.clear();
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
        const actionReview = this.actionReview;
        let pollDelay = 2000;
        try {
            const id = this.viewId;
            const read = async previews => {
                const json = await this.call('Snapshot', '(ub)', [id, previews], '(s)', 7000, view);
                if (this.view !== view)
                    throw new Error('Panel closed');
                return JSON.parse(json);
            };
            const fresh = await readPanelPreview(read, this.flowKey, GLib.get_monotonic_time() >= this.recheck);
            if (this.view !== view)
                return;
            this.loading = false;
            // A read that began before an action completed cannot re-enable image actions.
            if (actionReview === this.actionReview)
                this.actionReview = null;
            this.flowKey = fresh.key;
            if (fresh.details || fresh.snapshot.preview_retry) {
                if (this.previewRetries > 0 && previewPending(fresh.snapshot)) {
                    pollDelay = this.previewRetries-- === 2 ? 150 : 300;
                    this.recheck = 0;
                } else {
                    this.previewRetries = 0;
                    this.recheck = fresh.snapshot.preview_retry ? 0
                        : GLib.get_monotonic_time() + 20 * GLib.USEC_PER_SEC;
                }
            }
            this.display(fresh.snapshot, fresh.details, fresh.keep);
        } catch {
            if (this.view === view) {
                this.loading = false;
                this.flowKey = null;
                this.display(null, true);
            }
        } finally {
            if (this.view === view) {
                this.refreshing = null;
                if (this.refreshAfterAction) {
                    this.refreshAfterAction = false;
                    this.recheck = 0;
                    this.refresh();
                } else {
                    this.timer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, pollDelay, () => {
                        this.timer = 0;
                        this.refresh();
                        return GLib.SOURCE_REMOVE;
                    });
                }
            }
        }
    }

    display(snapshot, details, keep = {}) {
        this.snapshot = snapshot;
        if (details) {
            this.title.text = snapshot?.image?.title ?? (snapshot ? 'No wallpaper selected' : 'Panora');
            const image = snapshot?.image;
            this.subtitle.text = [image?.source_name ?? image?.origin,
                image?.width && image?.height ? image.width + ' × ' + image.height : ''].filter(Boolean).join(' · ');
            this.subtitle.visible = !!this.subtitle.text;
            const previous = snapshot?.flow?.previous?.data_uri;
            const next = snapshot?.flow?.next?.data_uri;
            if (!keep.previous || previous)
                this.previous.show(previous);
            if (!keep.current || !this.current.ready || image?.data_uri) {
                const placeholder = !image ? '' : (image.retry ?? snapshot.preview_retry) || image.preview_state === 'not_requested'
                    ? 'Loading preview…' : 'Preview unavailable';
                this.current.show(image?.data_uri, image?.data_uri ? 'Preview unavailable' : placeholder);
                this.current.actor.accessible_name = [this.title.text,
                    this.current.ready ? 'Current wallpaper' : placeholder].filter(Boolean).join(' — ');
            }
            if (!keep.next || next)
                this.next.show(next);
        }
        const ready = !!snapshot && !this.working && !snapshot.busy && !snapshot.setup_required;
        const navigate = ready && !snapshot.configuration_invalid;
        const image = ready && !this.actionReview && !!snapshot.image && !snapshot.uncertain;
        this.enable(this.previous.actor, navigate && snapshot.can_previous);
        this.enable(this.next.actor, navigate);
        this.enable(this.toggle, ready && !snapshot.uncertain);
        this.toggle.child.icon_name = snapshot?.paused ? 'media-playback-start-symbolic' : 'media-playback-pause-symbolic';
        this.toggle.accessible_name = snapshot?.paused ? 'Resume rotation' : 'Pause rotation';
        this.enable(this.save, image);
        this.enable(this.exclude, image && !snapshot.current_excluded);
        this.feedback.visible = !!this.feedback.text;
        this.updateState();
    }

    updateState() {
        if (!this.state)
            return;
        const snapshot = this.snapshot;
        const focus = global.stage.get_key_focus();
        const hint = [this.toggle, this.save, this.exclude].find(button => button.hover || button === focus);
        const next = Date.parse(snapshot?.next_at);
        this.state.text = this.loading ? 'Loading Panora…' : !snapshot ? 'Panora service unavailable'
            : this.working || snapshot.busy ? 'Playback action in progress'
            : snapshot.setup_required ? 'Add a wallpaper source in Panora' : snapshot.configuration_invalid ? 'Check Panora settings'
            : snapshot.uncertain ? 'Check the last wallpaper change in Panora'
            : snapshot.warning ? 'Check wallpaper status in Panora'
            : hint?.accessible_name ?? (snapshot.paused ? 'Rotation paused'
                : Number.isFinite(next) ? 'Next wallpaper at ' + timeFormat.format(next) : 'Rotation running');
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
        this.actionReview = Symbol();
        if (view === this.view && outcome !== 'applied')
            this.feedback.text = messages[outcome] ?? 'Action unconfirmed. Check Panora before trying again.';
        this.recheck = 0;
        if (action === 'previous' || action === 'next')
            this.previewRetries = 2;
        this.display(this.snapshot, false);
        if (this.timer) {
            GLib.source_remove(this.timer);
            this.timer = 0;
        }
        if (this.refreshing === this.view)
            this.refreshAfterAction = true;
        else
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
