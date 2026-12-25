package wireguard

import (
	"encoding/base64"
	"errors"
	"testing"
)

func key(b byte) string {
	k := make([]byte, 32)
	k[0] = b
	return base64.StdEncoding.EncodeToString(k)
}

func TestParseReadsAProviderFile(t *testing.T) {
	c, err := Parse("[Interface]\r\n# Key for laptop\r\nPrivateKey = " + key(1) + "\r\nAddress = 10.64.0.2/32,fc00::2/128\r\nDNS = 10.64.0.1\r\n\r\n[Peer]\r\nPublicKey = " + key(2) + "\r\nPresharedKey=" + key(3) + "\r\nAllowedIPs = 0.0.0.0/0,::/0\r\nEndpoint = 203.0.113.5:51820\r\n")
	if err != nil {
		t.Fatal(err)
	}
	want := Config{PrivateKey: key(1), PresharedKey: key(3), Addresses: "10.64.0.2/32", PublicKey: key(2), EndpointHost: "203.0.113.5", EndpointPort: "51820"}
	if c != want {
		t.Errorf("got %+v", c)
	}
}

func TestParseAddsAMissingPrefix(t *testing.T) {
	c, _ := Parse("[Interface]\nPrivateKey=" + key(1) + "\nAddress=10.2.0.2\n")
	if c.Addresses != "10.2.0.2/32" {
		t.Errorf("got %q", c.Addresses)
	}
}

func TestParseSaysWhatIsWrong(t *testing.T) {
	for text, want := range map[string]error{
		"client\nremote vpn.example.com 1194\n<ca>\n": ErrOpenVPN,
		"[Interface]\nAddress = 10.0.0.2/32\n":        ErrNoKey,
		"[Interface]\nPrivateKey = short\n":           ErrBadKey,
		"hello":                                       ErrNoKey,
	} {
		if _, err := Parse(text); !errors.Is(err, want) {
			t.Errorf("%q: got %v, want %v", text, err, want)
		}
	}
}
