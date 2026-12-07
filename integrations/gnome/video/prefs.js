import Adw from 'gi://Adw';
import Gio from 'gi://Gio';
import {ExtensionPreferences} from 'resource:///org/gnome/Shell/Extensions/js/extensions/prefs.js';

export default class PanoraVideoPreferences extends ExtensionPreferences {
    fillPreferencesWindow(window) {
        const settings = this.getSettings();
        const page = new Adw.PreferencesPage();
        const group = new Adw.PreferencesGroup({title: 'Video quality'});
        const quality = new Adw.SwitchRow({
            title: 'Higher quality',
            subtitle: 'Render up to 1280 × 720 at 30 fps. The default is 960 × 540 at 20 fps.',
        });
        settings.bind('higher-quality', quality, 'active', Gio.SettingsBindFlags.DEFAULT);
        group.add(quality);
        page.add(group);
        window.add(page);
    }
}
