//go:build client
// +build client

package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"time"
)

var defaultPublicDNSServers = []string{
	"223.5.5.5:53",
	"119.29.29.29:53",
	"114.114.114.114:53",
	"8.8.8.8:53",
	"1.1.1.1:53",
}

// normalizeDNSServer 规范化 DNS 服务器地址，仅保留纯 IP 或 IP:port 形式，过滤 DoH/DoT/域名/system 等项。
func normalizeDNSServer(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	lower := strings.ToLower(s)
	if strings.Contains(s, "://") || lower == "system" {
		return "", false
	}
	if ip := net.ParseIP(s); ip != nil {
		return net.JoinHostPort(ip.String(), "53"), true
	}
	host, port, err := net.SplitHostPort(s)
	if err == nil && port != "" {
		if ip := net.ParseIP(host); ip != nil {
			return net.JoinHostPort(ip.String(), port), true
		}
	}
	return "", false
}

// buildDNSServerList 按优先级合并并去重 DNS 服务器列表：
// x-flow-collect.dns-servers -> dns.default-nameserver -> 内置公共 DNS 兜底。
func buildDNSServerList(customServers, defaultNameservers []string) []string {
	seen := make(map[string]struct{})
	var result []string
	add := func(list []string) {
		for _, raw := range list {
			addr, ok := normalizeDNSServer(raw)
			if !ok {
				continue
			}
			if _, exists := seen[addr]; exists {
				continue
			}
			seen[addr] = struct{}{}
			result = append(result, addr)
		}
	}
	add(customServers)
	add(defaultNameservers)
	add(defaultPublicDNSServers)
	return result
}

// shouldUseCustomDNS 判断是否需要绕过系统默认 resolv.conf，使用自定义纯 Go UDP DNS 解析器。
func shouldUseCustomDNS() bool {
	if runtime.GOOS == "android" {
		return true
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Stat("/etc/resolv.conf"); os.IsNotExist(err) {
			return true
		}
	}
	return false
}

// lookupIPWithFallback 依次尝试给定 DNS 服务器列表解析域名，返回首个成功的结果。
func lookupIPWithFallback(ctx context.Context, host string, dnsServers []string, perServerTimeout time.Duration) ([]net.IPAddr, error) {
	if perServerTimeout <= 0 {
		perServerTimeout = 2500 * time.Millisecond
	}
	var lastErr error
	for _, srv := range dnsServers {
		subCtx, cancel := context.WithTimeout(ctx, perServerTimeout)
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(dctx context.Context, network, _ string) (net.Conn, error) {
				d := &net.Dialer{Timeout: perServerTimeout}
				return d.DialContext(dctx, network, srv)
			},
		}
		ips, err := r.LookupIPAddr(subCtx, host)
		cancel()
		if err == nil && len(ips) > 0 {
			return ips, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("dns %s returned no records for %s", srv, host)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no DNS servers available to resolve %s", host)
	}
	return nil, lastErr
}

// newResilientDialContext 返回适用于 Android CGO_ENABLED=0 环境的 DialContext：
// 在无 resolv.conf 或 Android 平台上使用纯 Go DNS 回退解析域名，再逐 IP 建立 TCP 连接。
func newResilientDialContext(dnsServers []string, forceCustomDNS bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	baseDialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || net.ParseIP(host) != nil || (!forceCustomDNS && !shouldUseCustomDNS()) {
			return baseDialer.DialContext(ctx, network, addr)
		}
		ips, err := lookupIPWithFallback(ctx, host, dnsServers, 2500*time.Millisecond)
		if err != nil {
			return nil, fmt.Errorf("custom DNS lookup %s failed: %w", host, err)
		}
		var dialErr error
		for _, ip := range ips {
			target := net.JoinHostPort(ip.IP.String(), port)
			conn, err := baseDialer.DialContext(ctx, network, target)
			if err == nil {
				return conn, nil
			}
			dialErr = err
		}
		return nil, dialErr
	}
}
