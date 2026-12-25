// Package clients edits the settings files of qBittorrent and SABnzbd. Both
// programs read theirs at start and rewrite it when they stop, so an edit only
// lasts when it is made while they are stopped.
package clients

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"os"
	"regexp"
	"strings"
)

const passwordKey = `WebUI\Password_PBKDF2`

// SetQBittorrent gives qBittorrent its password and, when it is not the usual
// one, its port for other people's connections.
func SetQBittorrent(conf, password, torrentPort string) error {
	return edit(conf, func(text string) (string, error) {
		if !passwordMatches(text, password) {
			hash, err := hashPassword(password)
			if err != nil {
				return "", err
			}
			text = setIn(text, "Preferences", passwordKey, `"`+hash+`"`)
		}
		if torrentPort != "" && torrentPort != "6881" {
			text = setIn(text, "BitTorrent", `Session\Port`, torrentPort)
		}
		return text, nil
	})
}

func derive(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha512.New, password, salt, 100000, 64)
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	digest, err := derive(password, salt)
	if err != nil {
		return "", err
	}
	b := base64.StdEncoding
	return "@ByteArray(" + b.EncodeToString(salt) + ":" + b.EncodeToString(digest) + ")", nil
}

var hashPattern = regexp.MustCompile(`(?m)^WebUI\\Password_PBKDF2="?@ByteArray\(([^:]+):([^)]+)\)"?\r?$`)

func passwordMatches(text, password string) bool {
	m := hashPattern.FindStringSubmatch(text)
	if m == nil {
		return false
	}
	salt, err1 := base64.StdEncoding.DecodeString(m[1])
	want, err2 := base64.StdEncoding.DecodeString(m[2])
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := derive(password, salt)
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// setIn sets key in an INI section, adding whichever of the two is missing.
func setIn(text, section, key, value string) string {
	lines := strings.Split(text, "\n")
	at := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "["+section+"]" {
			at = i
			continue
		}
		if at >= 0 && strings.HasPrefix(trimmed, "[") {
			break
		}
		if at >= 0 && strings.HasPrefix(line, key+"=") {
			lines[i] = key + "=" + value
			return strings.Join(lines, "\n")
		}
	}
	if at < 0 {
		return strings.TrimRight(text, "\n") + "\n\n[" + section + "]\n" + key + "=" + value + "\n"
	}
	lines = append(lines[:at+1], append([]string{key + "=" + value}, lines[at+1:]...)...)
	return strings.Join(lines, "\n")
}

// Usenet is the account SABnzbd downloads with.
type Usenet struct {
	Host, Port, User, Password, Connections string
}

// SetSABnzbd gives SABnzbd its key and account, and the settings the stack
// depends on. Only keys already in the file are changed; the seed has them all.
//
// Finished jobs are assembled in .staging and moved into the completed folder
// by a script, so that no half-finished job is ever seen there. pp=3 is
// repair, unpack and delete: SABnzbd's own default never unpacks. SABnzbd
// refuses requests under a name it does not know, and Prowlarr calls it
// "sabnzbd".
func SetSABnzbd(ini, apiKey string, account Usenet) error {
	misc := map[string]string{"api_key": apiKey, "complete_dir": "/downloads/completed/.staging", "script_dir": "/config/scripts"}
	category := map[string]string{"script": "move-finished.sh", "pp": "3"}
	server := map[string]string{"host": account.Host, "port": account.Port, "username": account.User, "password": quoteINI(account.Password), "connections": account.Connections}
	return edit(ini, func(text string) (string, error) {
		lines := strings.Split(text, "\n")
		var values map[string]string
		inMisc := false
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "[[") {
				inMisc = false
				values = category
				if strings.HasPrefix(trimmed, "[[server") {
					values = server
				}
				continue
			}
			if strings.HasPrefix(trimmed, "[") {
				inMisc = trimmed == "[misc]"
				values = nil
				if inMisc {
					values = misc
				}
				continue
			}
			name, old, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key := strings.TrimSpace(name)
			if inMisc && key == "host_whitelist" {
				lines[i] = name + "= " + listWith(old, "sabnzbd")
			} else if v, ok := values[key]; ok {
				lines[i] = name + "= " + v
			}
		}
		return strings.Join(lines, "\n"), nil
	})
}

// quoteINI protects what configobj, which reads this file, would cut off or
// split: comments, lists and edge spaces.
func quoteINI(v string) string {
	if !strings.ContainsAny(v, `#,"'`) && v == strings.TrimSpace(v) {
		return v
	}
	if !strings.Contains(v, `"`) {
		return `"` + v + `"`
	}
	if !strings.Contains(v, `'`) {
		return `'` + v + `'`
	}
	return `"""` + v + `"""`
}

// listWith is a configobj list with member in it. A trailing comma is what
// makes a single item a list.
func listWith(value, member string) string {
	var items []string
	present := false
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
			present = present || strings.EqualFold(item, member)
		}
	}
	if !present {
		items = append(items, member)
	}
	if len(items) == 1 {
		return items[0] + ","
	}
	return strings.Join(items, ", ")
}

func edit(path string, change func(string) (string, error)) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text, err := change(string(data))
	if err != nil {
		return err
	}
	if text != string(data) {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	return os.Chmod(path, 0o600)
}
