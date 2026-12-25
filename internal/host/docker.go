package host

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// DockerState is what stands between this user and a working Docker.
type DockerState int

const (
	DockerReady DockerState = iota
	DockerMissing
	DockerNoCompose
	DockerStopped
	DockerNotPermitted
	// DockerNeedsRestart: this terminal may use Docker, but the services that
	// start the stack may not yet, because permission is read at login.
	DockerNeedsRestart
	DockerIsPodman
	DockerRootless
	// NoUserServices: systemd does not run services for this user here.
	NoUserServices
)

// Runner runs a command and returns what it printed, stdout and stderr.
type Runner func(name string, args ...string) (string, error)

// Run is the real Runner.
func Run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// CheckDocker finds the first thing that is wrong.
func CheckDocker(run Runner, lookPath func(string) (string, error)) DockerState {
	docker, err := lookPath("docker")
	if err != nil {
		return DockerMissing
	}
	if out, _ := run(docker, "--version"); strings.Contains(strings.ToLower(out), "podman") {
		return DockerIsPodman
	}
	const info = "{{.ServerVersion}} {{.SecurityOptions}}"
	out, err := run(docker, "info", "--format", info)
	if err != nil {
		if strings.Contains(out, "permission denied") {
			return DockerNotPermitted
		}
		return DockerStopped
	}
	if strings.Contains(out, "rootless") {
		return DockerRootless
	}
	if _, err := run(docker, "compose", "version"); err != nil {
		return DockerNoCompose
	}
	// The stack is started by a systemd user service, so ask as one.
	if _, err := lookPath("systemd-run"); err != nil {
		return NoUserServices
	}
	out, err = run("systemd-run", "--user", "--quiet", "--collect", "--wait", "--pipe", docker, "info", "--format", info)
	if err != nil {
		if strings.Contains(out, "permission denied") {
			return DockerNeedsRestart
		}
		return NoUserServices
	}
	return DockerReady
}

// Remedy returns the usual commands for this system, or none when the system
// is not recognised.
func Remedy(state DockerState, system, user string) []string {
	start := "sudo systemctl enable --now docker"
	permit := "sudo usermod -aG docker " + user
	switch state {
	case DockerStopped:
		return []string{start}
	case DockerNotPermitted:
		return []string{permit}
	case DockerNoCompose:
		switch system {
		case "arch":
			return []string{"sudo pacman -S --needed docker-compose"}
		case "ubuntu":
			return []string{"sudo apt-get update", "sudo apt-get install -y docker-compose-v2 || sudo apt-get install -y docker-compose-plugin"}
		}
	case DockerMissing:
		switch system {
		case "arch":
			return []string{"sudo pacman -S --needed docker docker-compose", start, permit}
		case "ubuntu", "debian", "raspbian", "fedora", "centos", "rhel":
			return []string{"curl -fsSL https://get.docker.com | sudo sh", start, permit}
		}
	}
	return nil
}

// System names this Linux distribution. One that is built on Arch counts as
// Arch; others keep their own name, since Docker's script only knows some.
func System() string {
	data, _ := os.ReadFile("/etc/os-release")
	return systemFrom(string(data))
}

func systemFrom(release string) string {
	id, like := "", ""
	scanner := bufio.NewScanner(strings.NewReader(release))
	for scanner.Scan() {
		k, v, _ := strings.Cut(scanner.Text(), "=")
		switch k {
		case "ID":
			id = strings.Trim(v, `"'`)
		case "ID_LIKE":
			like = strings.Trim(v, `"'`)
		}
	}
	if slices.Contains(strings.Fields(like), "arch") {
		return "arch"
	}
	return id
}
