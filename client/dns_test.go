//go:build client
// +build client

package main

import (
	"context"
	"encoding/binary"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestNormalizeDNSServer(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"223.5.5.5", "223.5.5.5:53", true},
		{" 8.8.8.8:5353 ", "8.8.8.8:5353", true},
		{"2400:3200::1", "[2400:3200::1]:53", true},
		{"[2400:3200::1]:5353", "[2400:3200::1]:5353", true},
		{"https://dns.alidns.com/dns-query", "", false},
		{"tls://223.5.5.5:853", "", false},
		{"quic://dns.adguard.com", "", false},
		{"dhcp://wlan0", "", false},
		{"system", "", false},
		{"dns.google", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeDNSServer(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("normalizeDNSServer(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestBuildDNSServerList(t *testing.T) {
	got := buildDNSServerList(
		[]string{"1.2.3.4", "https://doh.example/dns-query", "223.5.5.5"},
		[]string{"114.114.114.114", "1.2.3.4:53", "tls://223.5.5.5:853", "9.9.9.9:5353"},
	)
	want := []string{
		"1.2.3.4:53",
		"223.5.5.5:53",
		"114.114.114.114:53",
		"9.9.9.9:5353",
		"119.29.29.29:53",
		"8.8.8.8:53",
		"1.1.1.1:53",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildDNSServerList() = %v, want %v", got, want)
	}
}

// startMockDNSServer 启动最小 UDP DNS 服务器，对所有 A 查询返回 127.0.0.1。
func startMockDNSServer(t *testing.T) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock dns: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			// 定位 Question 结尾
			i := 12
			for i < n && buf[i] != 0 {
				i += int(buf[i]) + 1
			}
			if i+5 > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(buf[i+1 : i+3])
			qEnd := i + 5

			resp := make([]byte, 0, qEnd+16)
			resp = append(resp, buf[:qEnd]...)
			// QR=1, AA=1, RD=copy, RA=1, RCODE=0
			resp[2] = 0x84 | (buf[2] & 0x01)
			resp[3] = 0x80
			binary.BigEndian.PutUint16(resp[4:6], 1) // QDCOUNT
			if qtype == 1 {                          // Type A
				binary.BigEndian.PutUint16(resp[6:8], 1) // ANCOUNT
				resp = append(resp, 0xc0, 0x0c)          // pointer to question name
				resp = append(resp, 0x00, 0x01)          // TYPE A
				resp = append(resp, 0x00, 0x01)          // CLASS IN
				resp = append(resp, 0x00, 0x00, 0x00, 60)
				resp = append(resp, 0x00, 0x04)
				resp = append(resp, 127, 0, 0, 1)
			} else {
				binary.BigEndian.PutUint16(resp[6:8], 0) // empty NOERROR for AAAA etc.
			}
			binary.BigEndian.PutUint16(resp[8:10], 0)
			binary.BigEndian.PutUint16(resp[10:12], 0)
			_, _ = pc.WriteTo(resp, addr)
		}
	}()
	return pc.LocalAddr().String(), func() {
		_ = pc.Close()
		<-done
	}
}

func TestLookupAndDialWithFallback(t *testing.T) {
	// 占用一个 UDP 端口后立即关闭，模拟不可达的首个 DNS 服务器
	deadPC, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen dead udp: %v", err)
	}
	deadAddr := deadPC.LocalAddr().String()
	_ = deadPC.Close()

	mockDNSAddr, stopDNS := startMockDNSServer(t)
	defer stopDNS()

	servers := []string{deadAddr, mockDNSAddr}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ips, err := lookupIPWithFallback(ctx, "mock.local", servers, 500*time.Millisecond)
	if err != nil {
		t.Fatalf("lookupIPWithFallback failed: %v", err)
	}
	if len(ips) == 0 || !ips[0].IP.Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("unexpected resolved IPs: %v", ips)
	}

	// 验证 newResilientDialContext 可通过自定义 DNS 连接本地 TCP 服务
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp: %v", err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_ = c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	dialCtx := newResilientDialContext(servers, true)
	conn, err := dialCtx(ctx, "tcp", net.JoinHostPort("mock.local", port))
	if err != nil {
		t.Fatalf("newResilientDialContext dial failed: %v", err)
	}
	_ = conn.Close()
}
