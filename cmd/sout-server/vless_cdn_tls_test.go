package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	sbox "github.com/sagernet/sing-box"
	sbcertificate "github.com/sagernet/sing-box/adapter/certificate"
	sbendpoint "github.com/sagernet/sing-box/adapter/endpoint"
	sbinbound "github.com/sagernet/sing-box/adapter/inbound"
	sboutbound "github.com/sagernet/sing-box/adapter/outbound"
	sbservice "github.com/sagernet/sing-box/adapter/service"
	sbdns "github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/vless"
)

// generateTestSelfSignedCert 在测试临时目录生成有效的 ECC 自签证书和私钥
func generateTestSelfSignedCert(t *testing.T, dir, domain string) (string, string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("创建测试证书目录失败: %v", err)
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: domain},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{domain, "*." + domain},
	}
	der, err := x509.CreateCertificate(crand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("生成测试证书失败: %v", err)
	}
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "privkey.pem")

	var certBuf bytes.Buffer
	_ = pem.Encode(&certBuf, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certPath, certBuf.Bytes(), 0644); err != nil {
		t.Fatalf("写入测试证书失败: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("序列化测试私钥失败: %v", err)
	}
	var keyBuf bytes.Buffer
	_ = pem.Encode(&keyBuf, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(keyPath, keyBuf.Bytes(), 0600); err != nil {
		t.Fatalf("写入测试私钥失败: %v", err)
	}
	return certPath, keyPath
}

func TestVlessCdnTLS_Helpers(t *testing.T) {
	if got := cleanPresetDomain("  https://CDN.Example.COM/foo/bar/  "); got != "CDN.Example.COM" {
		t.Errorf("cleanPresetDomain 错误: got %q, want %q", got, "CDN.Example.COM")
	}
	if got := cleanPresetDomain("http://cdn.test.org/"); got != "cdn.test.org" {
		t.Errorf("cleanPresetDomain 错误: got %q, want %q", got, "cdn.test.org")
	}

	autoPath := normalizeCdnWSPath("")
	if !regexp.MustCompile(`^/ws[0-9a-f]{8}$`).MatchString(autoPath) {
		t.Errorf("自动生成的 WS 路径格式不符合 /ws+8位十六进制: %q", autoPath)
	}
	if got := normalizeCdnWSPath("myws"); got != "/myws" {
		t.Errorf("normalizeCdnWSPath 未自动补 /: got %q", got)
	}
	if got := normalizeCdnWSPath("/custom-ws"); got != "/custom-ws" {
		t.Errorf("normalizeCdnWSPath 改变了合法路径: got %q", got)
	}

	p := findFreeCdnPort()
	if p <= 0 || p > 65535 {
		t.Errorf("findFreeCdnPort 返回非法端口: %d", p)
	}

	if err := validateCdnDomain("cdn.example.com"); err != nil {
		t.Errorf("合法 CDN 子域名被误拦截: %v", err)
	}
	for _, bad := range []string{"", "*.example.com", "cdn .example.com", "cdn\t.example.com"} {
		if err := validateCdnDomain(bad); err == nil {
			t.Errorf("非法 CDN 域名 %q 应被拦截但放行了", bad)
		}
	}
}

func TestDetectExistingPresets_VlessCdnTLS_NoCrossTalk(t *testing.T) {
	// 隔离全局 panelState，避免受外部状态干扰
	configurePanel("")

	// 场景 1: 仅有 vless-cdn-tls，不应误判为 vless_argo 或 vless_reality
	t.Run("only_vless_cdn_tls", func(t *testing.T) {
		tmpDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
		configurePanel(tmpDir)
		cfg := `{
			"inbounds": [
				{
					"type": "vless",
					"tag": "vless-cdn-tls-ab12",
					"listen": "::",
					"listen_port": 2053,
					"tls": {"enabled": true, "server_name": "cdn.example.com", "alpn": ["http/1.1"]},
					"transport": {"type": "ws", "path": "/ws1234abcd"}
				}
			]
		}`
		_ = os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), []byte(cfg), 0644)

		existing := detectExistingPresets(tmpDir)
		if !existing["vless_cdn_tls"].Exists || existing["vless_cdn_tls"].Port != 2053 {
			t.Errorf("期望检测到 vless_cdn_tls(2053)，实际: %+v", existing["vless_cdn_tls"])
		}
		if existing["vless_argo"].Exists {
			t.Errorf("vless-cdn-tls 不应误判为 vless_argo: %+v", existing["vless_argo"])
		}
		if existing["vless_reality"].Exists {
			t.Errorf("vless-cdn-tls 不应误判为 vless_reality: %+v", existing["vless_reality"])
		}
		if existing["tuic"].Exists {
			t.Errorf("vless-cdn-tls 不应误判为 tuic: %+v", existing["tuic"])
		}
		if existing["hysteria2"].Exists {
			t.Errorf("vless-cdn-tls 不应误判为 hysteria2: %+v", existing["hysteria2"])
		}
	})

	// 场景 2: 仅有 vless-argo，不应误判为 vless_cdn_tls
	t.Run("only_vless_argo", func(t *testing.T) {
		tmpDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
		configurePanel(tmpDir)
		cfg := `{
			"inbounds": [
				{
					"type": "vless",
					"tag": "vless-argo-xy99",
					"listen": "127.0.0.1",
					"listen_port": 2082,
					"transport": {"type": "ws", "path": "/wsargo"}
				}
			]
		}`
		_ = os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), []byte(cfg), 0644)

		existing := detectExistingPresets(tmpDir)
		if !existing["vless_argo"].Exists || existing["vless_argo"].Port != 2082 {
			t.Errorf("期望检测到 vless_argo(2082)，实际: %+v", existing["vless_argo"])
		}
		if existing["vless_cdn_tls"].Exists {
			t.Errorf("vless-argo 不应误判为 vless_cdn_tls: %+v", existing["vless_cdn_tls"])
		}
	})

	// 场景 3: 四类节点共存，互不串扰
	t.Run("all_four_coexist", func(t *testing.T) {
		tmpDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
		configurePanel(tmpDir)
		cfg := `{
			"inbounds": [
				{
					"type": "vless",
					"tag": "vless-argo-1111",
					"listen": "127.0.0.1",
					"listen_port": 2082,
					"transport": {"type": "ws", "path": "/wsargo"}
				},
				{
					"type": "vless",
					"tag": "vless-reality-2222",
					"listen": "::",
					"listen_port": 2083,
					"tls": {"enabled": true, "reality": {"enabled": true}}
				},
				{
					"type": "vless",
					"tag": "vless-cdn-tls-3333",
					"listen": "::",
					"listen_port": 8443,
					"tls": {"enabled": true, "server_name": "cdn.demo.com", "alpn": ["http/1.1"]},
					"transport": {"type": "ws", "path": "/wsabcdef12"}
				},
				{
					"type": "tuic",
					"tag": "tuic-4444",
					"listen": "::",
					"listen_port": 30001
				}
			]
		}`
		_ = os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), []byte(cfg), 0644)

		existing := detectExistingPresets(tmpDir)
		if existing["vless_argo"].Tag != "vless-argo-1111" || existing["vless_argo"].Port != 2082 {
			t.Errorf("vless_argo 识别异常: %+v", existing["vless_argo"])
		}
		if existing["vless_reality"].Tag != "vless-reality-2222" || existing["vless_reality"].Port != 2083 {
			t.Errorf("vless_reality 识别异常: %+v", existing["vless_reality"])
		}
		if existing["vless_cdn_tls"].Tag != "vless-cdn-tls-3333" || existing["vless_cdn_tls"].Port != 8443 {
			t.Errorf("vless_cdn_tls 识别异常: %+v", existing["vless_cdn_tls"])
		}
		if existing["tuic"].Tag != "tuic-4444" || existing["tuic"].Port != 30001 {
			t.Errorf("tuic 识别异常: %+v", existing["tuic"])
		}
		if existing["hysteria2"].Exists {
			t.Errorf("仅有 tuic 时不应误判 hysteria2 存在: %+v", existing["hysteria2"])
		}
	})
}

func TestCreateSingBoxCdnTLSNode_ConfigAndLinks(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
	certPath, keyPath := generateTestSelfSignedCert(t, tmpDir, "cdn.example.com")

	// 初始化包含一个现有 argo 节点的配置，验证 UUID 复用和互不干扰
	existingUUID := "11111111-2222-3333-4444-555555555555"
	initCfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-init",
				"listen":      "127.0.0.1",
				"listen_port": 2082,
				"users": []any{
					map[string]any{"name": "admin", "uuid": existingUUID},
				},
				"transport": map[string]any{
					"type": "ws",
					"path": "/wsargo",
					"headers": map[string]any{
						"Host": "argo.example.com",
					},
				},
			},
		},
	}
	initBytes, _ := json.MarshalIndent(initCfg, "", "  ")
	if err := os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), initBytes, 0644); err != nil {
		t.Fatalf("写入初始配置失败: %v", err)
	}

	cdnPort := findFreePort(0)
	if err := createSingBoxCdnTLSNode(tmpDir, "cdn.example.com", cdnPort, "", certPath, keyPath); err != nil {
		t.Fatalf("createSingBoxCdnTLSNode 失败: %v", err)
	}

	sb, err := DetectSingBox(tmpDir)
	if err != nil {
		t.Fatalf("DetectSingBox 失败: %v", err)
	}
	cfg, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	inbounds, _ := cfg["inbounds"].([]any)
	if len(inbounds) != 2 {
		t.Fatalf("期望 2 个入站，实际: %d", len(inbounds))
	}

	cdnIb, _ := inbounds[1].(map[string]any)
	cdnTag, _ := cdnIb["tag"].(string)
	if !strings.HasPrefix(cdnTag, "vless-cdn-tls-") || len(cdnTag) != len("vless-cdn-tls-")+4 {
		t.Errorf("tag 格式不符合 vless-cdn-tls-<4位随机>: %q", cdnTag)
	}
	if cdnIb["listen"] != "::" {
		t.Errorf("listen 必须为 ::，实际: %v", cdnIb["listen"])
	}
	if int(getFloat(cdnIb["listen_port"])) != cdnPort {
		t.Errorf("listen_port 错误: got %v, want %d", cdnIb["listen_port"], cdnPort)
	}

	// 检查 users 严禁 flow 且复用了 UUID
	users, _ := cdnIb["users"].([]any)
	if len(users) != 1 {
		t.Fatalf("期望 1 个用户，实际: %d", len(users))
	}
	u0, _ := users[0].(map[string]any)
	if u0["uuid"] != existingUUID {
		t.Errorf("期望复用 UUID %s，实际: %v", existingUUID, u0["uuid"])
	}
	if _, hasFlow := u0["flow"]; hasFlow {
		t.Errorf("vless-cdn-tls 严禁设置 flow 字段，但检测到: %v", u0["flow"])
	}

	// 检查 TLS 配置
	tlsMap, _ := cdnIb["tls"].(map[string]any)
	if en, _ := tlsMap["enabled"].(bool); !en {
		t.Errorf("tls.enabled 必须为 true")
	}
	if tlsMap["server_name"] != "cdn.example.com" {
		t.Errorf("tls.server_name 错误: %v", tlsMap["server_name"])
	}
	alpnArr, _ := tlsMap["alpn"].([]any)
	if len(alpnArr) != 1 || alpnArr[0] != "http/1.1" {
		t.Errorf("tls.alpn 必须为 [\"http/1.1\"]，实际: %v", tlsMap["alpn"])
	}
	if tlsMap["certificate_path"] != certPath || tlsMap["key_path"] != keyPath {
		t.Errorf("证书路径不匹配: cert=%v key=%v", tlsMap["certificate_path"], tlsMap["key_path"])
	}

	// 检查 transport 配置
	trMap, _ := cdnIb["transport"].(map[string]any)
	wsPath, _ := trMap["path"].(string)
	if !regexp.MustCompile(`^/ws[0-9a-f]{8}$`).MatchString(wsPath) {
		t.Errorf("ws path 格式异常: %q", wsPath)
	}
	if int(getFloat(trMap["max_early_data"])) != 2560 || trMap["early_data_header_name"] != "Sec-WebSocket-Protocol" {
		t.Errorf("early_data 配置不完整: %+v", trMap)
	}

	// 检查 singbox_inbound_addrs.json
	rawAddrs := sb.loadRawInboundAddrs()
	if len(rawAddrs[cdnTag]) != 1 {
		t.Fatalf("singbox_inbound_addrs.json 缺少 %s 条目", cdnTag)
	}
	if int(getFloat(rawAddrs[cdnTag][0]["server_port"])) != cdnPort {
		t.Errorf("addrs server_port 错误: %v", rawAddrs[cdnTag][0]["server_port"])
	}

	// 检查 NodeDetail 返回 IsCdnTLS=true 且 IsReality=false
	detail, err := sb.NodeDetail(2000)
	if err != nil {
		t.Fatalf("NodeDetail(2000) 失败: %v", err)
	}
	if !detail.IsCdnTLS || detail.IsReality || detail.IsTuicHy2 || !detail.ServerHasTLS {
		t.Errorf("NodeDetail 标记错误: IsCdnTLS=%v IsReality=%v IsTuicHy2=%v ServerHasTLS=%v",
			detail.IsCdnTLS, detail.IsReality, detail.IsTuicHy2, detail.ServerHasTLS)
	}
	if detail.CertDomain != "cdn.example.com" || detail.CertFile != certPath || detail.KeyFile != keyPath {
		t.Errorf("NodeDetail 证书信息回显错误: %+v", detail)
	}

	// 测试 1: 无额外 addrs 时，端口保留 cdnPort（绝不被 isArgoWs 强改 443）
	defaultLinks := sb.buildLinksForUser("vless", cdnTag, cdnPort, cdnIb, u0, "1.2.3.4", nil)
	if len(defaultLinks) != 1 {
		t.Fatalf("期望生成 1 条默认链接，实际: %d", len(defaultLinks))
	}
	uDef, err := url.Parse(defaultLinks[0])
	if err != nil {
		t.Fatalf("解析默认链接失败: %v", err)
	}
	if uDef.Hostname() != "cdn.example.com" || uDef.Port() != intToStr(cdnPort) {
		t.Errorf("默认链接地址/端口错误: host=%s port=%s (want cdn.example.com:%d), raw=%s",
			uDef.Hostname(), uDef.Port(), cdnPort, defaultLinks[0])
	}
	qDef := uDef.Query()
	if qDef.Get("encryption") != "none" || qDef.Get("security") != "tls" || qDef.Get("type") != "ws" ||
		qDef.Get("host") != "cdn.example.com" || qDef.Get("sni") != "cdn.example.com" ||
		qDef.Get("alpn") != "http/1.1" || qDef.Get("fp") != "chrome" ||
		qDef.Get("path") != wsPath+"?ed=2560" {
		t.Errorf("默认链接查询参数不符预期: %v (raw=%s)", qDef, defaultLinks[0])
	}
	if qDef.Get("flow") != "" {
		t.Errorf("链接不应包含 flow 参数: %s", defaultLinks[0])
	}
	if qDef.Get("allowInsecure") != "" {
		t.Errorf("链接不应包含多余 allowInsecure 参数: %s", defaultLinks[0])
	}

	// 测试 2: 优选 IPv4 / IPv6 场景
	prefAddrs := []NodeAddrItem{
		{Server: "104.16.1.1", ServerPort: 8443, Remark: "CF优选"},
		{Server: "2606:4700::1", ServerPort: cdnPort, Remark: "IPv6优选"},
	}
	prefLinks := sb.buildLinksForUser("vless", cdnTag, cdnPort, cdnIb, u0, "1.2.3.4", prefAddrs)
	if len(prefLinks) != 2 {
		t.Fatalf("期望 2 条优选链接，实际: %d", len(prefLinks))
	}
	uPref1, _ := url.Parse(prefLinks[0])
	if uPref1.Hostname() != "104.16.1.1" || uPref1.Port() != "8443" {
		t.Errorf("优选 IPv4 链接地址/端口错误: %s", prefLinks[0])
	}
	if uPref1.Query().Get("sni") != "cdn.example.com" || uPref1.Query().Get("host") != "cdn.example.com" || uPref1.Query().Get("alpn") != "http/1.1" {
		t.Errorf("优选 IPv4 链接 SNI/Host/ALPN 未保持域名配置: %s", prefLinks[0])
	}
	if !strings.Contains(prefLinks[1], "@[2606:4700::1]:"+intToStr(cdnPort)) {
		t.Errorf("优选 IPv6 链接未使用方括号包裹或端口被篡改: %s", prefLinks[1])
	}

	// 测试 3: UpdateNodeConfig 修改优选 IP 后仍保留 alpn: ["http/1.1"] 且服务端 TLS 保持开启
	if err := sb.UpdateNodeConfig(2000, "::", cdnPort, prefAddrs, false, "cdn.example.com", nil); err != nil {
		t.Fatalf("UpdateNodeConfig 失败: %v", err)
	}
	updatedAddrs := sb.loadRawInboundAddrs()[cdnTag]
	if len(updatedAddrs) != 2 {
		t.Fatalf("更新后 addrs 数量错误: %d", len(updatedAddrs))
	}
	tls0, _ := updatedAddrs[0]["tls"].(map[string]any)
	alpn0, _ := tls0["alpn"].([]any)
	if len(alpn0) != 1 || alpn0[0] != "http/1.1" {
		t.Errorf("UpdateNodeConfig 后 addrs.tls.alpn 丢失: %+v", tls0)
	}
}

func intToStr(n int) string {
	return (&big.Int{}).SetInt64(int64(n)).String()
}

func TestEmbeddedSingBox_ValidatesVlessCdnTLSConfig(t *testing.T) {
	tmpDir := t.TempDir()
	certPath, keyPath := generateTestSelfSignedCert(t, tmpDir, "cdn.verify.test")
	port := findFreePort(0)

	inbounds := sbinbound.NewRegistry()
	outbounds := sboutbound.NewRegistry()
	endpoints := sbendpoint.NewRegistry()
	dnsReg := sbdns.NewTransportRegistry()
	vless.RegisterInbound(inbounds)
	direct.RegisterOutbound(outbounds)
	local.RegisterTransport(dnsReg)

	ctx := sbox.Context(
		context.Background(),
		inbounds,
		outbounds,
		endpoints,
		dnsReg,
		sbservice.NewRegistry(),
		sbcertificate.NewRegistry(),
	)

	rawCfg := map[string]any{
		"log": map[string]any{"level": "error"},
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-cdn-tls-test",
				"listen":      "127.0.0.1",
				"listen_port": port,
				"users": []any{
					map[string]any{
						"name": "admin",
						"uuid": "11111111-2222-3333-4444-555555555555",
					},
				},
				"tls": map[string]any{
					"enabled":          true,
					"server_name":      "cdn.verify.test",
					"alpn":             []string{"http/1.1"},
					"certificate_path": certPath,
					"key_path":         keyPath,
				},
				"transport": map[string]any{
					"type":                   "ws",
					"path":                   "/ws8a1b2c3d",
					"headers":                map[string]any{"Host": "cdn.verify.test"},
					"max_early_data":         2560,
					"early_data_header_name": "Sec-WebSocket-Protocol",
				},
			},
		},
		"outbounds": []any{
			map[string]any{"type": "direct", "tag": "direct"},
		},
	}

	opt, err := decodeSingBoxOptions[option.Options](ctx, rawCfg)
	if err != nil {
		t.Fatalf("sing-box v1.14.9 解析 vless-cdn-tls 配置失败: %v", err)
	}
	instance, err := sbox.New(sbox.Options{
		Context: ctx,
		Options: opt,
	})
	if err != nil {
		t.Fatalf("sing-box v1.14.9 创建 vless-cdn-tls 实例失败: %v", err)
	}
	if err := instance.Start(); err != nil {
		t.Fatalf("sing-box v1.14.9 启动 vless-cdn-tls 入站失败: %v", err)
	}
	defer instance.Close()

	// 验证监听端口已真实就绪
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", intToStr(port)), 2*time.Second)
	if err != nil {
		t.Fatalf("无法连接到内嵌 sing-box 监听的 vless-cdn-tls 端口 %d: %v", port, err)
	}
	_ = conn.Close()
}

func TestSUI_VlessCdnTLS_NoArgoMisdetectionAndAPISchema(t *testing.T) {
	// 1. 测试 buildLinksFromInbound 不会将 vless-cdn-tls 误判为 isArgo
	tmpDir := t.TempDir()
	// 故意放一个 gateway_meta.json 确认不会把 cdn-tls 的 path 或端口覆盖掉
	_ = os.WriteFile(filepath.Join(tmpDir, "gateway_meta.json"), []byte(`{"domain":"argo.wrong.com","ws_path":"/wsargo"}`), 0644)

	s := &SUI{Host: "1.2.3.4", workDir: tmpDir}
	outJSON := []byte(`{
		"type": "vless",
		"tag": "vless-cdn-tls-abcd",
		"listen": "::",
		"listen_port": 2053,
		"tls": {
			"enabled": true,
			"server_name": "cdn.example.com",
			"alpn": ["http/1.1"]
		},
		"transport": {
			"type": "ws",
			"path": "/ws8a1b2c3d",
			"headers": {"Host": "cdn.example.com"},
			"max_early_data": 2560,
			"early_data_header_name": "Sec-WebSocket-Protocol"
		},
		"users": [
			{"name": "admin", "uuid": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}
		]
	}`)

	// 1a. 无 addrs 时：端口保持 2053，不改 443，path 不被 gateway_meta 覆盖
	linksNoAddr := s.buildLinksFromInbound(outJSON, nil, nil, "1.2.3.4", "vless-cdn-tls-abcd")
	if len(linksNoAddr) != 1 {
		t.Fatalf("期望 1 条默认链接，实际: %d", len(linksNoAddr))
	}
	u0, err := url.Parse(linksNoAddr[0])
	if err != nil {
		t.Fatalf("解析链接失败: %v", err)
	}
	if u0.Hostname() != "cdn.example.com" || u0.Port() != "2053" {
		t.Errorf("s-ui vless-cdn-tls 被误改端口或地址: %s", linksNoAddr[0])
	}
	q0 := u0.Query()
	if q0.Get("security") != "tls" || q0.Get("sni") != "cdn.example.com" || q0.Get("host") != "cdn.example.com" ||
		q0.Get("alpn") != "http/1.1" || q0.Get("fp") != "chrome" || q0.Get("path") != "/ws8a1b2c3d?ed=2560" ||
		q0.Get("encryption") != "none" || q0.Get("type") != "ws" {
		t.Errorf("s-ui vless-cdn-tls 链接参数不符预期: %v (raw=%s)", q0, linksNoAddr[0])
	}
	if q0.Get("flow") != "" || q0.Get("allowInsecure") != "" {
		t.Errorf("s-ui vless-cdn-tls 不应包含 flow 或 allowInsecure: %s", linksNoAddr[0])
	}

	// 1b. 带优选 IP addrs
	addrsJSON := []byte(`[
		{"server": "104.16.1.1", "server_port": 8443, "remark": "CF优选", "tls": {"enabled": true, "insecure": false, "server_name": "cdn.example.com", "alpn": ["http/1.1"], "utls": {"enabled": true, "fingerprint": "chrome"}}}
	]`)
	clientCfg := []byte(`{"vless": {"uuid": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "flow": "xtls-rprx-vision"}}`)
	linksPref := s.buildLinksFromInbound(outJSON, addrsJSON, clientCfg, "1.2.3.4", "vless-cdn-tls-abcd")
	if len(linksPref) != 1 {
		t.Fatalf("期望 1 条优选链接，实际: %d", len(linksPref))
	}
	u1, _ := url.Parse(linksPref[0])
	if u1.Hostname() != "104.16.1.1" || u1.Port() != "8443" {
		t.Errorf("s-ui 优选 IP 链接地址/端口错误: %s", linksPref[0])
	}
	if u1.Query().Get("flow") != "" {
		t.Errorf("即使 clientCfg 中有 vision flow，ws 传输层也绝不能输出 flow: %s", linksPref[0])
	}
	if u1.Query().Get("alpn") != "http/1.1" || u1.Query().Get("sni") != "cdn.example.com" {
		t.Errorf("s-ui 优选 IP 链接缺少 alpn 或 sni: %s", linksPref[0])
	}

	// 2. 通过 mock s-ui API 验证独立 TLS 模板命名 (cdn-tls-<domain>)、pinSHA256=""、NodeDetail 与 UpdateNodeConfig
	var savedTLS map[string]any
	var savedInbound map[string]any
	var editedInbound map[string]any

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tls"):
			// 故意返回一个同名 TUIC/Hy2 的 h3 模板，验证不会被复用！
			list := []map[string]any{
				{
					"id":   1,
					"name": "cdn.example.com",
					"server": map[string]any{
						"enabled":     true,
						"server_name": "cdn.example.com",
						"alpn":        []string{"h3"},
					},
				},
			}
			if savedTLS != nil {
				list = append(list, savedTLS)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"obj":     map[string]any{"tls": list},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/inbounds"):
			var list []map[string]any
			if savedInbound != nil {
				list = append(list, savedInbound)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"obj":     map[string]any{"inbounds": list},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/save"):
			_ = r.ParseForm()
			objType := r.FormValue("object")
			action := r.FormValue("action")
			dataStr := r.FormValue("data")
			var payload map[string]any
			_ = json.Unmarshal([]byte(dataStr), &payload)
			if objType == "tls" {
				payload["id"] = float64(2)
				savedTLS = payload
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"obj":     map[string]any{"id": 2},
				})
				return
			}
			if objType == "inbounds" {
				payload["id"] = float64(10)
				if action == "edit" {
					editedInbound = payload
				} else {
					savedInbound = payload
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"obj":     map[string]any{"id": 10},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{}})
		}
	}))
	defer ts.Close()

	tsURL, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("解析 mock s-ui URL 失败: %v", err)
	}
	mockPort := 80
	if pStr := tsURL.Port(); pStr != "" {
		if pv, ok := (&big.Int{}).SetString(pStr, 10); ok {
			mockPort = int(pv.Int64())
		}
	}
	mockSUI := &SUI{
		Host:     tsURL.Hostname(),
		Port:     mockPort,
		BasePath: "/",
		Scheme:   tsURL.Scheme,
		token:    "test-token",
		client:   ts.Client(),
	}

	tlsID, err := ensureSUICdnTLSTemplate(mockSUI, "cdn.example.com", "/home/ssc/cdn.example.com/fullchain.pem", "/home/ssc/cdn.example.com/privkey.pem")
	if err != nil {
		t.Fatalf("ensureSUICdnTLSTemplate 失败: %v", err)
	}
	if int(getFloat(tlsID)) != 2 {
		t.Fatalf("期望新建独立 TLS 模板 id=2（不复用 id=1 的 h3 模板），实际: %v", tlsID)
	}
	if savedTLS["name"] != "cdn-tls-cdn.example.com" {
		t.Errorf("s-ui TLS 模板名必须为 cdn-tls-cdn.example.com，实际: %v", savedTLS["name"])
	}
	srvTLS, _ := savedTLS["server"].(map[string]any)
	srvALPN, _ := srvTLS["alpn"].([]any)
	if len(srvALPN) != 1 || srvALPN[0] != "http/1.1" {
		t.Errorf("s-ui TLS server.alpn 必须为 [\"http/1.1\"]，实际: %v", srvTLS["alpn"])
	}

	// 模拟保存后的 inbound 并测试 NodeDetail 和 UpdateNodeConfig
	savedInbound = map[string]any{
		"id":          float64(10),
		"type":        "vless",
		"tag":         "vless-cdn-tls-mock",
		"tls_id":      float64(2),
		"listen":      "::",
		"listen_port": float64(2053),
		"transport": map[string]any{
			"type":    "ws",
			"path":    "/ws12345678",
			"headers": map[string]any{"Host": "cdn.example.com"},
		},
		"addrs": []any{
			map[string]any{
				"server":      "cdn.example.com",
				"server_port": float64(2053),
				"tls": map[string]any{
					"enabled":     true,
					"insecure":    false,
					"pinSHA256":   "",
					"server_name": "cdn.example.com",
					"alpn":        []string{"http/1.1"},
				},
			},
		},
	}

	detail, err := mockSUI.NodeDetail(10)
	if err != nil {
		t.Fatalf("s-ui NodeDetail 失败: %v", err)
	}
	if !detail.IsCdnTLS || detail.IsReality || detail.IsTuicHy2 || !detail.ServerHasTLS {
		t.Errorf("s-ui NodeDetail 标记错误: %+v", detail)
	}
	if detail.CertDomain != "cdn.example.com" || detail.CertType != "self_signed" {
		t.Errorf("s-ui NodeDetail 证书回显错误: domain=%q type=%q", detail.CertDomain, detail.CertType)
	}

	// 验证 s-ui NodeDetail 在 addrs 为空时，默认回显 CDN 域名和监听端口（绝不抢先填入宿主机公网 IP）
	savedInbound["addrs"] = []any{}
	detailEmptyAddrs, err := mockSUI.NodeDetail(10)
	if err != nil {
		t.Fatalf("s-ui NodeDetail(空addrs) 失败: %v", err)
	}
	if len(detailEmptyAddrs.Addrs) != 1 || detailEmptyAddrs.Addrs[0].Server != "cdn.example.com" || detailEmptyAddrs.Addrs[0].ServerPort != 2053 {
		t.Errorf("s-ui vless-cdn-tls 空 addrs 应回显 CDN 域名 cdn.example.com:2053，实际: %+v", detailEmptyAddrs.Addrs)
	}

	// 更新优选 IP 并确认保留 pinSHA256="" 与 alpn=["http/1.1"]
	if err := mockSUI.UpdateNodeConfig(10, "::", 8443, []NodeAddrItem{
		{Server: "104.16.1.1", ServerPort: 8443, Remark: "CF优选"},
	}, true, "cdn.example.com", nil); err != nil {
		t.Fatalf("s-ui UpdateNodeConfig 失败: %v", err)
	}
	if editedInbound == nil {
		t.Fatalf("UpdateNodeConfig 未触发保存")
	}
	editedAddrs, _ := editedInbound["addrs"].([]any)
	if len(editedAddrs) != 1 {
		t.Fatalf("editedAddrs 数量错误: %d", len(editedAddrs))
	}
	addr0, _ := editedAddrs[0].(map[string]any)
	addrTLS, _ := addr0["tls"].(map[string]any)
	if pin, exists := addrTLS["pinSHA256"]; !exists || pin != "" {
		t.Errorf("s-ui UpdateNodeConfig 必须显式保留 pinSHA256:\"\"，实际: %+v", addrTLS)
	}
	alpnEdit, _ := addrTLS["alpn"].([]any)
	if len(alpnEdit) != 1 || alpnEdit[0] != "http/1.1" {
		t.Errorf("s-ui UpdateNodeConfig 必须保留 alpn:[\"http/1.1\"]，实际: %+v", addrTLS)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe 失败: %v", err)
	}
	os.Stdout = w
	fn()
	_ = w.Close()
	os.Stdout = orig
	out, _ := io.ReadAll(r)
	_ = r.Close()
	return string(out)
}

func TestToolSingboxParsePorts_IgnoresVlessCdnTLS(t *testing.T) {
	tmpDir := t.TempDir()

	// 场景 1: 仅有 vless-cdn-tls 时，绝不能输出 old_node_port
	onlyCdnPath := filepath.Join(tmpDir, "only_cdn.json")
	_ = os.WriteFile(onlyCdnPath, []byte(`{
		"inbounds": [
			{
				"type": "vless",
				"tag": "vless-cdn-tls-a1b2",
				"listen": "::",
				"listen_port": 2053,
				"tls": {"enabled": true, "server_name": "cdn.example.com", "alpn": ["http/1.1"]},
				"transport": {"type": "ws", "path": "/ws8a1b2c3d"}
			}
		]
	}`), 0644)

	out1 := captureStdout(t, func() {
		toolSingboxParsePorts([]string{onlyCdnPath})
	})
	if strings.Contains(out1, "old_node_port") || strings.Contains(out1, "old_reality_port") {
		t.Errorf("toolSingboxParsePorts 误匹配了 vless-cdn-tls: %q", out1)
	}

	// 场景 2: 三者共存时，只识别 argo 为 old_node_port，reality 为 old_reality_port
	mixedPath := filepath.Join(tmpDir, "mixed.json")
	_ = os.WriteFile(mixedPath, []byte(`{
		"inbounds": [
			{
				"type": "vless",
				"tag": "vless-cdn-tls-a1b2",
				"listen": "::",
				"listen_port": 2053,
				"tls": {"enabled": true, "server_name": "cdn.example.com", "alpn": ["http/1.1"]},
				"transport": {"type": "ws", "path": "/ws8a1b2c3d"}
			},
			{
				"type": "vless",
				"tag": "vless-argo-c3d4",
				"listen": "127.0.0.1",
				"listen_port": 2082,
				"transport": {"type": "ws", "path": "/wsargo"}
			},
			{
				"type": "vless",
				"tag": "vless-reality-e5f6",
				"listen": "::",
				"listen_port": 2083,
				"tls": {"enabled": true, "reality": {"enabled": true}}
			}
		]
	}`), 0644)

	out2 := captureStdout(t, func() {
		toolSingboxParsePorts([]string{mixedPath})
	})
	if !strings.Contains(out2, "old_node_port=2082") {
		t.Errorf("期望 old_node_port=2082，实际输出: %q", out2)
	}
	if strings.Contains(out2, "old_node_port=2053") {
		t.Errorf("不应将 vless-cdn-tls(2053) 误识别为 old_node_port，实际输出: %q", out2)
	}
	if !strings.Contains(out2, "old_ws_path=wsargo") {
		t.Errorf("期望 old_ws_path=wsargo，实际输出: %q", out2)
	}
	if !strings.Contains(out2, "old_reality_port=2083") {
		t.Errorf("期望 old_reality_port=2083，实际输出: %q", out2)
	}
}

func TestSingBoxCdnTLS_CloneToTunnels_BranchLinks_And_Delete(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
	configurePanel(tmpDir)
	certPath, keyPath := generateTestSelfSignedCert(t, tmpDir, "cdn.branch.test")

	initCfg := map[string]any{"inbounds": []any{}}
	initBytes, _ := json.MarshalIndent(initCfg, "", "  ")
	if err := os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), initBytes, 0644); err != nil {
		t.Fatalf("写入初始配置失败: %v", err)
	}

	cdnPort := findFreePort(0)
	if err := createSingBoxCdnTLSNode(tmpDir, "cdn.branch.test", cdnPort, "/ws9988aabb", certPath, keyPath); err != nil {
		t.Fatalf("createSingBoxCdnTLSNode 失败: %v", err)
	}

	sb, err := DetectSingBox(tmpDir)
	if err != nil {
		t.Fatalf("DetectSingBox 失败: %v", err)
	}
	cfgBefore, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	inbsBefore, _ := cfgBefore["inbounds"].([]any)
	if len(inbsBefore) != 1 {
		t.Fatalf("期望 1 个母入站，实际: %d", len(inbsBefore))
	}
	cdnTag, _ := inbsBefore[0].(map[string]any)["tag"].(string)

	// 1. CloneToTunnels 分支克隆
	tunnels := []*Tunnel{
		{
			Slot:           1,
			Port:           findFreePort(0),
			Status:         "up",
			TargetRegion:   "JP",
			TargetPoolType: "residential",
			Node: Node{
				HostName:    "jp-home.test.net",
				CountryCode: "JP",
			},
		},
	}
	if _, err := sb.CloneToTunnels(1000, []string{"jp-home.test.net"}, tunnels); err != nil {
		t.Fatalf("CloneToTunnels 失败: %v", err)
	}

	// 验证克隆后的分支用户不含 flow 字段
	cfgCloned, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	ibCloned, _ := cfgCloned["inbounds"].([]any)[0].(map[string]any)
	usersCloned, _ := ibCloned["users"].([]any)
	if len(usersCloned) < 2 {
		t.Fatalf("期望克隆后至少有 2 个用户，实际: %d", len(usersCloned))
	}
	branchUser, _ := usersCloned[1].(map[string]any)
	if _, hasFlow := branchUser["flow"]; hasFlow {
		t.Errorf("克隆的 vless-cdn-tls 分支用户严禁包含 flow 字段: %+v", branchUser)
	}

	// 2. InboundBranchLinks 验证分支链接保留真实端口、TLS、WS、ALPN 且无 flow/allowInsecure
	branchLinks := sb.InboundBranchLinks(1000, 1002, cdnTag+" (家宽-日本)", "1.2.3.4")
	if len(branchLinks) != 1 {
		t.Fatalf("期望生成 1 条分支链接，实际: %d", len(branchLinks))
	}
	uBr, err := url.Parse(branchLinks[0])
	if err != nil {
		t.Fatalf("解析分支链接失败: %v", err)
	}
	if uBr.Hostname() != "cdn.branch.test" || uBr.Port() != intToStr(cdnPort) {
		t.Errorf("分支链接地址或端口异常: got %s:%s, want cdn.branch.test:%d, raw=%s",
			uBr.Hostname(), uBr.Port(), cdnPort, branchLinks[0])
	}
	qBr := uBr.Query()
	if qBr.Get("security") != "tls" || qBr.Get("type") != "ws" || qBr.Get("sni") != "cdn.branch.test" ||
		qBr.Get("host") != "cdn.branch.test" || qBr.Get("alpn") != "http/1.1" || qBr.Get("fp") != "chrome" ||
		qBr.Get("path") != "/ws9988aabb?ed=2560" || qBr.Get("encryption") != "none" {
		t.Errorf("分支链接参数不完整: %v (raw=%s)", qBr, branchLinks[0])
	}
	if qBr.Get("flow") != "" || qBr.Get("allowInsecure") != "" {
		t.Errorf("分支链接不应包含 flow 或 allowInsecure: %s", branchLinks[0])
	}

	// 3. DeleteInbounds 删除母节点后：addrs 记录被清理且 detectExistingPresets 恢复 Exists: false
	if err := sb.DeleteInbounds([]int{1000}, nil); err != nil {
		t.Fatalf("DeleteInbounds 失败: %v", err)
	}
	rawAddrsAfter := sb.loadRawInboundAddrs()
	if _, stillExists := rawAddrsAfter[cdnTag]; stillExists {
		t.Errorf("DeleteInbounds 删除母节点后，singbox_inbound_addrs.json 仍残留 tag=%s", cdnTag)
	}
	configurePanel(tmpDir)
	existingAfter := detectExistingPresets(tmpDir)
	if existingAfter["vless_cdn_tls"].Exists {
		t.Errorf("删除 vless-cdn-tls 母节点后，detectExistingPresets 应恢复 Exists=false，实际: %+v", existingAfter["vless_cdn_tls"])
	}
}

func TestVlessCdnTLS_UnlimitedCreation_And_OtherPresetsRestricted(t *testing.T) {
	tmpDir := t.TempDir()
	origDir := basePathDir
	basePathDir = tmpDir
	defer func() {
		basePathDir = origDir
		configurePanel("")
		invalidateInbounds()
	}()

	_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
	configurePanel(tmpDir)
	invalidateInbounds()

	cert1, key1 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "c1"), "cdn1.example.test")
	cert2, key2 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "c2"), "cdn2.example.test")
	cert3, key3 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "c3"), "cdn3.example.test")
	cert1New, key1New := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "c1new"), "cdn1-new.example.test")

	// 预置 argo / reality / tuic 三类基础节点，验证其防重限制保持不变
	argoPort := findFreePort(0)
	realityPort := findFreePortExcluding(0, map[int]bool{argoPort: true})
	tuicPort := findFreePortExcluding(0, map[int]bool{argoPort: true, realityPort: true})
	initCfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-init",
				"listen":      "127.0.0.1",
				"listen_port": argoPort,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"transport":   map[string]any{"type": "ws", "path": "/wsargo", "headers": map[string]any{"Host": "argo.example.test"}},
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-reality-init",
				"listen":      "::",
				"listen_port": realityPort,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision"}},
				"tls":         map[string]any{"enabled": true, "server_name": "apple.com", "reality": map[string]any{"enabled": true}},
			},
			map[string]any{
				"type":        "tuic",
				"tag":         "tuic-init",
				"listen":      "::",
				"listen_port": tuicPort,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555", "password": "pass"}},
				"tls":         map[string]any{"enabled": true, "server_name": "tuic.example.test", "certificate_path": cert1, "key_path": key1},
			},
		},
	}
	initBytes, _ := json.MarshalIndent(initCfg, "", "  ")
	if err := os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), initBytes, 0644); err != nil {
		t.Fatalf("写入初始配置失败: %v", err)
	}

	createHandler := apiNodeCreatePresetHandler(nil)
	postCreate := func(payload map[string]any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/node/create_preset", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		createHandler(rec, req)
		return rec
	}

	// 1. 其他三类基础预设仍然严格拦截重复创建
	for _, preset := range []string{"vless_argo", "vless_reality", "tuic"} {
		rec := postCreate(map[string]any{"preset": preset, "domain": "dup.example.test"})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("基础预设 %s 已存在时应返回 400，实际: %d body=%s", preset, rec.Code, rec.Body.String())
		}
	}

	// 2. 连续无限制创建 3 个 vless-cdn-tls 节点（2 个自动分配端口 + 1 个指定空闲端口）
	explicitPort := findFreePortExcluding(0, map[int]bool{argoPort: true, realityPort: true, tuicPort: true})
	for i, tc := range []map[string]any{
		{"preset": "vless_cdn_tls", "domain": "cdn1.example.test", "port": 0, "cert_type": "custom", "cert_file": cert1, "key_file": key1},
		{"preset": "vless_cdn_tls", "domain": "cdn2.example.test", "port": 0, "cert_type": "custom", "cert_file": cert2, "key_file": key2},
		{"preset": "vless_cdn_tls", "domain": "cdn3.example.test", "port": explicitPort, "cert_type": "custom", "cert_file": cert3, "key_file": key3},
	} {
		rec := postCreate(tc)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 个 vless-cdn-tls 创建失败: status=%d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}

	// 3. 尝试复用已被占用的端口创建第 4 个 vless-cdn-tls，必须被端口冲突校验拦截
	recConflict := postCreate(map[string]any{
		"preset":    "vless_cdn_tls",
		"domain":    "cdn4.example.test",
		"port":      explicitPort,
		"cert_type": "custom",
		"cert_file": cert1,
		"key_file":  key1,
	})
	if recConflict.Code != http.StatusBadRequest {
		t.Errorf("重复端口创建 vless-cdn-tls 应返回 400，实际: %d body=%s", recConflict.Code, recConflict.Body.String())
	}

	// 4. 核验配置中 3 个 vless-cdn-tls 的 tag 唯一、端口互不冲突
	sb, err := DetectSingBox(tmpDir)
	if err != nil {
		t.Fatalf("DetectSingBox 失败: %v", err)
	}
	cfg, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	inbs, _ := cfg["inbounds"].([]any)
	if len(inbs) != 6 {
		t.Fatalf("期望共 6 个入站(3基础+3cdn)，实际: %d", len(inbs))
	}
	seenTags := map[string]bool{}
	seenPorts := map[int]bool{}
	for _, raw := range inbs {
		m := raw.(map[string]any)
		tag, _ := m["tag"].(string)
		port := int(getFloat(m["listen_port"]))
		if seenTags[tag] {
			t.Errorf("检测到重复 tag: %s", tag)
		}
		seenTags[tag] = true
		if seenPorts[port] {
			t.Errorf("检测到重复监听端口: %d (tag=%s)", port, tag)
		}
		seenPorts[port] = true
	}

	// 5. 核验 /api/node/preset_info 返回 count=3, allow_multiple=true, nodes=3 且推荐端口不冲突
	infoReq := httptest.NewRequest(http.MethodGet, "/api/node/preset_info", nil)
	infoRec := httptest.NewRecorder()
	apiNodePresetInfoHandler(infoRec, infoReq)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("preset_info 失败: %d %s", infoRec.Code, infoRec.Body.String())
	}
	var infoResp struct {
		CdnDefaultPort int                           `json:"cdn_default_port"`
		ExistingNodes  map[string]ExistingPresetInfo `json:"existing_nodes"`
	}
	if err := json.Unmarshal(infoRec.Body.Bytes(), &infoResp); err != nil {
		t.Fatalf("解析 preset_info 响应失败: %v", err)
	}
	cdnInfo := infoResp.ExistingNodes["vless_cdn_tls"]
	if !cdnInfo.Exists || cdnInfo.Count != 3 || !cdnInfo.AllowMultiple || len(cdnInfo.Nodes) != 3 {
		t.Errorf("preset_info vless_cdn_tls 信息不符预期: %+v", cdnInfo)
	}
	if seenPorts[infoResp.CdnDefaultPort] {
		t.Errorf("cdn_default_port (%d) 与已占用端口冲突: %v", infoResp.CdnDefaultPort, seenPorts)
	}
	if infoResp.ExistingNodes["vless_argo"].AllowMultiple || infoResp.ExistingNodes["vless_reality"].AllowMultiple || infoResp.ExistingNodes["tuic"].AllowMultiple || infoResp.ExistingNodes["hysteria2"].AllowMultiple {
		t.Errorf("其他基础预设的 allow_multiple 必须为 false")
	}

	// 6. 单独为第 1 个 vless-cdn-tls (baseID=4000) 换绑证书，验证不干扰第 2/3 个节点
	if err := updateCdnTLSCert(tmpDir, 4000, "cdn1-new.example.test", cert1New, key1New); err != nil {
		t.Fatalf("updateCdnTLSCert 失败: %v", err)
	}
	cfgAfterCert, _ := sb.loadConfig()
	inbsAfterCert, _ := cfgAfterCert["inbounds"].([]any)
	ibCdn1 := inbsAfterCert[3].(map[string]any)
	ibCdn2 := inbsAfterCert[4].(map[string]any)
	if ibCdn1["tls"].(map[string]any)["server_name"] != "cdn1-new.example.test" ||
		ibCdn1["tls"].(map[string]any)["certificate_path"] != cert1New {
		t.Errorf("cdn1 证书换绑未生效: %+v", ibCdn1["tls"])
	}
	if ibCdn2["tls"].(map[string]any)["server_name"] != "cdn2.example.test" ||
		ibCdn2["tls"].(map[string]any)["certificate_path"] != cert2 {
		t.Errorf("cdn1 证书换绑意外干扰了 cdn2: %+v", ibCdn2["tls"])
	}
}

func TestVlessCdnTLS_Delete_SingBox_And_StrictGuard(t *testing.T) {
	tmpDir := t.TempDir()
	origDir := basePathDir
	basePathDir = tmpDir
	defer func() {
		basePathDir = origDir
		configurePanel("")
		invalidateInbounds()
		branchToggleMu.Lock()
		disabledBranches = make(map[string]bool)
		branchTogglePath = ""
		branchToggleMu.Unlock()
	}()

	_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
	configurePanel(tmpDir)
	initBranchToggle(tmpDir)
	invalidateInbounds()

	cert1, key1 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "d1"), "cdn-del1.example.test")
	cert2, key2 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "d2"), "cdn-del2.example.test")

	argoPort := findFreePort(0)
	cdn1Port := findFreePortExcluding(0, map[int]bool{argoPort: true})
	realityPort := findFreePortExcluding(0, map[int]bool{argoPort: true, cdn1Port: true})
	cdn2Port := findFreePortExcluding(0, map[int]bool{argoPort: true, cdn1Port: true, realityPort: true})

	initCfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-base",
				"listen":      "127.0.0.1",
				"listen_port": argoPort,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"transport":   map[string]any{"type": "ws", "path": "/wsargo", "headers": map[string]any{"Host": "argo.example.test"}},
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-cdn-tls-aaa1",
				"listen":      "::",
				"listen_port": cdn1Port,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"tls":         map[string]any{"enabled": true, "server_name": "cdn-del1.example.test", "alpn": []string{"http/1.1"}, "certificate_path": cert1, "key_path": key1},
				"transport":   map[string]any{"type": "ws", "path": "/ws1111aaaa", "headers": map[string]any{"Host": "cdn-del1.example.test"}},
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-reality-base",
				"listen":      "::",
				"listen_port": realityPort,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision"}},
				"tls":         map[string]any{"enabled": true, "server_name": "apple.com", "reality": map[string]any{"enabled": true}},
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-cdn-tls-bbb2",
				"listen":      "::",
				"listen_port": cdn2Port,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"tls":         map[string]any{"enabled": true, "server_name": "cdn-del2.example.test", "alpn": []string{"http/1.1"}, "certificate_path": cert2, "key_path": key2},
				"transport":   map[string]any{"type": "ws", "path": "/ws2222bbbb", "headers": map[string]any{"Host": "cdn-del2.example.test"}},
			},
		},
	}
	initBytes, _ := json.MarshalIndent(initCfg, "", "  ")
	if err := os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), initBytes, 0644); err != nil {
		t.Fatalf("写入初始配置失败: %v", err)
	}

	sb, err := DetectSingBox(tmpDir)
	if err != nil {
		t.Fatalf("DetectSingBox 失败: %v", err)
	}
	sb.saveRawInboundAddrs(map[string][]map[string]any{
		"vless-cdn-tls-aaa1": {{"server": "cdn-del1.example.test", "server_port": cdn1Port}},
		"vless-cdn-tls-bbb2": {{"server": "cdn-del2.example.test", "server_port": cdn2Port}},
	})

	t1 := &Tunnel{
		Slot: 1, Port: findFreePort(0), Status: "up", TargetRegion: "JP", TargetPoolType: "residential",
		Node: Node{HostName: "jp-shared.test.net", CountryCode: "JP"},
	}
	t2 := &Tunnel{
		Slot: 2, Port: findFreePort(0), Status: "up", TargetRegion: "US", TargetPoolType: "residential",
		Node: Node{HostName: "us-only.test.net", CountryCode: "US"},
	}
	tunnels := []*Tunnel{t1, t2}
	mgr := &Manager{
		tunnels: map[int]*Tunnel{1: t1, 2: t2},
	}

	// 为 argo(1000)、cdn1(2000)、cdn2(4000) 添加分支，其中 cdn1 挂 2 个分支
	if _, err := sb.CloneToTunnels(1000, []string{"jp-shared.test.net"}, tunnels); err != nil {
		t.Fatalf("CloneToTunnels(1000) 失败: %v", err)
	}
	if _, err := sb.CloneToTunnels(2000, []string{"jp-shared.test.net", "us-only.test.net"}, tunnels); err != nil {
		t.Fatalf("CloneToTunnels(2000) 失败: %v", err)
	}
	if _, err := sb.CloneToTunnels(4000, []string{"jp-shared.test.net"}, tunnels); err != nil {
		t.Fatalf("CloneToTunnels(4000) 失败: %v", err)
	}

	// 禁用 cdn1 直连及分支、禁用 cdn2 直连（但保留 cdn2 分流分支开启）、禁用 reality 直连（全关）
	_ = setBranchEnabled("vless-cdn-tls-aaa1", cdn1Port, false)
	_ = setBranchEnabled("vless-cdn-tls-aaa1 (家宽-日本)", cdn1Port, false)
	_ = setBranchEnabled("vless-cdn-tls-bbb2", cdn2Port, false)
	_ = setBranchEnabled("vless-reality-base", realityPort, false)
	invalidateInbounds()

	// 1. 核查 ExitsOf() 返回的 is_cdn_tls / deletable / enabled 语义
	view := mgr.ExitsOf()
	nodeByName := map[string]GroupedNode{}
	for _, n := range view.Nodes {
		nodeByName[n.Name] = n
	}
	if nodeByName["vless-argo-base"].IsCdnTLS || nodeByName["vless-argo-base"].Deletable || !nodeByName["vless-argo-base"].Enabled {
		t.Errorf("vless-argo-base 标记异常: %+v", nodeByName["vless-argo-base"])
	}
	if nodeByName["vless-reality-base"].IsCdnTLS || nodeByName["vless-reality-base"].Deletable || nodeByName["vless-reality-base"].Enabled {
		t.Errorf("vless-reality-base(已关) 标记异常: %+v", nodeByName["vless-reality-base"])
	}
	if !nodeByName["vless-cdn-tls-aaa1"].IsCdnTLS || !nodeByName["vless-cdn-tls-aaa1"].Deletable {
		t.Errorf("vless-cdn-tls-aaa1 应为可删除 CDN 节点: %+v", nodeByName["vless-cdn-tls-aaa1"])
	}
	if !nodeByName["vless-cdn-tls-bbb2"].IsCdnTLS || !nodeByName["vless-cdn-tls-bbb2"].Deletable || !nodeByName["vless-cdn-tls-bbb2"].Enabled {
		t.Errorf("vless-cdn-tls-bbb2 基础关但分流开，enabled 应为 true: %+v", nodeByName["vless-cdn-tls-bbb2"])
	}

	// 2. 通过 HTTP Handler 测试严格删除校验
	delHandler := apiNodeDeleteHandler(mgr)
	callDelete := func(method string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/node/delete", strings.NewReader(body))
		rec := httptest.NewRecorder()
		delHandler(rec, req)
		return rec
	}

	if rec := callDelete(http.MethodGet, ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/node/delete 应返回 405，实际: %d", rec.Code)
	}
	if rec := callDelete(http.MethodPost, `{"id":0}`); rec.Code != http.StatusBadRequest {
		t.Errorf("id=0 应返回 400，实际: %d", rec.Code)
	}
	if rec := callDelete(http.MethodPost, `{"id":2002}`); rec.Code != http.StatusBadRequest {
		t.Errorf("分支 ID 2002 应返回 400，实际: %d", rec.Code)
	}
	if rec := callDelete(http.MethodPost, `{"id":9000}`); rec.Code != http.StatusNotFound {
		t.Errorf("不存在节点 9000 应返回 404，实际: %d", rec.Code)
	}
	if rec := callDelete(http.MethodPost, `{"id":1000}`); rec.Code != http.StatusForbidden {
		t.Errorf("禁止删除 vless-argo(1000)，应返回 403，实际: %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := callDelete(http.MethodPost, `{"id":3000}`); rec.Code != http.StatusForbidden {
		t.Errorf("禁止删除 vless-reality(3000)，应返回 403，实际: %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. 删除中间的 vless-cdn-tls-aaa1 (id=2000)
	recDel := callDelete(http.MethodPost, `{"id":2000}`)
	if recDel.Code != http.StatusOK {
		t.Fatalf("删除 vless-cdn-tls-aaa1(2000) 失败: status=%d body=%s", recDel.Code, recDel.Body.String())
	}
	var delResp struct {
		OK              bool   `json:"ok"`
		ID              int    `json:"id"`
		Tag             string `json:"tag"`
		RemovedBranches int    `json:"removed_branches"`
		Message         string `json:"message"`
	}
	if err := json.Unmarshal(recDel.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("解析删除响应失败: %v", err)
	}
	if !delResp.OK || delResp.Tag != "vless-cdn-tls-aaa1" || delResp.RemovedBranches != 2 {
		t.Errorf("删除响应不符合预期: %+v", delResp)
	}

	// 4. 验证清理完整性与后续存活节点无损重映射 (4000 -> 3000)
	cfgAfter, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	inbsAfter, _ := cfgAfter["inbounds"].([]any)
	if len(inbsAfter) != 3 {
		t.Fatalf("删除后应剩余 3 个入站，实际: %d", len(inbsAfter))
	}
	// 新顺序: [0]=vless-argo-base(1000), [1]=vless-reality-base(2000), [2]=vless-cdn-tls-bbb2(3000)
	cdn2After := inbsAfter[2].(map[string]any)
	if cdn2After["tag"] != "vless-cdn-tls-bbb2" {
		t.Fatalf("第 3 个入站应为 vless-cdn-tls-bbb2，实际: %v", cdn2After["tag"])
	}
	foundRemappedUser := false
	for _, uRaw := range cdn2After["users"].([]any) {
		if uMap, ok := uRaw.(map[string]any); ok {
			if uMap["name"] == "soutu3000_s1" {
				foundRemappedUser = true
			}
			if uMap["name"] == "soutu4000_s1" {
				t.Errorf("vless-cdn-tls-bbb2 的分流用户未完成重映射，仍残留 soutu4000_s1")
			}
		}
	}
	if !foundRemappedUser {
		t.Errorf("vless-cdn-tls-bbb2 前移后应存在重映射分流用户 soutu3000_s1，实际 users=%+v", cdn2After["users"])
	}

	// 验证路由规则：无 soutu2000_* 残留，保留 soutu1000_s1 且 soutu3000_s1 指向共享隧道
	routeAfter := cfgAfter["route"].(map[string]any)
	rulesAfter, _ := routeAfter["rules"].([]any)
	hasArgoRoute := false
	hasCdn2RemappedRoute := false
	for _, rRaw := range rulesAfter {
		rMap, ok := rRaw.(map[string]any)
		if !ok {
			continue
		}
		ob, _ := rMap["outbound"].(string)
		for _, au := range toSUITagSlice(rMap["auth_user"]) {
			if strings.HasPrefix(au, "soutu2000_") {
				t.Errorf("被删节点 2000 的分流路由仍残留: %+v", rMap)
			}
			if au == "soutu1000_s1" && ob == "soutjpsharedtestnet" {
				hasArgoRoute = true
			}
			if au == "soutu3000_s1" && ob == "soutjpsharedtestnet" {
				hasCdn2RemappedRoute = true
			}
		}
	}
	if !hasArgoRoute || !hasCdn2RemappedRoute {
		t.Errorf("存活节点分流路由丢失: hasArgoRoute=%v hasCdn2RemappedRoute=%v rules=%+v", hasArgoRoute, hasCdn2RemappedRoute, rulesAfter)
	}

	// 验证共享隧道池出站完好无损
	obTags := map[string]bool{}
	for _, oRaw := range cfgAfter["outbounds"].([]any) {
		if oMap, ok := oRaw.(map[string]any); ok {
			if tg, _ := oMap["tag"].(string); tg != "" {
				obTags[tg] = true
			}
		}
	}
	if !obTags["soutjpsharedtestnet"] || !obTags["soutusonlytestnet"] {
		t.Errorf("删除节点不应误伤共享隧道池出站: %+v", obTags)
	}

	// 验证持久化绑定：无 2000 残留，4000 已更新为 3000
	bindingsAfter := sb.loadBranchBindings()
	has3000Binding := false
	for _, b := range bindingsAfter {
		if b.TemplateID == 2000 {
			t.Errorf("被删节点 2000 的 branchBinding 未清理: %+v", b)
		}
		if b.TemplateID == 3000 && b.Slot == 1 {
			has3000Binding = true
		}
	}
	if !has3000Binding {
		t.Errorf("前移节点 4000->3000 的 branchBinding 未正确重映射: %+v", bindingsAfter)
	}

	// 验证 addrs 与 disabled_branches 均已清理被删节点且未误伤存活节点
	rawAddrsAfter := sb.loadRawInboundAddrs()
	if _, ok := rawAddrsAfter["vless-cdn-tls-aaa1"]; ok {
		t.Errorf("singbox_inbound_addrs.json 仍残留被删节点 vless-cdn-tls-aaa1")
	}
	if _, ok := rawAddrsAfter["vless-cdn-tls-bbb2"]; !ok {
		t.Errorf("存活节点 vless-cdn-tls-bbb2 的 addrs 记录被误删")
	}
	if !isBranchEnabled("vless-cdn-tls-aaa1", cdn1Port) || !isBranchEnabled("vless-cdn-tls-aaa1 (家宽-日本)", cdn1Port) {
		t.Errorf("disabled_branches 中被删节点的开关状态未清理")
	}
	if isBranchEnabled("vless-cdn-tls-bbb2", cdn2Port) {
		t.Errorf("存活节点 vless-cdn-tls-bbb2 的禁用状态被误清除")
	}
}

func TestVlessCdnTLS_SUI_MultiCreate_And_DeleteWithBranches(t *testing.T) {
	tmpDir := t.TempDir()
	initBranchToggle(tmpDir)
	defer func() {
		branchToggleMu.Lock()
		disabledBranches = make(map[string]bool)
		branchTogglePath = ""
		branchToggleMu.Unlock()
	}()

	// 模拟完整的 s-ui 状态机
	nextInbID := 10
	nextTLSID := 10
	restarted := false

	inbounds := []map[string]any{
		{
			"id": float64(1), "type": "vless", "tag": "vless-argo-1111", "tls_id": float64(0),
			"listen": "127.0.0.1", "listen_port": float64(2082),
			"transport": map[string]any{"type": "ws", "path": "/wsargo"},
		},
		{
			"id": float64(2), "type": "vless", "tag": "vless-reality-2222", "tls_id": float64(1),
			"listen": "::", "listen_port": float64(2083),
		},
	}
	tlsList := []map[string]any{
		{"id": float64(1), "name": "reality", "server": map[string]any{"enabled": true, "reality": map[string]any{"enabled": true}}},
	}
	clients := []map[string]any{
		{
			"id": float64(1), "enable": true, "name": "admin", "remark": "",
			"inbounds": []any{float64(1), float64(2)},
			"config":   map[string]any{"vless": map[string]any{"name": "admin", "uuid": "aaaa-bbbb"}},
			"links":    []any{},
		},
	}
	routeRules := []any{
		map[string]any{"action": "route", "auth_user": []any{"soutu1_s1"}, "outbound": "soutjphome"},
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/inbounds"):
			if qID := r.URL.Query().Get("id"); qID != "" {
				var matched []map[string]any
				for _, ib := range inbounds {
					if intToStr(int(getFloat(ib["id"]))) == qID {
						matched = append(matched, ib)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"inbounds": matched}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"inbounds": inbounds}})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/tls"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"tls": tlsList}})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/clients"):
			if qID := r.URL.Query().Get("id"); qID != "" {
				var matched []map[string]any
				for _, c := range clients {
					if intToStr(int(getFloat(c["id"]))) == qID {
						matched = append(matched, c)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"clients": matched}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"clients": clients}})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/config"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"obj": map[string]any{
					"config": map[string]any{
						"route": map[string]any{
							"rules": routeRules,
							"final": "direct",
						},
					},
				},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/restartSb"):
			restarted = true
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/save"):
			_ = r.ParseForm()
			objType := r.FormValue("object")
			action := r.FormValue("action")
			dataStr := r.FormValue("data")
			switch objType {
			case "tls":
				var p map[string]any
				_ = json.Unmarshal([]byte(dataStr), &p)
				if action == "new" {
					p["id"] = float64(nextTLSID)
					nextTLSID++
					tlsList = append(tlsList, p)
				} else {
					for i, tItem := range tlsList {
						if int(getFloat(tItem["id"])) == int(getFloat(p["id"])) {
							tlsList[i] = p
							break
						}
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"id": p["id"]}})
			case "inbounds":
				if action == "del" {
					var delID int
					_ = json.Unmarshal([]byte(dataStr), &delID)
					var next []map[string]any
					for _, ib := range inbounds {
						if int(getFloat(ib["id"])) != delID {
							next = append(next, ib)
						}
					}
					inbounds = next
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
					return
				}
				var p map[string]any
				_ = json.Unmarshal([]byte(dataStr), &p)
				if action == "new" {
					p["id"] = float64(nextInbID)
					nextInbID++
					inbounds = append(inbounds, p)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{"id": p["id"]}})
			case "clients":
				if action == "del" {
					var delID int
					_ = json.Unmarshal([]byte(dataStr), &delID)
					var next []map[string]any
					for _, c := range clients {
						if int(getFloat(c["id"])) != delID {
							next = append(next, c)
						}
					}
					clients = next
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
					return
				}
				var p map[string]any
				_ = json.Unmarshal([]byte(dataStr), &p)
				if action == "new" {
					p["id"] = float64(len(clients) + 100)
					clients = append(clients, p)
				} else {
					for i, c := range clients {
						if int(getFloat(c["id"])) == int(getFloat(p["id"])) {
							clients[i] = p
							break
						}
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			case "config":
				var p map[string]any
				_ = json.Unmarshal([]byte(dataStr), &p)
				if rObj, ok := p["route"].(map[string]any); ok {
					if rr, ok := rObj["rules"].([]any); ok {
						routeRules = rr
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			}
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "obj": map[string]any{}})
		}
	}))
	defer ts.Close()

	tsURL, _ := url.Parse(ts.URL)
	mockPort := 80
	if pStr := tsURL.Port(); pStr != "" {
		if pv, ok := (&big.Int{}).SetString(pStr, 10); ok {
			mockPort = int(pv.Int64())
		}
	}
	mockSUI := &SUI{
		Host:     tsURL.Hostname(),
		Port:     mockPort,
		BasePath: "/",
		Scheme:   tsURL.Scheme,
		token:    "test-token",
		client:   ts.Client(),
		workDir:  tmpDir,
	}

	// 1. 连续创建 2 个 vless-cdn-tls 节点，验证 tag 唯一、端口不冲突、主客户端正确绑定
	tag1, err := createSUICdnTLSNodeWithClient(mockSUI, "cdn1.sui.test", 2053, "", "/home/ssc/cdn1.sui.test/fullchain.pem", "/home/ssc/cdn1.sui.test/privkey.pem")
	if err != nil {
		t.Fatalf("创建第 1 个 s-ui vless-cdn-tls 失败: %v", err)
	}
	tag2, err := createSUICdnTLSNodeWithClient(mockSUI, "cdn2.sui.test", 2087, "", "/home/ssc/cdn2.sui.test/fullchain.pem", "/home/ssc/cdn2.sui.test/privkey.pem")
	if err != nil {
		t.Fatalf("创建第 2 个 s-ui vless-cdn-tls 失败: %v", err)
	}
	if tag1 == tag2 {
		t.Errorf("两个 s-ui vless-cdn-tls 节点 tag 冲突: %s", tag1)
	}
	// 端口冲突拦截
	if _, err := createSUICdnTLSNodeWithClient(mockSUI, "cdn3.sui.test", 2053, "", "/home/ssc/cdn3.sui.test/fullchain.pem", "/home/ssc/cdn3.sui.test/privkey.pem"); err == nil {
		t.Errorf("重复端口 2053 创建 s-ui vless-cdn-tls 应报错")
	}

	// 2. 为第 1 个 vless-cdn-tls (id=10) 挂载 2 个分流客户端与路由，为第 2 个 (id=11) 挂载 1 个分流客户端与路由
	clients = append(clients,
		map[string]any{"id": float64(201), "enable": true, "name": "soutu10_s1", "inbounds": []any{float64(10)}},
		map[string]any{"id": float64(202), "enable": true, "name": "soutu10_s2", "inbounds": []any{float64(10)}},
		map[string]any{"id": float64(203), "enable": true, "name": "soutu11_s1", "inbounds": []any{float64(11)}},
	)
	routeRules = append(routeRules,
		map[string]any{"action": "route", "auth_user": []any{"soutu10_s1"}, "outbound": "soutjphome"},
		map[string]any{"action": "route", "auth_user": []any{"soutu10_s2", "soutu11_s1"}, "outbound": "soutushome"},
	)
	saveBranchBinding(tmpDir, branchBinding{TemplateID: 10, Slot: 1, Host: "jp-home"})
	saveBranchBinding(tmpDir, branchBinding{TemplateID: 10, Slot: 2, Host: "us-home"})
	saveBranchBinding(tmpDir, branchBinding{TemplateID: 11, Slot: 1, Host: "us-home"})
	_ = setBranchEnabled(tag1, 2053, false)

	// 3. 严禁删除非 vless-cdn-tls 基础节点 (argo=1, reality=2)
	if _, code, err := mockSUI.DeleteCdnTLSInbound(1, nil); err == nil || code != http.StatusForbidden {
		t.Errorf("s-ui 禁止删除 vless-argo(1)，期望 403，实际: code=%d err=%v", code, err)
	}
	if _, code, err := mockSUI.DeleteCdnTLSInbound(2, nil); err == nil || code != http.StatusForbidden {
		t.Errorf("s-ui 禁止删除 vless-reality(2)，期望 403，实际: code=%d err=%v", code, err)
	}
	if _, code, err := mockSUI.DeleteCdnTLSInbound(999, nil); err == nil || code != http.StatusNotFound {
		t.Errorf("s-ui 删除不存在节点应返回 404，实际: code=%d err=%v", code, err)
	}

	// 4. 删除第 1 个 vless-cdn-tls (id=10)
	res, code, err := mockSUI.DeleteCdnTLSInbound(10, nil)
	if err != nil || code != http.StatusOK {
		t.Fatalf("s-ui DeleteCdnTLSInbound(10) 失败: code=%d err=%v", code, err)
	}
	if res.Tag != tag1 || res.RemovedBranches != 2 {
		t.Errorf("s-ui 删除结果不符预期: %+v", res)
	}
	if !restarted {
		t.Errorf("s-ui 删除节点后未触发 restartSb 重载")
	}

	// 验证入站 10 已删除，入站 1、2、11 保留
	inbIDSet := map[int]bool{}
	for _, ib := range inbounds {
		inbIDSet[int(getFloat(ib["id"]))] = true
	}
	if inbIDSet[10] || !inbIDSet[1] || !inbIDSet[2] || !inbIDSet[11] {
		t.Errorf("s-ui 删除后入站集合异常: %+v", inbIDSet)
	}

	// 验证分流客户端 soutu10_s1/soutu10_s2 已删，主客户端 admin 与 soutu11_s1 保留，且 admin.inbounds 不再含 10
	cliNames := map[string]map[string]any{}
	for _, c := range clients {
		n, _ := c["name"].(string)
		cliNames[n] = c
	}
	if _, ok := cliNames["soutu10_s1"]; ok {
		t.Errorf("分流客户端 soutu10_s1 未清理")
	}
	if _, ok := cliNames["soutu10_s2"]; ok {
		t.Errorf("分流客户端 soutu10_s2 未清理")
	}
	if _, ok := cliNames["soutu11_s1"]; !ok {
		t.Errorf("存活节点分流客户端 soutu11_s1 被误删")
	}
	adminCli, ok := cliNames["admin"]
	if !ok {
		t.Fatalf("主客户端 admin 绝不能被删除")
	}
	for _, rawID := range adminCli["inbounds"].([]any) {
		if int(getFloat(rawID)) == 10 {
			t.Errorf("主客户端 admin 仍残留已删除入站 ID=10: %+v", adminCli["inbounds"])
		}
	}

	// 验证路由规则：soutu10_* 已清理，soutu1_s1 和共享规则中的 soutu11_s1 完好保留
	hasArgoRule := false
	hasCdn2Rule := false
	for _, rRaw := range routeRules {
		rMap, ok := rRaw.(map[string]any)
		if !ok {
			continue
		}
		for _, u := range toSUITagSlice(rMap["auth_user"]) {
			if strings.HasPrefix(u, "soutu10_") {
				t.Errorf("s-ui 路由规则仍残留被删节点分流用户 %s: %+v", u, rMap)
			}
			if u == "soutu1_s1" {
				hasArgoRule = true
			}
			if u == "soutu11_s1" {
				hasCdn2Rule = true
			}
		}
	}
	if !hasArgoRule || !hasCdn2Rule {
		t.Errorf("s-ui 存活节点路由被误删: hasArgoRule=%v hasCdn2Rule=%v rules=%+v", hasArgoRule, hasCdn2Rule, routeRules)
	}

	// 验证持久化绑定与禁用状态清理
	bindingsAfter := loadBranchBindings(tmpDir)
	if len(bindingsAfter) != 1 || bindingsAfter[0].TemplateID != 11 {
		t.Errorf("s-ui sui_branch_bindings.json 清理异常: %+v", bindingsAfter)
	}
	if !isBranchEnabled(tag1, 2053) {
		t.Errorf("disabled_branches 中被删 s-ui 节点状态未清理")
	}
}
