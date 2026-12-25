package stack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
)

// The settings files a new installation starts from.
var seeds = [][2]string{
	{"defaults/prowlarr/config.xml", "config/prowlarr/config.xml"},
	{"defaults/prowlarr/prowlarr.db", "config/prowlarr/prowlarr.db"},
	{"defaults/qbittorrent/qBittorrent.conf", "config/qbittorrent/qBittorrent/qBittorrent.conf"},
	{"defaults/qbittorrent/categories.json", "config/qbittorrent/qBittorrent/categories.json"},
	{"defaults/sabnzbd/sabnzbd.ini", "config/sabnzbd/sabnzbd.ini"},
}

// seed copies the settings files that are not there yet.
func (s *Stack) seed() error {
	if _, err := os.Stat(s.path("config")); errors.Is(err, fs.ErrNotExist) {
		// The seeds are up to date, so no migration applies to them.
		var ids []string
		found, _ := filepath.Glob(s.path("migrations", "[0-9]*"))
		slices.Sort(found)
		for _, m := range found {
			ids = append(ids, filepath.Base(m)+"\n")
		}
		if err := write(s.path("config/.migrations"), strings.Join(ids, ""), 0o644); err != nil {
			return err
		}
	}
	for _, f := range seeds {
		if _, err := os.Stat(s.path(f[1])); err == nil {
			continue
		}
		data, err := os.ReadFile(s.path(f[0]))
		if err != nil {
			return err
		}
		if err := write(s.path(f[1]), string(data), 0o600); err != nil {
			return err
		}
	}
	// This script belongs to the stack, not to the user: always the latest.
	script, err := os.ReadFile(s.path("defaults/sabnzbd/scripts/move-finished.sh"))
	if err != nil {
		return err
	}
	if err := write(s.path("config/sabnzbd/scripts/move-finished.sh"), string(script), 0o755); err != nil {
		return err
	}
	return os.MkdirAll(s.path("config/subliminal"), 0o755)
}

func write(path, text string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var apiKeyPattern = regexp.MustCompile(`<ApiKey>([^<]*)</ApiKey>`)

// SearchKey returns Prowlarr's API key. Prowlarr makes one up when it first
// starts; giving it one before that means there is nothing to wait for.
func (s *Stack) SearchKey() (string, error) {
	path := s.path("config/prowlarr/config.xml")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	m := apiKeyPattern.FindStringSubmatch(string(data))
	if m == nil {
		return "", errors.New("config/prowlarr/config.xml has no ApiKey")
	}
	if m[1] != "" {
		return m[1], nil
	}
	key := random(16)
	return key, write(path, strings.Replace(string(data), m[0], "<ApiKey>"+key+"</ApiKey>", 1), 0o600)
}

// stateDir is where other programs look for this stack.
func stateDir() string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		base = filepath.Join(os.Getenv("HOME"), ".local/state")
	}
	return filepath.Join(base, "prowlarr-stack")
}

// LogPath is where the details of a run are kept.
func LogPath() string { return filepath.Join(stateDir(), "setup.log") }

// writeWiring states the connections, with their credentials, for Media
// Centaur to read. Only this user may read the file.
func (s *Stack) writeWiring(env *envfile.File, key string) error {
	type client struct {
		Type     string `json:"type,omitempty"`
		URL      string `json:"url"`
		Username string `json:"username,omitempty"`
		Password string `json:"password,omitempty"`
		APIKey   string `json:"api_key,omitempty"`
	}
	url := func(port string) string { return fmt.Sprintf("http://127.0.0.1:%d", portOf(env, port)) }
	data, err := json.MarshalIndent(struct {
		Format    int    `json:"format"`
		Version   string `json:"stack_version"`
		Prowlarr  client `json:"prowlarr"`
		Torrent   client `json:"torrent"`
		Usenet    client `json:"usenet"`
		Completed string `json:"completed_dir"`
	}{
		1, s.Version(),
		client{URL: url(searchPort), APIKey: key},
		client{Type: "qbittorrent", URL: url(torrentsPort), Username: "admin", Password: env.Get(qbtPassword)},
		client{Type: "sabnzbd", URL: url(usenetPort), APIKey: env.Get(sabKey)},
		env.Get(answers.CompletedDir),
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(stateDir(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(stateDir(), 0o700); err != nil {
		return err
	}
	return write(filepath.Join(stateDir(), "wiring.json"), string(data)+"\n", 0o600)
}

func unitDir() string { return filepath.Join(os.Getenv("HOME"), ".config/systemd/user") }

func (s *Stack) writeUnits(env *envfile.File) error {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return err
	}
	fill := func(name string) (string, error) {
		data, err := os.ReadFile(s.path("defaults", name))
		return strings.NewReplacer("INSTALL_DIR", s.Dir, "DOCKER", docker).Replace(string(data)), err
	}
	_, missing := os.Stat(filepath.Join(unitDir(), unitName))
	unit, err := fill(unitName)
	if err != nil {
		return err
	}
	if drives := attachedDrives(env); len(drives) > 0 {
		unit = strings.Replace(unit, "[Unit]\n", "[Unit]\nRequiresMountsFor="+strings.Join(drives, " ")+"\n", 1)
	}
	if err := write(filepath.Join(unitDir(), unitName), unit, 0o644); err != nil {
		return err
	}
	watch := filepath.Join(unitDir(), watchName)
	watching := env.Get(answers.DownloadsVPN) == "1"
	if watching {
		text, err := fill(watchName)
		if err != nil {
			return err
		}
		if err := write(watch, text, 0o644); err != nil {
			return err
		}
	} else if _, err := os.Stat(watch); err == nil {
		s.userctl("disable", "--now", watchName)
		os.Remove(watch)
	}
	if out, err := s.userctl("daemon-reload"); err != nil {
		return fmt.Errorf("systemd: %s", out)
	}
	if out, err := s.userctl("enable", unitName); err != nil {
		return fmt.Errorf("systemd: %s", out)
	}
	if watching {
		s.userctl("enable", watchName)
	}
	if missing != nil {
		s.startWithoutLogin(env)
	}
	return nil
}

// attachedDrives are the folders' drives other than the computer's own.
func attachedDrives(env *envfile.File) []string {
	var out []string
	for _, k := range []string{downloadsDrive, completedDrive} {
		if d := env.Get(k); d != "" && d != "/" && !slices.Contains(out, d) {
			out = append(out, strings.ReplaceAll(d, " ", `\x20`))
		}
	}
	return out
}

// startWithoutLogin lets a new installation start with the computer rather
// than when its user logs in. A drive that the desktop attaches is only there
// after a login, so then that is the right moment.
func (s *Stack) startWithoutLogin(env *envfile.File) {
	for _, d := range attachedDrives(env) {
		if strings.HasPrefix(d, "/run/media/") || strings.HasPrefix(d, "/media/") {
			return
		}
	}
	s.command(30*time.Second, nil, "loginctl", "--no-ask-password", "enable-linger")
}

// writeManifest lists what this installation owns. ./uninstall reads it.
func (s *Stack) writeManifest(env *envfile.File) error {
	name := "?"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("prowlarr-stack %s", s.Version())
	line("installed:    %s", time.Now().Format("2006-01-02 15:04:05 -0700"))
	line("install dir:  %s", s.Dir)
	line("user:         %s", name)
	line("")
	line("# Files owned by this install (paths relative to install dir unless absolute)")
	for _, f := range []string{".env", ".version", "MANIFEST"} {
		line("file:   %s", f)
	}
	line("dir:    config/")
	for _, f := range seeds {
		line("file:   %s", f[1])
	}
	line("")
	line("# System artifacts")
	line("systemd-unit:  %s", filepath.Join(unitDir(), unitName))
	if env.Get(answers.DownloadsVPN) == "1" {
		line("tunnel-watch-unit:  %s", filepath.Join(unitDir(), watchName))
	}
	line("wiring:  %s", filepath.Join(stateDir(), "wiring.json"))
	line("log:  %s", LogPath())
	line("")
	line("# Docker")
	for _, image := range s.fromCompose(imageNames) {
		line("image:  %s", image)
	}
	for _, c := range s.fromCompose(containerNames) {
		line("container:  %s", c)
	}
	line("network:  %s_default", filepath.Base(s.Dir))
	line("")
	line("# Your files. Uninstalling leaves them, unless you ask otherwise.")
	line("external:  %s/", env.Get(answers.DownloadsDir))
	line("external:  %s/", env.Get(answers.CompletedDir))
	return write(s.path("MANIFEST"), b.String(), 0o644)
}
