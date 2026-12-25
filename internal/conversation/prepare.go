package conversation

import (
	"errors"
	"strings"

	"github.com/media-centaur/prowlarr-stack/internal/host"
)

const dockerPage = "https://docs.docker.com/engine/install/"

// Obstacle says what keeps the stack from running here, for a run that can't
// ask. It returns nil when nothing does.
func Obstacle(state host.DockerState) error {
	text := map[host.DockerState]string{
		host.DockerMissing:      "Docker isn't installed. See " + dockerPage,
		host.DockerNoCompose:    "Docker Compose isn't installed. See https://docs.docker.com/compose/install/linux/",
		host.DockerStopped:      "Docker isn't running. Start it with: sudo systemctl enable --now docker",
		host.DockerNotPermitted: "This account isn't allowed to use Docker. Allow it with: sudo usermod -aG docker $USER, then restart the computer",
		host.DockerNeedsRestart: "Docker was set up after you logged in. Restart the computer first",
		host.DockerIsPodman:     "This computer has Podman in place of Docker, and the stack doesn't work with it. See " + dockerPage,
		host.DockerRootless:     "Docker runs in rootless mode here, and the VPN doesn't work with that. See " + dockerPage,
		host.NoUserServices:     "This account has no background services here. Log in as this user directly instead of with su or sudo",
	}[state]
	if text == "" {
		return nil
	}
	return errors.New(text)
}

// prepare gets Docker working, with the user's permission for each change.
func (c *Conversation) prepare() error {
	tried := map[host.DockerState]bool{}
	for {
		state := c.Docker()
		if state == host.DockerReady {
			break
		}
		remedy := host.Remedy(state, c.System, c.User)
		headline := map[host.DockerState]string{
			host.DockerMissing:      "The stack runs in Docker, which isn't installed yet.",
			host.DockerNoCompose:    "Docker is installed, but its Compose part is missing.",
			host.DockerStopped:      "Docker is installed, but it isn't running.",
			host.DockerNotPermitted: "Docker is installed, but this account isn't allowed to use it.",
		}[state]
		if headline == "" {
			return Obstacle(state)
		}
		c.UI.Fail(headline, "")
		c.UI.Say("")
		if remedy == nil || tried[state] {
			page := dockerPage
			if state == host.DockerNoCompose {
				page = "https://docs.docker.com/compose/install/linux/"
			}
			c.UI.Say("Follow the steps for your system: " + page)
			if _, err := c.UI.Ask("Press Enter when that's done", ""); err != nil {
				return err
			}
			continue
		}
		tried[state] = true
		c.UI.Say("These commands fix that. They ask for your password.", "")
		for _, command := range remedy {
			c.UI.Say("    " + command)
		}
		c.UI.Say("")
		n, err := c.UI.Choose(0, "Run them for me", "I'll do it myself")
		if err != nil {
			return err
		}
		if n == 0 {
			for _, command := range remedy {
				if err := c.Shell(command); err != nil {
					c.UI.Fail("This command didn't work: "+command, "")
					break
				}
			}
		} else if _, err := c.UI.Ask("Press Enter when that's done", ""); err != nil {
			return err
		}
		// Permission is read at login, by this terminal and by the service that
		// starts the stack alike.
		if strings.Contains(strings.Join(remedy, " "), "usermod") {
			if now := c.Docker(); now == host.DockerNotPermitted || now == host.DockerNeedsRestart {
				c.UI.Heading("Restart the computer now.")
				c.UI.Say("Then run this to continue:", "", "    "+c.Command)
				return ErrStopped
			}
		}
	}
	if container, folder := c.OtherInstallation(); container != "" {
		if folder == "" {
			return errors.New("Docker already has a program called " + container + ", from outside this stack. Remove it first: docker rm -f " + container)
		}
		return errors.New("a stack from " + folder + " already runs on this computer. Use that one, or remove it first")
	}
	if !c.Installed {
		c.UI.OK("This computer is ready")
	}
	return nil
}
