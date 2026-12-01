package main

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed extension/extension.js extension/metadata.json icons/gclip.svg
var extensionFiles embed.FS

const (
	extUUID     = "gclip@local"
	mediaSchema = "org.gnome.settings-daemon.plugins.media-keys"
	keyPath     = "/org/gnome/settings-daemon/plugins/media-keys/custom-keybindings/gclip/"
)

type paths struct{ bin, ext, service, desktop, autostart, icon string }

func installPaths() paths {
	data := xdg("XDG_DATA_HOME", ".local/share")
	config := xdg("XDG_CONFIG_HOME", ".config")
	return paths{
		bin:       filepath.Join(data, "gclip-app", "gclip"),
		ext:       filepath.Join(data, "gnome-shell", "extensions", extUUID),
		service:   filepath.Join(data, "dbus-1", "services", appID+".service"),
		desktop:   filepath.Join(data, "applications", appID+".desktop"),
		autostart: filepath.Join(config, "autostart", appID+".desktop"),
		icon:      filepath.Join(data, "icons", "hicolor", "scalable", "apps", "gclip.svg"),
	}
}

func isInstalledCopy() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	a, err1 := os.Stat(self)
	b, err2 := os.Stat(installPaths().bin)
	return err1 == nil && err2 == nil && os.SameFile(a, b)
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	os.Remove(tmp)
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path) // works even while the old binary is running
}

// stopRunning ends the process that currently owns our D-Bus name, if any.
func stopRunning() {
	out, err := exec.Command("gdbus", "call", "--session",
		"--dest", "org.freedesktop.DBus", "--object-path", "/org/freedesktop/DBus",
		"--method", "org.freedesktop.DBus.GetConnectionUnixProcessID", appID).Output()
	if err != nil {
		return
	}
	m := regexp.MustCompile(`uint32 (\d+)`).FindSubmatch(out)
	if m == nil {
		return
	}
	pid, err := strconv.Atoi(string(m[1]))
	if err != nil || pid == os.Getpid() || syscall.Kill(pid, syscall.SIGTERM) != nil {
		return
	}
	for i := 0; i < 40 && syscall.Kill(pid, 0) == nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
}

func install() error {
	p := installPaths()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	quoted := `"` + p.bin + `"`
	desktop := "[Desktop Entry]\nType=Application\nName=Clipboard\nComment=Clipboard history\nIcon=gclip\nCategories=Utility;\nExec=" + quoted + "\n"
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{p.bin, binary, 0o755},
		{p.service, []byte("[D-BUS Service]\nName=" + appID + "\nExec=" + quoted + " --background\n"), 0o644},
		{p.desktop, []byte(desktop), 0o644},
	}
	for _, name := range []string{"extension.js", "metadata.json"} {
		data, err := extensionFiles.ReadFile("extension/" + name)
		if err != nil {
			return err
		}
		files = append(files, struct {
			path string
			data []byte
			mode os.FileMode
		}{filepath.Join(p.ext, name), data, 0o644})
	}
	icon, err := extensionFiles.ReadFile("icons/gclip.svg")
	if err != nil {
		return err
	}
	files = append(files, struct {
		path string
		data []byte
		mode os.FileMode
	}{p.icon, icon, 0o644})
	for _, f := range files {
		if err := writeFile(f.path, f.data, f.mode); err != nil {
			return err
		}
	}
	cfg, _ := loadConfig(configPath())
	if err := syncAutostart(cfg.Autostart); err != nil {
		return err
	}
	// Leftovers of the earlier Python version.
	for _, old := range []string{"gclip.py", "store.py"} {
		os.Remove(filepath.Join(filepath.Dir(p.bin), old))
	}
	home, _ := os.UserHomeDir()
	link := filepath.Join(home, ".local", "bin", "gclip")
	if info, err := os.Lstat(link); os.IsNotExist(err) || (err == nil && info.Mode()&os.ModeSymlink != 0) {
		os.MkdirAll(filepath.Dir(link), 0o755)
		os.Remove(link)
		os.Symlink(p.bin, link)
	}
	stopRunning()
	return errors.Join(enableExtension(), setupShortcut(p.bin))
}

func syncAutostart(enabled bool) error {
	p := installPaths()
	if !enabled {
		if err := os.Remove(p.autostart); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	entry := "[Desktop Entry]\nType=Application\nName=gclip\nNoDisplay=true\nExec=\"" + p.bin + "\" --background\n"
	return writeFile(p.autostart, []byte(entry), 0o644)
}

var quotedString = regexp.MustCompile(`'((?:[^'\\]|\\.)*)'`)

func parseList(s string) []string {
	var out []string
	for _, m := range quotedString.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

func formatList(l []string) string {
	if len(l) == 0 {
		return "@as []"
	}
	return "['" + strings.Join(l, "', '") + "']"
}

func gsettings(args ...string) (string, error) {
	out, err := exec.Command("gsettings", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gsettings %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func editList(schema, key string, edit func([]string) []string) error {
	out, err := gsettings("get", schema, key)
	if err != nil {
		return err
	}
	old := parseList(out)
	updated := edit(slices.Clone(old))
	if slices.Equal(old, updated) {
		return nil
	}
	_, err = gsettings("set", schema, key, formatList(updated))
	return err
}

func with(value string) func([]string) []string {
	return func(l []string) []string {
		if slices.Contains(l, value) {
			return l
		}
		return append(l, value)
	}
}

func without(value string) func([]string) []string {
	return func(l []string) []string {
		return slices.DeleteFunc(l, func(s string) bool { return strings.EqualFold(s, value) })
	}
}

// enableExtension writes the setting directly: GNOME Shell only discovers a new
// extension after the next login, so "gnome-extensions enable" would fail now.
func enableExtension() error {
	return errors.Join(
		editList("org.gnome.shell", "enabled-extensions", with(extUUID)),
		editList("org.gnome.shell", "disabled-extensions", without(extUUID)),
	)
}

func setupShortcut(bin string) error {
	cfg, _ := loadConfig(configPath())
	// Super+V opens notifications by default: take over just that binding.
	if err := editList("org.gnome.shell.keybindings", "toggle-message-tray", without(cfg.Shortcut)); err != nil {
		return err
	}
	if err := editList(mediaSchema, "custom-keybindings", with(keyPath)); err != nil {
		return err
	}
	custom := mediaSchema + ".custom-keybinding:" + keyPath
	// Running the program passes the activation token, so the window gets focus.
	command := "'" + strings.ReplaceAll(bin, "'", `'\''`) + "'"
	for _, kv := range [][2]string{{"name", "gclip"}, {"command", strconv.Quote(command)}, {"binding", cfg.Shortcut}} {
		if _, err := gsettings("set", custom, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func uninstall() error {
	p := installPaths()
	stopRunning()
	err := errors.Join(
		editList("org.gnome.shell", "enabled-extensions", without(extUUID)),
		editList(mediaSchema, "custom-keybindings", without(keyPath)),
	)
	home, _ := os.UserHomeDir()
	link := filepath.Join(home, ".local", "bin", "gclip")
	if target, e := os.Readlink(link); e == nil && target == p.bin {
		os.Remove(link)
	}
	for _, f := range []string{filepath.Dir(p.bin), p.ext, p.service, p.desktop, p.autostart, p.icon} {
		err = errors.Join(err, os.RemoveAll(f))
	}
	fmt.Println("Removed. History and config were kept.")
	fmt.Println("Restore Super+V for notifications: gsettings reset org.gnome.shell.keybindings toggle-message-tray")
	return err
}
