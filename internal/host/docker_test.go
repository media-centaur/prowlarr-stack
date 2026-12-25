package host

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckDocker(t *testing.T) {
	bad := errors.New("exit 1")
	type reply struct {
		out string
		err error
	}
	ok := map[string]reply{"--version": {"Docker version 29", nil}, "info": {"29 [name=seccomp]", nil}, "compose": {"", nil}, "systemd-run": {"29", nil}}
	with := func(k string, r reply) map[string]reply {
		m := map[string]reply{}
		for a, b := range ok {
			m[a] = b
		}
		m[k] = r
		return m
	}
	for name, c := range map[string]struct {
		replies map[string]reply
		want    DockerState
	}{
		"ready":         {ok, DockerReady},
		"podman":        {with("--version", reply{"podman version 5", nil}), DockerIsPodman},
		"stopped":       {with("info", reply{"Cannot connect to the Docker daemon", bad}), DockerStopped},
		"not permitted": {with("info", reply{"permission denied while trying to connect", bad}), DockerNotPermitted},
		"rootless":      {with("info", reply{"29 [name=rootless]", nil}), DockerRootless},
		"no compose":    {with("compose", reply{"unknown command", bad}), DockerNoCompose},
		"after usermod": {with("systemd-run", reply{"permission denied while trying to connect", bad}), DockerNeedsRestart},
		"no user bus":   {with("systemd-run", reply{"Failed to connect to bus", bad}), NoUserServices},
	} {
		run := func(cmd string, args ...string) (string, error) {
			k := args[0]
			if cmd == "systemd-run" {
				k = cmd
			}
			return c.replies[k].out, c.replies[k].err
		}
		if got := CheckDocker(run, func(s string) (string, error) { return s, nil }); got != c.want {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
	if got := CheckDocker(nil, func(string) (string, error) { return "", bad }); got != DockerMissing {
		t.Errorf("missing: got %v", got)
	}
}

func TestRemedyOnlyForSystemsWeKnow(t *testing.T) {
	if r := Remedy(DockerMissing, "arch", "alex"); !strings.Contains(r[0], "pacman") || r[2] != "sudo usermod -aG docker alex" {
		t.Errorf("got %v", r)
	}
	if r := Remedy(DockerMissing, "nixos", "alex"); r != nil {
		t.Errorf("got %v", r)
	}
}

func TestSystem(t *testing.T) {
	for release, want := range map[string]string{
		"ID=ubuntu\nID_LIKE=debian":               "ubuntu",
		"ID=endeavouros\nID_LIKE=\"arch\"":        "arch",
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"": "linuxmint",
	} {
		if got := systemFrom(release); got != want {
			t.Errorf("%q: got %q", release, got)
		}
	}
}
