// Command prowlarr-stack installs, changes and checks a prowlarr-stack
// installation. ./setup and ./check run it from the installation's folder.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/term"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/clients"
	"github.com/media-centaur/prowlarr-stack/internal/conversation"
	"github.com/media-centaur/prowlarr-stack/internal/host"
	"github.com/media-centaur/prowlarr-stack/internal/prowlarr"
	"github.com/media-centaur/prowlarr-stack/internal/stack"
	"github.com/media-centaur/prowlarr-stack/internal/ui"
)

const usage = `Usage: ./setup [vpn|usenet|folders|subtitles] [--non-interactive] [--verbose]
       ./check [--verbose]

  ./setup               install, or change the answers of an installed stack
  ./setup vpn           change one section; the others are kept
  --non-interactive     ask nothing: use the answers in .env (see .env.example)
  --verbose             show the details that otherwise only go to the log
  ./check               prove that everything works
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Print(usage)
		return 0
	}
	command, args := args[0], args[1:]
	unattended, verbose := false, false
	section := answers.Section("")
	for _, a := range args {
		switch {
		case a == "--non-interactive":
			unattended = true
		case a == "--verbose":
			verbose = true
		case command == "setup" && slices.Contains(answers.Sections, answers.Section(a)):
			section = answers.Section(a)
		default:
			fmt.Fprintf(os.Stderr, "error: unknown option %s\n\n%s", a, usage)
			return 2
		}
	}
	u := ui.Terminal()
	fail := func(err error) int {
		u.Fail(sentence(err.Error()), "")
		return 1
	}
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	log, err := openLog(verbose)
	if err != nil {
		return fail(err)
	}
	s := &stack.Stack{Dir: dir, Log: log, Report: u.Step}

	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-interrupted
		u.Restore()
		fmt.Fprintln(u.Out, "\n\n  Stopped. Run "+s.Dir+"/setup to continue.")
		os.Exit(130)
	}()

	switch command {
	case "setup":
		err = setup(s, u, section, unattended)
	case "check":
		if !s.Verify(func(r stack.Result) { conversation.Show(u, r) }) {
			return 1
		}
	case "wait-for-drives":
		err = s.WaitForDrives()
	case "tag-vpn-indexers":
		err = tagVPN(s, u)
	case "tag-cf-indexers":
		err = tagCloudflare(s, u)
	default:
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch {
	case errors.Is(err, conversation.ErrStopped):
		return 1
	case errors.Is(err, ui.ErrClosed):
		return fail(errors.New("There is no terminal to ask questions in. Use --non-interactive with the answers in .env."))
	case err != nil:
		var f *stack.Failure
		if errors.As(err, &f) {
			u.Fail(f.Text, f.Fix)
			fmt.Fprintf(u.Out, "    Details: %s\n", stack.LogPath())
			return 1
		}
		return fail(err)
	}
	return 0
}

func sentence(text string) string {
	if text == "" {
		return text
	}
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

// openLog starts a new log, readable only by this user.
func openLog(verbose bool) (io.Writer, error) {
	path := stack.LogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err == nil && info.Size() > 1<<20 {
		f.Truncate(0)
	}
	if verbose {
		return io.MultiWriter(f, os.Stdout), nil
	}
	return f, nil
}

func setup(s *stack.Stack, u *ui.UI, section answers.Section, unattended bool) error {
	if os.Getuid() == 0 && os.Getenv("SUDO_USER") != "" {
		return errors.New("run this without sudo: the stack belongs to your own account")
	}
	env, err := s.Env()
	if err != nil {
		return err
	}
	docker := func() host.DockerState { return host.CheckDocker(host.Run, exec.LookPath) }
	if unattended {
		if err := conversation.Obstacle(docker()); err != nil {
			return err
		}
		notes, err := s.Apply(env)
		for _, n := range notes {
			u.Warn(n, "")
		}
		if err != nil {
			return err
		}
		if !s.Verify(func(r stack.Result) { conversation.Show(u, r) }) {
			return errors.New("the stack was set up, but not everything works")
		}
		u.OK("Ready")
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return ui.ErrClosed
	}
	me, err := user.Current()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_, missing := os.Stat(filepath.Join(s.Dir, "MANIFEST"))
	// Over SSH the browser is on another computer. The third word is the address
	// that the user connected to.
	address := "localhost"
	if words := strings.Fields(os.Getenv("SSH_CONNECTION")); len(words) == 4 && !strings.Contains(words[2], ":") {
		address = words[2]
	}
	c := &conversation.Conversation{
		UI: u, Env: env, Address: address, Installed: missing == nil, Command: shorten(s.Dir, home) + "/setup",
		Machine: conversation.Machine{
			Docker: docker, System: host.System(), User: me.Username,
			Shell: func(command string) error {
				cmd := exec.Command("sh", "-c", command)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
				return cmd.Run()
			},
			OtherInstallation: s.OtherInstallation,
			Home:              home,
			Drives:            func() []host.Place { return host.Drives(home) },
			Free:              host.Free,
			Usable:            stack.Usable,
			Locations:         s.Locations,
			Resolve: func(name string) (string, error) {
				address, err := net.ResolveIPAddr("ip4", name)
				if err != nil {
					return "", err
				}
				return address.String(), nil
			},
			ReadFile: func(path string) (string, error) {
				data, err := os.ReadFile(path)
				return string(data), err
			},
			TestUsenet: clients.TestUsenet,
			Apply:      s.Apply,
			Verify:     s.Verify,
		},
	}
	return c.Run(section)
}

func shorten(dir, home string) string {
	if rest, ok := strings.CutPrefix(dir, home+"/"); ok {
		return "~/" + rest
	}
	return dir
}

func tagVPN(s *stack.Stack, u *ui.UI) error {
	env, err := s.Env()
	if err != nil {
		return err
	}
	if env.Get(answers.Provider) == "" {
		return errors.New("there is no VPN set up. Add one with ./setup vpn")
	}
	p, err := s.Prowlarr()
	if err != nil {
		return err
	}
	changed, err := p.UseVPN()
	if err != nil {
		return err
	}
	for _, name := range changed {
		u.OK(name + " now uses your VPN")
	}
	if len(changed) == 0 {
		u.OK("Every torrent site already uses your VPN")
	}
	return nil
}

func tagCloudflare(s *stack.Stack, u *ui.UI) error {
	p, err := s.Prowlarr()
	if err != nil {
		return err
	}
	return p.OpenBlockedSites(func(r prowlarr.SiteResult) {
		text := r.Name + " " + r.Outcome
		if r.Outcome == prowlarr.SiteWorks || r.Outcome == prowlarr.SiteOpened {
			u.OK(text)
		} else {
			u.Fail(text, "")
		}
	})
}
