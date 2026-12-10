import Clutter from 'gi://Clutter';
import Cogl from 'gi://Cogl';
import Gio from 'gi://Gio';
import GioUnix from 'gi://GioUnix';
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import St from 'gi://St';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import {decoderCommand, readFrameHeader, cropFrame, videoProfile} from './frames.js';
import {shouldPause, visibleWindowFrames} from './coverage.js';

const applicationWindowTypes = new Set([
    Meta.WindowType.NORMAL, Meta.WindowType.DIALOG, Meta.WindowType.MODAL_DIALOG,
    Meta.WindowType.UTILITY, Meta.WindowType.TOOLBAR, Meta.WindowType.SPLASHSCREEN,
]);

const busName = 'io.github.vadim82.Panora.Video1';
const interfaceXML = `<node><interface name="io.github.vadim82.Panora.Video1">
    <signal name="Available"/>
    <method name="Ready"><arg type="b" direction="out"/></method>
    <method name="CoverageReady"><arg type="b" direction="out"/></method>
    <method name="PlayWithCoverage"><arg name="clip" type="h" direction="in"/>
        <arg name="lease" type="h" direction="in"/><arg name="percent" type="u" direction="in"/>
        <arg type="b" direction="out"/></method>
    <method name="Play"><arg name="clip" type="h" direction="in"/>
        <arg name="lease" type="h" direction="in"/><arg type="b" direction="out"/></method>
</interface></node>`;
const objectPath = '/io/github/vadim82/Panora/Video';
const displayConfig = 'org.gnome.Mutter.DisplayConfig';
const displayPath = '/org/gnome/Mutter/DisplayConfig';
const properties = 'org.freedesktop.DBus.Properties';
const powerProperty = 'PowerSaveMode';

class Renderer {
    constructor(extension, invocation, threshold) {
        this.extension = extension;
        this.invocation = invocation;
        this.threshold = threshold;
        this.covered = false;
        this.cancel = new Gio.Cancellable();
        this.actors = [];
    }

    start(files, clip, lease) {
        this.timeout = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 3000, () => {
            this.timeout = 0;
            this.stop();
            return GLib.SOURCE_REMOVE;
        });
        this.lease = new GioUnix.InputStream({fd: files.get(lease), close_fd: true});
        this.watchLease();

        this.profile = videoProfile(this.extension.settings.get_boolean('higher-quality'));
        const {width, height} = this.profile;
        const launcher = new Gio.SubprocessLauncher({
            flags: Gio.SubprocessFlags.STDOUT_PIPE | Gio.SubprocessFlags.STDERR_SILENCE,
        });
        try {
            launcher.take_fd(files.get(clip), 3);
            this.decoder = launcher.spawnv(decoderCommand(this.profile));
        } finally {
            launcher.close();
        }
        // A hidden desktop stops consuming frames. Observe process exit there too.
        this.decoder.wait_async(this.cancel, (decoder, result) => {
            try { decoder.wait_finish(result); } catch { /* Canceled or unavailable. */ }
            this.decoderFailed();
        });
        this.input = new Gio.DataInputStream({base_stream: this.decoder.get_stdout_pipe(),
            buffer_size: width * height * 3 + 64});
        this.context = global.stage.context.get_backend().get_cogl_context();
        this.readFrames();
    }

    watchLease() {
        this.lease.read_bytes_async(64, GLib.PRIORITY_DEFAULT, this.cancel, (stream, result) => {
            try {
                const data = stream.read_bytes_finish(result).get_data();
                if (data?.length && this.threshold !== null && !this.cancel.is_cancelled()) {
                    const latest = data[data.length - 1];
                    if (latest <= 100) {
                        this.threshold = latest;
                        if (this.extension.active === this)
                            this.updateVisibility();
                        this.watchLease();
                        return;
                    }
                }
            } catch { /* Closed or canceled. */ }
            stream.close(null);
            this.stop();
        });
    }

    hidden() {
        if (this.extension.sessionHidden())
            return true;
        if (this.threshold === null) // Legacy Play only pauses for fullscreen windows.
            return Main.layoutManager.monitors.every(m => global.display.get_monitor_in_fullscreen(m.index));
        return this.covered;
    }

    sampleCoverage() {
        const workspace = global.workspace_manager.get_active_workspace();
        // Mutter includes sticky windows in this workspace list.
        const windows = visibleWindowFrames(workspace.list_windows(), applicationWindowTypes);
        this.covered = shouldPause(Main.layoutManager.monitors, windows, this.threshold, this.covered);
    }

    updateVisibility() {
        if (this.threshold > 0 && !this.extension.sessionHidden()) {
            this.sampleCoverage();
            if (!this.coverageTimer) {
                this.coverageTimer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 500, () => {
                    this.sampleCoverage();
                    if (!this.covered)
                        this.readFrames();
                    return GLib.SOURCE_CONTINUE;
                });
            }
        } else {
            this.stopCoverage();
            if (!this.threshold)
                this.covered = false;
        }
        this.readFrames();
    }

    stopCoverage() {
        if (this.coverageTimer) {
            GLib.source_remove(this.coverageTimer);
            this.coverageTimer = 0;
        }
    }

    syncOutputs() {
        for (const actor of this.actors)
            actor.destroy();
        this.actors = [];
        if (!this.content)
            return;
        for (const {x, y, width, height} of Main.layoutManager.monitors) {
            const output = new Clutter.Actor({x, y, width, height, clip_to_allocation: true, reactive: false});
            const frame = cropFrame(this.width, this.height, width, height);
            output.add_child(new Clutter.Actor({...frame, content: this.content,
                content_gravity: Clutter.ContentGravity.RESIZE_FILL, reactive: false}));
            Main.layoutManager._backgroundGroup.add_child(output);
            this.actors.push(output);
        }
    }

    async fillTo(length) {
        while (this.input.get_available() < length) {
            if (!await this.input.fill_async(-1, GLib.PRIORITY_DEFAULT, this.cancel))
                throw new Error('Decoder stream ended');
        }
    }

    async readFrames() {
        if (this.reading || this.frameTimer || this.cancel.is_cancelled())
            return;
        this.reading = true;
        try {
            // A full output pipe stalls the decoder when the Shell stops consuming
            // frames. Its first frame is required even for a covered desktop.
            if (this.invocation || !this.hidden()) {
                const started = GLib.get_monotonic_time();
                let frame = readFrameHeader(this.input.peek_buffer(), this.profile);
                while (!frame) {
                    await this.fillTo(this.input.get_available() + 1);
                    frame = readFrameHeader(this.input.peek_buffer(), this.profile);
                }
                await this.fillTo(frame.end);
                if (this.cancel.is_cancelled())
                    return;
                const resized = this.width !== frame.width || this.height !== frame.height;
                this.width = frame.width;
                this.height = frame.height;
                if (resized)
                    this.content = St.ImageContent.new_with_preferred_size(this.width, this.height);
                // Upload once and share the content across independently cropped actors.
                this.content.set_data(this.context, this.input.peek_buffer().subarray(frame.offset, frame.end),
                    Cogl.PixelFormat.RGB_888, this.width, this.height, this.width * 3);
                this.input.skip(frame.end, this.cancel);
                if (resized)
                    this.syncOutputs();
                if (this.invocation) {
                    if (this.actors.length === 0)
                        throw new Error('No active GNOME outputs');
                    this.extension.present(this);
                    this.reply(true);
                    this.updateVisibility();
                }
                if (!this.hidden()) {
                    const elapsed = (GLib.get_monotonic_time() - started) / 1000;
                    const delay = Math.max(1, Math.ceil(1000 / this.profile.fps - elapsed));
                    this.frameTimer = GLib.timeout_add(GLib.PRIORITY_DEFAULT, delay, () => {
                        this.frameTimer = 0;
                        this.readFrames();
                        return GLib.SOURCE_REMOVE;
                    });
                }
            }
        } catch {
            this.decoderFailed();
        } finally {
            this.reading = false;
            if (this.cancel.is_cancelled())
                this.input.close(null);
        }
    }

    reply(accepted) {
        if (this.timeout) {
            GLib.source_remove(this.timeout);
            this.timeout = 0;
        }
        if (this.invocation) {
            this.invocation.return_value(new GLib.Variant('(b)', [accepted]));
            this.invocation = null;
        }
    }

    decoderFailed() {
        if (this.cancel.is_cancelled())
            return;
        if (this.extension.active === this) {
            // Only the service that owns this accepted Play receives the marker.
            // Older services pass a read-only pipe and still use EOF to stop us.
            const output = new GioUnix.OutputStream({fd: this.lease.get_fd(), close_fd: false});
            try {
                if (output.can_poll())
                    output.write_nonblocking(Uint8Array.of(0x46), null); // 'F'
            } catch { /* The service has closed its end or uses a read-only pipe. */ }
        }
        this.stop();
    }

    stop() {
        if (this.cancel.is_cancelled())
            return;
        this.cancel.cancel();
        this.stopCoverage();
        if (this.frameTimer) {
            GLib.source_remove(this.frameTimer);
            this.frameTimer = 0;
        }
        this.reply(false);
        this.decoder?.force_exit();
        if (!this.reading)
            this.input?.close(null);
        if (this.lease && !this.lease.has_pending() && !this.lease.is_closed())
            this.lease.close(null);
        for (const actor of this.actors)
            actor.destroy();
        this.actors = [];
        this.extension.forget(this);
    }
}

export default class PanoraVideo extends Extension {
    enable() {
        this.renderers = new Set();
        this.active = null;
        this.sleeping = false;
        this.displayPowerSave = false;
        this.settings = this.getSettings();
        this.signals = [];
        const connect = (object, signal, callback) => {
            this.signals.push([object, object.connect(signal, callback)]);
        };
        const visibilityChanged = () => this.active?.updateVisibility();
        const sessionReady = () => {
            visibilityChanged();
            if (this.renderers.size === 0 && this.dbus && this.Ready() && !this.sessionHidden())
                this.dbus.emit_signal('Available', null);
        };
        connect(global.display, 'in-fullscreen-changed', sessionReady);
        connect(Main.overview, 'showing', visibilityChanged);
        connect(Main.overview, 'hidden', sessionReady);
        connect(Main.sessionMode, 'updated', sessionReady);
        connect(Main.layoutManager, 'monitors-changed', () => {
            for (const renderer of this.renderers)
                renderer.syncOutputs();
            sessionReady();
        });
        connect(this.settings, 'changed::higher-quality', () => {
            // The service reapplies its accepted clip. Keep the old frame
            // visible until the replacement acknowledges its first frame.
            if (this.renderers.size > 0 && this.Ready())
                this.dbus.emit_signal('Available', null);
        });
        this.sleepSignal = Gio.DBus.system.signal_subscribe('org.freedesktop.login1',
            'org.freedesktop.login1.Manager', 'PrepareForSleep', '/org/freedesktop/login1',
            null, Gio.DBusSignalFlags.NONE, (_bus, _sender, _path, _iface, _name, parameters) => {
                [this.sleeping] = parameters.deep_unpack();
                sessionReady();
            });
        this.dbus = Gio.DBusExportedObject.wrapJSObject(interfaceXML, this);
        this.dbus.export(Gio.DBus.session, objectPath);
        this.nameID = Gio.bus_own_name_on_connection(Gio.DBus.session, busName,
            Gio.BusNameOwnerFlags.NONE, null, null);
        this.stopDisplayPowerWatch = this.watchDisplayPower(sessionReady);
    }

    watchDisplayPower(sessionReady) {
        const connection = Gio.DBus.session;
        const cancel = new Gio.Cancellable();
        const modeType = GLib.VariantType.new('i');
        let receivedChange = false;
        const update = value => {
            const mode = value.get_int32();
            // Mutter uses 0 for on, -1 for unavailable, and 1–3 for power saving.
            const powerSave = mode >= 1 && mode <= 3;
            if (powerSave !== this.displayPowerSave) {
                this.displayPowerSave = powerSave;
                sessionReady();
            }
        };
        const signal = connection.signal_subscribe(displayConfig, properties, 'PropertiesChanged',
            displayPath, displayConfig, Gio.DBusSignalFlags.NONE, (_bus, _sender, _path, _iface, _name, parameters) => {
                const value = parameters.get_child_value(1).lookup_value(powerProperty, modeType);
                if (value && !cancel.is_cancelled()) {
                    receivedChange = true;
                    update(value);
                }
            });
        // Mutter is in this Shell process. A synchronous property read would block it.
        connection.call(displayConfig, displayPath, properties, 'Get', new GLib.Variant('(ss)', [displayConfig, powerProperty]),
            GLib.VariantType.new('(v)'), Gio.DBusCallFlags.NO_AUTO_START, 1000, cancel, (bus, result) => {
                let value;
                try { value = bus.call_finish(result).get_child_value(0).get_variant(); }
                catch { return; } // Other visibility signals still work without this property.
                if (!cancel.is_cancelled() && !receivedChange && value.is_of_type(modeType))
                    update(value);
            });
        return () => {
            cancel.cancel();
            connection.signal_unsubscribe(signal);
        };
    }

    Ready() {
        return GLib.getenv('XDG_SESSION_TYPE') === 'wayland' && Main.layoutManager.monitors.length > 0 &&
            GLib.file_test('/usr/bin/ffmpeg', GLib.FileTest.IS_EXECUTABLE);
    }

    CoverageReady() {
        return this.Ready();
    }

    sessionHidden() {
        return this.sleeping || this.displayPowerSave || Main.sessionMode.isLocked || Main.overview.visible ||
            Main.layoutManager.monitors.length === 0;
    }

    PlayAsync([clip, lease], invocation, files) {
        this.play(clip, lease, null, invocation, files);
    }

    PlayWithCoverageAsync([clip, lease, percent], invocation, files) {
        this.play(clip, lease, percent, invocation, files);
    }

    play(clip, lease, threshold, invocation, files) {
        if (!this.Ready() || this.renderers.size >= 2 || clip !== 0 || lease !== 1 ||
            files?.get_length() !== 2 || threshold > 100) {
            invocation.return_value(new GLib.Variant('(b)', [false]));
            return;
        }
        const renderer = new Renderer(this, invocation, threshold);
        this.renderers.add(renderer);
        try {
            renderer.start(files, clip, lease);
        } catch {
            renderer.stop();
        }
    }

    present(renderer) {
        this.active?.stop();
        this.active = renderer;
    }

    forget(renderer) {
        this.renderers.delete(renderer);
        if (this.active === renderer)
            this.active = null;
    }

    disable() {
        this.stopDisplayPowerWatch();
        Gio.bus_unown_name(this.nameID);
        this.dbus.unexport();
        this.dbus = null;
        Gio.DBus.system.signal_unsubscribe(this.sleepSignal);
        for (const [object, signal] of this.signals)
            object.disconnect(signal);
        this.settings = null;
        for (const renderer of this.renderers)
            renderer.stop();
    }
}
