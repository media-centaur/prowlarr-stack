package answers

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/media-centaur/prowlarr-stack/internal/envfile"
)

const key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func env(t *testing.T, pairs ...string) *envfile.File {
	t.Helper()
	f, err := envfile.Load(filepath.Join(t.TempDir(), ".env"))
	if err != nil {
		t.Fatal(err)
	}
	f.Set(DownloadsDir, "/data/downloads")
	f.Set(CompletedDir, "/data/completed")
	for i := 0; i < len(pairs); i += 2 {
		f.Set(pairs[i], pairs[i+1])
	}
	return f
}

func texts(ps []Problem) string {
	var s []string
	for _, p := range ps {
		s = append(s, p.Text)
	}
	return strings.Join(s, "\n")
}

func TestUsenetOnlyNeedsNothingFromTheVPN(t *testing.T) {
	if ps := Problems(env(t, Provider, "")); len(ps) != 0 {
		t.Error(texts(ps))
	}
}

func TestProviderRequirements(t *testing.T) {
	for _, c := range []struct {
		pairs []string
		want  string
	}{
		{[]string{Provider, "nordvpn", PrivateKey, key}, ""},
		{[]string{Provider, "protonvpn"}, PrivateKey},
		{[]string{Provider, "mullvad", PrivateKey, key}, Addresses},
		{[]string{Provider, "airvpn", PrivateKey, key, Addresses, "10.0.0.2/32"}, PresharedKey},
		{[]string{Provider, "custom", PrivateKey, key, Addresses, "10.0.0.2/32"}, EndpointIP},
		{[]string{Provider, "fastestvpn", PrivateKey, key}, ""},
		{[]string{Provider, "nordvpn", PrivateKey, "short"}, PrivateKey},
	} {
		got := texts(Problems(env(t, c.pairs...)))
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%v: got %q, want %q", c.pairs[:2], got, c.want)
		}
	}
}

// A problem is shown on screen and written to the log.
func TestProblemsNeverContainASecret(t *testing.T) {
	got := texts(Problems(env(t, Provider, "nordvpn", PrivateKey, "not-a-real-key", PresharedKey, "also-not-a-key")))
	if strings.Contains(got, "not-a") {
		t.Error(got)
	}
}

func TestFolders(t *testing.T) {
	for _, bad := range []string{"relative", "/", "/a:b"} {
		if CheckFolder(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(Problems(env(t, CompletedDir, "/data/downloads/"))) == 0 {
		t.Error("the same folder twice was accepted")
	}
}

func TestLanguages(t *testing.T) {
	for v, ok := range map[string]bool{"en": true, "en,nl": true, "pt-BR": true, "zh-Hant": true, "english": false, "en,": false, "en, nl": false} {
		if (CheckLanguages(v) == nil) != ok {
			t.Errorf("%q: want accepted=%v", v, ok)
		}
	}
}

// gluetun rejects a country for Windscribe, whose servers have regions.
func TestWindscribeIsPlacedByRegion(t *testing.T) {
	f := env(t, Provider, "windscribe", Countries, "Netherlands")
	Normalize(f)
	if f.Get(Countries) != "" || f.Get(Regions) != "Netherlands" {
		t.Errorf("countries %q, regions %q", f.Get(Countries), f.Get(Regions))
	}
}

func TestDeclineForgetsSecretsAndCountsAsAnswered(t *testing.T) {
	f := env(t, Provider, "nordvpn", PrivateKey, key, DownloadsVPN, "1")
	Decline(f, VPN)
	if !Answered(f, VPN) || f.Has(PrivateKey) || f.Has(DownloadsVPN) {
		t.Error("declining must leave only the empty provider")
	}
}

func TestRecogniseProvider(t *testing.T) {
	if p, ok := RecogniseProvider("Endpoint = nl-ams.prod.surfshark.com:51820"); !ok || p.Slug != "surfshark" {
		t.Errorf("got %v", p)
	}
	if _, ok := RecogniseProvider("wg0.conf"); ok {
		t.Error("recognised nothing in particular")
	}
}
