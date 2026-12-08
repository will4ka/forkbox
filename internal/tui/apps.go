package tui

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// appChoices are the rows of the Apps picker: the processes that own a
// network socket right now first, then the installed desktop applications.
// Every row writes one process entry into the field: a binary path, or a
// directory prefix (trailing slash) for Flatpak apps.
func (m *Model) appChoices() []pickerItem {
	out := make([]pickerItem, 0, 32)
	seen := map[string]bool{}
	add := func(entry, text, note string) {
		if entry == "" || seen[entry] {
			return
		}
		seen[entry] = true
		out = append(out, pickerItem{id: entry, text: text, note: note})
	}
	for _, p := range socketProcesses() {
		add(p, filepath.Base(p), "running, owns a socket")
	}
	for _, a := range desktopApps() {
		note := "desktop app"
		if a.flatpakID != "" {
			note = "flatpak " + a.flatpakID
		}
		add(a.entry, a.name, note)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].text < out[j].text })
	return out
}

// desktopApp is one installed application: the process entry it maps to and
// the display name of the app.
type desktopApp struct {
	entry, name, flatpakID string
}

// desktopDirs lists the directories .desktop files live in, the user's first
// (XDG_DATA_HOME, then XDG_DATA_DIRS with its spec default).
func desktopDirs() []string {
	var out []string
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(h, ".local", "share")
		}
	}
	if home != "" {
		out = append(out, filepath.Join(home, "applications"))
	}
	data := os.Getenv("XDG_DATA_DIRS")
	if data == "" {
		data = "/usr/local/share:/usr/share"
	}
	for _, dir := range filepath.SplitList(data) {
		out = append(out, filepath.Join(dir, "applications"))
	}
	return out
}

// desktopApps parses the installed .desktop files: the Exec line becomes one
// process entry. A flatpak launch maps to the app directory under
// /var/lib/flatpak/app/<id>/, which matches every binary the sandbox runs.
func desktopApps() []desktopApp {
	var out []desktopApp
	seen := map[string]bool{}
	for _, dir := range desktopDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".desktop") {
				continue
			}
			name, execLine := parseDesktop(filepath.Join(dir, e.Name()))
			if execLine == "" {
				continue
			}
			entry, id := execToEntry(execLine)
			if entry == "" || seen[dir+"/"+e.Name()] {
				continue
			}
			seen[dir+"/"+e.Name()] = true
			if name == "" {
				name = filepath.Base(entry)
			}
			out = append(out, desktopApp{entry: entry, name: name, flatpakID: id})
		}
	}
	return out
}

// parseDesktop extracts Name and Exec from a .desktop file.
func parseDesktop(path string) (name, execLine string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "Name=") && name == "":
			name = strings.TrimPrefix(line, "Name=")
		case strings.HasPrefix(line, "Exec="):
			execLine = strings.TrimPrefix(line, "Exec=")
		}
	}
	return name, execLine
}

// execToEntry turns an Exec line into one process entry and, for flatpak
// launches, the application id. Field codes (%f, %u, ...) are dropped.
func execToEntry(line string) (entry, flatpakID string) {
	argv, err := splitCommandLine(stripFieldCodes(line))
	if err != nil || len(argv) == 0 {
		return "", ""
	}
	if base := filepath.Base(argv[0]); base == "flatpak" {
		for _, arg := range argv {
			if arg != "run" && strings.Contains(arg, ".") && !strings.HasPrefix(arg, "--") {
				return "/var/lib/flatpak/app/" + arg + "/", arg
			}
		}
		return "", ""
	}
	bin := argv[0]
	if !strings.Contains(bin, "/") {
		if resolved, err := exec.LookPath(bin); err == nil {
			bin = resolved
		} else {
			return "", ""
		}
	}
	if _, err := os.Stat(bin); err != nil {
		return "", ""
	}
	// The process matcher compares /proc/<pid>/exe, which resolves symlinks:
	// offer the real binary, not the launcher (chromium ships one).
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	return bin, ""
}

// stripFieldCodes removes the % placeholders of an Exec line.
func stripFieldCodes(line string) string {
	var b strings.Builder
	for _, r := range line {
		switch r {
		case '%':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// splitCommandLine splits an Exec line into words honouring quotes. The
// Exec spec quotes are single, double and backslash escapes; shell words are
// close enough for suggestions.
func splitCommandLine(line string) ([]string, error) {
	return FieldsQuoted(line), nil
}

// FieldsQuoted splits on spaces, honouring ' and " quoting.
func FieldsQuoted(line string) []string {
	var out []string
	var cur strings.Builder
	inWord, quote := false, rune(0)
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out
}

// socketProcesses lists the unique executable paths of this user's processes
// that own a TCP or UDP socket right now.
func socketProcesses() []string {
	inodes := socketInodes()
	if len(inodes) == 0 {
		return nil
	}
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	seenPID, seenExe := map[int]bool{}, map[string]bool{}
	var out []string
	for _, e := range procs {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		sockets := map[string]bool{}
		ownsSocket := false
		fds, err := os.ReadDir("/proc/" + e.Name() + "/fd")
		if err != nil {
			continue // not ours to read
		}
		for _, fd := range fds {
			link, err := os.Readlink("/proc/" + e.Name() + "/fd/" + fd.Name())
			if err != nil {
				continue
			}
			if ino, ok := strings.CutPrefix(link, "socket:["); ok {
				sockets[strings.TrimSuffix(ino, "]")] = true
			}
		}
		for ino := range sockets {
			if inodes[ino] {
				ownsSocket = true
				break
			}
		}
		if !ownsSocket || seenPID[pid] {
			continue
		}
		seenPID[pid] = true
		exe, err := os.Readlink("/proc/" + e.Name() + "/exe")
		if err != nil {
			continue
		}
		if !seenExe[exe] {
			seenExe[exe] = true
			out = append(out, exe)
		}
	}
	sort.Strings(out)
	return out
}

// socketInodes collects the inodes of the live TCP and UDP sockets from
// /proc/net, which is world readable.
func socketInodes() map[string]bool {
	out := map[string]bool{}
	for _, table := range []string{"tcp", "tcp6", "udp", "udp6"} {
		f, err := os.Open("/proc/net/" + table)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Scan() // the header line
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 10 {
				continue
			}
			out[fields[9]] = true
		}
		f.Close()
	}
	return out
}
