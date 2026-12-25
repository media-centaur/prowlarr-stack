// Package wireguard reads the configuration file a VPN provider hands out.
package wireguard

import (
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"strings"
)

// Config is what the stack needs from a provider's file.
type Config struct {
	PrivateKey   string
	PresharedKey string
	Addresses    string // comma-separated, IPv4 only when the file has any
	PublicKey    string // the server's
	EndpointHost string
	EndpointPort string
}

// ValidKey reports whether s is a WireGuard key: 32 bytes in base64.
func ValidKey(s string) bool {
	b, err := base64.StdEncoding.DecodeString(s)
	return err == nil && len(b) == 32 && len(s) == 44
}

// ValidAddresses reports whether s is a comma-separated list of addresses with
// a prefix length, such as 10.64.0.2/32.
func ValidAddresses(s string) bool {
	for _, a := range strings.Split(s, ",") {
		if _, err := netip.ParsePrefix(strings.TrimSpace(a)); err != nil {
			return false
		}
	}
	return s != ""
}

var (
	ErrOpenVPN = errors.New("this is an OpenVPN file. Choose WireGuard on your provider's website and download that one")
	ErrNoKey   = errors.New("there is no private key in this file. Some websites show it only once: create a new file and use that one")
	ErrBadKey  = errors.New("the private key in this file is damaged. Download the file again")
)

// Parse reads the text of a WireGuard file.
func Parse(text string) (Config, error) {
	var c Config
	var addresses []string
	section := ""
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Trim(line, "[]"))
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch section + "." + strings.ToLower(strings.TrimSpace(key)) {
		case "interface.privatekey":
			c.PrivateKey = value
		case "interface.address":
			for _, a := range strings.Split(value, ",") {
				addresses = append(addresses, withPrefix(strings.TrimSpace(a)))
			}
		case "peer.publickey":
			c.PublicKey = value
		case "peer.presharedkey":
			c.PresharedKey = value
		case "peer.endpoint":
			if host, port, err := net.SplitHostPort(value); err == nil {
				c.EndpointHost, c.EndpointPort = host, port
			}
		}
	}
	if c.PrivateKey == "" {
		if strings.Contains(text, "<ca>") || strings.Contains(text, "\nremote ") || strings.HasPrefix(text, "client") {
			return Config{}, ErrOpenVPN
		}
		return Config{}, ErrNoKey
	}
	if !ValidKey(c.PrivateKey) || (c.PresharedKey != "" && !ValidKey(c.PresharedKey)) {
		return Config{}, ErrBadKey
	}
	c.Addresses = strings.Join(preferIPv4(addresses), ",")
	return c, nil
}

func withPrefix(a string) string {
	if addr, err := netip.ParseAddr(a); err == nil {
		return netip.PrefixFrom(addr, addr.BitLen()).String()
	}
	return a
}

// preferIPv4 drops IPv6 addresses when there is an IPv4 one: the tunnel only
// needs one, and Docker networks have no IPv6 by default.
func preferIPv4(addresses []string) []string {
	var v4 []string
	for _, a := range addresses {
		if p, err := netip.ParsePrefix(a); err == nil && p.Addr().Is4() {
			v4 = append(v4, a)
		}
	}
	if len(v4) > 0 {
		return v4
	}
	return addresses
}
