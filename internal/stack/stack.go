// Package stack makes this computer match the answers, and proves that the
// result works. Nothing here asks a question.
package stack

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/media-centaur/prowlarr-stack/internal/envfile"
)

// The services in docker-compose.yml.
const (
	tunnel      = "gluetun"
	search      = "prowlarr"
	solver      = "byparr"
	torrents    = "qbittorrent"
	usenet      = "sabnzbd"
	subtitles   = "subliminal"
	composeFile = "docker-compose.yml"
	unitName    = "prowlarr-stack.service"
	watchName   = "prowlarr-stack-tunnel-watch.service"
)

// Stack is one installation.
type Stack struct {
	Dir string
	// Log receives everything the commands print. It never receives a secret:
	// none is passed on a command line, and gluetun's own log is filtered.
	Log io.Writer
	// Report says that a step has started, for the screen.
	Report func(string)
}

// Env loads the installation's .env.
func (s *Stack) Env() (*envfile.File, error) { return envfile.Load(s.path(".env")) }

// Version is the installed release, or "dev" in a source checkout.
func (s *Stack) Version() string {
	data, err := os.ReadFile(s.path(".version"))
	if err != nil {
		return "dev"
	}
	return strings.TrimSpace(string(data))
}

func (s *Stack) path(parts ...string) string {
	return filepath.Join(append([]string{s.Dir}, parts...)...)
}

func (s *Stack) report(text string) {
	fmt.Fprintf(s.Log, "== %s %s\n", time.Now().Format(time.TimeOnly), text)
	if s.Report != nil {
		s.Report(text)
	}
}

// environment is this process's own, without anything .env sets: Compose
// prefers the shell's value, and a shell that loaded an older .env (direnv
// does) would overrule the answers just given.
func (s *Stack) environment(extra ...string) []string {
	env, err := s.Env()
	if err != nil {
		return append(os.Environ(), extra...)
	}
	drop := map[string]bool{}
	for _, k := range append(env.Keys(), "COMPOSE_FILE", "COMPOSE_PROFILES", "COMPOSE_PROJECT_NAME") {
		drop[k] = true
	}
	var out []string
	for _, pair := range os.Environ() {
		if k, _, _ := strings.Cut(pair, "="); !drop[k] {
			out = append(out, pair)
		}
	}
	return append(out, extra...)
}

func (s *Stack) command(limit time.Duration, extra []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = s.Dir
	cmd.Env = s.environment(extra...)
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.MultiWriter(&out, s.Log)
	err := cmd.Run()
	if err != nil {
		fmt.Fprintf(s.Log, "%s %s: %v\n", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out.String()), err
}

const noLimit = 24 * time.Hour

func (s *Stack) compose(args ...string) (string, error) {
	return s.command(noLimit, nil, "docker", append([]string{"compose"}, args...)...)
}

// everything runs compose over every service, including those of a feature
// that has since been turned off.
func (s *Stack) everything(args ...string) (string, error) {
	return s.command(noLimit, []string{"COMPOSE_PROFILES=*"}, "docker", append([]string{"compose"}, args...)...)
}

// inside runs a command in a service's container.
func (s *Stack) inside(limit time.Duration, service string, args ...string) (string, error) {
	return s.command(limit, nil, "docker", append([]string{"compose", "exec", "-T", service}, args...)...)
}

// fetch reads a web page from inside a service's container.
func (s *Stack) fetch(service, url string) (string, error) {
	return s.inside(25*time.Second, service, "wget", "-qO-", "--timeout=20", url)
}

// Running reports whether any of the stack's containers is running.
func (s *Stack) Running() bool {
	out, err := s.everything("ps", "-q")
	return err == nil && out != ""
}

// stop stops the service, and then any container it did not account for.
func (s *Stack) stop() error {
	s.userctl("stop", watchName)
	s.userctl("stop", unitName)
	if s.Running() {
		_, err := s.everything("down")
		return err
	}
	return nil
}

func (s *Stack) userctl(args ...string) (string, error) {
	return s.command(10*time.Minute, nil, "systemctl", append([]string{"--user"}, args...)...)
}

// tunnelHealth is gluetun's health: healthy, unhealthy, starting or missing.
func (s *Stack) tunnelHealth() string {
	id, err := s.compose("ps", "-aq", tunnel)
	if err != nil || id == "" {
		return "missing"
	}
	health, err := s.command(20*time.Second, nil, "docker", "inspect", "--format", "{{.State.Health.Status}}", id)
	if err != nil {
		return "missing"
	}
	return health
}

var tunnelProblem = regexp.MustCompile(` (ERROR|WARN) (.*)`)

// tunnelLog is what gluetun complained about. Its other lines include the
// settings, with parts of the keys.
func (s *Stack) tunnelLog() string {
	id, _ := s.compose("ps", "-aq", tunnel)
	if id == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "docker", "logs", "--tail", "60", id).CombinedOutput()
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if m := tunnelProblem.FindStringSubmatch(line); m != nil && !strings.Contains(strings.ToLower(m[2]), "key") {
			lines = append(lines, m[1]+" "+m[2])
		}
	}
	return strings.Join(lines, "\n")
}

// poll tries until done says so or the time is up.
func poll(limit, pause time.Duration, done func() bool) bool {
	deadline := time.Now().Add(limit)
	for {
		if done() {
			return true
		}
		if time.Now().Add(pause).After(deadline) {
			return false
		}
		time.Sleep(pause)
	}
}

var containerNames = regexp.MustCompile(`(?m)^\s*container_name:\s*(\S+)`)
var imageNames = regexp.MustCompile(`(?m)^\s*image:\s*(\S+)`)

func (s *Stack) fromCompose(pattern *regexp.Regexp) []string {
	data, _ := os.ReadFile(s.path(composeFile))
	var out []string
	for _, m := range pattern.FindAllStringSubmatch(string(data), -1) {
		out = append(out, m[1])
	}
	return out
}

// OtherInstallation returns the folder of another project whose containers
// have the names this one needs, or "" when there is none.
func (s *Stack) OtherInstallation() (container, folder string) {
	for _, name := range s.fromCompose(containerNames) {
		out, err := s.command(20*time.Second, nil, "docker", "ps", "-a",
			"--filter", "name=^/"+name+"$", "--format", `{{.Names}}|{{.Label "com.docker.compose.project.working_dir"}}`)
		if err != nil || out == "" {
			continue
		}
		if _, dir, _ := strings.Cut(out, "|"); dir != s.Dir {
			return name, dir
		}
	}
	return "", ""
}

// Locations lists where a VPN provider has WireGuard servers, in the words
// gluetun uses for them.
func (s *Stack) Locations(provider string, byRegion bool) []string {
	image := ""
	for _, name := range s.fromCompose(imageNames) {
		if strings.Contains(name, tunnel) {
			image = name
		}
	}
	if image == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "run", "--rm", image, "format-servers", "-"+provider).Output()
	if err != nil {
		return nil
	}
	column := "Country"
	if byRegion {
		column = "Region"
	}
	return parseLocations(string(out), column)
}

func parseLocations(table, column string) []string {
	place, kind := -1, -1
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(table, "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if place < 0 {
			for i, c := range cells {
				switch c {
				case column:
					place = i
				case "VPN":
					kind = i
				}
			}
			if place < 0 {
				return nil
			}
			continue
		}
		if len(cells) <= place || len(cells) <= kind || cells[place] == "" || strings.HasPrefix(cells[place], "--") {
			continue
		}
		if (kind < 0 || cells[kind] == "wireguard") && !seen[cells[place]] {
			seen[cells[place]] = true
			out = append(out, cells[place])
		}
	}
	return out
}
