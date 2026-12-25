package host

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// TimeZone returns this computer's zone, such as Europe/Amsterdam.
func TimeZone() string {
	if link, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, zone, ok := strings.Cut(link, "/zoneinfo/"); ok {
			return zone
		}
	}
	if data, err := os.ReadFile("/etc/timezone"); err == nil {
		if zone := strings.TrimSpace(string(data)); zone != "" {
			return zone
		}
	}
	return "Etc/UTC"
}

// LAN returns this computer's address on its network, and that network. Both
// are zero without a connection.
func LAN() (netip.Addr, netip.Prefix) {
	// Connecting a UDP socket sends nothing; it only picks the way out.
	conn, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		return netip.Addr{}, netip.Prefix{}
	}
	defer conn.Close()
	addr := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	interfaces, _ := net.InterfaceAddrs()
	for _, a := range interfaces {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr() == addr {
			return addr, p.Masked()
		}
	}
	return addr, netip.Prefix{}
}

// PortFree reports whether a program could listen on port, for TCP and UDP.
func PortFree(port int) bool {
	address := ":" + strconv.Itoa(port)
	tcp, err := net.Listen("tcp", address)
	if err != nil {
		return false
	}
	tcp.Close()
	udp, err := net.ListenPacket("udp", address)
	if err != nil {
		return false
	}
	udp.Close()
	return true
}
