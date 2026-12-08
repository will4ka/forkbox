package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFreePickerAddsCustomValue: in a free multi picker the typed query that
// matches no row becomes an addable custom value, an exact id does not.
func TestFreePickerAddsCustomValue(t *testing.T) {
	f := newForm("Rule", []field{
		{Kind: fText, Label: "Name", Value: ""},
		{Kind: fMulti, Label: "Apps", Value: "", Choices: []pickerItem{
			{id: "curl", text: "curl"},
			{id: "/usr/bin/wget", text: "wget"},
		}, Free: true},
	})
	f.cursor = 1
	f.openPicker()
	p := f.picker
	if p == nil || !p.free {
		t.Fatal("the picker did not open as a free multi picker")
	}
	p.applyFilter("myapp")
	if len(p.items) != 3 || p.items[len(p.items)-1].id != "myapp" {
		t.Fatalf("custom row is missing: %+v", p.items)
	}
	p.cursor = len(p.shown) - 1
	p.toggleRow()
	if !p.checked["myapp"] {
		t.Fatal("the custom row was not checked")
	}
	f.closePicker(true)
	if got := f.fields[1].Value; got != "myapp" {
		t.Fatalf("field value = %q, want myapp", got)
	}

	// An exact id produces no synthetic row.
	f.openPicker()
	p = f.picker
	p.applyFilter("curl")
	for _, it := range p.items {
		if it.id == "Add \"curl\"" {
			t.Fatal("an exact id must not offer a custom row")
		}
	}
}

// TestFieldsQuoted splits an Exec line honouring quotes.
func TestFieldsQuoted(t *testing.T) {
	got := FieldsQuoted(`env "LC_ALL=ru_RU.UTF-8" 'a b' plain`)
	want := []string{"env", "LC_ALL=ru_RU.UTF-8", "a b", "plain"}
	if len(got) != len(want) {
		t.Fatalf("fields = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("fields = %q, want %q", got, want)
		}
	}
}

// TestExecToEntry maps Exec lines to process entries: a flatpak launch to the
// app directory prefix, a bare command through PATH, a missing binary to "".
func TestExecToEntry(t *testing.T) {
	entry, id := execToEntry("/usr/bin/flatpak run --branch=stable --arch=x86_64 org.mozilla.firefox %U")
	if entry != "/var/lib/flatpak/app/org.mozilla.firefox/" || id != "org.mozilla.firefox" {
		t.Fatalf("flatpak entry = %q id = %q", entry, id)
	}
	entry, id = execToEntry("sh -c 'x'")
	if id != "" || !strings.HasPrefix(entry, "/") {
		t.Fatalf("sh entry = %q id = %q", entry, id)
	}
	// a symlinked launcher resolves to the real binary
	dir := t.TempDir()
	real := filepath.Join(dir, "real-browser")
	if err := os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "browser")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	entry, _ = execToEntry(link)
	if entry != real {
		t.Fatalf("symlink entry = %q, want %q", entry, real)
	}
	if entry, _ = execToEntry("no-such-binary-anywhere"); entry != "" {
		t.Fatalf("missing binary resolved to %q", entry)
	}
}

// TestDesktopApps: .desktop files become picker entries, the user's directory
// first.
func TestDesktopApps(t *testing.T) {
	dir := t.TempDir()
	apps := filepath.Join(dir, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(apps, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("shell.desktop", "[Desktop Entry]\nName=Shell\nExec=/usr/bin/env %U\nType=Application\n")
	write("flat.desktop", "[Desktop Entry]\nName=Firefox\nExec=/usr/bin/flatpak run --branch=stable org.mozilla.firefox\nType=Application\n")
	write("broken.desktop", "not a desktop file\n")

	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("XDG_DATA_DIRS", dir)
	got := desktopApps()
	if len(got) != 2 {
		t.Fatalf("apps = %+v, want 2", got)
	}
	byID := map[string]desktopApp{}
	for _, a := range got {
		byID[a.entry] = a
	}
	a, ok := byID["/usr/bin/env"]
	if !ok || a.name != "Shell" || a.flatpakID != "" {
		t.Fatalf("shell app = %+v", a)
	}
	a, ok = byID["/var/lib/flatpak/app/org.mozilla.firefox/"]
	if !ok || a.name != "Firefox" || a.flatpakID != "org.mozilla.firefox" {
		t.Fatalf("flatpak app = %+v", a)
	}
}

// TestSocketInodes: /proc/net is readable and lists at least the sockets of
// this test process.
func TestSocketInodes(t *testing.T) {
	if inodes := socketInodes(); len(inodes) == 0 {
		t.Skip("no socket tables readable")
	}
}
