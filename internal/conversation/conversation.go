// Package conversation is the installer as its user meets it: it asks for the
// answers, shows them together, has them applied, and stays until the result
// works or the user stops.
package conversation

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/media-centaur/prowlarr-stack/internal/answers"
	"github.com/media-centaur/prowlarr-stack/internal/clients"
	"github.com/media-centaur/prowlarr-stack/internal/envfile"
	"github.com/media-centaur/prowlarr-stack/internal/host"
	"github.com/media-centaur/prowlarr-stack/internal/stack"
	"github.com/media-centaur/prowlarr-stack/internal/ui"
)

// Machine is everything the conversation does to, or learns from, the
// computer it runs on.
type Machine struct {
	Docker            func() host.DockerState
	System, User      string
	Shell             func(command string) error
	OtherInstallation func() (container, folder string)
	Home              string
	Drives            func() []host.Place
	Free              func(path string) uint64
	Usable            func(folder string) error
	Locations         func(provider string, byRegion bool) []string
	Resolve           func(host string) (string, error)
	ReadFile          func(path string) (string, error)
	TestUsenet        func(clients.Usenet) error
	Apply             func(*envfile.File) ([]string, error)
	Verify            func(show func(stack.Result)) bool
}

// Conversation holds the state of one run.
type Conversation struct {
	UI *ui.UI
	Machine
	Env *envfile.File
	// Installed: an earlier run got as far as a complete installation.
	Installed bool
	// Address is this computer's, for the browser the user has at hand.
	Address string
	// Command is what the user types to come back.
	Command string
}

// ErrStopped means that the user chose to stop.
var ErrStopped = errors.New("stopped")

// Run holds the whole conversation. With a section it goes straight there.
func (c *Conversation) Run(section answers.Section) error {
	c.UI.Title("Prowlarr stack")
	if !c.Installed {
		c.UI.Say("", "This takes a few minutes. Press Enter to accept a suggestion.", "Nothing is installed until you've seen a summary.", "")
	}
	if err := c.prepare(); err != nil {
		return err
	}
	before := c.Env.Clone()
	if section != "" {
		if err := c.ask(section); err != nil {
			return err
		}
	} else if !c.Installed {
		if err := c.askEverything(); err != nil {
			return err
		}
	}
	for {
		changed := !c.Installed || !c.Env.Equal(before)
		if err := c.summary(changed); err != nil {
			return err
		}
		// Changing something in the summary may have changed the verdict.
		changed = !c.Installed || !c.Env.Equal(before)
		done, err := c.carryOut(changed)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
	}
}

// askEverything asks what has not been answered yet. Each answer is kept as it
// is given, so that an interrupted installation continues where it stopped.
func (c *Conversation) askEverything() error {
	keep := func() error { return c.Env.Save() }
	if !answers.Answered(c.Env, answers.VPN) && !answers.Answered(c.Env, answers.Usenet) {
		c.UI.Heading("How do you want to download?")
		n, err := c.UI.Choose(0, "Torrents   needs a VPN subscription", "Usenet     needs a Usenet account", "Both")
		if err != nil {
			return err
		}
		switch n {
		case 0:
			answers.Decline(c.Env, answers.Usenet)
		case 1:
			answers.Decline(c.Env, answers.VPN)
		}
		if err := keep(); err != nil {
			return err
		}
	}
	for _, s := range answers.Sections {
		if answers.Answered(c.Env, s) {
			continue
		}
		if err := c.ask(s); err != nil {
			return err
		}
		if err := keep(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Conversation) ask(s answers.Section) error {
	switch s {
	case answers.VPN:
		return c.askVPN()
	case answers.Usenet:
		return c.askUsenet()
	case answers.Folders:
		return c.askFolders()
	}
	return c.askSubtitles()
}

// summary shows every answer, and changes them until Enter is pressed.
func (c *Conversation) summary(changed bool) error {
	before := c.Env.Clone()
	for {
		c.UI.Heading("Summary")
		for i, s := range answers.Sections {
			c.UI.Say(fmt.Sprintf("%d  %-10s %s", i+1, s.Title(), answers.Summary(c.Env, s)))
		}
		action := "check that everything works"
		if !c.Installed {
			action = "install"
		} else if changed || !c.Env.Equal(before) {
			action = "apply the changes"
		}
		text, err := c.UI.Ask("Press Enter to "+action+", or type a number to change something", "")
		if err != nil {
			return err
		}
		if text == "" {
			return nil
		}
		n, err := strconv.Atoi(text)
		if err != nil {
			n = 1 + slices.IndexFunc(answers.Sections, func(s answers.Section) bool { return strings.EqualFold(text, s.Title()) })
		}
		if n < 1 || n > len(answers.Sections) {
			c.UI.Say(fmt.Sprintf("Type a number from 1 to %d.", len(answers.Sections)))
			continue
		}
		if err := c.ask(answers.Sections[n-1]); err != nil {
			return err
		}
	}
}

// carryOut applies and verifies. It returns false to show the summary again.
func (c *Conversation) carryOut(changed bool) (bool, error) {
	c.UI.Say("")
	for apply := changed; ; {
		if apply {
			if again, err := c.apply(); err != nil {
				return false, err
			} else if again {
				continue
			}
		}
		if c.Verify(c.show) {
			c.finish()
			return true, nil
		}
		c.UI.Heading("Something isn't working yet.")
		n, err := c.UI.Choose(0, "Try again", "Change an answer", "Stop here")
		if err != nil {
			return false, err
		}
		switch n {
		case 0:
			apply = true
		case 1:
			return false, nil
		case 2:
			return false, ErrStopped
		}
	}
}

// apply reports whether to apply once more, with an answer changed.
func (c *Conversation) apply() (again bool, err error) {
	notes, err := c.Apply(c.Env)
	for _, n := range notes {
		c.UI.Warn(n, "")
	}
	if err == nil {
		c.Installed = true
		return false, nil
	}
	var f *stack.Failure
	if !errors.As(err, &f) {
		return false, err
	}
	c.UI.Fail(f.Text, f.Fix)
	c.UI.Say("")
	options := []string{"Try again"}
	if f.Section != "" {
		options = append(options, "Change your answers about "+map[answers.Section]string{
			answers.VPN: "the VPN", answers.Usenet: "Usenet", answers.Folders: "the folders", answers.Subtitles: "subtitles"}[f.Section])
	}
	if f.Section == answers.VPN {
		options = append(options, "Continue without a VPN; torrent sites can't be searched")
	}
	options = append(options, "Stop here; your answers are saved")
	standard := min(1, len(options)-2)
	n, err := c.UI.Choose(standard, options...)
	switch {
	case err != nil:
		return false, err
	case n == 0:
		return true, nil
	case n == len(options)-1:
		return false, ErrStopped
	case n == 2:
		answers.Decline(c.Env, answers.VPN)
		return true, nil
	}
	return true, c.ask(f.Section)
}

func (c *Conversation) show(r stack.Result) { Show(c.UI, r) }

// Show prints one result of a check.
func Show(u *ui.UI, r stack.Result) {
	switch {
	case r.OK:
		u.OK(r.Text)
	case r.Warning:
		u.Warn(r.Text, r.Detail)
	default:
		u.Fail(r.Text, r.Detail)
	}
}

func (c *Conversation) finish() {
	c.UI.Heading("Ready.")
	for _, page := range stack.Pages(c.Env, c.Address) {
		c.UI.Say(fmt.Sprintf("%-10s %s", page[0], page[1]))
	}
	c.UI.Say("",
		"Next, choose the sites to search: open Search, then Indexers, then Add Indexer.",
		"In Media Centaur, open Settings → Acquisition and accept the prowlarr-stack card.",
		"",
		"To change something later, run "+c.Command)
}
