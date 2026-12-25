package clients

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"time"
)

var (
	ErrUsenetLogin       = errors.New("the server refused the username or password")
	ErrUsenetUnreachable = errors.New("the server didn't answer at that address")
)

// TestUsenet logs in to the news server and out again.
func TestUsenet(account Usenet) error {
	return testUsenet(account, nil)
}

func testUsenet(account Usenet, config *tls.Config) error {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	address := net.JoinHostPort(account.Host, account.Port)
	conn, err := tls.DialWithDialer(dialer, "tcp", address, config)
	if err != nil {
		return fmt.Errorf("%w (%s)", ErrUsenetUnreachable, address)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	if strings.ContainsAny(account.User+account.Password, "\r\n") {
		return ErrUsenetLogin
	}
	text := textproto.NewConn(conn)
	if _, _, err := text.ReadCodeLine(20); err != nil {
		return fmt.Errorf("%w (%s)", ErrUsenetUnreachable, address)
	}
	text.PrintfLine("AUTHINFO USER %s", account.User)
	code, _, err := text.ReadCodeLine(0)
	if code == 381 {
		text.PrintfLine("AUTHINFO PASS %s", account.Password)
		code, _, err = text.ReadCodeLine(0)
	}
	text.PrintfLine("QUIT")
	if code == 281 {
		return nil
	}
	if err != nil && code == 0 {
		return fmt.Errorf("%w (%s)", ErrUsenetUnreachable, address)
	}
	return ErrUsenetLogin
}
