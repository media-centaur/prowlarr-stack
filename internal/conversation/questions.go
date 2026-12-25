package conversation

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/stack"
	"github.com/media-centaur/prowlarr-stack/internal/wireguard"
)

const vpnGuide = "https://github.com/media-centaur/prowlarr-stack/blob/main/docs/providers.md"

func (c *Conversation) askVPN() error {
	c.UI.Heading("Your VPN")
	c.UI.Say(
		"Download the WireGuard file from your VPN provider's website.",
		"Need help? "+vpnGuide,
		"Drag the file into this window, or paste your key. Press Enter to go without a VPN.")
	config, source, err := c.askWireGuard()
	if err != nil {
		return err
	}
	if config.PrivateKey == "" {
		answers.Decline(c.Env, answers.VPN)
		c.UI.Say("No VPN. Torrent sites can't be searched until you add one.")
		return nil
	}
	provider, err := c.askProvider(config, source)
	if err != nil {
		return err
	}
	routed := c.Env.Get(answers.DownloadsVPN)
	place := c.Env.Get(provider.Location)
	if c.Env.Get(answers.Provider) != provider.Slug {
		place = ""
	}
	answers.Decline(c.Env, answers.VPN)
	c.Env.Set(answers.PrivateKey, config.PrivateKey)

	if provider.Slug == answers.Custom {
		ip, err := c.Resolve(config.EndpointHost)
		if err != nil {
			return fmt.Errorf("the VPN server %s in your file can't be found: %w", config.EndpointHost, err)
		}
		c.Env.Set(answers.EndpointIP, ip)
		c.Env.Set(answers.EndpointPort, config.EndpointPort)
		c.Env.Set(answers.ServerKey, config.PublicKey)
	}
	if config.Addresses == "" && (provider.Address || provider.Slug == answers.Custom) {
		if config.Addresses, err = c.askChecked("The address that came with the key, such as 10.64.222.21/32", "", answers.Addresses); err != nil {
			return err
		}
	}
	if config.PresharedKey == "" && provider.Preshared {
		if config.PresharedKey, err = c.askChecked("The preshared key that came with it", "", answers.PresharedKey); err != nil {
			return err
		}
	}
	c.Env.Set(answers.Addresses, config.Addresses)
	c.Env.Set(answers.PresharedKey, config.PresharedKey)
	// Last, because it is what marks the section as answered.
	c.Env.Set(answers.Provider, provider.Slug)

	if provider.Slug != answers.Custom {
		if place, err = c.askPlace(provider, place); err != nil {
			return err
		}
		c.Env.Set(provider.Location, place)
	}

	c.UI.Heading("Should the downloads go through the VPN too? Your searches always do.")
	standard := 0
	if routed == "1" {
		standard = 1
	}
	n, err := c.UI.Choose(standard,
		"No    faster; the people you share with can see your address",
		"Yes   hides your address; usually slower")
	if err != nil {
		return err
	}
	c.Env.Set(answers.DownloadsVPN, fmt.Sprint(n))
	return nil
}

// askWireGuard returns an empty configuration when there is none to give.
func (c *Conversation) askWireGuard() (config wireguard.Config, source string, err error) {
	for {
		text, err := c.UI.Ask("File or key", "")
		if err != nil {
			return config, "", err
		}
		switch {
		case text == "":
			return wireguard.Config{}, "", nil
		case wireguard.ValidKey(text):
			c.UI.OK("That's a WireGuard key")
			return wireguard.Config{PrivateKey: text}, "", nil
		case strings.HasPrefix(text, "["):
			// The text of the file, pasted.
			source = text + "\n" + strings.Join(c.UI.Rest(), "\n")
		case !looksLikeFile(text):
			c.UI.Say("That's not a WireGuard key: a key has 44 characters and ends with =.")
			continue
		default:
			path := c.path(text)
			content, err := c.ReadFile(path)
			if err != nil {
				c.UI.Say("There's no file at " + path + " that this account can read.")
				continue
			}
			source = filepath.Base(path) + "\n" + content
		}
		config, err := wireguard.Parse(source)
		if err != nil {
			c.UI.Say("That doesn't work: " + err.Error() + ".")
			continue
		}
		c.UI.OK("Read your key")
		return config, source, nil
	}
}

func looksLikeFile(text string) bool {
	return strings.ContainsAny(text[:1], "/~'\".") || strings.HasPrefix(text, "file:") || strings.HasSuffix(strings.TrimRight(text, `'" `), ".conf")
}

// path undoes what terminals do to a file that is dragged into them.
func (c *Conversation) path(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 1 && (text[0] == '\'' || text[0] == '"') && text[len(text)-1] == text[0] {
		text = text[1 : len(text)-1]
	} else if after, ok := strings.CutPrefix(text, "file://"); ok {
		if plain, err := url.PathUnescape(after); err == nil {
			text = plain
		}
	} else {
		text = strings.ReplaceAll(text, `\`, "")
	}
	if text == "~" || strings.HasPrefix(text, "~/") {
		text = c.Home + text[1:]
	}
	return text
}

func (c *Conversation) askProvider(config wireguard.Config, source string) (answers.VPNProvider, error) {
	var names []string
	for _, p := range answers.Providers {
		names = append(names, p.Name)
	}
	guess := -1
	if p, ok := answers.RecogniseProvider(source); ok {
		guess = slices.IndexFunc(answers.Providers, func(q answers.VPNProvider) bool { return q.Slug == p.Slug })
	}
	for {
		c.UI.Heading("Which VPN is it?")
		n, err := c.UI.Choose(guess, append(names, "Another one")...)
		if err != nil {
			return answers.VPNProvider{}, err
		}
		if n < len(answers.Providers) {
			return answers.Providers[n], nil
		}
		if config.EndpointHost != "" && config.PublicKey != "" {
			return answers.VPNProvider{Slug: answers.Custom, Location: answers.Countries}, nil
		}
		c.UI.Say("For another VPN, a key alone isn't enough. Its WireGuard file is needed.")
		if config, source, err = c.askWireGuard(); err != nil {
			return answers.VPNProvider{}, err
		}
		if config.PrivateKey == "" {
			return answers.VPNProvider{}, ErrStopped
		}
	}
}

func (c *Conversation) askPlace(p answers.VPNProvider, standard string) (string, error) {
	word := "country"
	if p.Location == answers.Regions {
		word = "region"
	}
	c.UI.Heading("Which " + word + " should the VPN connect through?")
	c.UI.Say("One close to you is usually fastest. Type ? to see them all.")
	known := c.Locations(p.Slug, p.Location == answers.Regions)
	if standard == "" && (known == nil || slices.Contains(known, "Netherlands")) {
		standard = "Netherlands"
	}
	for {
		text, err := c.UI.Ask(strings.ToUpper(word[:1])+word[1:], standard)
		if err != nil {
			return "", err
		}
		if text == "?" {
			c.UI.Say(wrap(known, 72)...)
			continue
		}
		if text == "" {
			continue
		}
		if known == nil {
			return text, nil
		}
		if place, wrong := match(text, known); wrong == "" {
			return place, nil
		} else if close := similar(wrong, known); len(close) > 0 {
			c.UI.Say(p.Name + " has no servers in " + wrong + ". Did you mean " + strings.Join(close, " or ") + "?")
		} else {
			c.UI.Say(p.Name + " has no servers in " + wrong + ". Type ? to see where it does.")
		}
	}
}

// match finds each comma-separated place in known, whatever its capitals.
func match(text string, known []string) (places, wrong string) {
	var out []string
	for _, want := range strings.Split(text, ",") {
		want = strings.TrimSpace(want)
		i := slices.IndexFunc(known, func(k string) bool { return strings.EqualFold(k, want) })
		if i < 0 {
			return "", want
		}
		out = append(out, known[i])
	}
	return strings.Join(out, ","), ""
}

func similar(text string, known []string) []string {
	var out []string
	start := strings.ToLower(text)
	start = start[:min(3, len(start))]
	for _, k := range known {
		if strings.HasPrefix(strings.ToLower(k), start) && len(out) < 3 {
			out = append(out, k)
		}
	}
	return out
}

func wrap(words []string, width int) []string {
	var lines []string
	line := ""
	for _, w := range words {
		if line != "" && len(line)+len(w)+2 > width {
			lines = append(lines, line+",")
			line = ""
		}
		if line != "" {
			line += ", "
		}
		line += w
	}
	return append(lines, line)
}

// askChecked repeats a question until the answer meets the rule for its key.
func (c *Conversation) askChecked(prompt, standard, key string) (string, error) {
	i := slices.IndexFunc(answers.All, func(a answers.Answer) bool { return a.Key == key })
	for {
		text, err := c.UI.Ask(prompt, standard)
		if err != nil {
			return "", err
		}
		if text == "" {
			continue
		}
		if check := answers.All[i].Check; check != nil {
			if err := check(text); err != nil {
				c.UI.Say("That doesn't work: " + err.Error() + ".")
				continue
			}
		}
		return text, nil
	}
}

func (c *Conversation) askUsenet() error {
	before := c.Env.Clone()
	c.UI.Heading("Your Usenet account")
	c.UI.Say("Your Usenet provider's website or welcome email has these.", "Press Enter to go without Usenet.")
	for {
		text, err := c.UI.Ask("Server address, such as news.example.com", before.Get(answers.UsenetHost))
		if err != nil {
			return err
		}
		if text == "" || strings.EqualFold(text, "none") {
			answers.Decline(c.Env, answers.Usenet)
			return nil
		}
		server, port, _ := strings.Cut(text, ":")
		if port == "" {
			if port = before.Get(answers.UsenetPort); port == "" {
				port = "563"
			}
		}
		if i := slices.IndexFunc(answers.All, func(a answers.Answer) bool { return a.Key == answers.UsenetHost }); answers.All[i].Check(server) != nil {
			c.UI.Say("Type the server's address only, such as news.example.com.")
			continue
		}
		user, err := c.UI.Ask("Username", before.Get(answers.UsenetUser))
		if err != nil {
			return err
		}
		password, err := c.UI.Secret("Password (nothing appears as you type)")
		if err != nil {
			return err
		}
		c.Env.Set(answers.UsenetHost, server)
		c.Env.Set(answers.UsenetPort, port)
		c.Env.Set(answers.UsenetUser, user)
		c.Env.Set(answers.UsenetPass, password)

		c.UI.Step("Logging in")
		err = c.TestUsenet(stack.Account(c.Env))
		if err == nil {
			c.UI.OK("Logged in to your Usenet account")
			return nil
		}
		c.UI.Fail("That didn't work: "+err.Error()+".", "")
		n, err := c.UI.Choose(0, "Try again", "Keep these answers anyway", "Go without Usenet")
		if err != nil {
			return err
		}
		switch n {
		case 1:
			return nil
		case 2:
			answers.Decline(c.Env, answers.Usenet)
			return nil
		}
		before = c.Env.Clone()
	}
}

func (c *Conversation) askFolders() error {
	c.UI.Heading("Where should downloads go?")
	home := filepath.Join(c.Home, "Videos")
	type option struct{ label, place string }
	options := []option{{"Your Videos folder", home}}
	best, most := 0, c.Free(home)
	labels := []string{fmt.Sprintf("Your Videos folder   %s free", size(most))}
	for _, d := range c.Drives() {
		options = append(options, option{d.Path, d.Path})
		labels = append(labels, fmt.Sprintf("%s   %s free", d.Path, size(d.Free)))
		if d.Free > most {
			best, most = len(options)-1, d.Free
		}
	}
	current := ""
	if answers.Answered(c.Env, answers.Folders) {
		current = c.Env.Get(answers.CompletedDir)
		options = append(options, option{"", ""})
		labels = append(labels, "Keep "+current)
		best = len(options) - 1
	}
	labels = append(labels, "Somewhere else")
	for {
		n, err := c.UI.Choose(best, labels...)
		if err != nil {
			return err
		}
		if n < len(options) && options[n].place == "" {
			return nil
		}
		downloads, completed := "", ""
		if n < len(options) {
			downloads, completed = filepath.Join(options[n].place, "downloads"), filepath.Join(options[n].place, "completed")
		} else if downloads, completed, err = c.askOtherFolders(); err != nil {
			return err
		}
		if !c.makeUsable(downloads, completed) {
			c.UI.Say("Choose another place.")
			continue
		}
		c.Env.Set(answers.DownloadsDir, downloads)
		c.Env.Set(answers.CompletedDir, completed)
		c.UI.OK("Finished files go to " + completed)
		return nil
	}
}

func (c *Conversation) askOtherFolders() (downloads, completed string, err error) {
	c.UI.Say("Type the full name of each folder. New ones are created.")
	for {
		if completed, err = c.askFolder("Finished files", ""); err != nil {
			return
		}
		if downloads, err = c.askFolder("Downloads in progress", filepath.Join(filepath.Dir(completed), "downloads")); err != nil {
			return
		}
		if downloads != completed {
			return
		}
		c.UI.Say("These must be two different folders.")
	}
}

func (c *Conversation) askFolder(prompt, standard string) (string, error) {
	for {
		text, err := c.UI.Ask(prompt, standard)
		if err != nil {
			return "", err
		}
		if text == "" {
			continue
		}
		folder := c.path(text)
		if err := answers.CheckFolder(folder); err != nil {
			c.UI.Say("That doesn't work: " + err.Error() + ".")
			continue
		}
		return filepath.Clean(folder), nil
	}
}

// makeUsable creates the folders, with the administrator's help if the user
// agrees to it.
func (c *Conversation) makeUsable(folders ...string) bool {
	var refused []string
	for _, f := range folders {
		if err := c.Usable(f); err != nil {
			c.UI.Fail(err.Error(), "")
			refused = append(refused, "'"+strings.ReplaceAll(f, "'", `'\''`)+"'")
		}
	}
	if len(refused) == 0 {
		return true
	}
	command := "sudo install -d -o " + c.User + " " + strings.Join(refused, " ")
	c.UI.Say("This command gives them to your account. It asks for your password.", "", "    "+command, "")
	n, err := c.UI.Choose(0, "Run it for me", "Choose another place")
	if err != nil || n == 1 {
		return false
	}
	if c.Shell(command) != nil {
		return false
	}
	return !slices.ContainsFunc(folders, func(f string) bool { return c.Usable(f) != nil })
}

func size(bytes uint64) string {
	if bytes >= 1e12 {
		return fmt.Sprintf("%.1f TB", float64(bytes)/1e12)
	}
	return fmt.Sprintf("%d GB", bytes/1e9)
}

func (c *Conversation) askSubtitles() error {
	c.UI.Heading("Subtitles")
	c.UI.Say("Which languages? Use short codes: en for English, nl for Dutch, or en,nl for both.")
	standard := c.Env.Get(answers.Languages)
	prompt := "Languages, or Enter for none"
	if standard != "" {
		prompt = "Languages, or none"
	}
	for {
		text, err := c.UI.Ask(prompt, standard)
		if err != nil {
			return err
		}
		text = strings.ReplaceAll(text, " ", "")
		if text == "" || strings.EqualFold(text, "none") {
			answers.Decline(c.Env, answers.Subtitles)
			return nil
		}
		if err := answers.CheckLanguages(text); err != nil {
			c.UI.Say("That doesn't work: " + err.Error() + ".")
			continue
		}
		c.Env.Set(answers.Languages, text)
		return nil
	}
}
