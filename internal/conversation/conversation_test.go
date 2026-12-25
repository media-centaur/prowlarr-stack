package conversation

import (
	"bytes"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/clients"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/host"
	"github.com/media-centaur/prowlarr-stack/internal/stack"
	"github.com/media-centaur/prowlarr-stack/internal/ui"
)

func key(b byte) string {
	k := make([]byte, 32)
	k[0] = b
	return base64.StdEncoding.EncodeToString(k)
}

// typed is a user who types these lines. A line with \n in it is pasted as one.
type typed struct {
	lines []string
	rest  string
}

func (in *typed) Read(p []byte) (int, error) {
	if in.rest == "" {
		if len(in.lines) == 0 {
			return 0, errors.New("closed")
		}
		in.rest, in.lines = in.lines[0]+"\n", in.lines[1:]
	}
	p[0] = in.rest[0]
	in.rest = in.rest[1:]
	return 1, nil
}

func (in *typed) Waiting() bool { return in.rest != "" }

type session struct {
	*Conversation
	out     *bytes.Buffer
	in      *typed
	applied []*envfile.File
	checks  int
	shell   []string
}

func start(t *testing.T, lines ...string) *session {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	e, _ := envfile.Load(path)
	s := &session{out: &bytes.Buffer{}, in: &typed{lines: lines}}
	s.Conversation = &Conversation{
		UI: &ui.UI{In: s.in, Out: s.out}, Env: e, Command: "~/prowlarr-stack/setup", Address: "localhost",
		Machine: Machine{
			Docker: func() host.DockerState { return host.DockerReady }, System: "ubuntu", User: "alex", Home: "/home/alex",
			Shell:             func(c string) error { s.shell = append(s.shell, c); return nil },
			OtherInstallation: func() (string, string) { return "", "" },
			Drives:            func() []host.Place { return []host.Place{{Path: "/mnt/videos", Free: 3e12}} },
			Free:              func(string) uint64 { return 2e11 },
			Usable:            func(string) error { return nil },
			Locations:         func(string, bool) []string { return []string{"Netherlands", "New Zealand", "Sweden"} },
			Resolve:           func(string) (string, error) { return "203.0.113.5", nil },
			ReadFile: func(p string) (string, error) {
				if p == "/home/alex/My Files/wg-NL-12.conf" {
					return "[Interface]\nPrivateKey = " + key(1) + "\nAddress = 10.2.0.2/32\n[Peer]\n# proton\nPublicKey = " + key(2) + "\nEndpoint = 203.0.113.5:51820\n", nil
				}
				return "", errors.New("no such file")
			},
			TestUsenet: func(clients.Usenet) error { return nil },
			Apply: func(e *envfile.File) ([]string, error) {
				s.applied = append(s.applied, e.Clone())
				return nil, nil
			},
			Verify: func(show func(stack.Result)) bool {
				s.checks++
				show(stack.Result{OK: true, Text: "Search is working"})
				return true
			},
		},
	}
	return s
}

func (s *session) want(t *testing.T, pairs ...string) {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if got := s.Env.Get(pairs[i]); got != pairs[i+1] {
			t.Errorf("%s: got %q, want %q", pairs[i], got, pairs[i+1])
		}
	}
}

func (s *session) run(t *testing.T) {
	t.Helper()
	if err := s.Run(""); err != nil {
		t.Fatalf("%v\n%s", err, s.out)
	}
	if n := len(s.in.lines); n > 0 {
		t.Errorf("%d answers were never asked for: %q\n%s", n, s.in.lines, s.out)
	}
}

func TestTorrentsWithADraggedFile(t *testing.T) {
	s := start(t, "", `'/home/alex/My Files/wg-NL-12.conf'`, "", "sweden", "", "", "en, nl", "")
	s.run(t)
	s.want(t, answers.Provider, "protonvpn", answers.PrivateKey, key(1), answers.Addresses, "10.2.0.2/32",
		answers.Countries, "Sweden", answers.DownloadsVPN, "0", answers.UsenetHost, "",
		answers.DownloadsDir, "/mnt/videos/downloads", answers.CompletedDir, "/mnt/videos/completed", answers.Languages, "en,nl")
	if len(s.applied) != 1 || s.checks != 1 || !strings.Contains(s.out.String(), "Ready.") {
		t.Errorf("applied %d, checked %d", len(s.applied), s.checks)
	}
	if strings.Contains(s.out.String(), key(1)) {
		t.Error("the key was shown")
	}
}

func TestUsenetOnlyNeverMentionsAVPNQuestion(t *testing.T) {
	s := start(t, "2", "news.example.com", "alex", "secret", "", "", "")
	s.run(t)
	s.want(t, answers.Provider, "", answers.UsenetHost, "news.example.com", answers.UsenetPort, "563", answers.UsenetUser, "alex", answers.UsenetPass, "secret")
	if strings.Contains(s.out.String(), "Your VPN") {
		t.Error("asked about a VPN")
	}
}

func TestAPastedFileIsReadWhole(t *testing.T) {
	file := "[Interface]\nPrivateKey = " + key(1) + "\nAddress = 10.0.0.2/32\n\n[Peer]\nPublicKey = " + key(2) + "\nEndpoint = vpn.example.org:51820\nPersistentKeepalive = 25"
	s := start(t, "1", file, "8", "2", "", "", "")
	s.run(t)
	s.want(t, answers.Provider, "custom", answers.EndpointIP, "203.0.113.5", answers.EndpointPort, "51820", answers.ServerKey, key(2),
		answers.Countries, "", answers.DownloadsVPN, "1")
}

func TestAPastedKeyAsksForWhatTheProviderNeeds(t *testing.T) {
	s := start(t, "1", "nonsense", key(1), "7", "10.0.0.2", "10.0.0.2/32", key(3), "Swedn", "Sweden", "", "", "", "")
	s.run(t)
	s.want(t, answers.Provider, "windscribe", answers.Addresses, "10.0.0.2/32", answers.PresharedKey, key(3), answers.Regions, "Sweden", answers.Countries, "")
	if !strings.Contains(s.out.String(), "Did you mean Sweden?") {
		t.Error("no suggestion")
	}
}

func TestARefusedKeyIsReplacedOnTheSpot(t *testing.T) {
	s := start(t, "1", key(1), "4", "", "", "", "", "", "2", key(2), "4", "", "")
	apply := s.Apply
	s.Apply = func(e *envfile.File) ([]string, error) {
		apply(e)
		if len(s.applied) == 1 {
			return nil, &stack.Failure{Section: answers.VPN, Text: "The VPN didn't connect."}
		}
		return nil, nil
	}
	s.run(t)
	if len(s.applied) != 2 || s.applied[1].Get(answers.PrivateKey) != key(2) {
		t.Errorf("applied %d times", len(s.applied))
	}
}

func TestContinuingWithoutTheVPNForgetsTheKey(t *testing.T) {
	s := start(t, "1", key(1), "4", "", "", "", "", "", "3")
	apply := s.Apply
	s.Apply = func(e *envfile.File) ([]string, error) {
		apply(e)
		if e.Get(answers.Provider) != "" {
			return nil, &stack.Failure{Section: answers.VPN, Text: "The VPN didn't connect."}
		}
		return nil, nil
	}
	s.run(t)
	if s.Env.Has(answers.PrivateKey) {
		t.Error("the key was kept")
	}
}

func TestAnInterruptedInstallationContinues(t *testing.T) {
	s := start(t, "2", "news.example.com", "alex", "secret")
	if err := s.Run(""); !errors.Is(err, ui.ErrClosed) {
		t.Fatalf("got %v", err)
	}
	if len(s.applied) != 0 {
		t.Error("something was applied before the summary")
	}
	s.in.lines = []string{"", "", ""}
	s.out.Reset()
	s.run(t)
	if strings.Contains(s.out.String(), "Your Usenet account") || s.Env.Get(answers.UsenetUser) != "alex" {
		t.Error("asked again for what was answered")
	}
}

func installed(t *testing.T, lines ...string) *session {
	s := start(t, lines...)
	s.Installed = true
	answers.Decline(s.Env, answers.VPN)
	answers.Decline(s.Env, answers.Usenet)
	answers.Decline(s.Env, answers.Subtitles)
	s.Env.Set(answers.DownloadsDir, "/data/downloads")
	s.Env.Set(answers.CompletedDir, "/data/completed")
	return s
}

func TestRunningItAgainOnlyChecks(t *testing.T) {
	s := installed(t, "")
	s.run(t)
	if len(s.applied) != 0 || s.checks != 1 {
		t.Errorf("applied %d, checked %d", len(s.applied), s.checks)
	}
}

func TestChangingOneSectionKeepsTheOthers(t *testing.T) {
	s := installed(t, "4", "en", "")
	s.run(t)
	s.want(t, answers.Languages, "en", answers.CompletedDir, "/data/completed")
	if len(s.applied) != 1 {
		t.Errorf("applied %d", len(s.applied))
	}
}

func TestKeepingTheFoldersIsTheDefault(t *testing.T) {
	s := installed(t, "folders", "", "")
	s.run(t)
	s.want(t, answers.DownloadsDir, "/data/downloads", answers.CompletedDir, "/data/completed")
}

func TestAFailedCheckOffersANextStep(t *testing.T) {
	s := installed(t, "", "1")
	s.Verify = func(show func(stack.Result)) bool {
		s.checks++
		show(stack.Result{OK: s.checks > 1, Text: "Search"})
		return s.checks > 1
	}
	s.run(t)
	if len(s.applied) != 1 || s.checks != 2 {
		t.Errorf("applied %d, checked %d", len(s.applied), s.checks)
	}
}

func TestDockerIsInstalledOnlyWithPermission(t *testing.T) {
	s := start(t, "1")
	state := host.DockerMissing
	s.Docker = func() host.DockerState { return state }
	s.Shell = func(c string) error { s.shell = append(s.shell, c); state = host.DockerNotPermitted; return nil }
	if err := s.Run(""); !errors.Is(err, ErrStopped) {
		t.Fatalf("got %v", err)
	}
	if out := s.out.String(); len(s.shell) != 3 || !strings.Contains(out, s.shell[0]) || !strings.Contains(out, "Restart the computer now.") || !strings.Contains(out, "~/prowlarr-stack/setup") {
		t.Errorf("ran %q\n%s", s.shell, out)
	}
}

func TestAnUnknownSystemGetsALink(t *testing.T) {
	s := start(t, "")
	s.System = "nixos"
	first := true
	s.Docker = func() host.DockerState {
		if first {
			first = false
			return host.DockerMissing
		}
		return host.DockerReady
	}
	s.Run("")
	if !strings.Contains(s.out.String(), dockerPage) || len(s.shell) != 0 {
		t.Errorf("ran %q\n%s", s.shell, s.out)
	}
}

func TestAFolderThatBelongsToSomeoneElse(t *testing.T) {
	s := installed(t, "3", "2", "1", "")
	s.Usable = func(folder string) error {
		if len(s.shell) == 0 {
			return errors.New("This account can't create " + folder + ".")
		}
		return nil
	}
	s.run(t)
	if len(s.shell) != 1 || s.shell[0] != "sudo install -d -o alex '/mnt/videos/downloads' '/mnt/videos/completed'" {
		t.Errorf("ran %q", s.shell)
	}
	s.want(t, answers.CompletedDir, "/mnt/videos/completed")
}

func TestDraggedPaths(t *testing.T) {
	c := &Conversation{Machine: Machine{Home: "/home/alex"}}
	for in, want := range map[string]string{
		`'/a b/c.conf'`:        "/a b/c.conf",
		`/a\ b/c.conf `:        "/a b/c.conf",
		`file:///a%20b/c.conf`: "/a b/c.conf",
		`~/c.conf`:             "/home/alex/c.conf",
		`"/a b/c.conf"`:        "/a b/c.conf",
	} {
		if got := c.path(in); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}
