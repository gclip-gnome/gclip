package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Shortcut        string   `toml:"shortcut"`
	HistoryDir      string   `toml:"history_dir"`
	MaxItems        int      `toml:"max_items"`
	MaxItemMB       int      `toml:"max_item_mb"`
	SaveImages      bool     `toml:"save_images"`
	IgnoreRegex     []string `toml:"ignore_regex"`
	Width           int      `toml:"width"`
	Height          int      `toml:"height"`
	PreviewLines    int      `toml:"preview_lines"`
	Theme           string   `toml:"theme"`
	CloseOnSelect   bool     `toml:"close_on_select"`
	HideOnFocusLoss bool     `toml:"hide_on_focus_loss"`
	Autostart       bool     `toml:"autostart"`
	TrayIcon        bool     `toml:"tray_icon"`

	ignore []*regexp.Regexp
	// keepAll is set when the history limit could not be read. Nothing is
	// trimmed then, so a typo in the file never deletes history.
	keepAll bool
}

func defaults() Config {
	return Config{
		Shortcut: "<Super>v", MaxItems: 500, MaxItemMB: 10, SaveImages: true,
		Width: 460, Height: 600, PreviewLines: 3, Theme: "system",
		CloseOnSelect: true, Autostart: true, TrayIcon: true,
	}
}

const defaultTOML = `# gclip configuration. Changes apply when the window is reopened.

# Shortcut that opens the window. After changing it run:
#   ~/.local/share/gclip-app/gclip setup-shortcut
shortcut = "<Super>v"

# Where to keep the history. Empty = ~/.local/share/gclip
# Note: /tmp is wiped on reboot.
history_dir = ""

max_items = 500          # pinned entries don't count toward the limit
max_item_mb = 10         # larger items are skipped
save_images = true

# What not to save (regular expressions in single quotes)
# ignore_regex = ['^ghp_[A-Za-z0-9]+$', '(?i)password\s*[:=]']
ignore_regex = []

width = 460
height = 600
preview_lines = 3
theme = "system"         # system | dark | light
close_on_select = true
hide_on_focus_loss = false  # true also hides the window while you drag it
autostart = true            # start saving the clipboard after login
tray_icon = true            # icon in the GNOME top bar
`

func xdg(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback)
}

func configPath() string {
	return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "gclip", "config.toml")
}

// loadConfig never fails: bad values fall back to defaults and are reported.
func loadConfig(path string) (Config, []string) {
	cfg := defaults()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		err = os.MkdirAll(filepath.Dir(path), 0o755)
		if err == nil {
			err = os.WriteFile(path, []byte(defaultTOML), 0o644)
		}
		if err != nil {
			return cfg, []string{"Config error: " + err.Error()}
		}
	}
	var raw map[string]toml.Primitive
	md, err := toml.DecodeFile(path, &raw)
	if err != nil {
		cfg.keepAll = true
		return cfg, []string{"Config error: " + err.Error()}
	}
	fields := map[string]any{
		"shortcut": &cfg.Shortcut, "history_dir": &cfg.HistoryDir,
		"max_items": &cfg.MaxItems, "max_item_mb": &cfg.MaxItemMB,
		"save_images": &cfg.SaveImages, "ignore_regex": &cfg.IgnoreRegex,
		"width": &cfg.Width, "height": &cfg.Height,
		"preview_lines": &cfg.PreviewLines, "theme": &cfg.Theme,
		"close_on_select": &cfg.CloseOnSelect, "hide_on_focus_loss": &cfg.HideOnFocusLoss,
		"autostart": &cfg.Autostart, "tray_icon": &cfg.TrayIcon,
	}
	var warnings []string
	for _, k := range md.Keys() {
		key := k.String()
		value, ok := raw[key]
		if !ok {
			continue
		}
		if key == "close_on_focus_loss" { // old option: it broke window dragging
			continue
		}
		target, known := fields[key]
		if !known {
			warnings = append(warnings, "Unknown option: "+key)
			continue
		}
		switch t := target.(type) {
		case *int:
			var n int
			if md.PrimitiveDecode(value, &n) != nil || n < 1 || n > 1_000_000 {
				warnings = append(warnings, "Invalid value for option: "+key)
				if key == "max_items" {
					cfg.keepAll = true
				}
			} else {
				*t = n
			}
		case *string:
			var s string
			if md.PrimitiveDecode(value, &s) != nil {
				warnings = append(warnings, "Wrong type for option: "+key)
			} else {
				*t = s
			}
		case *bool:
			var b bool
			if md.PrimitiveDecode(value, &b) != nil {
				warnings = append(warnings, "Wrong type for option: "+key)
			} else {
				*t = b
			}
		case *[]string:
			var list []string
			if md.PrimitiveDecode(value, &list) != nil {
				warnings = append(warnings, "Wrong type for option: "+key)
			} else {
				*t = list
			}
		}
	}
	for _, p := range cfg.IgnoreRegex {
		re, err := regexp.Compile(p)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Invalid regex: %s", p))
			continue
		}
		cfg.ignore = append(cfg.ignore, re)
	}
	return cfg, warnings
}

// captureConfig returns the settings for saving a new clipboard entry. The
// file is read again, so privacy options apply without opening the window.
// While the file has errors, the last loaded patterns stay active too.
func captureConfig(current Config, path string) Config {
	fresh, warnings := loadConfig(path)
	c := current
	if len(warnings) == 0 {
		c.SaveImages, c.MaxItemMB, c.ignore = fresh.SaveImages, fresh.MaxItemMB, fresh.ignore
	} else {
		c.ignore = append(slices.Clone(current.ignore), fresh.ignore...)
	}
	// Trimming follows the limit loaded with the window, unless the file is
	// unreadable or disagrees: never delete history in the background then.
	c.keepAll = current.keepAll || fresh.keepAll || fresh.MaxItems != current.MaxItems
	return c
}

// setOption changes one top-level value and keeps the rest of the file,
// including comments, as the user wrote it. value must be valid TOML.
func setOption(path, key, value string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var check map[string]any
	if _, err := toml.Decode(string(data), &check); err != nil {
		return fmt.Errorf("fix the config file first (Advanced): %w", err)
	}
	line := regexp.MustCompile(`(?m)^([ \t]*` + regexp.QuoteMeta(key) + `[ \t]*=[ \t]*)("[^"\n]*"|'[^'\n]*'|[^ \t\r\n#]+)`)
	var out string
	if line.Match(data) {
		out = line.ReplaceAllString(string(data), "${1}"+value)
	} else {
		out = strings.TrimRight(string(data), "\n") + "\n" + key + " = " + value + "\n"
	}
	if _, err := toml.Decode(out, &check); err != nil {
		return fmt.Errorf("could not change %s, edit it in Advanced", key)
	}
	// Write through a symlinked config instead of replacing the link.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return writePrivate(path, []byte(out))
}

func historyDir(cfg Config) string {
	if cfg.HistoryDir == "" {
		return filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "gclip")
	}
	d := os.ExpandEnv(cfg.HistoryDir)
	if len(d) > 1 && d[:2] == "~/" {
		home, _ := os.UserHomeDir()
		d = filepath.Join(home, d[2:])
	}
	return d
}
