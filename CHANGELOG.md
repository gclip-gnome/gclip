# Changelog

## 1.2.0

- Fixed: closing Settings could lower a large history limit and delete entries
- Fixed: a mistake in the config file could trim the history to the default limit
- Changes to `ignore_regex`, `save_images` and `max_item_mb` apply to the next copy
- Fixed the CI workflow; tagged versions now build a release zip
- New mobile-first website with a live demo

## 1.1.0

- New app icon, used in the app list and installed with gclip
- Uninstall removes the icon too

## 1.0.0

First public release.

- Saves text and PNG images from the clipboard
- Search, pinning, and a configurable history size
- GNOME Shell extension with a top bar icon
- Settings window and a commented `config.toml`
