import Clutter from 'gi://Clutter';
import Cogl from 'gi://Cogl';
import Gio from 'gi://Gio';
import GioUnix from 'gi://GioUnix';
import GLib from 'gi://GLib';
import St from 'gi://St';
import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';

const busName = 'io.github.vadim82.Panora.Video1';
const interfaceXML = `<node><interface name="io.github.vadim82.Panora.Video1">
    <signal name="Available"/>
    <method name="Ready"><arg type="b" direction="out"/></method>
    <method name="Play"><arg name="clip" type="h" direction="in"/>
        <arg name="lease" type="h" direction="in"/><arg type="b" direction="out"/></method>
</interface></node>`;
const objectPath = '/io/github/vadim82/Panora/Video';

class Renderer {
    constructor(extension, invocation) {
        this.extension = extension;
        this.invocation = invocation;
        this.cancel = new Gio.Cancellable();
    }

    start(files, clip, lease) {
        this.timeout = GLib.timeout_add(GLib.PRIORITY_DEFAULT, 3000, () => {
            this.timeout = 0;
            this.stop();
            return GLib.SOURCE_REMOVE;
        });
        this.lease = new GioUnix.InputStream({fd: files.get(lease), close_fd: true});
        this.lease.read_bytes_async(1, GLib.PRIORITY_DEFAULT, this.cancel, (stream, result) => {
            try { stream.read_bytes_finish(result); } catch { /* Closed or canceled. */ }
            stream.close(null);
            this.stop();
        });

        const monitor = Main.layoutManager.primaryMonitor;
        const scale = Math.min(1, 960 / monitor.width, 540 / monitor.height);
        this.width = Math.max(2, 2 * Math.floor(monitor.width * scale / 2));
        this.height = Math.max(2, 2 * Math.floor(monitor.height * scale / 2));
        this.frameSize = this.width * this.height * 3;
        const size = `${this.width}:${this.height}`;
        const filter = `fps=20,scale=${size}:force_original_aspect_ratio=increase,crop=${size},setsar=1`;
        const launcher = new Gio.SubprocessLauncher({
            flags: Gio.SubprocessFlags.STDOUT_PIPE | Gio.SubprocessFlags.STDERR_SILENCE,
        });
        try {
            launcher.take_fd(files.get(clip), 3);
            this.decoder = launcher.spawnv(['/usr/bin/ffmpeg', '-nostdin', '-v', 'error', '-xerror',
                '-max_alloc', '33554432', '-protocol_whitelist', 'file', '-f', 'mov', '-enable_drefs', '0',
                '-threads', '2', '-stream_loop', '-1', '-re', '-i', '/proc/self/fd/3',
                '-map', '0:v:0', '-an', '-filter_threads', '1', '-vf', filter,
                '-threads', '1', '-pix_fmt', 'rgb24', '-f', 'rawvideo', 'pipe:1']);
        } finally {
            launcher.close();
        }
        this.input = new Gio.DataInputStream({base_stream: this.decoder.get_stdout_pipe(),
            buffer_size: this.frameSize});
        this.content = St.ImageContent.new_with_preferred_size(this.width, this.height);
        this.actor = new Clutter.Actor({x: monitor.x, y: monitor.y, width: monitor.width,
            height: monitor.height, content: this.content, reactive: false});
        this.context = global.stage.context.get_backend().get_cogl_context();
        this.readFrames();
    }

    async readFrames() {
        if (this.reading || this.cancel.is_cancelled())
            return;
        this.reading = true;
        try {
            // A full output pipe stalls the decoder when the Shell stops consuming
            // frames. Its first frame is required even for a covered desktop.
            while (this.invocation || !this.extension.hidden()) {
                while (this.input.get_available() < this.frameSize) {
                    if (!await this.input.fill_async(-1, GLib.PRIORITY_DEFAULT, this.cancel))
                        throw new Error('Decoder stream ended');
                }
                if (this.cancel.is_cancelled())
                    break;
                // Upload before consuming the buffered frame. Uint8Array storage is
                // visible to the JS memory manager at the actual frame size.
                this.content.set_data(this.context, this.input.peek_buffer(), Cogl.PixelFormat.RGB_888,
                    this.width, this.height, this.width * 3);
                this.input.skip(this.frameSize, this.cancel);
                if (this.invocation) {
                    Main.layoutManager._backgroundGroup.add_child(this.actor);
                    this.extension.present(this);
                    this.reply(true);
                }
            }
        } catch {
            this.stop();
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

    stop() {
        if (this.cancel.is_cancelled())
            return;
        this.cancel.cancel();
        this.reply(false);
        this.decoder?.force_exit();
        if (!this.reading)
            this.input?.close(null);
        if (this.lease && !this.lease.has_pending() && !this.lease.is_closed())
            this.lease.close(null);
        this.actor?.destroy();
        this.extension.forget(this);
    }
}

export default class PanoraVideo extends Extension {
    enable() {
        this.renderers = new Set();
        this.active = null;
        this.sleeping = false;
        this.signals = [];
        const connect = (object, signal, callback) => {
            this.signals.push([object, object.connect(signal, callback)]);
        };
        const visibilityChanged = () => this.active?.readFrames();
        const sessionReady = () => {
            visibilityChanged();
            if (this.renderers.size === 0 && this.dbus && this.Ready() && !this.hidden())
                this.dbus.emit_signal('Available', null);
        };
        connect(global.display, 'in-fullscreen-changed', visibilityChanged);
        connect(Main.overview, 'hidden', visibilityChanged);
        connect(Main.sessionMode, 'updated', sessionReady);
        connect(Main.layoutManager, 'monitors-changed', () => {
            const monitor = Main.layoutManager.primaryMonitor;
            for (const renderer of this.renderers) {
                if (Main.layoutManager.monitors.length > 1 || (monitor &&
                    (renderer.actor.width !== monitor.width || renderer.actor.height !== monitor.height)))
                    renderer.stop();
                else if (monitor)
                    renderer.actor.set_position(monitor.x, monitor.y);
            }
            sessionReady();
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
    }

    Ready() {
        return GLib.getenv('XDG_SESSION_TYPE') === 'wayland' && Main.layoutManager.monitors.length === 1 &&
            GLib.file_test('/usr/bin/ffmpeg', GLib.FileTest.IS_EXECUTABLE);
    }

    hidden() {
        return !Main.layoutManager.primaryMonitor || this.sleeping || Main.sessionMode.isLocked || Main.overview.visible ||
            global.display.get_monitor_in_fullscreen(Main.layoutManager.primaryIndex);
    }

    PlayAsync([clip, lease], invocation, files) {
        if (!this.Ready() || this.renderers.size >= 2 || clip !== 0 || lease !== 1 ||
            files?.get_length() !== 2) {
            invocation.return_value(new GLib.Variant('(b)', [false]));
            return;
        }
        const renderer = new Renderer(this, invocation);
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
        Gio.bus_unown_name(this.nameID);
        this.dbus.unexport();
        this.dbus = null;
        Gio.DBus.system.signal_unsubscribe(this.sleepSignal);
        for (const [object, signal] of this.signals)
            object.disconnect(signal);
        for (const renderer of this.renderers)
            renderer.stop();
    }
}
