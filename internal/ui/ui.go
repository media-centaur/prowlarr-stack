// Package ui is the conversation's terminal: plain lines and numbered choices,
// so that it works over SSH, in a screen reader and without colour.
package ui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// ErrClosed means that there is nobody to answer.
var ErrClosed = errors.New("the input was closed")

// UI is a terminal, or a script of answers in a test.
type UI struct {
	In    io.Reader
	Out   io.Writer
	Color bool
	saved *term.State
}

// Terminal returns the UI on this process's own terminal.
func Terminal() *UI {
	color := term.IsTerminal(int(os.Stdout.Fd())) && os.Getenv("NO_COLOR") == ""
	return &UI{In: os.Stdin, Out: os.Stdout, Color: color}
}

func (u *UI) paint(code, text string) string {
	if !u.Color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// Title starts the conversation.
func (u *UI) Title(text string) { fmt.Fprintf(u.Out, "\n%s\n", u.paint("1", text)) }

// Heading starts a new subject.
func (u *UI) Heading(text string) { fmt.Fprintf(u.Out, "\n%s\n", u.paint("1", text)) }

// Say prints lines of plain text.
func (u *UI) Say(lines ...string) {
	for _, l := range lines {
		if l == "" {
			fmt.Fprintln(u.Out)
			continue
		}
		fmt.Fprintf(u.Out, "  %s\n", l)
	}
}

// Step says that something has started.
func (u *UI) Step(text string) { fmt.Fprintf(u.Out, "  %s %s\n", u.paint("2", "…"), text) }

// OK says that something worked.
func (u *UI) OK(text string) { fmt.Fprintf(u.Out, "  %s %s\n", u.paint("32", "✓"), text) }

// Fail says that something did not work, and what to do about it.
func (u *UI) Fail(text, detail string) {
	fmt.Fprintf(u.Out, "  %s %s\n", u.paint("31", "✗"), text)
	u.detail(detail)
}

// Warn says something that needs attention.
func (u *UI) Warn(text, detail string) {
	fmt.Fprintf(u.Out, "  %s %s\n", u.paint("33", "!"), text)
	u.detail(detail)
}

func (u *UI) detail(text string) {
	if text != "" {
		fmt.Fprintf(u.Out, "    %s\n", text)
	}
}

// line reads one line, a byte at a time so that nothing typed ahead is lost to
// a prompt that reads differently.
func (u *UI) line() (string, error) {
	var b []byte
	one := make([]byte, 1)
	for {
		n, err := u.In.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimRight(string(b), "\r"), nil
			}
			b = append(b, one[0])
		}
		if err != nil {
			if len(b) > 0 {
				return string(b), nil
			}
			return "", ErrClosed
		}
	}
}

// Ask reads a line. Enter alone gives the default.
func (u *UI) Ask(prompt, standard string) (string, error) {
	if standard != "" {
		prompt += " [" + standard + "]"
	}
	fmt.Fprintf(u.Out, "  %s: ", prompt)
	text, err := u.line()
	if err != nil {
		fmt.Fprintln(u.Out)
		return "", err
	}
	if text = strings.TrimSpace(text); text == "" {
		return standard, nil
	}
	return text, nil
}

// Secret reads a line without showing it.
func (u *UI) Secret(prompt string) (string, error) {
	fmt.Fprintf(u.Out, "  %s: ", prompt)
	f, ok := u.In.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return u.line()
	}
	u.saved, _ = term.GetState(int(f.Fd()))
	text, err := term.ReadPassword(int(f.Fd()))
	u.saved = nil
	fmt.Fprintln(u.Out)
	if err != nil {
		return "", ErrClosed
	}
	return strings.TrimSpace(string(text)), nil
}

// Restore makes typing visible again after an interruption.
func (u *UI) Restore() {
	if f, ok := u.In.(*os.File); ok && u.saved != nil {
		term.Restore(int(f.Fd()), u.saved)
	}
}

// Rest reads the lines that were pasted along with the last one.
func (u *UI) Rest() []string {
	var out []string
	for u.waiting() {
		l, err := u.line()
		if err != nil {
			break
		}
		out = append(out, l)
	}
	return out
}

func (u *UI) waiting() bool {
	switch in := u.In.(type) {
	case *os.File:
		fds := []unix.PollFd{{Fd: int32(in.Fd()), Events: unix.POLLIN}}
		n, _ := unix.Poll(fds, 300)
		return n > 0 && fds[0].Revents&unix.POLLIN != 0
	case interface{ Waiting() bool }:
		return in.Waiting()
	}
	return false
}

// Choose offers numbered options and returns the index of the chosen one.
// standard is the one Enter picks, or -1 when there is none.
func (u *UI) Choose(standard int, options ...string) (int, error) {
	for i, o := range options {
		u.Say(fmt.Sprintf("%d  %s", i+1, o))
	}
	preset := ""
	if standard >= 0 {
		preset = strconv.Itoa(standard + 1)
	}
	for {
		text, err := u.Ask("Choose", preset)
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		u.Say(fmt.Sprintf("Type a number from 1 to %d.", len(options)))
	}
}
