import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import Meta from 'gi://Meta';
import St from 'gi://St';

import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';

const APP_ID = 'io.github.gclip';
const APP_PATH = '/io/github/gclip';
// Hard cap; the real limit is max_item_mb in config.toml.
const MAX_BYTES = 50 * 1024 * 1024;
// Password managers mark data that must not be saved with this.
const SECRET_HINT = 'x-kde-passwordManagerHint';
const TEXT_TYPES = ['text/plain;charset=utf-8', 'UTF8_STRING', 'text/plain'];

export default class GclipExtension extends Extension {
    enable() {
        this._clipboard = St.Clipboard.get_default();
        this._selection = global.display.get_selection();
        this._serial = 0;
        this._indicator = null;
        // Follow autostart and tray_icon from the app's config, live.
        this._config = Gio.File.new_for_path(GLib.build_filenamev(
            [GLib.get_user_config_dir(), 'gclip', 'config.toml']));
        this._monitor = this._config.monitor_file(
            Gio.FileMonitorFlags.WATCH_MOVES, null);
        this._monitorSignal = this._monitor.connect('changed', () => this._readConfig());
        this._readConfig();
        this._signal = this._selection.connect('owner-changed', (_s, type) => {
            if (type === Meta.SelectionType.SELECTION_CLIPBOARD)
                this._capture();
        });
    }

    disable() {
        this._monitor.disconnect(this._monitorSignal);
        this._monitor.cancel();
        this._monitor = null;
        this._config = null;
        this._indicator?.destroy();
        this._indicator = null;
        this._selection.disconnect(this._signal);
        this._signal = null;
        this._selection = null;
        this._clipboard = null;
    }

    _readConfig() {
        let text = '';
        try {
            const [, contents] = this._config.load_contents(null);
            text = new TextDecoder().decode(contents);
        } catch {
            // No config yet: use the defaults.
        }
        const off = key => new RegExp(`^[ \\t]*${key}[ \\t]*=[ \\t]*false\\b`, 'm').test(text);
        this._autostart = !off('autostart');
        const show = !off('tray_icon');
        if (show && !this._indicator) {
            this._indicator = this._createIndicator();
        } else if (!show) {
            this._indicator?.destroy();
            this._indicator = null;
        }
    }

    _createIndicator() {
        const indicator = new PanelMenu.Button(0.5, 'gclip', false);
        indicator.add_child(new St.Icon({
            icon_name: 'edit-paste-symbolic',
            style_class: 'system-status-icon',
        }));
        indicator.menu.addAction('Open clipboard', () => this._launch('--show'));
        indicator.menu.addAction('Settings', () => this._launch('--settings'));
        Main.panel.addToStatusArea(this.uuid, indicator);
        return indicator;
    }

    // Launching with a context lets the new window take focus.
    _launch(argument) {
        const program = GLib.build_filenamev(
            [GLib.get_user_data_dir(), 'gclip-app', 'gclip']);
        try {
            Gio.AppInfo.create_from_commandline(
                `${GLib.shell_quote(program)} ${argument}`, 'gclip',
                Gio.AppInfoCreateFlags.SUPPORTS_STARTUP_NOTIFICATION
            ).launch([], global.create_app_launch_context(0, -1));
        } catch (e) {
            console.warn(`gclip: ${e.message}`);
        }
    }

    _capture() {
        const serial = ++this._serial;
        const type = St.ClipboardType.CLIPBOARD;
        const mimes = this._clipboard.get_mimetypes(type);
        if (mimes.includes(SECRET_HINT))
            return;
        const text = TEXT_TYPES.find(m => mimes.includes(m));
        const mime = text ?? (mimes.includes('image/png') ? 'image/png' : null);
        if (!mime)
            return;
        this._clipboard.get_content(type, mime, (_c, bytes) => {
            // Ignore stale replies and callbacks after disable().
            if (!this._clipboard || serial !== this._serial || !bytes)
                return;
            const size = bytes.get_size();
            if (size === 0 || size > MAX_BYTES)
                return;
            this._send(text ? 'text/plain' : mime, bytes);
        });
    }

    _send(mime, bytes) {
        const payload = GLib.Variant.new_tuple([
            new GLib.Variant('s', mime),
            GLib.Variant.new_from_bytes(new GLib.VariantType('ay'), bytes, true),
        ]);
        Gio.DBus.session.call(
            APP_ID, APP_PATH, 'org.gtk.Actions', 'Activate',
            new GLib.Variant('(sava{sv})', ['add', [payload], {}]),
            null,
            // With autostart off, don't start the app just because of a copy.
            this._autostart ? Gio.DBusCallFlags.NONE : Gio.DBusCallFlags.NO_AUTO_START,
            -1, null,
            (connection, result) => {
                try {
                    connection.call_finish(result);
                } catch (e) {
                    if (this._autostart)
                        console.warn(`gclip: ${e.message}`);
                }
            });
    }
}
