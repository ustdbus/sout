package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sbox "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	sbdialer "github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

func TestIsLocalOrPrivateDestination(t *testing.T) {
	tests := []struct {
		name     string
		addr     string
		expected bool
	}{
		// 本地回环与局域网域名
		{"localhost domain", "localhost:80", true},
		{"localhost uppercase", "LOCALHOST:8080", true},
		{"localhost with dot", "localhost.:80", true},
		{"local mDNS domain", "printer.local:631", true},

		// 本地回环 IP
		{"loopback IPv4", "127.0.0.1:8899", true},
		{"loopback IPv4 other", "127.0.0.2:80", true},
		{"loopback IPv6", "[::1]:8899", true},

		// 私有/局域网 IPv4 (RFC 1918)
		{"private 10.x.x.x", "10.0.0.1:80", true},
		{"private 172.16.x.x", "172.16.1.1:443", true},
		{"private 192.168.x.x", "192.168.1.1:8899", true},

		// 链路本地与未指定地址
		{"link-local unicast IPv4", "169.254.1.1:80", true},
		{"link-local unicast IPv6", "[fe80::1]:80", true},
		{"unspecified IPv4", "0.0.0.0:80", true},
		{"unspecified IPv6", "[::]:80", true},

		// 公网域名（必须走代理/出口，不能判定为本地）
		{"public domain google", "google.com:443", false},
		{"public domain cloudflare", "cloudflare.com:443", false},
		{"public domain sub", "api.github.com:443", false},

		// 公网 IP（必须走代理/出口，不能判定为本地）
		{"public IPv4 cloudflare DNS", "1.1.1.1:53", false},
		{"public IPv4 google DNS", "8.8.8.8:53", false},
		{"public IPv4 web", "104.21.45.67:443", false},
		{"public IPv6 cloudflare DNS", "[2606:4700:4700::1111]:53", false},
		{"public IPv6 google DNS", "[2001:4860:4860::8888]:53", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dst := M.ParseSocksaddr(tc.addr)
			if !dst.IsValid() {
				t.Fatalf("ParseSocksaddr(%q) is invalid", tc.addr)
			}
			actual := isLocalOrPrivateDestination(dst)
			if actual != tc.expected {
				t.Errorf("isLocalOrPrivateDestination(%s) = %v, expected %v", tc.addr, actual, tc.expected)
			}
		})
	}

	// 额外验证由 netip.Addr 直接构造的 Socksaddr
	t.Run("from netip.Addr", func(t *testing.T) {
		localAddr := M.SocksaddrFrom(netip.MustParseAddr("127.0.0.1"), 8899)
		if !isLocalOrPrivateDestination(localAddr) {
			t.Errorf("expected 127.0.0.1 to be local")
		}

		privateAddr := M.SocksaddrFrom(netip.MustParseAddr("192.168.0.1"), 80)
		if !isLocalOrPrivateDestination(privateAddr) {
			t.Errorf("expected 192.168.0.1 to be local")
		}

		publicAddr := M.SocksaddrFrom(netip.MustParseAddr("1.1.1.1"), 53)
		if isLocalOrPrivateDestination(publicAddr) {
			t.Errorf("expected 1.1.1.1 to NOT be local")
		}
	})
}

func TestInboundBoxConfigRouteRules(t *testing.T) {
	// 验证 rebuildInboundBoxLocked 中的 route 与 outbounds 配置能被 sing-box 正常解析
	dnsConfig := buildEmbeddedDNSConfig(dnsStrategyPreferIPv4)

	boxConfig := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"dns": dnsConfig,
		"outbounds": []any{
			map[string]any{
				"type": "direct",
				"tag":  "direct",
			},
			map[string]any{
				"type": soutDynamicOutboundType,
				"tag":  soutDynamicOutboundType,
			},
		},
		"route": map[string]any{
			"rules": []any{
				map[string]any{
					"ip_cidr": []any{"255.255.255.255/32", "224.0.0.0/4", "ff00::/8"},
					"action":  "reject",
					"method":  "drop",
				},
				map[string]any{
					"domain":   []any{"localhost"},
					"outbound": "direct",
				},
				map[string]any{
					"ip_is_private": true,
					"outbound":      "direct",
				},
				map[string]any{
					"inbound":  []any{"cf-tunnel-in"},
					"outbound": "direct",
				},
			},
			"final": soutDynamicOutboundType,
		},
	}

	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}

	opt, err := decodeSingBoxOptions[option.Options](engine.inboundCtx, boxConfig)
	if err != nil {
		t.Fatalf("sing-box options decode failed: %v", err)
	}

	if opt.Route == nil {
		t.Fatalf("expected Route config to be parsed")
	}
	if len(opt.Route.Rules) != 4 {
		t.Fatalf("expected 4 route rules, got %d", len(opt.Route.Rules))
	}
	if opt.Route.Rules[0].DefaultOptions.Action != constant.RuleActionTypeReject || opt.Route.Rules[0].DefaultOptions.RejectOptions.Method != constant.RuleActionRejectMethodDrop {
		t.Fatalf("expected first inboundBox rule to reject with drop, got action=%q method=%q", opt.Route.Rules[0].DefaultOptions.Action, opt.Route.Rules[0].DefaultOptions.RejectOptions.Method)
	}
}

func TestOutboundBoxRouteRulesDropEndpointIngressAndBroadcast(t *testing.T) {
	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}

	rulesRaw := buildOutboundBoxRouteRules(
		[]any{"soutopenvpn1", "soutwireguard2"},
		[]any{
			map[string]any{"inbound": []any{"soutsocks1"}, "outbound": "direct"},
		},
	)
	boxConfig := map[string]any{
		"log": map[string]any{"level": "warn", "timestamp": true},
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": "direct"},
		},
		"route": map[string]any{
			"rules": rulesRaw,
			"final": "direct",
		},
	}

	opt, err := decodeSingBoxOptions[option.Options](engine.outboundCtx, boxConfig)
	if err != nil {
		t.Fatalf("outboundBox options decode failed: %v", err)
	}
	if len(opt.Route.Rules) != 3 {
		t.Fatalf("expected 3 outboundBox route rules, got %d", len(opt.Route.Rules))
	}
	r0 := opt.Route.Rules[0].DefaultOptions
	if r0.Action != constant.RuleActionTypeReject || r0.RejectOptions.Method != constant.RuleActionRejectMethodDrop {
		t.Fatalf("expected rule[0] to drop endpoint ingress, got action=%q method=%q", r0.Action, r0.RejectOptions.Method)
	}
	if len(r0.Inbound) != 2 || r0.Inbound[0] != "soutopenvpn1" || r0.Inbound[1] != "soutwireguard2" {
		t.Fatalf("unexpected rule[0] inbound tags: %v", r0.Inbound)
	}
	r1 := opt.Route.Rules[1].DefaultOptions
	if r1.Action != constant.RuleActionTypeReject || r1.RejectOptions.Method != constant.RuleActionRejectMethodDrop || len(r1.IPCIDR) != 3 {
		t.Fatalf("expected rule[1] to drop broadcast/multicast CIDRs, got %+v", r1)
	}

	instance, err := sbox.New(sbox.Options{
		Context: engine.outboundCtx,
		Options: opt,
	})
	if err != nil {
		t.Fatalf("sbox.New for outboundBox failed: %v", err)
	}
	_ = instance.Close()
}

func TestDynamicOutboundBlocksEndpointIngressAndBroadcast(t *testing.T) {
	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}
	dyn := &soutDynamicOutbound{engine: engine}

	withInbound := func(tag string) context.Context {
		return adapter.WithContext(context.Background(), &adapter.InboundContext{Inbound: tag})
	}

	// 1. 隧道 Endpoint 反向入站（哪怕目标是 127.0.0.1 或公网）必须一律拦截，绝不能返回 SystemDialer
	for _, epTag := range []string{"soutopenvpn1", "soutwireguard2"} {
		for _, dstStr := range []string{"255.255.255.255:68", "127.0.0.1:8081", "1.1.1.1:53"} {
			if d, _, err := dyn.endpointFor(withInbound(epTag), M.ParseSocksaddr(dstStr)); err == nil || d != nil {
				t.Fatalf("expected endpointFor(%s -> %s) to reject, got dialer=%v err=%v", epTag, dstStr, d, err)
			}
		}
	}

	// 2. 任何入站发往受限广播或多播地址均必须拦截
	for _, dstStr := range []string{"255.255.255.255:68", "224.0.0.251:5353", "[ff02::fb]:5353"} {
		if d, _, err := dyn.endpointFor(withInbound("vless-in"), M.ParseSocksaddr(dstStr)); err == nil || d != nil {
			t.Fatalf("expected broadcast/multicast destination %s to be rejected, got dialer=%v err=%v", dstStr, d, err)
		}
	}

	// 3. Cloudflare 反向隧道回源本地与正常直连入站不受影响
	if d, _, err := dyn.endpointFor(withInbound("cf-tunnel-in"), M.ParseSocksaddr("127.0.0.1:8081")); err != nil || d != N.SystemDialer {
		t.Fatalf("expected cf-tunnel-in -> 127.0.0.1:8081 to use SystemDialer, got dialer=%v err=%v", d, err)
	}
	if d, _, err := dyn.endpointFor(withInbound("vless-in"), M.ParseSocksaddr("1.1.1.1:443")); err != nil || d != N.SystemDialer {
		t.Fatalf("expected unrouted vless-in -> 1.1.1.1:443 to use SystemDialer, got dialer=%v err=%v", d, err)
	}
}

func TestSingBoxAndSUIRouteGuardsIdempotencyAndOrder(t *testing.T) {
	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}

	// 模拟升级前旧配置：localhost 和 ip_is_private 排在最前面，缺少广播与 Endpoint 丢弃规则
	legacyRules := []any{
		map[string]any{"domain": []any{"localhost"}, "outbound": "direct"},
		map[string]any{"ip_is_private": true, "outbound": "direct"},
		map[string]any{"inbound": []any{"vless-in"}, "action": "reject", "method": "drop"},
		map[string]any{"inbound": []any{"vless-in"}, "domain": []any{"ads.example.com"}, "action": "reject", "method": "drop"},
		map[string]any{"auth_user": []any{"soutu1000_s1"}, "outbound": "soutvpn1"},
	}

	// 1. 验证纯 sout 单机模式路由写入逻辑 (ensureSingBoxRouteRules)
	sbRules := ensureSingBoxRouteRules(legacyRules, []string{"soutopenvpn1"}, []string{"vless-in"})
	if jsonRulesEqual(legacyRules, sbRules) {
		t.Fatalf("expected legacy rules to be detected as changed after ensureSingBoxRouteRules")
	}
	// 再次执行必须严格幂等
	sbRules2 := ensureSingBoxRouteRules(sbRules, []string{"soutopenvpn1"}, []string{"vless-in"})
	if !jsonRulesEqual(sbRules, sbRules2) {
		t.Fatalf("ensureSingBoxRouteRules must be strictly idempotent")
	}
	// 顺序校验：[0]=endpoint drop, [1]=broadcast drop, [2]=localhost, [3]=ip_is_private, [4]=用户入站封禁, [5]=用户广告封禁, [6]=用户分流
	if len(sbRules) != 7 {
		t.Fatalf("expected 7 sing-box rules, got %d", len(sbRules))
	}
	if sbRules[0].(map[string]any)["action"] != "reject" || toSUITagSlice(sbRules[0].(map[string]any)["inbound"])[0] != "soutopenvpn1" {
		t.Fatalf("expected rule[0] to be endpoint drop BEFORE ip_is_private, got %+v", sbRules[0])
	}
	if sbRules[1].(map[string]any)["action"] != "reject" {
		t.Fatalf("expected rule[1] to be broadcast/multicast drop, got %+v", sbRules[1])
	}
	if _, priv := sbRules[3].(map[string]any)["ip_is_private"]; !priv {
		t.Fatalf("expected rule[3] to be ip_is_private AFTER drop guards, got %+v", sbRules[3])
	}

	// 2. 验证 sout + s-ui 联动模式路由写入逻辑 (ensureSUIRouteRules)
	suiRules := ensureSUIRouteRules(legacyRules, []string{"wg-ep-1", "warp-ep"}, []string{"vless-in"})
	if len(suiRules) != 7 {
		t.Fatalf("expected 7 s-ui rules, got %d", len(suiRules))
	}
	// s-ui 规则必须显式带 action: "route" / "reject"
	if suiRules[2].(map[string]any)["action"] != "route" || suiRules[3].(map[string]any)["action"] != "route" {
		t.Fatalf("expected s-ui direct rules to carry explicit action=route, got %+v / %+v", suiRules[2], suiRules[3])
	}
	// 当 s-ui 中删除所有 endpoints 时，受管 endpoint drop 规则应自动移除且保留用户自定义 vless-in reject 规则
	suiNoEp := ensureSUIRouteRules(suiRules, nil, []string{"vless-in"})
	if len(suiNoEp) != 6 {
		t.Fatalf("expected 6 s-ui rules after removing endpoints, got %d", len(suiNoEp))
	}
	if !jsonRulesEqual(suiNoEp, ensureSUIRouteRules(suiNoEp, nil, []string{"vless-in"})) {
		t.Fatalf("ensureSUIRouteRules without endpoints must be strictly idempotent")
	}

	// 3. 将两套规则分别喂给真实 sing-box 解析器验证 100% 合法兼容
	for name, candidate := range map[string][]any{"singbox": sbRules, "sui": suiRules} {
		cfg := map[string]any{
			"outbounds": []any{
				map[string]any{"type": "direct", "tag": "direct"},
				map[string]any{"type": "direct", "tag": "soutvpn1"},
			},
			"route": map[string]any{
				"rules": candidate,
				"final": "direct",
			},
		}
		if _, err := decodeSingBoxOptions[option.Options](engine.outboundCtx, cfg); err != nil {
			t.Fatalf("%s generated route rules failed sing-box schema decode: %v", name, err)
		}
	}

	// 4. 验证 s-ui 持久化分流客户端路由自愈 (reconcileSUIBranchRoutes)
	bindings := []branchBinding{
		{TemplateID: 1, Slot: 1, Host: "warp-node"},
		{TemplateID: 1, Slot: 2, Host: "vpn-new-host"},
	}
	tunnels := []*Tunnel{
		{Slot: 1, Status: "up", Node: Node{HostName: "warp-node"}},
		{Slot: 2, Status: "up", Node: Node{HostName: "vpn-new-host"}},
	}
	existingUsers := map[string]bool{
		"soutu1_s1": true,
		"soutu1_s2": true,
	}
	baseRules := []any{
		map[string]any{"action": "sniff"},
		map[string]any{"action": "route", "auth_user": []string{"soutu1_s2"}, "outbound": "soutvpnoldhost"},
	}
	reconciled := reconcileSUIBranchRoutes(baseRules, bindings, tunnels, existingUsers)
	finalSUI := ensureSUIRouteRules(reconciled, nil, []string{"vless-in"})
	if !jsonRulesEqual(finalSUI, ensureSUIRouteRules(reconcileSUIBranchRoutes(finalSUI, bindings, tunnels, existingUsers), nil, []string{"vless-in"})) {
		t.Fatalf("reconcileSUIBranchRoutes + ensureSUIRouteRules must be strictly idempotent")
	}
	foundS1, foundS2 := false, false
	for _, item := range finalSUI {
		m := item.(map[string]any)
		users := toSUITagSlice(m["auth_user"])
		if len(users) == 1 && users[0] == "soutu1_s1" && m["outbound"] == "soutwarpnode" {
			foundS1 = true
		}
		if len(users) == 1 && users[0] == "soutu1_s2" && m["outbound"] == "soutvpnnewhost" {
			foundS2 = true
		}
	}
	if !foundS1 || !foundS2 {
		t.Fatalf("expected reconciled s-ui rules to heal soutu1_s1 and soutu1_s2 routes, got %+v", finalSUI)
	}
}

func TestValidateInboundTLSFiles(t *testing.T) {
	// 1. cf-tunnel-in 无条件放行
	cfIn := map[string]any{
		"type": "cloudflared",
		"tag":  "cf-tunnel-in",
	}
	if !validateInboundTLSFiles(cfIn, "cf-tunnel-in") {
		t.Fatalf("cf-tunnel-in should always pass validation")
	}

	// 2. Reality 模式无证书放行
	realityIn := map[string]any{
		"type": "vless",
		"tag":  "vless-reality",
		"tls": map[string]any{
			"enabled": true,
			"reality": map[string]any{
				"enabled": true,
			},
		},
	}
	if !validateInboundTLSFiles(realityIn, "vless-reality") {
		t.Fatalf("reality inbound should pass validation without cert files")
	}

	// 3. 证书文件不存在的 TUIC / Hy2 必须被拦截跳过
	tuicInvalid := map[string]any{
		"type": "tuic",
		"tag":  "tuic-ww4f",
		"tls": map[string]any{
			"enabled":          true,
			"certificate_path": "/path/to/non_existent_fullchain.pem",
			"key_path":         "/path/to/non_existent_privkey.pem",
		},
	}
	if validateInboundTLSFiles(tuicInvalid, "tuic-ww4f") {
		t.Fatalf("inbound with missing cert file must be rejected to protect tunnel")
	}
}

var (
	_ N.Dialer                            = (*preferIPDirectDialer)(nil)
	_ sbdialer.PacketDialerWithDestination = (*preferIPDirectDialer)(nil)
	_ sbdialer.PacketDialerWithDestination = (*soutDynamicOutbound)(nil)
)

func TestResolveOutboundDNSStrategyForDir(t *testing.T) {
	tests := []struct {
		name        string
		writeFile   bool
		content     string
		expected    string
	}{
		{name: "dual_stack defaults to prefer_ipv4", writeFile: true, content: "dual_stack\n", expected: dnsStrategyPreferIPv4},
		{name: "ipv4_only defaults to prefer_ipv4", writeFile: true, content: "ipv4_only\n", expected: dnsStrategyPreferIPv4},
		{name: "ipv6_only selects prefer_ipv6", writeFile: true, content: "ipv6_only\n", expected: dnsStrategyPreferIPv6},
		{name: "ipv6_only trims spaces and case", writeFile: true, content: "  IPV6_ONLY \r\n", expected: dnsStrategyPreferIPv6},
		{name: "missing file defaults to prefer_ipv4", writeFile: false, expected: dnsStrategyPreferIPv4},
		{name: "empty file defaults to prefer_ipv4", writeFile: true, content: "   \n", expected: dnsStrategyPreferIPv4},
		{name: "unknown value defaults to prefer_ipv4", writeFile: true, content: "weird_mode\n", expected: dnsStrategyPreferIPv4},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.writeFile {
				if err := os.WriteFile(filepath.Join(dir, "network_mode"), []byte(tc.content), 0600); err != nil {
					t.Fatalf("write network_mode failed: %v", err)
				}
			}
			got := resolveOutboundDNSStrategyForDir(dir)
			if got != tc.expected {
				t.Fatalf("resolveOutboundDNSStrategyForDir(%q) = %q, want %q", tc.content, got, tc.expected)
			}
		})
	}

	if got := resolveOutboundDNSStrategyForDir(""); got != dnsStrategyPreferIPv4 {
		t.Fatalf("empty dir should default to %q, got %q", dnsStrategyPreferIPv4, got)
	}

	// 验证 buildEmbeddedDNSConfig 生成的两种策略均可被 sing-box 正常解析
	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}
	defer func() { _ = engine.close() }()

	for _, strat := range []string{dnsStrategyPreferIPv4, dnsStrategyPreferIPv6} {
		cfg := map[string]any{
			"dns": buildEmbeddedDNSConfig(strat),
			"outbounds": []any{
				map[string]any{"type": "direct", "tag": "direct"},
			},
			"route": map[string]any{"final": "direct"},
		}
		opt, err := decodeSingBoxOptions[option.Options](engine.outboundCtx, cfg)
		if err != nil {
			t.Fatalf("decode dns config with strategy %q failed: %v", strat, err)
		}
		if opt.DNS == nil {
			t.Fatalf("expected DNS options for strategy %q", strat)
		}
	}
}

type stubConn struct{}

func (stubConn) Read([]byte) (int, error)         { return 0, nil }
func (stubConn) Write(p []byte) (int, error)      { return len(p), nil }
func (stubConn) Close() error                     { return nil }
func (stubConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (stubConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (stubConn) SetDeadline(time.Time) error      { return nil }
func (stubConn) SetReadDeadline(time.Time) error  { return nil }
func (stubConn) SetWriteDeadline(time.Time) error { return nil }

type stubPacketConn struct{}

func (stubPacketConn) ReadFrom([]byte) (int, net.Addr, error) { return 0, nil, nil }
func (stubPacketConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	return len(p), nil
}
func (stubPacketConn) Close() error                     { return nil }
func (stubPacketConn) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (stubPacketConn) SetDeadline(time.Time) error      { return nil }
func (stubPacketConn) SetReadDeadline(time.Time) error  { return nil }
func (stubPacketConn) SetWriteDeadline(time.Time) error { return nil }

type mockDirectBaseDialer struct {
	dialed   []M.Socksaddr
	listened []M.Socksaddr
	dialFn   func(network string, dst M.Socksaddr) (net.Conn, error)
}

func (m *mockDirectBaseDialer) DialContext(_ context.Context, network string, dst M.Socksaddr) (net.Conn, error) {
	m.dialed = append(m.dialed, dst)
	if m.dialFn != nil {
		return m.dialFn(network, dst)
	}
	return stubConn{}, nil
}

func (m *mockDirectBaseDialer) ListenPacket(_ context.Context, dst M.Socksaddr) (net.PacketConn, error) {
	m.listened = append(m.listened, dst)
	return stubPacketConn{}, nil
}

func TestPreferIPDirectDialer(t *testing.T) {
	v4A := netip.MustParseAddr("93.184.216.34")
	v6A := netip.MustParseAddr("2606:2800:220:1:248:1893:25c8:1946")

	t.Run("prefer_ipv4 dials IPv4 first on dual-stack domain", func(t *testing.T) {
		base := &mockDirectBaseDialer{}
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv4,
			lookup: func(_ context.Context, network, host string) ([]netip.Addr, error) {
				if network != "ip" || host != "example.com" {
					t.Fatalf("unexpected lookup(%q, %q)", network, host)
				}
				// 故意把 IPv6 放前面，验证仍优先选择 IPv4
				return []netip.Addr{v6A, v4A}, nil
			},
		}
		if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr("example.com:443")); err != nil {
			t.Fatalf("DialContext failed: %v", err)
		}
		if len(base.dialed) != 1 || base.dialed[0].Addr != v4A || base.dialed[0].Port != 443 {
			t.Fatalf("expected single IPv4 dial to %s:443, got %v", v4A, base.dialed)
		}
	})

	t.Run("prefer_ipv4 falls back to IPv6 when IPv4 fails", func(t *testing.T) {
		base := &mockDirectBaseDialer{
			dialFn: func(_ string, dst M.Socksaddr) (net.Conn, error) {
				if dst.IsIPv4() {
					return nil, errors.New("ipv4 unreachable")
				}
				return stubConn{}, nil
			},
		}
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv4,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{v6A, v4A}, nil
			},
		}
		if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr("example.com:443")); err != nil {
			t.Fatalf("expected fallback to IPv6 to succeed, got %v", err)
		}
		if len(base.dialed) != 2 || base.dialed[0].Addr != v4A || base.dialed[1].Addr != v6A {
			t.Fatalf("expected dial order [IPv4, IPv6], got %v", base.dialed)
		}
	})

	t.Run("prefer_ipv4 falls back to IPv6 for IPv6-only domain", func(t *testing.T) {
		base := &mockDirectBaseDialer{}
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv4,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{v6A}, nil
			},
		}
		if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr("ipv6only.example:443")); err != nil {
			t.Fatalf("DialContext failed on IPv6-only domain: %v", err)
		}
		if len(base.dialed) != 1 || base.dialed[0].Addr != v6A {
			t.Fatalf("expected fallback dial to IPv6 %s, got %v", v6A, base.dialed)
		}
	})

	t.Run("ipv6_only prefers IPv6 and falls back to IPv4", func(t *testing.T) {
		base := &mockDirectBaseDialer{}
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv6,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{v4A, v6A}, nil
			},
		}
		if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr("example.com:443")); err != nil {
			t.Fatalf("DialContext failed: %v", err)
		}
		if len(base.dialed) != 1 || base.dialed[0].Addr != v6A {
			t.Fatalf("expected IPv6 first in ipv6_only mode, got %v", base.dialed)
		}

		// 若仅有 IPv4，仍可回退 IPv4
		baseV4Only := &mockDirectBaseDialer{}
		dV4Only := &preferIPDirectDialer{
			base:     baseV4Only,
			strategy: dnsStrategyPreferIPv6,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{v4A}, nil
			},
		}
		if _, err := dV4Only.DialContext(context.Background(), "tcp", M.ParseSocksaddr("v4only.example:443")); err != nil {
			t.Fatalf("DialContext fallback to IPv4 failed: %v", err)
		}
		if len(baseV4Only.dialed) != 1 || baseV4Only.dialed[0].Addr != v4A {
			t.Fatalf("expected IPv4 fallback in ipv6_only mode, got %v", baseV4Only.dialed)
		}
	})

	t.Run("raw IP, unspecified UDP and local targets passthrough without DNS lookup", func(t *testing.T) {
		base := &mockDirectBaseDialer{}
		lookupCalled := false
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv4,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				lookupCalled = true
				return nil, errors.New("should not resolve")
			},
		}

		for _, addr := range []string{"1.1.1.1:443", "[2606:4700:4700::1111]:443", "localhost:8080", "127.0.0.1:8081"} {
			if _, err := d.DialContext(context.Background(), "tcp", M.ParseSocksaddr(addr)); err != nil {
				t.Fatalf("DialContext(%s) failed: %v", addr, err)
			}
		}
		for _, udpDst := range []M.Socksaddr{M.ParseSocksaddr("0.0.0.0:0"), M.ParseSocksaddr("[::]:0"), M.ParseSocksaddr("1.1.1.1:53"), {}} {
			_, resolvedAddr, err := d.ListenPacketWithDestination(context.Background(), udpDst)
			if err != nil {
				t.Fatalf("ListenPacketWithDestination(%v) failed: %v", udpDst, err)
			}
			if resolvedAddr.IsValid() {
				t.Fatalf("expected empty resolvedAddr for passthrough UDP destination %v, got %v", udpDst, resolvedAddr)
			}
		}
		if lookupCalled {
			t.Fatalf("expected zero DNS lookups for raw IP/local/unspecified destinations")
		}
	})

	t.Run("ListenPacketWithDestination resolves UDP domain by strategy", func(t *testing.T) {
		base := &mockDirectBaseDialer{}
		d := &preferIPDirectDialer{
			base:     base,
			strategy: dnsStrategyPreferIPv4,
			lookup: func(_ context.Context, _, _ string) ([]netip.Addr, error) {
				return []netip.Addr{v6A, v4A}, nil
			},
		}
		_, addr, err := d.ListenPacketWithDestination(context.Background(), M.ParseSocksaddr("quic.example:443"))
		if err != nil {
			t.Fatalf("ListenPacketWithDestination failed: %v", err)
		}
		if addr != v4A {
			t.Fatalf("expected resolved UDP IPv4 %s, got %s", v4A, addr)
		}
		if len(base.listened) != 1 || base.listened[0].Addr != v4A || base.listened[0].Port != 443 {
			t.Fatalf("expected base ListenPacket with %s:443, got %v", v4A, base.listened)
		}
	})

	t.Run("endpointFor returns preferIPDirectDialer for direct domains and SystemDialer for raw IPs and cf-tunnel-in", func(t *testing.T) {
		engine, err := newEmbeddedEngine("127.0.0.1")
		if err != nil {
			t.Fatalf("newEmbeddedEngine failed: %v", err)
		}
		defer func() { _ = engine.close() }()

		dualDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dualDir, "network_mode"), []byte("dual_stack\n"), 0600)
		engine.dataDir = dualDir

		dyn := &soutDynamicOutbound{engine: engine}
		ctx := adapter.WithContext(context.Background(), &adapter.InboundContext{Inbound: "vless-in"})

		d, _, err := dyn.endpointFor(ctx, M.ParseSocksaddr("example.com:443"))
		if err != nil {
			t.Fatalf("endpointFor direct domain failed: %v", err)
		}
		pd, ok := d.(*preferIPDirectDialer)
		if !ok {
			t.Fatalf("expected *preferIPDirectDialer for direct domain, got %T", d)
		}
		if pd.strategy != dnsStrategyPreferIPv4 {
			t.Fatalf("expected strategy %q in dual_stack, got %q", dnsStrategyPreferIPv4, pd.strategy)
		}

		// 切换到 ipv6_only 目录
		v6Dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(v6Dir, "network_mode"), []byte("ipv6_only\n"), 0600)
		engine.dataDir = v6Dir
		d6, _, err := dyn.endpointFor(ctx, M.ParseSocksaddr("example.com:443"))
		if err != nil {
			t.Fatalf("endpointFor ipv6_only direct domain failed: %v", err)
		}
		pd6, ok := d6.(*preferIPDirectDialer)
		if !ok || pd6.strategy != dnsStrategyPreferIPv6 {
			t.Fatalf("expected *preferIPDirectDialer with prefer_ipv6, got %T (%+v)", d6, d6)
		}

		// 裸 IP、localhost 和 cf-tunnel-in 保持 SystemDialer 直接透传
		for _, dst := range []string{"1.1.1.1:443", "[2606:4700:4700::1111]:443", "localhost:8080"} {
			gotD, _, err := dyn.endpointFor(ctx, M.ParseSocksaddr(dst))
			if err != nil || gotD != N.SystemDialer {
				t.Fatalf("expected SystemDialer for %s, got %T err=%v", dst, gotD, err)
			}
		}
		cfCtx := adapter.WithContext(context.Background(), &adapter.InboundContext{Inbound: "cf-tunnel-in"})
		if gotD, _, err := dyn.endpointFor(cfCtx, M.ParseSocksaddr("example.com:443")); err != nil || gotD != N.SystemDialer {
			t.Fatalf("expected cf-tunnel-in to always passthrough SystemDialer, got %T err=%v", gotD, err)
		}
	})
}

func TestResolveEndpointDestinationOpenVPNAndWireGuard(t *testing.T) {
	v4 := netip.MustParseAddr("1.2.3.4")
	v6 := netip.MustParseAddr("2606:4700:4700::1111")

	t.Run("OpenVPN queries ip4 only and resolves A record", func(t *testing.T) {
		var queriedNet string
		lookup := func(_ context.Context, network, host string) ([]netip.Addr, error) {
			queriedNet = network
			if host != "dual.example.com" {
				t.Fatalf("unexpected host %q", host)
			}
			return []netip.Addr{v4}, nil
		}
		dst, err := resolveEndpointDestination(context.Background(), lookup, M.ParseSocksaddr("dual.example.com:443"), false, dnsStrategyPreferIPv4)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if queriedNet != "ip4" {
			t.Fatalf("OpenVPN must query ip4 only, got %q", queriedNet)
		}
		if !dst.IsIPv4() || dst.Addr != v4 || dst.Port != 443 {
			t.Fatalf("expected %s:443, got %s", v4, dst)
		}
	})

	t.Run("OpenVPN returns clear error when no IPv4 available", func(t *testing.T) {
		lookupEmpty := func(_ context.Context, network, _ string) ([]netip.Addr, error) {
			if network != "ip4" {
				t.Fatalf("expected ip4 query, got %q", network)
			}
			return nil, nil
		}
		_, err := resolveEndpointDestination(context.Background(), lookupEmpty, M.ParseSocksaddr("ipv6only.example.com:443"), false, dnsStrategyPreferIPv4)
		if err == nil || !strings.Contains(err.Error(), "IPv4") {
			t.Fatalf("expected clear IPv4 error when no A record, got %v", err)
		}

		lookupErr := func(_ context.Context, network, _ string) ([]netip.Addr, error) {
			if network != "ip4" {
				t.Fatalf("expected ip4 query, got %q", network)
			}
			return nil, errors.New("no such host")
		}
		_, err = resolveEndpointDestination(context.Background(), lookupErr, M.ParseSocksaddr("ipv6only.example.com:443"), false, dnsStrategyPreferIPv4)
		if err == nil || !strings.Contains(err.Error(), "IPv4") {
			t.Fatalf("expected wrapped IPv4 lookup error, got %v", err)
		}
	})

	t.Run("OpenVPN blocks raw IPv6 without DNS lookup", func(t *testing.T) {
		called := false
		lookup := func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			called = true
			return nil, nil
		}
		_, err := resolveEndpointDestination(context.Background(), lookup, M.ParseSocksaddr("[2606:4700:4700::1111]:443"), false, dnsStrategyPreferIPv4)
		if err == nil || !strings.Contains(err.Error(), "IPv6") {
			t.Fatalf("expected raw IPv6 to be blocked on OpenVPN, got %v", err)
		}
		if called {
			t.Fatalf("should not invoke DNS lookup for raw IPv6")
		}
	})

	t.Run("WireGuard keeps dual-stack with strategy preference and fallback", func(t *testing.T) {
		var queriedNet string
		dualLookup := func(_ context.Context, network, _ string) ([]netip.Addr, error) {
			queriedNet = network
			return []netip.Addr{v6, v4}, nil
		}

		// prefer_ipv4 -> 选 IPv4
		dst, err := resolveEndpointDestination(context.Background(), dualLookup, M.ParseSocksaddr("dual.example.com:443"), true, dnsStrategyPreferIPv4)
		if err != nil || queriedNet != "ip" || dst.Addr != v4 {
			t.Fatalf("WireGuard prefer_ipv4 expected %s via ip lookup, got dst=%s net=%q err=%v", v4, dst, queriedNet, err)
		}

		// prefer_ipv4 + 纯 IPv6 域名 -> 回退 IPv6
		v6OnlyLookup := func(_ context.Context, _, _ string) ([]netip.Addr, error) {
			return []netip.Addr{v6}, nil
		}
		dst, err = resolveEndpointDestination(context.Background(), v6OnlyLookup, M.ParseSocksaddr("v6only.example.com:443"), true, dnsStrategyPreferIPv4)
		if err != nil || dst.Addr != v6 {
			t.Fatalf("WireGuard prefer_ipv4 IPv6-only fallback expected %s, got dst=%s err=%v", v6, dst, err)
		}

		// ipv6_only (prefer_ipv6) -> 优先选 IPv6
		dst, err = resolveEndpointDestination(context.Background(), dualLookup, M.ParseSocksaddr("dual.example.com:443"), true, dnsStrategyPreferIPv6)
		if err != nil || dst.Addr != v6 {
			t.Fatalf("WireGuard prefer_ipv6 expected %s, got dst=%s err=%v", v6, dst, err)
		}

		// WireGuard 允许裸 IPv6 直通
		rawV6 := M.ParseSocksaddr("[2606:4700:4700::1111]:443")
		dst, err = resolveEndpointDestination(context.Background(), nil, rawV6, true, dnsStrategyPreferIPv4)
		if err != nil || dst != rawV6 {
			t.Fatalf("WireGuard should allow raw IPv6, got dst=%s err=%v", dst, err)
		}
	})
}
