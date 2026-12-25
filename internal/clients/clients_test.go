package clients

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seed(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../../defaults/" + name)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), filepath.Base(name))
	os.WriteFile(path, data, 0o644)
	return path
}

func read(path string) string { b, _ := os.ReadFile(path); return string(b) }

func TestQBittorrentPassword(t *testing.T) {
	conf := seed(t, "qbittorrent/qBittorrent.conf")
	if err := SetQBittorrent(conf, "first", "6881"); err != nil {
		t.Fatal(err)
	}
	one := read(conf)
	if !passwordMatches(one, "first") || passwordMatches(one, "other") {
		t.Error("the hash does not verify the password")
	}
	SetQBittorrent(conf, "first", "6881")
	if read(conf) != one {
		t.Error("the same password again changed the file")
	}
	SetQBittorrent(conf, "second", "6881")
	if two := read(conf); !passwordMatches(two, "second") || strings.Count(two, passwordKey) != 1 {
		t.Error("the new password did not replace the old one")
	}
	if info, _ := os.Stat(conf); info.Mode().Perm() != 0o600 {
		t.Error("the file is readable by others")
	}
}

func TestQBittorrentPortOnlyWhenMoved(t *testing.T) {
	conf := seed(t, "qbittorrent/qBittorrent.conf")
	SetQBittorrent(conf, "x", "6882")
	if !strings.Contains(read(conf), "\nSession\\Port=6882\n") {
		t.Error("the port was not changed")
	}
	SetQBittorrent(conf, "x", "6881")
	if !strings.Contains(read(conf), "\nSession\\Port=6882\n") {
		t.Error("a port the user may have chosen was overwritten")
	}
}

func TestSABnzbd(t *testing.T) {
	ini := seed(t, "sabnzbd/sabnzbd.ini")
	account := Usenet{"news.example.com", "563", "alex", `p#a,ss`, "30"}
	if err := SetSABnzbd(ini, "abc123", account); err != nil {
		t.Fatal(err)
	}
	got := read(ini)
	for _, want := range []string{"\napi_key = abc123\n", "\nhost = news.example.com\n", "\nport = 563\n", "\nusername = alex\n", "\npassword = \"p#a,ss\"\n", "\nconnections = 30\n", "\nhost_whitelist = sabnzbd,\n", "\npp = 3\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	// SABnzbd's own address shares its key names with the news server's.
	if !strings.Contains(got, "[misc]\nhost = 0.0.0.0\nport = 8080\n") {
		t.Error("SABnzbd's own address was changed")
	}
	SetSABnzbd(ini, "abc123", account)
	if read(ini) != got {
		t.Error("the same settings again changed the file")
	}
}

func TestWhitelistKeepsTheUsersEntries(t *testing.T) {
	for in, want := range map[string]string{
		"":                    "sabnzbd,",
		" 4f2a, nas.example ": "4f2a, nas.example, sabnzbd",
		" SABnzbd,":           "SABnzbd,",
	} {
		if got := listWith(in, "sabnzbd"); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
}
