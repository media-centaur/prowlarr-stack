package stack

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/clients"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/prowlarr"
)

// Result is one thing that was tried.
type Result struct {
	OK     bool
	Text   string
	Detail string
	// Warning marks something outside this stack: it is said, but an update is
	// not undone for it.
	Warning bool
}

// Verify proves that the stack works by using it, and reports each result as
// it is known. It returns whether all is well.
func (s *Stack) Verify(show func(Result)) bool {
	good := true
	say := func(r Result) {
		fmt.Fprintf(s.Log, "check: ok=%v %s %s\n", r.OK, r.Text, r.Detail)
		good = good && (r.OK || r.Warning)
		show(r)
	}
	env, err := s.Env()
	if err != nil {
		say(Result{Text: "The settings can't be read.", Detail: err.Error()})
		return false
	}
	vpn := env.Get(answers.Provider) != ""
	if vpn {
		if !poll(90*time.Second, 2*time.Second, func() bool { return s.tunnelHealth() == "healthy" }) {
			say(Result{Text: "Your VPN isn't connected.", Detail: lastLine(s.tunnelLog())})
			return false
		}
		say(Result{OK: true, Text: "Connected to your VPN"})
	}

	key, err := s.SearchKey()
	if err != nil {
		say(Result{Text: "Prowlarr's settings can't be read.", Detail: err.Error()})
		return false
	}
	p := s.prowlarrAt(env, key)
	if !poll(2*time.Minute, 2*time.Second, p.Ready) {
		say(Result{Text: "Search isn't working: Prowlarr doesn't answer.", Detail: "docker compose logs prowlarr"})
		return false
	}
	say(Result{OK: true, Text: "Search is working"})
	if vpn {
		s.verifySolver(say)
	}
	verifyClients(p, say)
	if host := env.Get(answers.UsenetHost); host != "" {
		if err := clients.TestUsenet(Account(env)); err != nil {
			say(Result{Text: "Your Usenet account didn't work: " + err.Error() + ".", Warning: true})
		} else {
			say(Result{OK: true, Text: "Logged in to your Usenet account"})
		}
	}
	if env.Get(answers.Languages) != "" {
		ok := poll(2*time.Minute, 3*time.Second, func() bool {
			_, err := s.inside(30*time.Second, subtitles, "subliminal", "--version")
			return err == nil
		})
		say(result(ok, "Subtitles are working", "Subtitles aren't working.", "docker compose logs subliminal"))
	}
	s.verifyPrivacy(env, p, say)
	return good
}

func result(ok bool, yes, no, detail string) Result {
	if ok {
		return Result{OK: true, Text: yes}
	}
	return Result{Text: no, Detail: detail}
}

func (s *Stack) verifySolver(say func(Result)) {
	ok := poll(2*time.Minute, 3*time.Second, func() bool {
		body, err := s.fetch(tunnel, "http://127.0.0.1:8191/health")
		return err == nil && strings.Contains(body, "Byparr")
	})
	say(result(ok, "Sites that check your browser can be opened", "The program that opens sites which check your browser doesn't answer.", "docker compose logs byparr"))
}

func verifyClients(p *prowlarr.Client, say func(Result)) {
	var results []prowlarr.ClientResult
	var err error
	poll(2*time.Minute, 3*time.Second, func() bool {
		results, err = p.TestClients()
		if err != nil {
			return false
		}
		for _, r := range results {
			if !r.OK {
				return false
			}
		}
		return true
	})
	if err != nil {
		say(Result{Text: "Prowlarr couldn't test the download programs.", Detail: err.Error()})
		return
	}
	for _, r := range results {
		say(result(r.OK, "Downloads work with "+r.Name, "Prowlarr can't reach "+r.Name+".", r.Reason))
	}
}

// address is this service's address as the internet sees it.
func (s *Stack) address(service string) string {
	found := ""
	poll(40*time.Second, 2*time.Second, func() bool {
		body, err := s.fetch(service, "https://api.ipify.org")
		if _, bad := netip.ParseAddr(strings.TrimSpace(body)); err != nil || bad != nil {
			return false
		}
		found = strings.TrimSpace(body)
		return true
	})
	return found
}

// verifyPrivacy checks that torrent searches, and downloads when asked for,
// leave through the tunnel.
func (s *Stack) verifyPrivacy(env *envfile.File, p *prowlarr.Client, say func(Result)) {
	if env.Get(answers.Provider) == "" {
		sites, err := p.TorrentSites()
		if err != nil {
			say(Result{Text: "Prowlarr's list of sites can't be read.", Detail: err.Error()})
		} else if len(sites) > 0 {
			say(Result{Text: "These torrent sites need a VPN: " + strings.Join(sites, ", ") + ".", Detail: "Add your VPN, or turn them off in Prowlarr."})
		}
		return
	}
	outside, err := p.SitesOutsideVPN()
	if err != nil {
		say(Result{Text: "Prowlarr's list of sites can't be read.", Detail: err.Error()})
		return
	}
	if len(outside) > 0 {
		say(Result{Text: "These torrent sites don't use your VPN yet: " + strings.Join(outside, ", ") + ".", Detail: "Run " + s.path("scripts/tag-vpn-indexers")})
		return
	}
	through, direct := s.address(tunnel), s.address(search)
	if through == "" || direct == "" {
		say(Result{Text: "The VPN couldn't be compared with your own connection.", Detail: "api.ipify.org didn't answer"})
		return
	}
	if through == direct {
		say(Result{Text: "The VPN doesn't hide your address: it is " + through + " either way.", Detail: "If your whole computer uses this VPN, turn that off."})
		return
	}
	if env.Get(answers.DownloadsVPN) != "1" {
		say(Result{OK: true, Text: "Torrent searches use your VPN"})
		return
	}
	say(result(s.address(torrents) == through, "Torrent searches and downloads use your VPN", "Torrent downloads don't use your VPN.", "docker compose logs qbittorrent"))
}

// work says what the download clients still hold. One that does not answer
// can't be asked, and does not block: a stopped stack could otherwise never
// have its folders corrected.
func (s *Stack) work(env *envfile.File) []string {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Timeout: 10 * time.Second, Jar: jar}
	var held []string

	base := fmt.Sprintf("http://127.0.0.1:%d/api/v2/", portOf(env, torrentsPort))
	if r, err := client.PostForm(base+"auth/login", url.Values{"username": {"admin"}, "password": {env.Get(qbtPassword)}}); err == nil {
		r.Body.Close()
		var list []json.RawMessage
		if decode(client, base+"torrents/info", nil, &list) && len(list) > 0 {
			held = append(held, count(len(list), "qBittorrent has %d torrent"))
		}
	}
	var queue struct {
		Queue struct {
			Total int `json:"noofslots_total"`
		}
	}
	form := url.Values{"mode": {"queue"}, "output": {"json"}, "apikey": {env.Get(sabKey)}}
	if decode(client, fmt.Sprintf("http://127.0.0.1:%d/api", portOf(env, usenetPort)), form, &queue) && queue.Queue.Total > 0 {
		held = append(held, count(queue.Queue.Total, "SABnzbd has %d download"))
	}
	return held
}

func count(n int, format string) string {
	text := fmt.Sprintf(format, n)
	if n != 1 {
		text += "s"
	}
	return text
}

func decode(client *http.Client, address string, form url.Values, into any) bool {
	var r *http.Response
	var err error
	if form == nil {
		r, err = client.Get(address)
	} else {
		r, err = client.PostForm(address, form)
	}
	if err != nil {
		return false
	}
	defer r.Body.Close()
	return r.StatusCode == 200 && json.NewDecoder(r.Body).Decode(into) == nil
}

// Address is where a program's page opens, seen from host.
func Address(env *envfile.File, key, host string) string {
	return fmt.Sprintf("http://%s:%d", host, portOf(env, key))
}

// Pages lists the programs' pages.
func Pages(env *envfile.File, host string) [][2]string {
	return [][2]string{
		{"Search", Address(env, searchPort, host)},
		{"Torrents", Address(env, torrentsPort, host)},
		{"Usenet", Address(env, usenetPort, host)},
	}
}
