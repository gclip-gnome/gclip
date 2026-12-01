package main

import (
	"errors"
	"os/exec"
	"strconv"

	"github.com/jwijenbergh/purego"
	"github.com/jwijenbergh/puregotk/v4/adw"
	"github.com/jwijenbergh/puregotk/v4/gio"
	"github.com/jwijenbergh/puregotk/v4/gobject"
	"github.com/jwijenbergh/puregotk/v4/gtk"
)

var themes = []string{"system", "dark", "light"}

var switchOptions = []struct{ group, key, title, subtitle string }{
	{"General", "autostart", "Start after login", "Save the clipboard from the start"},
	{"General", "tray_icon", "Top bar icon", "Show gclip next to the system icons"},
	{"General", "save_images", "Save images", ""},
	{"Window", "close_on_select", "Close after picking", ""},
	{"Window", "hide_on_focus_loss", "Hide when clicking outside", "Also hides the window while dragging it"},
}

func (a *App) buildSettings() {
	a.prefs = adw.NewPreferencesWindow()
	a.prefs.SetTitle("Settings")
	a.prefs.SetDefaultSize(440, 580)
	a.prefs.SetSearchEnabled(false)
	a.prefs.SetHideOnClose(true)
	// Not modal or transient: GNOME would glue it to the main window.
	a.prefs.SetModal(false) // preferences windows are modal by default
	a.prefs.SetApplication(&a.app.Application)

	page := adw.NewPreferencesPage()
	groups := map[string]*adw.PreferencesGroup{}
	for _, name := range []string{"General", "Window", "Advanced"} {
		g := adw.NewPreferencesGroup()
		g.SetTitle(name)
		groups[name] = g
		page.Add(g)
	}
	a.switches = map[string]*adw.SwitchRow{}
	for _, o := range switchOptions {
		row := adw.NewSwitchRow()
		row.SetTitle(o.title)
		row.SetSubtitle(o.subtitle)
		row.SetName(o.key) // tells the shared callback which option changed
		gobject.SignalConnect(row.GoPointer(), "notify::active", a.onSwitch)
		a.switches[o.key] = row
		groups[o.group].Add(&row.Widget)
	}

	a.themeRow = adw.NewComboRow()
	a.themeRow.SetTitle("Theme")
	a.themeRow.SetModel(gtk.NewStringList([]string{"System", "Dark", "Light"}))
	gobject.SignalConnect(a.themeRow.GoPointer(), "notify::selected", a.onTheme)
	groups["Window"].Add(&a.themeRow.Widget)

	a.limitRow = adw.NewSpinRowWithRange(10, 5000, 10)
	a.limitRow.SetTitle("History size")
	a.limitRow.SetSubtitle("Applied when you close Settings")
	groups["General"].Add(&a.limitRow.Widget)

	edit := adw.NewActionRow()
	edit.SetTitle("Config file")
	edit.SetSubtitle("All options, opened in nano")
	button := gtk.NewButtonWithLabel("Advanced")
	button.SetValign(gtk.AlignCenterValue)
	button.ConnectClicked(&a.onAdvanced)
	edit.AddSuffix(&button.Widget)
	groups["Advanced"].Add(&edit.Widget)

	about := adw.NewActionRow()
	about.SetTitle("Version")
	number := gtk.NewLabel(version)
	number.AddCssClass("dim-label")
	about.AddSuffix(&number.Widget)
	aboutGroup := adw.NewPreferencesGroup()
	aboutGroup.SetTitle("About")
	aboutGroup.Add(&about.Widget)
	page.Add(aboutGroup)

	a.prefs.Add(page)
	a.prefs.ConnectCloseRequest(&a.onLimitCommit)
}

func (a *App) showSettings() {
	if a.prefs != nil && a.prefs.GetVisible() {
		a.prefs.Present() // refilling would drop an unsaved history size
		return
	}
	if a.prefs == nil {
		a.buildSettings()
	}
	a.reload()
	a.fillSettings()
	a.prefs.Present()
}

// fillSettings copies the config into the widgets without saving it back.
func (a *App) fillSettings() {
	a.filling = true
	defer func() { a.filling = false }()
	values := map[string]bool{
		"autostart": a.cfg.Autostart, "tray_icon": a.cfg.TrayIcon,
		"save_images": a.cfg.SaveImages, "close_on_select": a.cfg.CloseOnSelect,
		"hide_on_focus_loss": a.cfg.HideOnFocusLoss,
	}
	for key, row := range a.switches {
		row.SetActive(values[key])
	}
	for i, t := range themes {
		if t == a.cfg.Theme {
			a.themeRow.SetSelected(uint32(i))
		}
	}
	a.limitRow.SetValue(float64(a.cfg.MaxItems))
	// The field clamps values outside its range, so remember what it shows.
	a.shownLimit = int(a.limitRow.GetValue())
}

func (a *App) save(key, value string) {
	err := setOption(configPath(), key, value)
	a.reload()
	if err != nil {
		a.report(err)
		a.fillSettings()
		toast := adw.NewToast("Not saved: check the config file (Advanced)")
		a.prefs.AddToast(toast)
	}
}

func (a *App) connectSettings() {
	a.onSettings = func(gtk.Button) { a.showSettings() }
	a.onSwitch = purego.NewCallback(func(object, _, _ uintptr) {
		if a.filling {
			return
		}
		row := adw.SwitchRow{}
		row.Ptr = object
		a.save(row.GetName(), strconv.FormatBool(row.GetActive()))
	})
	a.onTheme = purego.NewCallback(func(_, _, _ uintptr) {
		if i := a.themeRow.GetSelected(); !a.filling && int(i) < len(themes) {
			a.save("theme", strconv.Quote(themes[i]))
		}
	})
	// Lowering the limit deletes entries, so apply it only on close.
	a.onLimitCommit = func(gtk.Window) bool {
		// Save only a change made by the user.
		if n := int(a.limitRow.GetValue()); n != a.shownLimit {
			a.shownLimit = n
			a.save("max_items", strconv.Itoa(n))
			a.refreshLater()
		}
		return false
	}
	a.onAdvanced = func(gtk.Button) {
		a.prefs.Close()
		if err := openInNano(configPath()); err != nil {
			a.show() // the main window displays the error
			a.report(err)
			gtk.NewFileLauncher(gio.FileNewForPath(configPath())).Launch(&a.window.Window, nil, nil, 0)
		}
	}
}

// terminals lists how to run a command in common terminal emulators.
var terminals = [][]string{
	{"xdg-terminal-exec"},
	{"ptyxis", "--new-window", "--"},
	{"kgx", "--"},
	{"gnome-terminal", "--"},
	{"ghostty", "-e"},
	{"kitty"},
	{"alacritty", "-e"},
	{"foot"},
	{"wezterm", "start", "--"},
	{"konsole", "-e"},
	{"xterm", "-e"},
}

func openInNano(path string) error {
	if _, err := exec.LookPath("nano"); err != nil {
		return errors.New("nano is not installed")
	}
	for _, t := range terminals {
		if _, err := exec.LookPath(t[0]); err != nil {
			continue
		}
		args := append(append([]string{}, t[1:]...), "nano", path)
		cmd := exec.Command(t[0], args...)
		if err := cmd.Start(); err != nil {
			continue
		}
		go cmd.Wait()
		return nil
	}
	return errors.New("no terminal found for nano")
}
