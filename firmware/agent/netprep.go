package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

// The camera has no CA store and boots with its clock at 1970. TLS needs both fixed.

//go:embed ca-certificates.crt
var caBundle []byte

// rootPool is the embedded CA set, shared by the HTTP client and the WebSocket link.
var rootPool *x509.CertPool

func useEmbeddedRoots() {
	pool := x509.NewCertPool()
	if pool.AppendCertsFromPEM(caBundle) {
		rootPool = pool
		http.DefaultTransport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	}
}

// clientTLS returns a TLS config that trusts the embedded roots, for connections (like the link's
// WebSocket) that do not go through http.DefaultTransport.
func clientTLS() *tls.Config {
	if rootPool == nil {
		return nil
	}
	return &tls.Config{RootCAs: rootPool}
}

// usableDNS replaces a name server address that cannot be real. When the router offers an IPv6 name
// server, the vendor's Wi-Fi daemon writes its first bytes to resolv.conf as an IPv4 address
// (fdb6:d690:... becomes 253.182.214.144), leaving a dead backup behind the router's own address.
func usableDNS(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if ip := net.ParseIP(host).To4(); ip != nil && ip[0] >= 224 { // multicast or reserved
		return "1.1.1.1:53"
	}
	return addr
}

func fixResolver() {
	net.DefaultResolver = &net.Resolver{PreferGo: true,
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, usableDNS(addr))
		}}
}

// syncClock sets the system clock over SNTP. It runs on every start, as the clock that carries the
// time across sleeps drifts.
func syncClock(server string) error {
	c, err := net.DialTimeout("udp", net.JoinHostPort(server, "123"), 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	pkt := make([]byte, 48)
	pkt[0] = 0x23 // v4, client
	if _, err := c.Write(pkt); err != nil {
		return err
	}
	if n, err := c.Read(pkt); err != nil {
		return err
	} else if n < 48 {
		return errors.New("short SNTP reply")
	}
	t := time.Unix(int64(binary.BigEndian.Uint32(pkt[40:]))-2208988800, 0)
	if !clockSet(t) {
		return errors.New("implausible SNTP time")
	}
	tv := syscall.NsecToTimeval(t.UnixNano())
	return syscall.Settimeofday(&tv)
}
