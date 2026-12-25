// Package answers is the one list of what the stack asks its user, and the
// rules an answer has to meet. The conversation, an unattended install, a
// restore and an update all read it.
//
// An answer is a fact only the user can supply. Everything else is a derived
// value: see package stack.
package answers

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/wireguard"
)

// Section is a group of answers that can be changed on its own.
type Section string

const (
	VPN       Section = "vpn"
	Usenet    Section = "usenet"
	Folders   Section = "folders"
	Subtitles Section = "subtitles"
)

// Sections in the order they are asked.
var Sections = []Section{VPN, Usenet, Folders, Subtitles}

// Title is how a section is named on screen.
func (s Section) Title() string {
	return map[Section]string{VPN: "VPN", Usenet: "Usenet", Folders: "Folders", Subtitles: "Subtitles"}[s]
}

// The keys, as they appear in .env.
const (
	Provider      = "VPN_SERVICE_PROVIDER"
	PrivateKey    = "WIREGUARD_PRIVATE_KEY"
	Addresses     = "WIREGUARD_ADDRESSES"
	PresharedKey  = "WIREGUARD_PRESHARED_KEY"
	EndpointIP    = "WIREGUARD_ENDPOINT_IP"
	EndpointPort  = "WIREGUARD_ENDPOINT_PORT"
	ServerKey     = "WIREGUARD_PUBLIC_KEY"
	Countries     = "SERVER_COUNTRIES"
	Regions       = "SERVER_REGIONS"
	DownloadsVPN  = "QBITTORRENT_USE_VPN"
	UsenetHost    = "USENET_SERVER_HOST"
	UsenetPort    = "USENET_SERVER_PORT"
	UsenetUser    = "USENET_SERVER_USERNAME"
	UsenetPass    = "USENET_SERVER_PASSWORD"
	UsenetConns   = "USENET_SERVER_CONNECTIONS"
	DownloadsDir  = "DOWNLOADS_DIR"
	CompletedDir  = "COMPLETED_DIR"
	Languages     = "SUBTITLE_LANGUAGES"
	SubtitlesUser = "OPENSUBTITLES_USERNAME"
	SubtitlesPass = "OPENSUBTITLES_PASSWORD"
)

// Answer describes one key.
type Answer struct {
	Key     string
	Section Section
	Secret  bool
	// Check says what is wrong with a non-empty value.
	Check func(string) error
}

// All is the list.
var All = []Answer{
	{Provider, VPN, false, checkProvider},
	{PrivateKey, VPN, true, checkKey},
	{Addresses, VPN, false, checkAddresses},
	{PresharedKey, VPN, true, checkKey},
	{EndpointIP, VPN, false, nil},
	{EndpointPort, VPN, false, checkPort},
	{ServerKey, VPN, false, checkKey},
	{Countries, VPN, false, nil},
	{Regions, VPN, false, nil},
	{DownloadsVPN, VPN, false, checkSwitch},
	{UsenetHost, Usenet, false, checkHost},
	{UsenetPort, Usenet, false, checkPort},
	{UsenetUser, Usenet, false, nil},
	{UsenetPass, Usenet, true, nil},
	{UsenetConns, Usenet, false, checkCount},
	{DownloadsDir, Folders, false, CheckFolder},
	{CompletedDir, Folders, false, CheckFolder},
	{Languages, Subtitles, false, CheckLanguages},
	{SubtitlesUser, Subtitles, false, nil},
	{SubtitlesPass, Subtitles, true, nil},
}

// VPNProvider is what differs between the providers the installer knows.
type VPNProvider struct {
	Slug, Name string
	Hosts      []string // words that identify its files
	Address    bool     // needs WIREGUARD_ADDRESSES
	Preshared  bool     // needs WIREGUARD_PRESHARED_KEY
	Location   string   // the key that chooses where its servers are
}

// Custom is gluetun's name for a server given by address, which covers any
// provider that hands out a complete WireGuard file.
const Custom = "custom"

// Providers in the order they are offered.
var Providers = []VPNProvider{
	{"airvpn", "AirVPN", []string{"airvpn", "airdns"}, true, true, Countries},
	{"ivpn", "IVPN", []string{"ivpn"}, true, false, Countries},
	{"mullvad", "Mullvad", []string{"mullvad"}, true, false, Countries},
	{"nordvpn", "NordVPN", []string{"nordvpn"}, false, false, Countries},
	{"protonvpn", "ProtonVPN", []string{"proton"}, false, false, Countries},
	{"surfshark", "Surfshark", []string{"surfshark"}, true, false, Countries},
	// Windscribe's servers have a region and no country.
	{"windscribe", "Windscribe", []string{"windscribe", "whiskergalaxy"}, true, true, Regions},
}

// FindProvider returns the provider with this slug. Another slug is accepted
// from a file of answers, since gluetun supports many more; the zero
// requirements then leave the judgement to gluetun.
func FindProvider(slug string) (VPNProvider, bool) {
	i := slices.IndexFunc(Providers, func(p VPNProvider) bool { return p.Slug == slug })
	if i < 0 {
		return VPNProvider{Slug: slug, Name: slug, Location: Countries}, false
	}
	return Providers[i], true
}

// RecogniseProvider guesses the provider from a file's name and text.
func RecogniseProvider(text string) (VPNProvider, bool) {
	text = strings.ToLower(text)
	for _, p := range Providers {
		if slices.ContainsFunc(p.Hosts, func(h string) bool { return strings.Contains(text, h) }) {
			return p, true
		}
	}
	return VPNProvider{}, false
}

// Answered reports whether a section has been answered, "no" included.
func Answered(env *envfile.File, s Section) bool {
	switch s {
	case VPN:
		return env.Has(Provider)
	case Usenet:
		return env.Has(UsenetHost)
	case Folders:
		return env.Get(DownloadsDir) != "" && env.Get(CompletedDir) != ""
	case Subtitles:
		return env.Has(Languages)
	}
	return false
}

// Decline records "no" for a section, and forgets what it held: a key for a
// VPN that is no longer used should not stay on disk.
func Decline(env *envfile.File, s Section) {
	for _, a := range All {
		if a.Section == s {
			env.Unset(a.Key)
		}
	}
	switch s {
	case VPN:
		env.Set(Provider, "")
	case Usenet:
		env.Set(UsenetHost, "")
	case Subtitles:
		env.Set(Languages, "")
	}
}

// Problem is an answer that cannot be used.
type Problem struct {
	Section Section
	Text    string
}

// Normalize corrects what an older version or a hand-written file states in
// another way.
func Normalize(env *envfile.File) {
	if p, _ := FindProvider(env.Get(Provider)); p.Location == Regions && env.Get(Countries) != "" {
		if env.Get(Regions) == "" {
			env.Set(Regions, env.Get(Countries))
		}
		env.Set(Countries, "")
	}
	if env.Get(Provider) == Custom {
		env.Set(Countries, "")
	}
	if env.Get(Provider) == "" && env.Get(DownloadsVPN) == "1" && env.Has(Provider) {
		env.Set(DownloadsVPN, "0")
	}
}

// Problems lists what keeps the answers from being applied.
func Problems(env *envfile.File) []Problem {
	var out []Problem
	add := func(s Section, format string, args ...any) {
		out = append(out, Problem{s, fmt.Sprintf(format, args...)})
	}
	for _, a := range All {
		if v := env.Get(a.Key); v != "" && a.Check != nil {
			if err := a.Check(v); err != nil {
				add(a.Section, "%s: %v", a.Key, err)
			}
		}
	}
	need := func(s Section, why string, keys ...string) {
		for _, k := range keys {
			if env.Get(k) == "" {
				add(s, "%s is needed%s", k, why)
			}
		}
	}
	if slug := env.Get(Provider); slug != "" {
		need(VPN, "", PrivateKey)
		p, _ := FindProvider(slug)
		if p.Address {
			need(VPN, " by "+p.Name, Addresses)
		}
		if p.Preshared {
			need(VPN, " by "+p.Name, PresharedKey)
		}
		if slug == Custom {
			need(VPN, " when VPN_SERVICE_PROVIDER is custom", Addresses, EndpointIP, EndpointPort, ServerKey)
		}
	}
	need(Folders, "", DownloadsDir, CompletedDir)
	if d := env.Get(DownloadsDir); d != "" && filepath.Clean(d) == filepath.Clean(env.Get(CompletedDir)) {
		add(Folders, "%s and %s must be two different folders", DownloadsDir, CompletedDir)
	}
	return out
}

// Summary describes a section's answers in a few words, without secrets.
func Summary(env *envfile.File, s Section) string {
	switch s {
	case VPN:
		slug := env.Get(Provider)
		if slug == "" {
			return "none; torrent sites can't be searched"
		}
		p, known := FindProvider(slug)
		name := p.Name
		if slug == Custom {
			name = "your provider's server"
		} else if !known {
			name = slug
		}
		if place := env.Get(p.Location); place != "" && slug != Custom {
			name += ", " + strings.ReplaceAll(place, ",", ", ")
		}
		if env.Get(DownloadsVPN) == "1" {
			return name + ", for searches and downloads"
		}
		return name + ", for searches"
	case Usenet:
		if env.Get(UsenetHost) == "" {
			return "none"
		}
		return env.Get(UsenetHost)
	case Folders:
		return env.Get(CompletedDir)
	case Subtitles:
		if env.Get(Languages) == "" {
			return "none"
		}
		return strings.ReplaceAll(env.Get(Languages), ",", ", ")
	}
	return ""
}

var (
	slugPattern     = regexp.MustCompile(`^[a-z][a-z0-9 _-]*$`)
	hostPattern     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)
	languagePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)
)

func checkProvider(v string) error {
	if !slugPattern.MatchString(v) {
		return errors.New("use the provider's name in small letters, such as protonvpn")
	}
	return nil
}

func checkKey(v string) error {
	if !wireguard.ValidKey(v) {
		return errors.New("a WireGuard key is 44 characters long and ends with =")
	}
	return nil
}

func checkAddresses(v string) error {
	if !wireguard.ValidAddresses(v) {
		return errors.New("use an address such as 10.64.222.21/32")
	}
	return nil
}

func checkPort(v string) error {
	if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
		return errors.New("a port is a number from 1 to 65535")
	}
	return nil
}

func checkCount(v string) error {
	if n, err := strconv.Atoi(v); err != nil || n < 1 {
		return errors.New("use a number, such as 20")
	}
	return nil
}

func checkSwitch(v string) error {
	if v != "0" && v != "1" {
		return errors.New("use 1 for yes or 0 for no")
	}
	return nil
}

func checkHost(v string) error {
	if !hostPattern.MatchString(v) {
		return errors.New("use the server's address, such as news.example.com")
	}
	return nil
}

// CheckFolder accepts what Docker Compose can mount: it splits a mount at ':'.
func CheckFolder(v string) error {
	if !filepath.IsAbs(v) {
		return errors.New("use the full name of the folder, starting with /")
	}
	if strings.ContainsAny(v, ":\n") {
		return errors.New("the folder's name can't contain a colon")
	}
	if filepath.Clean(v) == "/" {
		return errors.New("choose a folder, not the whole drive")
	}
	return nil
}

// CheckLanguages accepts language codes separated by commas, without spaces.
func CheckLanguages(v string) error {
	for _, code := range strings.Split(v, ",") {
		if !languagePattern.MatchString(code) {
			return fmt.Errorf("%q isn't a language code. Use codes such as en, nl or pt-BR", code)
		}
	}
	return nil
}
