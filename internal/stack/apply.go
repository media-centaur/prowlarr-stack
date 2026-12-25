package stack

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/clients"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/host"
	"github.com/media-centaur/prowlarr-stack/internal/prowlarr"
)

// Failure is why the answers could not be applied. Section names the answer
// that would solve it, when one would.
type Failure struct {
	Section answers.Section
	Text    string
	Fix     string
}

func (f *Failure) Error() string { return f.Text }

func failure(err error) error {
	var f *Failure
	if err == nil || errors.As(err, &f) {
		return err
	}
	return &Failure{Text: err.Error()}
}

// Apply makes this computer match env, and saves it. Running it again changes
// nothing. It returns what the user should know about the values it chose.
func (s *Stack) Apply(env *envfile.File) (notes []string, err error) {
	notes, err = s.apply(env)
	return notes, failure(err)
}

func (s *Stack) apply(env *envfile.File) ([]string, error) {
	answers.Normalize(env)
	if problems := answers.Problems(env); len(problems) > 0 {
		p := problems[0]
		return nil, &Failure{Section: p.Section, Text: p.Text}
	}
	if err := s.checkFolders(env); err != nil {
		return nil, err
	}
	notes := derive(env, s.facts())
	if u, p := env.Get(answers.SubtitlesUser), env.Get(answers.SubtitlesPass); (u == "") != (p == "") {
		notes = append(notes, "OpenSubtitles needs both a username and a password, so it is skipped for now.")
	}
	if err := env.Save(); err != nil {
		return notes, err
	}

	if err := s.download(); err != nil {
		return notes, err
	}
	// The programs rewrite their settings as they stop, so stop them first.
	if err := s.stop(); err != nil {
		return notes, errors.New("the running programs could not be stopped")
	}
	if err := s.seed(); err != nil {
		return notes, err
	}
	key, err := s.SearchKey()
	if err != nil {
		return notes, err
	}
	if err := clients.SetQBittorrent(s.path("config/qbittorrent/qBittorrent/qBittorrent.conf"), env.Get(qbtPassword), env.Get(peerPort)); err != nil {
		return notes, err
	}
	if err := clients.SetSABnzbd(s.path("config/sabnzbd/sabnzbd.ini"), env.Get(sabKey), Account(env)); err != nil {
		return notes, err
	}
	// The tunnel first and alone: a wrong key is then known in seconds.
	if env.Get(answers.Provider) != "" {
		if err := s.connect(); err != nil {
			return notes, err
		}
	}
	if err := s.writeUnits(env); err != nil {
		return notes, err
	}
	s.report("Starting the programs")
	if out, err := s.userctl("restart", unitName); err != nil {
		log, _ := s.command(20*time.Second, nil, "journalctl", "--user", "-u", unitName, "-n", "15", "--no-pager", "-o", "cat")
		fmt.Fprintln(s.Log, log)
		return notes, &Failure{Text: "The programs did not start.", Fix: lastLine(log, out)}
	}
	if err := s.configure(env, key); err != nil {
		return notes, err
	}
	if err := s.writeWiring(env, key); err != nil {
		return notes, err
	}
	return notes, s.writeManifest(env)
}

func lastLine(texts ...string) string {
	for _, t := range texts {
		lines := strings.Split(strings.TrimSpace(t), "\n")
		if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
			return l
		}
	}
	return ""
}

// Account is the Usenet account in env.
func Account(env *envfile.File) clients.Usenet {
	a := clients.Usenet{Host: env.Get(answers.UsenetHost), Port: env.Get(answers.UsenetPort), User: env.Get(answers.UsenetUser), Password: env.Get(answers.UsenetPass), Connections: env.Get(answers.UsenetConns)}
	if a.Port == "" {
		a.Port = "563"
	}
	return a
}

// checkFolders makes sure that both folders can be written to, on the drive
// they are meant to be on. Creating a folder on a drive that is not attached
// would fill the drive below it instead.
func (s *Stack) checkFolders(env *envfile.File) error {
	if folder, drive := missingDrive(env, host.Drive); folder != "" {
		text := "The drive that holds " + folder + " isn't connected."
		if drive != "" {
			text = "The drive at " + drive + ", which holds " + folder + ", isn't connected."
		}
		return &Failure{answers.Folders, text, "Connect it, or choose another folder."}
	}
	if saved, err := s.Env(); err == nil {
		if err := s.guardFolders(saved, env); err != nil {
			return err
		}
	}
	for _, k := range []string{answers.DownloadsDir, answers.CompletedDir} {
		if err := Usable(env.Get(k)); err != nil {
			return &Failure{answers.Folders, err.Error(), "Choose another folder, or make this one yours."}
		}
	}
	return nil
}

// Usable creates folder if needed, and checks that this user can write there.
func Usable(folder string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return fmt.Errorf("This account can't create %s.", folder)
	}
	probe, err := os.CreateTemp(folder, ".prowlarr-stack-*")
	if err != nil {
		return fmt.Errorf("This account can't write to %s.", folder)
	}
	probe.Close()
	os.Remove(probe.Name())
	return nil
}

// guardFolders refuses to change a folder while a client holds work in the
// one it has: the client would look for those files in the new one.
func (s *Stack) guardFolders(saved, env *envfile.File) error {
	oldD, oldC := saved.Get(answers.DownloadsDir), saved.Get(answers.CompletedDir)
	if oldD == "" || oldC == "" || (oldD == env.Get(answers.DownloadsDir) && oldC == env.Get(answers.CompletedDir)) {
		return nil
	}
	if held := s.work(saved); len(held) > 0 {
		return &Failure{answers.Folders,
			"The folders can't change while " + strings.Join(held, " and ") + ".",
			"Let them finish or remove them, then change the folders."}
	}
	return nil
}

// download fetches the images that are not on this computer yet.
func (s *Stack) download() error {
	list, err := s.compose("config", "--images")
	if err != nil {
		return &Failure{Text: "Docker Compose doesn't accept the settings.", Fix: lastLine(list)}
	}
	missing := 0
	for _, image := range strings.Fields(list) {
		if _, err := s.command(20*time.Second, nil, "docker", "image", "inspect", "--format", "{{.Id}}", image); err != nil {
			missing++
		}
	}
	if missing == 0 {
		return nil
	}
	s.report("Downloading the programs. This can take a few minutes")
	if out, err := s.compose("pull", "--quiet"); err != nil {
		return &Failure{Text: "The programs could not be downloaded.", Fix: lastLine(out)}
	}
	return nil
}

// connect starts the tunnel and waits for it.
func (s *Stack) connect() error {
	s.report("Connecting to your VPN")
	refused := &Failure{answers.VPN, "The VPN didn't connect.",
		"The key may be wrong or expired. Create a new file or key on your provider's website and try that."}
	if out, err := s.compose("up", "-d", tunnel); err != nil {
		return &Failure{answers.VPN, "The VPN program did not start.", lastLine(out)}
	}
	fatal := ""
	healthy := poll(90*time.Second, 2*time.Second, func() bool {
		if s.tunnelHealth() == "healthy" {
			return true
		}
		// A setting it can't use makes it stop; waiting would not help.
		state, _ := s.compose("ps", "-a", "--format", "{{.State}}", tunnel)
		fatal = state
		return state == "exited"
	})
	if healthy && fatal != "exited" {
		return nil
	}
	log := s.tunnelLog()
	fmt.Fprintln(s.Log, log)
	if fatal == "exited" {
		refused.Text = "The VPN doesn't accept these settings."
		refused.Fix = shorten(lastLine(strings.ReplaceAll(log, "ERROR ", "")))
	}
	return refused
}

func shorten(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// prowlarrAt returns a client for this installation's Prowlarr.
func (s *Stack) prowlarrAt(env *envfile.File, key string) *prowlarr.Client {
	return prowlarr.New(fmt.Sprintf("http://127.0.0.1:%d", portOf(env, searchPort)), key)
}

// Prowlarr returns a client for the running Prowlarr.
func (s *Stack) Prowlarr() (*prowlarr.Client, error) {
	env, err := s.Env()
	if err != nil {
		return nil, err
	}
	key, err := s.SearchKey()
	if err != nil {
		return nil, err
	}
	c := s.prowlarrAt(env, key)
	if !c.Ready() {
		return nil, errors.New("Prowlarr isn't running. Start it with " + filepath.Join(s.Dir, "scripts/start"))
	}
	return c, nil
}

// configure connects Prowlarr to everything else.
func (s *Stack) configure(env *envfile.File, key string) error {
	p := s.prowlarrAt(env, key)
	if !poll(3*time.Minute, 2*time.Second, p.Ready) {
		return &Failure{Text: "Prowlarr did not start within three minutes.", Fix: "See what it says: docker compose logs prowlarr"}
	}
	c := prowlarr.Clients{QBittorrentHost: torrents, QBittorrentPort: portOf(env, torrentsPort), QBittorrentPassword: env.Get(qbtPassword), SABnzbdKey: env.Get(sabKey)}
	if env.Get(answers.DownloadsVPN) == "1" {
		// It shares the tunnel's network, and so its name.
		c.QBittorrentHost = tunnel
	}
	if err := p.SetClients(c); err != nil {
		return err
	}
	if env.Get(answers.Provider) == "" {
		return nil
	}
	if err := p.SetProxies(); err != nil {
		return err
	}
	_, err := p.UseVPN()
	return err
}

// WaitForDrives returns once the folders' drives are attached. systemd runs it
// before starting the programs.
func (s *Stack) WaitForDrives() error {
	env, err := s.Env()
	if err != nil {
		return err
	}
	folder := ""
	if poll(5*time.Minute, 5*time.Second, func() bool {
		folder, _ = missingDrive(env, host.Drive)
		return folder == ""
	}) {
		return nil
	}
	return fmt.Errorf("the drive that holds %s isn't connected", folder)
}
