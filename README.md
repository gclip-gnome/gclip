<div align="center">

<img src="docs/favicon.svg" width="72" alt="">

# gclip

**Copy once. Find it later.**

A small clipboard history for GNOME, written in Go.<br>
It looks like the rest of your desktop and keeps everything on your computer.

[![Release](https://img.shields.io/github/v/release/gclip-gnome/gclip?style=flat-square&color=1c71d8)](https://github.com/gclip-gnome/gclip/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-1c71d8?style=flat-square)](LICENSE)
[![GNOME 46+](https://img.shields.io/badge/GNOME-46%2B-4a86cf?style=flat-square&logo=gnome&logoColor=white)](#requirements)
[![Made with Go](https://img.shields.io/badge/made%20with-Go-00add8?style=flat-square&logo=go&logoColor=white)](https://go.dev)

<br>

<img src="docs/assets/screenshot.png" width="420" alt="gclip in the dark theme: a search field and five saved entries, one of them pinned">

</div>

<br>

## Why gclip?

You copy a hex color, then a command, then a link, and then you need the color again.
gclip remembers all of it so you don't have to scroll back through your tabs.

It's one file, it sets itself up, and it doesn't talk to the internet.

- **Text and images.** Plain text and PNGs are saved as you copy them.
- **Search.** Just start typing; the list filters as you go.
- **Pins.** Pin the things you keep needing. They stay until you remove them.
- **Survives reboots.** 500 entries by default, with no time limit.
- **Top bar icon.** Open the clipboard or the settings from the GNOME panel.
- **Looks native.** GTK 4 and libadwaita, so it follows your light or dark theme.
- **Quiet about secrets.** Anything a password manager marks as secret is skipped.

## Install

1. Grab the zip from the [latest release](https://github.com/gclip-gnome/gclip/releases/latest) and extract it.
2. Double-click the `gclip` file.
3. Log out and back in.

That's it. If double-clicking does nothing, make it executable first:

```sh
chmod +x gclip && ./gclip
```

**Remove it again** with (your history and config are kept):

```sh
~/.local/share/gclip-app/gclip uninstall
```

### Requirements

- Linux on x86_64
- GNOME 46 or newer
- GTK 4 and libadwaita 1.4 or newer (already there on any recent GNOME desktop)

## Using it

| What you want | Keys |
| --- | --- |
| Show or hide gclip | <kbd>Super</kbd> + <kbd>V</kbd> |
| Copy the selected entry | <kbd>Enter</kbd>, then paste with <kbd>Ctrl</kbd> + <kbd>V</kbd> |
| Pin or unpin | <kbd>Ctrl</kbd> + <kbd>P</kbd> |
| Remove an entry (empty search) | <kbd>Delete</kbd> |
| Close | <kbd>Esc</kbd> |

## Settings

Most things are switches in the settings window (top bar icon → *Settings*).
If you'd rather edit the file (the *Advanced* button opens it in nano), it lives at `~/.config/gclip/config.toml`.
A fully commented copy is in [`config/config.toml`](config/config.toml).

| Option | Default | What it does |
| --- | --- | --- |
| `shortcut` | `"<Super>v"` | Opens the window. Run `~/.local/share/gclip-app/gclip setup-shortcut` after changing it. |
| `history_dir` | `""` | Where the history is kept. Empty means `~/.local/share/gclip`. |
| `max_items` | `500` | How many entries to keep. Pinned ones don't count. |
| `max_item_mb` | `10` | Bigger items are skipped. |
| `save_images` | `true` | Save PNG images too. |
| `ignore_regex` | `[]` | Patterns that should never be saved (see below). |
| `width`, `height` | `460`, `600` | Window size. |
| `preview_lines` | `3` | How many lines of a long entry to show. |
| `theme` | `"system"` | `system`, `dark` or `light`. |
| `close_on_select` | `true` | Hide the window after you pick something. |
| `hide_on_focus_loss` | `false` | Hide when you click away. |
| `autostart` | `true` | Start saving the clipboard after login. |
| `tray_icon` | `true` | Show the icon in the top bar. |

`ignore_regex`, `save_images` and `max_item_mb` apply to the next thing you copy. Other changes apply the next time the window is opened.

### Keeping things out of your history

`ignore_regex` takes regular expressions in single quotes. Anything that matches is never saved:

```toml
ignore_regex = ['^ghp_[A-Za-z0-9]+$', '(?i)password\s*[:=]']
```

## Privacy

Your history stays in `~/.local/share/gclip/`, readable only by you, and gclip doesn't send it anywhere.

It is **not encrypted**, though. Entries that a password manager marks as secret are skipped,
but not every app does that, so use `ignore_regex` for anything you never want written to disk.

## How it works

gclip is two small pieces:

- **The app** is written in Go and talks to GTK 4 and libadwaita through
  [puregotk](https://github.com/jwijenbergh/puregotk), so it builds without cgo.
  It keeps the history and draws the window.
- **A tiny GNOME Shell extension** ([`extension/`](extension/)) watches the clipboard and
  hands new entries to the app over D-Bus. It also adds the top bar icon.
  An ordinary app can't watch the clipboard in the background on GNOME, which is why it exists.

On first run gclip copies itself to `~/.local/share/gclip-app/`, adds the extension, an autostart entry and the <kbd>Super</kbd> + <kbd>V</kbd> shortcut,
all inside your home folder. Double-clicking a newer version later updates it.

## Building from source

You'll need Go 1.24 or newer.

```sh
git clone https://github.com/gclip-gnome/gclip.git
cd gclip
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o gclip .
./gclip install
```

If you change anything in `extension/`, log out and back in after installing so GNOME Shell reloads it.

GTK is loaded at runtime, so there's no `-dev` package to install. `go test ./...` runs the tests.
See [CONTRIBUTING.md](CONTRIBUTING.md) if you'd like to send a patch.

## Releasing

Push a version tag and GitHub Actions builds the zip and attaches it to a new release:

```sh
git tag v1.2.0
git push origin v1.2.0
```

## A note on how it was made

gclip is an early release, and parts of it were written with help from an AI assistant.
If something looks off, [open an issue](https://github.com/gclip-gnome/gclip/issues). It really helps.

## License

[MIT](LICENSE). gclip is not affiliated with the GNOME Project.

<div align="center">
<sub>Made for people who copy things twice.</sub>
</div>
