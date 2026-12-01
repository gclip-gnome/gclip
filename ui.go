package main

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/jwijenbergh/purego"
	"github.com/jwijenbergh/puregotk/v4/adw"
	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/gio"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gobject"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/jwijenbergh/puregotk/v4/pango"
)

const (
	maxRows     = 100
	maxPreview  = 600
	keyEscape   = 0xff1b
	keyUp       = 0xff52
	keyDown     = 0xff54
	keyDelete   = 0xffff
	controlMask = gdk.ModifierType(1 << 2)
)

// All callbacks live in struct fields for the whole run: the bindings cache them
// by address and only a limited number can ever be created.
type App struct {
	app    *adw.Application
	cfg    Config
	store  *Store
	notice string

	window *adw.ApplicationWindow
	search *gtk.SearchEntry
	banner *adw.Banner
	list   *gtk.ListBox
	stack  *gtk.Stack
	empty  *adw.StatusPage
	dialog bool
	rowIDs []string

	prefs         *adw.PreferencesWindow
	switches      map[string]*adw.SwitchRow
	themeRow      *adw.ComboRow
	limitRow      *adw.SpinRow
	shownLimit    int // what the field showed when it was filled
	filling       bool
	onSettings    func(gtk.Button)
	onAdvanced    func(gtk.Button)
	onSwitch      uintptr
	onTheme       uintptr
	onLimitCommit func(gtk.Window) bool

	onStartup      func(gio.Application)
	onCommandLine  func(gio.Application, uintptr) int32
	onAdd          func(gio.SimpleAction, uintptr)
	onToggle       func(gio.SimpleAction, uintptr)
	onSearch       func(gtk.SearchEntry)
	onEnter        func(gtk.SearchEntry)
	onRow          func(gtk.ListBox, uintptr)
	onPin          func(gtk.Button)
	onRemove       func(gtk.Button)
	onClear        func(gtk.Button)
	onResponse     func(adw.MessageDialog, string)
	onKey          func(gtk.EventControllerKey, uint32, uint32, gdk.ModifierType) bool
	onActive       uintptr
	onIdleRefresh  glib.SourceFunc
	refreshPending bool
}

func (a *App) report(err error) {
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "gclip:", err)
	if a.banner != nil {
		a.banner.SetTitle(glib.MarkupEscapeText(err.Error(), -1))
		a.banner.SetRevealed(true)
	}
}

func (a *App) reload() {
	cfg, warnings := loadConfig(configPath())
	a.cfg = cfg
	dir := historyDir(cfg)
	if a.store == nil || a.store.Dir != dir {
		s, err := openStore(dir)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Cannot use %s: %v", dir, err))
			if a.store == nil {
				s, err = openStore(historyDir(defaults()))
				if err != nil {
					fmt.Fprintln(os.Stderr, "gclip:", err)
					os.Exit(1)
				}
			}
		}
		if s != nil {
			a.store = s
		}
	}
	// Problems are collected so that all of them reach the banner.
	if !cfg.keepAll {
		if err := a.store.Trim(cfg.MaxItems); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	if isInstalledCopy() {
		if err := syncAutostart(cfg.Autostart); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	scheme := adw.ColorSchemeDefaultValue
	switch cfg.Theme {
	case "dark":
		scheme = adw.ColorSchemeForceDarkValue
	case "light":
		scheme = adw.ColorSchemeForceLightValue
	}
	adw.StyleManagerGetDefault().SetColorScheme(scheme)
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "gclip:", w)
	}
	if a.notice != "" {
		warnings = append([]string{a.notice}, warnings...)
		a.notice = ""
	}
	if a.banner != nil {
		a.banner.SetTitle(glib.MarkupEscapeText(strings.Join(warnings, "; "), -1))
		a.banner.SetRevealed(len(warnings) > 0)
	}
}

func margins(w *gtk.Widget, top, bottom, start, end int32) {
	w.SetMarginTop(top)
	w.SetMarginBottom(bottom)
	w.SetMarginStart(start)
	w.SetMarginEnd(end)
}

func (a *App) button(icon, tooltip string, cb *func(gtk.Button)) *gtk.Button {
	b := gtk.NewButtonFromIconName(icon)
	b.SetTooltipText(tooltip)
	b.ConnectClicked(cb)
	return b
}

func (a *App) buildWindow() {
	a.window = adw.NewApplicationWindow(&a.app.Application)
	a.window.SetTitle("Clipboard")
	a.window.SetHideOnClose(true)

	header := adw.NewHeaderBar()
	header.PackStart(&a.button("user-trash-symbolic", "Clear (pinned items stay)", &a.onClear).Widget)
	header.PackEnd(&a.button("emblem-system-symbolic", "Settings", &a.onSettings).Widget)

	a.search = gtk.NewSearchEntry()
	a.search.SetPlaceholderText("Search…")
	margins(&a.search.Widget, 0, 6, 12, 12)
	a.search.ConnectSearchChanged(&a.onSearch)
	a.search.ConnectActivate(&a.onEnter)

	a.banner = adw.NewBanner("")
	a.list = gtk.NewListBox()
	a.list.SetSelectionMode(gtk.SelectionBrowseValue)
	a.list.SetValign(gtk.AlignStartValue)
	a.list.AddCssClass("boxed-list")
	margins(&a.list.Widget, 12, 12, 12, 12)
	a.list.ConnectRowActivated(&a.onRow)

	scroll := gtk.NewScrolledWindow()
	scroll.SetVexpand(true)
	scroll.SetPolicy(gtk.PolicyNeverValue, gtk.PolicyAutomaticValue)
	scroll.SetChild(&a.list.Widget)
	a.empty = adw.NewStatusPage()
	a.empty.SetIconName("edit-paste-symbolic")
	a.empty.SetVexpand(true)
	a.stack = gtk.NewStack()
	a.stack.AddNamed(&scroll.Widget, "list")
	a.stack.AddNamed(&a.empty.Widget, "empty")

	view := adw.NewToolbarView()
	view.AddTopBar(&header.Widget)
	view.AddTopBar(&a.search.Widget)
	view.AddTopBar(&a.banner.Widget)
	view.SetContent(&a.stack.Widget)
	a.window.SetContent(&view.Widget)

	keys := gtk.NewEventControllerKey()
	keys.SetPropagationPhase(gtk.PhaseCaptureValue)
	keys.ConnectKeyPressed(&a.onKey)
	a.window.AddController(&keys.EventController)
	gobject.SignalConnect(a.window.GoPointer(), "notify::is-active", a.onActive)
}

func (a *App) visible() bool { return a.window != nil && a.window.GetVisible() }

// toggle hides a focused window and otherwise shows it.
func (a *App) toggle() {
	if a.visible() && a.window.IsActive() {
		a.window.SetVisible(false)
		return
	}
	a.show()
}

func (a *App) show() {
	if a.visible() {
		a.window.Present()
		a.search.GrabFocus()
		return
	}
	if a.window == nil {
		a.buildWindow()
	}
	a.reload()
	a.window.SetDefaultSize(int32(a.cfg.Width), int32(a.cfg.Height))
	a.search.SetText("")
	a.refresh(0)
	a.window.Present()
	a.search.GrabFocus()
}

func (a *App) refresh(keep int) {
	for row := a.list.GetRowAtIndex(0); row != nil; row = a.list.GetRowAtIndex(0) {
		a.list.Remove(&row.Widget)
	}
	query := a.search.GetText()
	items := a.store.Search(query, maxRows)
	a.rowIDs = a.rowIDs[:0]
	for _, it := range items {
		a.rowIDs = append(a.rowIDs, it.ID)
		a.list.Append(&a.makeRow(it).Widget)
	}
	if len(items) > 0 {
		a.list.SelectRow(a.list.GetRowAtIndex(int32(max(0, min(keep, len(items)-1)))))
		a.stack.SetVisibleChildName("list")
		return
	}
	if query == "" {
		a.empty.SetTitle("Empty")
		a.empty.SetDescription("Copy something and it will show up here.")
	} else {
		a.empty.SetTitle("No results")
		a.empty.SetDescription("")
	}
	a.stack.SetVisibleChildName("empty")
}

func preview(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\x00", ""))
	if utf8.RuneCountInString(s) > maxPreview {
		s = string([]rune(s)[:maxPreview])
	}
	return s
}

func bytesOf(data []byte) *glib.Bytes { return glib.NewBytes(data, uint(len(data))) }

func (a *App) makeRow(it Item) *gtk.ListBoxRow {
	box := gtk.NewBox(gtk.OrientationHorizontalValue, 8)
	margins(&box.Widget, 10, 10, 12, 6)
	text := it.Text
	var content *gtk.Widget
	if it.Mime == "image/png" {
		text = "[broken image]"
		if _, data, err := a.store.Get(it.ID); err == nil {
			b := bytesOf(data)
			texture, err := gdk.NewTextureFromBytes(b)
			b.Unref()
			if err == nil {
				picture := gtk.NewPictureForPaintable(texture)
				texture.Unref()
				picture.SetHalign(gtk.AlignStartValue)
				picture.SetCanShrink(true)
				picture.SetSizeRequest(-1, 100)
				picture.SetContentFit(gtk.ContentFitScaleDownValue)
				content = &picture.Widget
			}
		}
	}
	if content == nil {
		label := gtk.NewLabel(preview(text))
		label.SetXalign(0)
		label.SetWrap(true)
		label.SetWrapMode(pango.WrapWordCharValue)
		label.SetLines(int32(a.cfg.PreviewLines))
		label.SetEllipsize(pango.EllipsizeEndValue)
		label.SetMaxWidthChars(30)
		content = &label.Widget
	}
	content.SetHexpand(true)
	box.Append(content)

	icon, tip := "non-starred-symbolic", "Pin (Ctrl+P)"
	if it.Pinned {
		icon, tip = "starred-symbolic", "Unpin"
	}
	for _, b := range []*gtk.Button{
		a.button(icon, tip, &a.onPin),
		a.button("window-close-symbolic", "Remove (Delete)", &a.onRemove),
	} {
		b.SetName(it.ID) // tells the shared callback which entry was clicked
		b.SetValign(gtk.AlignCenterValue)
		b.AddCssClass("circular")
		b.AddCssClass("flat")
		box.Append(&b.Widget)
	}
	row := gtk.NewListBoxRow()
	row.SetChild(&box.Widget)
	return row
}

func (a *App) selected() (int, string) {
	row := a.list.GetSelectedRow()
	if row == nil || a.stack.GetVisibleChildName() != "list" {
		return 0, ""
	}
	i := int(row.GetIndex())
	if i < 0 || i >= len(a.rowIDs) {
		return 0, ""
	}
	return i, a.rowIDs[i]
}

// refreshLater rebuilds the list after the current signal handler has returned,
// so a button is never destroyed while it is still handling its own click.
func (a *App) refreshLater() {
	if a.window != nil && !a.refreshPending {
		a.refreshPending = true
		glib.IdleAdd(&a.onIdleRefresh, 0)
	}
}

func (a *App) use(id string) {
	it, data, err := a.store.Get(id)
	if err != nil {
		a.report(err)
		return
	}
	clipboard := a.window.GetClipboard()
	if it.Mime == "image/png" {
		b := bytesOf(data)
		provider := gdk.NewContentProviderForBytes(it.Mime, b)
		b.Unref()
		clipboard.SetContent(provider)
		provider.Unref()
	} else {
		clipboard.SetText(it.Text)
	}
	// Move the entry to the top.
	_, err = a.store.Add(it.Mime, data, captureConfig(a.cfg, configPath()))
	a.report(err)
	if a.cfg.CloseOnSelect {
		a.window.SetVisible(false)
	} else {
		a.refreshLater()
	}
}

func (a *App) move(step int) {
	i, _ := a.selected()
	if row := a.list.GetRowAtIndex(int32(i + step)); row != nil && i+step >= 0 {
		a.list.SelectRow(row)
		row.GrabFocus() // scrolls the row into view
		a.search.GrabFocus()
	}
}

func (a *App) connectCallbacks() {
	a.onStartup = func(gio.Application) {
		a.app.Hold() // keep running without a window
		signature := glib.NewVariantType("(say)")
		add := gio.NewSimpleAction("add", signature)
		add.ConnectActivate(&a.onAdd)
		a.app.AddAction(add)
		toggle := gio.NewSimpleAction("toggle", nil)
		toggle.ConnectActivate(&a.onToggle)
		a.app.AddAction(toggle)
		a.reloadKeepingNotice()
	}
	a.onCommandLine = func(_ gio.Application, ptr uintptr) int32 {
		var n int32
		args := gio.ApplicationCommandLineNewFromInternalPtr(ptr).GetArguments(&n)
		if len(args) > 2 && args[1] == "--notice" {
			a.notice = args[2]
			if a.visible() {
				a.window.SetVisible(false)
			}
		}
		var mode string
		if len(args) > 1 {
			mode = args[1]
		}
		switch mode {
		case "--background":
		case "--show", "--notice":
			a.show()
		case "--settings":
			a.showSettings()
		default:
			a.toggle()
		}
		return 0
	}
	a.onAdd = func(_ gio.SimpleAction, ptr uintptr) {
		if ptr == 0 {
			return
		}
		param := (*glib.Variant)(*(*unsafe.Pointer)(unsafe.Pointer(&ptr)))
		mime := param.GetChildValue(0)
		payload := param.GetChildValue(1)
		defer mime.Unref()
		defer payload.Unref()
		b := payload.GetDataAsBytes()
		defer b.Unref()
		var size uint
		raw := b.GetData(&size)
		if raw == 0 || size == 0 {
			return
		}
		data := append([]byte(nil), unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&raw))), size)...)
		var n uint
		added, err := a.store.Add(mime.GetString(&n), data, captureConfig(a.cfg, configPath()))
		a.report(err)
		if added && a.visible() {
			a.refreshLater()
		}
	}
	a.onToggle = func(gio.SimpleAction, uintptr) { a.toggle() }
	a.onSearch = func(gtk.SearchEntry) { a.refresh(0) }
	a.onEnter = func(gtk.SearchEntry) {
		if _, id := a.selected(); id != "" {
			a.use(id)
		}
	}
	a.onRow = func(_ gtk.ListBox, ptr uintptr) {
		i := int(gtk.ListBoxRowNewFromInternalPtr(ptr).GetIndex())
		if i >= 0 && i < len(a.rowIDs) {
			a.use(a.rowIDs[i])
		}
	}
	a.onPin = func(b gtk.Button) {
		a.report(a.store.TogglePin(b.GetName()))
		a.refreshLater()
	}
	a.onRemove = func(b gtk.Button) {
		a.report(a.store.Delete(b.GetName()))
		a.refreshLater()
	}
	a.onIdleRefresh = func(uintptr) bool {
		a.refreshPending = false
		i, _ := a.selected()
		a.refresh(i)
		return false
	}
	a.onClear = func(gtk.Button) {
		a.dialog = true
		d := adw.NewMessageDialog(&a.window.Window, "Clear history?", "Pinned entries will stay.")
		d.AddResponse("cancel", "Cancel")
		d.AddResponse("clear", "Clear")
		d.SetResponseAppearance("clear", adw.ResponseDestructiveValue)
		d.ConnectResponse(&a.onResponse)
		d.Present()
	}
	a.onResponse = func(_ adw.MessageDialog, response string) {
		a.dialog = false
		if response == "clear" {
			a.report(a.store.Clear())
			a.refreshLater()
		}
	}
	a.connectSettings()
	a.onKey = func(_ gtk.EventControllerKey, key, _ uint32, state gdk.ModifierType) bool {
		if a.dialog {
			return false
		}
		i, id := a.selected()
		switch {
		case key == keyEscape:
			a.window.SetVisible(false)
		case key == keyDown:
			a.move(1)
		case key == keyUp:
			a.move(-1)
		case key == keyDelete && id != "" && a.search.GetText() == "":
			a.report(a.store.Delete(id))
			a.refresh(i)
		case state&controlMask != 0 && (key == 'p' || key == 'P') && id != "":
			a.report(a.store.TogglePin(id))
			a.refresh(i)
		default:
			return false
		}
		return true
	}
	a.onActive = purego.NewCallback(func(_, _, _ uintptr) {
		if !a.window.IsActive() && !a.dialog && a.cfg.HideOnFocusLoss &&
			(a.prefs == nil || !a.prefs.GetVisible()) {
			a.window.SetVisible(false)
		}
	})
}

// reloadKeepingNotice loads config before any window exists.
func (a *App) reloadKeepingNotice() {
	notice := a.notice
	a.reload()
	a.notice = notice
}

func runApp(args []string) int {
	a := &App{app: adw.NewApplication(appID, gio.GApplicationHandlesCommandLineValue)}
	a.connectCallbacks()
	a.app.ConnectStartup(&a.onStartup)
	a.app.ConnectCommandLine(&a.onCommandLine)
	return int(a.app.Run(int32(len(args)), args))
}
