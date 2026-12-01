package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

type Item struct {
	ID     string `json:"id"` // content hash
	Mime   string `json:"mime"`
	Text   string `json:"text,omitempty"` // images are kept as <id>.png
	Pinned bool   `json:"pinned,omitempty"`
}

// Store keeps the history newest first. Only one process (the app) writes it.
type Store struct {
	Dir   string
	items []Item
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Refuse symlinks and directories owned by someone else (matters in /tmp).
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || !ok || int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%s is not a directory owned by you", dir)
	}
	s := &Store{Dir: dir}
	data, err := os.ReadFile(s.index())
	if errors.Is(err, fs.ErrNotExist) {
		return s, s.save()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.items); err != nil {
		// Keep the damaged file for recovery and start fresh.
		if err := os.Rename(s.index(), s.index()+".broken"); err != nil {
			return nil, err
		}
		s.items = nil
	}
	return s, nil
}

func (s *Store) index() string          { return filepath.Join(s.Dir, "history.json") }
func (s *Store) image(id string) string { return filepath.Join(s.Dir, id+".png") }

// writePrivate replaces a file atomically; the result is readable by the owner only.
func writePrivate(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s *Store) save() error {
	data, err := json.Marshal(s.items)
	if err != nil {
		return err
	}
	return writePrivate(s.index(), data)
}

func (s *Store) find(id string) int {
	for i, it := range s.items {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) toFront(i int) {
	it := s.items[i]
	copy(s.items[1:i+1], s.items[:i])
	s.items[0] = it
}

// Add stores an entry; duplicates move to the top. Returns false if skipped.
func (s *Store) Add(mime string, data []byte, cfg Config) (bool, error) {
	if len(data) == 0 || len(data) > cfg.MaxItemMB*1024*1024 {
		return false, nil
	}
	it := Item{Mime: mime}
	switch {
	case strings.HasPrefix(mime, "text/"):
		it.Mime = "text/plain"
		it.Text = strings.ToValidUTF8(string(data), "�")
		if strings.TrimSpace(it.Text) == "" {
			return false, nil
		}
		for _, re := range cfg.ignore {
			if re.MatchString(it.Text) {
				return false, nil
			}
		}
		data = []byte(it.Text)
	case mime == "image/png" && cfg.SaveImages:
	default:
		return false, nil
	}
	sum := sha256.Sum256(append([]byte(it.Mime+"\x00"), data...))
	it.ID = hex.EncodeToString(sum[:])
	if i := s.find(it.ID); i >= 0 {
		s.toFront(i)
	} else {
		if it.Mime == "image/png" {
			if err := writePrivate(s.image(it.ID), data); err != nil {
				return false, err
			}
		}
		s.items = append([]Item{it}, s.items...)
	}
	if !cfg.keepAll {
		s.trim(cfg.MaxItems)
	}
	return true, s.save()
}

func (s *Store) drop(keep func(i int, it Item) bool) {
	kept := make([]Item, 0, len(s.items))
	for i, it := range s.items {
		if keep(i, it) {
			kept = append(kept, it)
		} else if it.Mime == "image/png" {
			os.Remove(s.image(it.ID))
		}
	}
	s.items = kept
}

func (s *Store) trim(max int) {
	n := 0
	s.drop(func(_ int, it Item) bool {
		if it.Pinned {
			return true
		}
		n++
		return n <= max
	})
}

func (s *Store) Trim(max int) error { s.trim(max); return s.save() }

// Search returns up to limit entries, pinned first.
func (s *Store) Search(query string, limit int) []Item {
	q := strings.ToLower(query)
	var out []Item
	for _, it := range s.items {
		if q == "" || strings.Contains(strings.ToLower(it.Text), q) {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pinned && !out[j].Pinned })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Store) Get(id string) (Item, []byte, error) {
	i := s.find(id)
	if i < 0 {
		return Item{}, nil, fs.ErrNotExist
	}
	it := s.items[i]
	if it.Mime == "image/png" {
		data, err := os.ReadFile(s.image(id))
		return it, data, err
	}
	return it, []byte(it.Text), nil
}

func (s *Store) TogglePin(id string) error {
	if i := s.find(id); i >= 0 {
		s.items[i].Pinned = !s.items[i].Pinned
	}
	return s.save()
}

func (s *Store) Delete(id string) error {
	s.drop(func(_ int, it Item) bool { return it.ID != id })
	return s.save()
}

// Clear removes everything except pinned entries.
func (s *Store) Clear() error {
	s.drop(func(_ int, it Item) bool { return it.Pinned })
	return s.save()
}
