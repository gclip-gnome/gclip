package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func texts(s *Store, q string) string {
	var out []string
	for _, it := range s.Search(q, 100) {
		out = append(out, it.Text)
	}
	return strings.Join(out, ",")
}

func add(t *testing.T, s *Store, c Config, v string) {
	if _, err := s.Add("text/plain", []byte(v), c); err != nil {
		t.Fatal(err)
	}
}

func TestStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "h")
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := defaults()
	for _, v := range []string{"a", "b", "a"} {
		add(t, s, c, v)
	}
	s, _ = openStore(dir)
	if got := texts(s, ""); got != "a,b" {
		t.Fatal("dedupe/persist", got)
	}
	s.TogglePin(s.Search("b", 1)[0].ID)
	c.MaxItems = 2
	for _, v := range []string{"1", "2", "ŻÓŁĆ"} {
		add(t, s, c, v)
	}
	if got := texts(s, ""); got != "b,ŻÓŁĆ,2" {
		t.Fatal("limit/pin", got)
	}
	if got := texts(s, "żół"); got != "ŻÓŁĆ" {
		t.Fatal("search", got)
	}
	s.Clear()
	if got := texts(s, ""); got != "b" {
		t.Fatal("clear", got)
	}
	if _, err := s.Add("image/png", []byte("png"), c); err != nil {
		t.Fatal(err)
	}
	img := s.Search("", 10)[1].ID
	for _, p := range []string{s.index(), s.image(img)} {
		if i, err := os.Stat(p); err != nil || i.Mode().Perm() != 0o600 {
			t.Fatal("permissions", p, err)
		}
	}
	s.Delete(img)
	if _, err := os.Stat(s.image(img)); !os.IsNotExist(err) {
		t.Fatal("image not removed")
	}
	os.WriteFile(s.index(), []byte("junk"), 0o600)
	if s, err = openStore(dir); err != nil || texts(s, "") != "" {
		t.Fatal("broken index", err)
	}
	link := dir + "-link"
	os.Symlink(dir, link)
	if _, err := openStore(link); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	c, w := loadConfig(p)
	if len(w) != 0 || c.MaxItems != 500 {
		t.Fatal(w)
	}
	os.WriteFile(p, []byte("max_items = \"x\"\nwidth = 500\nfoo = 1\nignore_regex = [\"(\", \"^s\"]\n"), 0o644)
	c, w = loadConfig(p)
	if c.MaxItems != 500 || c.Width != 500 || len(w) != 3 || len(c.ignore) != 1 {
		t.Fatal(c, w)
	}
	os.WriteFile(p, []byte("= broken"), 0o644)
	if _, w = loadConfig(p); len(w) != 1 {
		t.Fatal(w)
	}
}

func TestSetOption(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(p, []byte("# note\ntheme = \"system\"   # keep\nclose_on_focus_loss = true\n"), 0o600)
	if err := setOption(p, "theme", `"dark"`); err != nil {
		t.Fatal(err)
	}
	if err := setOption(p, "autostart", "false"); err != nil {
		t.Fatal(err)
	}
	c, w := loadConfig(p)
	data, _ := os.ReadFile(p)
	if c.Theme != "dark" || c.Autostart || c.HideOnFocusLoss || len(w) != 0 ||
		!strings.Contains(string(data), `theme = "dark"   # keep`) {
		t.Fatal(c, w, string(data))
	}
	os.WriteFile(p, []byte("= broken"), 0o600)
	if setOption(p, "theme", `"dark"`) == nil {
		t.Fatal("broken config overwritten")
	}
}

func TestBadConfigKeepsHistory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	for _, content := range []string{"= broken", `max_items = "5000"`, "max_items = 0"} {
		os.WriteFile(p, []byte(content), 0o600)
		if c, _ := loadConfig(p); !c.keepAll {
			t.Fatal("would trim with", content)
		}
	}
	s, err := openStore(filepath.Join(t.TempDir(), "h"))
	if err != nil {
		t.Fatal(err)
	}
	c := defaults()
	c.MaxItems, c.keepAll = 1, true
	add(t, s, c, "a")
	add(t, s, c, "b")
	if got := texts(s, ""); got != "b,a" {
		t.Fatal(got)
	}
}

func TestCaptureConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	os.WriteFile(p, []byte("ignore_regex = ['^old']"), 0o600)
	current, _ := loadConfig(p)
	os.WriteFile(p, []byte("ignore_regex = ['^new']"), 0o600)
	c := captureConfig(current, p)
	if len(c.ignore) != 1 || c.ignore[0].String() != "^new" || c.keepAll {
		t.Fatal("fresh patterns", c.ignore)
	}
	os.WriteFile(p, []byte("= broken"), 0o600)
	c = captureConfig(current, p)
	if len(c.ignore) != 1 || c.ignore[0].String() != "^old" || !c.keepAll {
		t.Fatal("broken file", c.ignore)
	}
	os.WriteFile(p, []byte("max_items = 5000"), 0o600)
	if !captureConfig(current, p).keepAll {
		t.Fatal("trimmed after the limit changed on disk")
	}
}

func TestList(t *testing.T) {
	if got := formatList(parseList("['a', 'b@c']\n")); got != "['a', 'b@c']" {
		t.Fatal(got)
	}
	if got := formatList(parseList("@as []")); got != "@as []" {
		t.Fatal(got)
	}
}
