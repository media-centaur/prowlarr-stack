package clients

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

// newsServer answers logins the way a news server does.
func newsServer(t *testing.T) (string, string) {
	t.Helper()
	borrowed := httptest.NewUnstartedServer(nil)
	borrowed.StartTLS()
	certificate := borrowed.TLS.Certificates[0]
	borrowed.Close()
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{certificate}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprint(c, "200 welcome\r\n")
				lines := bufio.NewScanner(c)
				for lines.Scan() {
					switch line := lines.Text(); {
					case strings.HasPrefix(line, "AUTHINFO USER"):
						fmt.Fprint(c, "381 password\r\n")
					case line == "AUTHINFO PASS right":
						fmt.Fprint(c, "281 ok\r\n")
					case strings.HasPrefix(line, "AUTHINFO PASS"):
						fmt.Fprint(c, "481 no\r\n")
					case line == "QUIT":
						return
					}
				}
			}()
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	return host, port
}

func TestUsenetLogin(t *testing.T) {
	host, port := newsServer(t)
	insecure := &tls.Config{InsecureSkipVerify: true}
	if err := testUsenet(Usenet{Host: host, Port: port, User: "u", Password: "right"}, insecure); err != nil {
		t.Error(err)
	}
	if err := testUsenet(Usenet{Host: host, Port: port, User: "u", Password: "wrong"}, insecure); !errors.Is(err, ErrUsenetLogin) {
		t.Errorf("got %v", err)
	}
	if err := testUsenet(Usenet{Host: "127.0.0.1", Port: "1", User: "u"}, insecure); !errors.Is(err, ErrUsenetUnreachable) {
		t.Errorf("got %v", err)
	}
}
