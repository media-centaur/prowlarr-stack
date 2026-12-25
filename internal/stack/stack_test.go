package stack

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
)

func env(t *testing.T, pairs ...string) *envfile.File {
	t.Helper()
	f, _ := envfile.Load(filepath.Join(t.TempDir(), ".env"))
	f.Set(answers.DownloadsDir, "/mnt/videos/downloads")
	f.Set(answers.CompletedDir, "/mnt/videos/completed")
	for i := 0; i < len(pairs); i += 2 {
		f.Set(pairs[i], pairs[i+1])
	}
	return f
}

func sampleFacts() facts {
	return facts{
		uid: 1001, gid: 100, zone: "Europe/Paris",
		address: netip.MustParseAddr("192.168.1.10"), subnet: netip.MustParsePrefix("192.168.1.0/24"),
		drive:    func(string) string { return "/mnt/videos" },
		portFree: func(int) bool { return true },
	}
}

func TestDeriveNeedsNoAnswers(t *testing.T) {
	e := env(t, answers.Provider, "mullvad", answers.Languages, "en", "HOST_LAN_IP", "10.0.0.1", oldDriveSwitch, "1")
	if notes := derive(e, sampleFacts()); len(notes) != 0 {
		t.Errorf("notes %v", notes)
	}
	for k, want := range map[string]string{
		userID: "1001", groupID: "100", timeZone: "Europe/Paris", lanSubnet: "192.168.1.0/24",
		profiles: "vpn,subtitles", files: "docker-compose.yml",
		downloadsDrive: "/mnt/videos", searchPort: "9696", answers.UsenetPort: "563",
	} {
		if got := e.Get(k); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
	if e.Has(oldDriveSwitch) || e.Has("HOST_LAN_IP") {
		t.Error("obsolete keys were kept")
	}
}

func TestDeriveKeepsGeneratedSecrets(t *testing.T) {
	e := env(t)
	derive(e, sampleFacts())
	password, key := e.Get(qbtPassword), e.Get(sabKey)
	if len(password) < 16 || len(key) != 32 {
		t.Errorf("lengths %d and %d", len(password), len(key))
	}
	derive(e, sampleFacts())
	if e.Get(qbtPassword) != password || e.Get(sabKey) != key {
		t.Error("a second run made new ones")
	}
}

func TestBusyPortsMoveOnceAndThenStay(t *testing.T) {
	e := env(t)
	f := sampleFacts()
	busy := []int{8080, 8081}
	f.portFree = func(n int) bool { return !slices.Contains(busy, n) }
	notes := derive(e, f)
	if len(notes) != 1 || !strings.Contains(notes[0], "8080") || e.Get(torrentsPort) != "8082" {
		t.Fatalf("notes %v, port %s", notes, e.Get(torrentsPort))
	}
	// Now the stack itself holds them all.
	f.running, f.portFree = true, func(int) bool { return false }
	if notes := derive(e, f); len(notes) != 0 || e.Get(torrentsPort) != "8082" {
		t.Errorf("a running stack was moved: %v", notes)
	}
}

func TestSubnet(t *testing.T) {
	for known, want := range map[string]string{
		"":                           "192.168.1.0/24",
		"10.0.0.0/8":                 "192.168.1.0/24", // moved to another network
		"192.168.0.0/16":             "192.168.0.0/16", // written by hand
		"10.8.0.0/24,192.168.1.0/24": "10.8.0.0/24,192.168.1.0/24",
	} {
		e := env(t, lanSubnet, known)
		setSubnet(e, sampleFacts())
		if got := e.Get(lanSubnet); got != want {
			t.Errorf("%q: got %q", known, got)
		}
	}
}

func TestMissingDrive(t *testing.T) {
	onMain := func(string) string { return "/" }
	attached := func(string) string { return "/mnt/videos" }
	for name, c := range map[string]struct {
		pairs   []string
		drive   func(string) string
		missing bool
	}{
		"first time":                     {nil, onMain, false},
		"attached":                       {[]string{downloadsDrive, "/mnt/videos", completedDrive, "/mnt/videos"}, attached, false},
		"not attached":                   {[]string{downloadsDrive, "/mnt/videos", completedDrive, "/mnt/videos"}, onMain, true},
		"was always on the main drive":   {[]string{downloadsDrive, "/", completedDrive, "/"}, onMain, false},
		"record is about another folder": {[]string{downloadsDrive, "/mnt/old", completedDrive, "/mnt/old"}, onMain, false},
		"older release, not attached":    {[]string{oldDriveSwitch, "0"}, onMain, true},
		"older release, main drive":      {[]string{oldDriveSwitch, "1"}, onMain, false},
	} {
		folder, _ := missingDrive(env(t, c.pairs...), c.drive)
		if (folder != "") != c.missing {
			t.Errorf("%s: got %q", name, folder)
		}
	}
}

// install is a copy of what a release contains, without the program.
func install(t *testing.T) *Stack {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"defaults", "migrations", "docker-compose.yml", "docker-compose.qbt-vpn.yml"} {
		if out, err := exec.Command("cp", "-r", "../../"+f, dir).CombinedOutput(); err != nil {
			t.Fatalf("%s", out)
		}
	}
	os.WriteFile(filepath.Join(dir, ".version"), []byte("v9.9.9\n"), 0o644)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	return &Stack{Dir: dir, Log: io.Discard}
}

func TestSeedKeepsWhatIsThere(t *testing.T) {
	s := install(t)
	if err := s.seed(); err != nil {
		t.Fatal(err)
	}
	if done, _ := os.ReadFile(s.path("config/.migrations")); !strings.HasPrefix(string(done), "0001-") || !strings.Contains(string(done), "\n0004-") {
		t.Errorf("migrations: %q", done)
	}
	ini := s.path("config/sabnzbd/sabnzbd.ini")
	os.WriteFile(ini, []byte("mine"), 0o600)
	os.Remove(s.path("config/.migrations"))
	s.seed()
	if data, _ := os.ReadFile(ini); string(data) != "mine" {
		t.Error("a settings file was overwritten")
	}
	// An older installation still has to run its migrations.
	if _, err := os.Stat(s.path("config/.migrations")); err == nil {
		t.Error("migrations were marked as done on an existing installation")
	}
}

func TestSearchKeyIsMadeOnce(t *testing.T) {
	s := install(t)
	s.seed()
	one, err := s.SearchKey()
	if err != nil || len(one) != 32 {
		t.Fatalf("%d characters, %v", len(one), err)
	}
	if two, _ := s.SearchKey(); two != one {
		t.Error("the key changed")
	}
}

func TestWiring(t *testing.T) {
	s := install(t)
	e := env(t, qbtPassword, `a"b\c d`, sabKey, "sab", torrentsPort, "8082")
	if err := s.writeWiring(e, "key"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stateDir(), "wiring.json")
	data, _ := os.ReadFile(path)
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"format": 1.0, "stack_version": "v9.9.9", "completed_dir": "/mnt/videos/completed",
		"prowlarr": map[string]any{"url": "http://127.0.0.1:9696", "api_key": "key"},
		"torrent":  map[string]any{"type": "qbittorrent", "url": "http://127.0.0.1:8082", "username": "admin", "password": `a"b\c d`},
		"usenet":   map[string]any{"type": "sabnzbd", "url": "http://127.0.0.1:8085", "api_key": "sab"},
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("got  %s\nwant %s", a, b)
	}
	file, _ := os.Stat(path)
	folder, _ := os.Stat(stateDir())
	if file.Mode().Perm() != 0o600 || folder.Mode().Perm() != 0o700 {
		t.Error("others can read the wiring")
	}
}

// ./uninstall is still a shell script, and reads the manifest.
func TestTheShellReadsTheManifest(t *testing.T) {
	common, _ := filepath.Abs("../../scripts/lib/common")
	s := install(t)
	if err := s.writeManifest(env(t)); err != nil {
		t.Fatal(err)
	}
	ask := func(function string) string {
		out, err := exec.Command("bash", "-c", `source "$1"; "$2" "$3"`, "-", common, function, s.path("MANIFEST")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	if got := ask("parse_manifest_version"); got != "v9.9.9" {
		t.Errorf("version %q", got)
	}
	if got := strings.Fields(ask("parse_manifest_images")); len(got) != 6 || !strings.HasPrefix(got[0], "qmcgaw/gluetun:") {
		t.Errorf("images %v", got)
	}
	if got := ask("parse_manifest_systemd_unit"); got != filepath.Join(unitDir(), unitName) {
		t.Errorf("unit %q", got)
	}
}

func TestLocations(t *testing.T) {
	table := "| Region | Country | City | VPN |\n| --- | --- | --- | --- |\n| Europe | Albania | Tirana | openvpn |\n| Europe | Austria | Vienna | wireguard |\n| Europe | Austria | Graz | wireguard |\n"
	if got := parseLocations(table, "Country"); !slices.Equal(got, []string{"Austria"}) {
		t.Errorf("got %v", got)
	}
	if got := parseLocations(table, "Region"); !slices.Equal(got, []string{"Europe"}) {
		t.Errorf("got %v", got)
	}
	if got := parseLocations("error", "Country"); got != nil {
		t.Errorf("got %v", got)
	}
}

// direnv users have an earlier .env in their shell.
func TestTheShellCannotOverruleTheAnswers(t *testing.T) {
	s := install(t)
	os.WriteFile(s.path(".env"), []byte("SERVER_COUNTRIES=Sweden\n"), 0o600)
	t.Setenv("SERVER_COUNTRIES", "Norway")
	t.Setenv("COMPOSE_PROFILES", "vpn")
	t.Setenv("UNRELATED", "1")
	got := s.environment()
	if slices.Contains(got, "SERVER_COUNTRIES=Norway") || slices.Contains(got, "COMPOSE_PROFILES=vpn") || !slices.Contains(got, "UNRELATED=1") {
		t.Error("the shell's values were kept")
	}
}

// clientsHolding answers like a qBittorrent and a SABnzbd with this much work.
func clientsHolding(t *testing.T, list, queue string) *envfile.File {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/torrents/info":
			io.WriteString(w, list)
		case "/api":
			io.WriteString(w, queue)
		}
	}))
	t.Cleanup(server.Close)
	u, _ := url.Parse(server.URL)
	return env(t, torrentsPort, u.Port(), usenetPort, u.Port())
}

func TestFoldersStayWhileAClientHoldsWork(t *testing.T) {
	s := &Stack{Log: io.Discard}
	busy := clientsHolding(t, `[{},{}]`, `{"queue":{"noofslots_total":1}}`)
	moved := busy.Clone()
	moved.Set(answers.CompletedDir, "/mnt/other/completed")
	err := s.guardFolders(busy, moved)
	if err == nil || !strings.Contains(err.Error(), "qBittorrent has 2 torrents and SABnzbd has 1 download.") {
		t.Errorf("got %v", err)
	}
	if err := s.guardFolders(busy, busy); err != nil {
		t.Errorf("unchanged folders: %v", err)
	}
	idle := clientsHolding(t, `[]`, `{"queue":{"noofslots_total":0}}`)
	moved = idle.Clone()
	moved.Set(answers.CompletedDir, "/mnt/other/completed")
	if err := s.guardFolders(idle, moved); err != nil {
		t.Errorf("idle clients: %v", err)
	}
	stopped := env(t, torrentsPort, "1", usenetPort, "1")
	moved = stopped.Clone()
	moved.Set(answers.CompletedDir, "/mnt/other/completed")
	if err := s.guardFolders(stopped, moved); err != nil {
		t.Errorf("stopped clients: %v", err)
	}
}

func TestTunnelLogPatternDropsKeys(t *testing.T) {
	for line, want := range map[string]bool{
		"2026-01-01T00:00:00Z ERROR VPN settings: country not valid": true,
		"2026-01-01T00:00:00Z INFO Private key: 0KF...VS=":           false,
	} {
		if got := tunnelProblem.MatchString(line); got != want {
			t.Errorf("%q: got %v", line, got)
		}
	}
}
