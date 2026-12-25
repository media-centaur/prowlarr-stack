package envfile

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var awkward = []string{"", "plain", "two words", `pa$$word`, `a"b`, `it's`, `it's "$x" \n`, `back\slash`, "United States,Canada", "#hash", " edge "}

func TestValuesSurviveSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	for _, v := range awkward {
		f, _ := Load(path)
		f.Set("KEY", v)
		if err := f.Save(); err != nil {
			t.Fatal(err)
		}
		g, _ := Load(path)
		if got := g.Get("KEY"); got != v {
			t.Errorf("wrote %q, read %q", v, got)
		}
	}
}

// Compose reads the same file, and passes the VPN and subtitle credentials to
// the containers from it.
func TestDockerComposeReadsTheSameValues(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services:\n  a:\n    image: a\n    environment:\n      - KEY=${KEY}\n"), 0o600)
	for _, v := range awkward {
		f, _ := Load(filepath.Join(dir, ".env"))
		f.Set("KEY", v)
		f.Save()
		cmd := exec.Command("docker", "compose", "config", "--format", "json")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("docker compose config: %v", err)
		}
		var config struct {
			Services map[string]struct{ Environment map[string]string }
		}
		if err := json.Unmarshal(out, &config); err != nil {
			t.Fatal(err)
		}
		// config prints a literal $ as $$, so that its output is valid input.
		if got := strings.ReplaceAll(config.Services["a"].Environment["KEY"], "$$", "$"); got != v {
			t.Errorf("wrote %q, compose read %q", v, got)
		}
	}
}

// The remaining shell scripts read it too.
func TestShellReaderAgrees(t *testing.T) {
	common, _ := filepath.Abs("../../scripts/lib/common")
	path := filepath.Join(t.TempDir(), ".env")
	for _, v := range awkward {
		f, _ := Load(path)
		f.Set("KEY", v)
		f.Save()
		out, err := exec.Command("bash", "-c", `source "$1"; read_env_value "$2" KEY`, "-", common, path).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSuffix(string(out), "\n"); got != v {
			t.Errorf("wrote %q, shell read %q", v, got)
		}
	}
}

func TestReadsWhatTheShellWrites(t *testing.T) {
	common, _ := filepath.Abs("../../scripts/lib/common")
	for _, v := range awkward {
		path := filepath.Join(t.TempDir(), ".env")
		if err := exec.Command("bash", "-c", `source "$1"; write_env_value "$2" KEY "$3"`, "-", common, path, v).Run(); err != nil {
			t.Fatal(err)
		}
		f, _ := Load(path)
		if got := f.Get("KEY"); got != v {
			t.Errorf("shell wrote %q, read %q", v, got)
		}
	}
}

func TestAbsentAndEmptyDiffer(t *testing.T) {
	f, _ := Load(filepath.Join(t.TempDir(), ".env"))
	if f.Has("KEY") {
		t.Error("absent key reported as present")
	}
	f.Set("KEY", "")
	if !f.Has("KEY") || f.Get("KEY") != "" {
		t.Error("an empty answer must be kept")
	}
	f.Unset("KEY")
	if f.Has("KEY") {
		t.Error("Unset left the key")
	}
}

func TestSaveKeepsCommentsAndIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("# mine\nOTHER=1\nKEY=old\n"), 0o644)
	f, _ := Load(path)
	f.Set("KEY", "new")
	f.Save()
	data, _ := os.ReadFile(path)
	if string(data) != "# mine\nOTHER=1\nKEY=new\n" {
		t.Errorf("got %q", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}
