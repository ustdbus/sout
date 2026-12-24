package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

func resetPlatformStateForTest(t *testing.T) {
	t.Helper()
	runtimeCfgMu.Lock()
	origNonRoot := runtimeNonRoot
	origWorkDir := runtimeWorkDir
	origActualWeb := runtimeActualWebPort
	origGOOS := runtimeGOOSOverride
	runtimeCfgMu.Unlock()

	basePathMu.Lock()
	origBPDir := basePathDir
	origBPCur := basePathCur
	basePathMu.Unlock()

	t.Cleanup(func() {
		runtimeCfgMu.Lock()
		runtimeNonRoot = origNonRoot
		runtimeWorkDir = origWorkDir
		runtimeActualWebPort = origActualWeb
		runtimeGOOSOverride = origGOOS
		runtimeCfgMu.Unlock()

		basePathMu.Lock()
		basePathDir = origBPDir
		basePathCur = origBPCur
		basePathMu.Unlock()
	})
}

func TestDefaultWorkDirAndPathDecoupling(t *testing.T) {
	resetPlatformStateForTest(t)

	// 1. Linux root 默认保持 /var/lib/sout
	if got := defaultWorkDirFor("linux", false, "", "/root"); got != "/var/lib/sout" {
		t.Fatalf("linux root defaultWorkDirFor = %q, want /var/lib/sout", got)
	}
	// 2. FreeBSD 默认 $HOME/sout
	wantBSD := filepath.Join("/usr/home/demo", "sout")
	if got := defaultWorkDirFor("freebsd", false, "", "/usr/home/demo"); got != wantBSD {
		t.Fatalf("freebsd defaultWorkDirFor = %q, want %q", got, wantBSD)
	}
	// 3. Linux -non-root 默认 $HOME/sout
	wantNR := filepath.Join("/home/alice", "sout")
	if got := defaultWorkDirFor("linux", true, "", "/home/alice"); got != wantNR {
		t.Fatalf("non-root defaultWorkDirFor = %q, want %q", got, wantNR)
	}
	// 4. SOUT_DIR 环境变量优先级最高
	if got := defaultWorkDirFor("freebsd", true, "/custom/sout", "/usr/home/demo"); got != "/custom/sout" {
		t.Fatalf("env override defaultWorkDirFor = %q, want /custom/sout", got)
	}

	// 5. Linux root + /var/lib/sout 保持全部传统路径
	runtimeCfgMu.Lock()
	runtimeGOOSOverride = "linux"
	runtimeNonRoot = false
	runtimeWorkDir = "/var/lib/sout"
	runtimeCfgMu.Unlock()
	t.Setenv("SOUT_NON_ROOT", "")
	if usesWorkDirSubpaths("/var/lib/sout") {
		t.Fatalf("expected Linux root /var/lib/sout to preserve legacy system paths")
	}
	if acmeCertRootDir("/var/lib/sout") != "/home/acme" {
		t.Fatalf("unexpected linux root acmeCertRootDir: %s", acmeCertRootDir("/var/lib/sout"))
	}
	if sscCertRootDir("/var/lib/sout") != "/home/ssc" {
		t.Fatalf("unexpected linux root sscCertRootDir: %s", sscCertRootDir("/var/lib/sout"))
	}
	if updateLogFilePath("/var/lib/sout") != "/var/log/sout-update.log" {
		t.Fatalf("unexpected linux root updateLogFilePath: %s", updateLogFilePath("/var/lib/sout"))
	}

	// 6. FreeBSD / non-root 下全部收口到 workDir，彻底脱离系统路径
	tmpDir := t.TempDir()
	runtimeCfgMu.Lock()
	runtimeGOOSOverride = "freebsd"
	runtimeNonRoot = true
	runtimeWorkDir = tmpDir
	runtimeCfgMu.Unlock()

	if !usesWorkDirSubpaths(tmpDir) {
		t.Fatalf("expected FreeBSD non-root to use workDir subpaths")
	}
	if got := acmeCertRootDir(tmpDir); got != filepath.Join(tmpDir, "certs", "acme") {
		t.Fatalf("unexpected freebsd acmeCertRootDir: %s", got)
	}
	if got := sscCertRootDir(tmpDir); got != filepath.Join(tmpDir, "certs", "ssc") {
		t.Fatalf("unexpected freebsd sscCertRootDir: %s", got)
	}
	if got := updateLogFilePath(tmpDir); got != filepath.Join(tmpDir, "logs", "sout-update.log") {
		t.Fatalf("unexpected freebsd updateLogFilePath: %s", got)
	}
	cands := singboxConfigCandidates(tmpDir)
	for _, c := range cands {
		if strings.HasPrefix(c, "/etc/") || strings.HasPrefix(c, "/usr/local/") {
			t.Fatalf("FreeBSD singboxConfigCandidates leaked system path: %s", c)
		}
	}
}

func TestBindPermissionErrorAndDynamicPortFallback(t *testing.T) {
	resetPlatformStateForTest(t)

	if !isBindPermissionError(syscall.EPERM) {
		t.Fatalf("expected syscall.EPERM to match isBindPermissionError")
	}
	if !isBindPermissionError(syscall.EACCES) {
		t.Fatalf("expected syscall.EACCES to match isBindPermissionError")
	}
	if !isBindPermissionError(errors.New("listen tcp 127.0.0.1:43322: bind: operation not permitted")) {
		t.Fatalf("expected 'operation not permitted' string to match")
	}
	if isBindPermissionError(errors.New("listen tcp :8081: bind: address already in use")) {
		t.Fatalf("expected 'address already in use' NOT to match isBindPermissionError")
	}

	// FreeBSD / 非 root 环境下 freeRandomPort 返回 0（由实际监听方直接 bind 127.0.0.1:0）
	runtimeCfgMu.Lock()
	runtimeGOOSOverride = "freebsd"
	runtimeNonRoot = true
	runtimeCfgMu.Unlock()
	p, err := freeRandomPort(map[int]bool{})
	if err != nil || p != 0 {
		t.Fatalf("expected freeRandomPort in restricted env to return (0, nil), got (%d, %v)", p, err)
	}

	// Linux 非受限环境下 freeRandomPort 仍返回 20000-60000 范围内的有效端口
	runtimeCfgMu.Lock()
	runtimeGOOSOverride = "linux"
	runtimeNonRoot = false
	runtimeCfgMu.Unlock()
	t.Setenv("SOUT_NON_ROOT", "")
	t.Setenv("SOUT_RESTRICTED_PORTS", "")
	p2, err := freeRandomPort(map[int]bool{})
	if err != nil || p2 < randPortMin || p2 >= randPortMax {
		t.Fatalf("expected freeRandomPort in linux root env to return [%d,%d), got (%d, %v)", randPortMin, randPortMax, p2, err)
	}
}

func TestDynamicWebPortAndGatewayAutoOriginRewrite(t *testing.T) {
	resetPlatformStateForTest(t)
	ShutdownGateway()

	tmpDir := t.TempDir()
	setRuntimeOptions(tmpDir, true)
	basePathMu.Lock()
	basePathDir = tmpDir
	basePathCur = "/paneltest"
	basePathMu.Unlock()

	webSettingsMu.Lock()
	origWebCfg := webSettingsCur
	origWebPath := webSettingsPath
	webSettingsMu.Unlock()
	defer func() {
		webSettingsMu.Lock()
		webSettingsCur = origWebCfg
		webSettingsPath = origWebPath
		webSettingsMu.Unlock()
	}()

	// 1. 加载 -web 0 配置并验证有效监听地址为 127.0.0.1:0
	cfg, err := loadWebSettings(tmpDir, 0, true)
	if err != nil {
		t.Fatalf("loadWebSettings(0) failed: %v", err)
	}
	if cfg.Port != 0 {
		t.Fatalf("expected cfg.Port=0, got %d", cfg.Port)
	}
	if got := cfg.effectiveListenAddr(); got != "127.0.0.1:0" {
		t.Fatalf("expected effectiveListenAddr=127.0.0.1:0, got %q", got)
	}

	// 2. 启动动态端口 Web 服务并校验 web.port 落盘
	srv := newWebServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello-dynamic-web:" + r.URL.Path))
	}))
	if err := srv.reload(cfg); err != nil {
		t.Fatalf("webServer.reload(0) failed: %v", err)
	}
	defer func() {
		srv.mu.Lock()
		if srv.ln != nil {
			_ = srv.ln.Close()
		}
		if srv.srv != nil {
			_ = srv.srv.Close()
		}
		srv.mu.Unlock()
	}()

	webPort := srv.getActualPort()
	if webPort <= 0 {
		t.Fatalf("expected actual webPort > 0, got %d", webPort)
	}
	if filePort := readPortFile(tmpDir, "web.port"); filePort != webPort {
		t.Fatalf("web.port mismatch: file=%d, actual=%d", filePort, webPort)
	}

	// 3. 启动内置网关（TunnelPort=0，SoutPort=0），验证 gateway.port 落盘与自动反代到动态 webPort
	meta := GatewayMeta{
		Enabled:      true,
		Mode:         "named_tunnel",
		Domain:       "bsd.example.com",
		TunnelPort:   0,
		TunnelEngine: "sing-box",
		SoutPort:     0,
		SoutPath:     "paneltest",
		SubPath:      "subtest",
		WsPath:       "wsargo",
	}
	rawMeta, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(tmpDir, "gateway_meta.json"), rawMeta, 0600); err != nil {
		t.Fatal(err)
	}

	ReloadGateway(tmpDir)
	defer ShutdownGateway()

	gwPort, cfgPort, gwRunning := getGatewayRuntimePorts()
	if !gwRunning || gwPort <= 0 || cfgPort != 0 {
		t.Fatalf("unexpected gateway runtime ports: actual=%d, cfg=%d, running=%v", gwPort, cfgPort, gwRunning)
	}
	if fileGWPort := readPortFile(tmpDir, "gateway.port"); fileGWPort != gwPort {
		t.Fatalf("gateway.port mismatch: file=%d, actual=%d", fileGWPort, gwPort)
	}

	// 验证通过网关动态端口访问面板路径能够反代到动态 webPort
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/paneltest/ping", gwPort))
	if err != nil {
		t.Fatalf("gateway proxy request failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "hello-dynamic-web:/paneltest/ping") {
		t.Fatalf("unexpected gateway proxy response: status=%d body=%q", resp.StatusCode, string(body))
	}

	// 4. 验证 sing-cloudflared 远端回源目标自动重写到网关实际动态端口
	for _, origin := range []string{"127.0.0.1:8081", "[::1]:8081", "localhost:8081", "127.0.0.1:80"} {
		rewritten := rewriteCloudflaredGatewayDestination(M.ParseSocksaddr(origin))
		if int(rewritten.Port) != gwPort || rewritten.Addr.String() != "127.0.0.1" {
			t.Fatalf("rewriteCloudflaredGatewayDestination(%s) = %s, want 127.0.0.1:%d", origin, rewritten.String(), gwPort)
		}
	}
	// 公网目标绝不重写
	pub := M.ParseSocksaddr("1.1.1.1:443")
	if got := rewriteCloudflaredGatewayDestination(pub); got != pub {
		t.Fatalf("public destination must not be rewritten: got %s, want %s", got.String(), pub.String())
	}

	// 5. 验证 GetGatewayStatus 输出与关闭清理
	st := GetGatewayStatus(tmpDir)
	if st["gateway_running"] != true || st["gateway_port"] != gwPort || st["tunnel_port"] != gwPort {
		t.Fatalf("unexpected gateway status: %+v", st)
	}
	ShutdownGateway()
	if _, err := os.Stat(filepath.Join(tmpDir, "gateway.port")); !os.IsNotExist(err) {
		t.Fatalf("expected gateway.port to be removed after ShutdownGateway")
	}
}

func TestEmbeddedEnginePortZeroCaptureForWSInbound(t *testing.T) {
	resetPlatformStateForTest(t)

	engine, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine failed: %v", err)
	}
	defer func() { _ = engine.close() }()

	inb := map[string]any{
		"type":        "vless",
		"tag":         "vless-argo-dyn0",
		"listen":      "127.0.0.1",
		"listen_port": 0,
		"users": []any{
			map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"},
		},
		"transport": map[string]any{
			"type": "ws",
			"path": "/wsargotest",
		},
	}
	if err := engine.SyncInbounds([]map[string]any{inb}); err != nil {
		t.Fatalf("SyncInbounds with listen_port=0 failed: %v", err)
	}

	bound := engine.GetBoundPort("vless-argo-dyn0")
	if bound <= 0 || bound > 65535 {
		t.Fatalf("expected captured dynamic port for vless-argo-dyn0, got %d", bound)
	}
	if byWS := engine.BoundPortForWSPath("wsargotest"); byWS != bound {
		t.Fatalf("BoundPortForWSPath('wsargotest') = %d, want %d", byWS, bound)
	}
}

func TestFreeBSDMemoryProtectionAndReleaseAssetName(t *testing.T) {
	resetPlatformStateForTest(t)

	// 1. SOUT_MEM_LIMIT_MB 显式配置（<=160MB 走轻量档位）
	ok, soft, gc, interval, _ := resolveLowMemoryProtection("freebsd", 128*1024*1024, 0)
	if !ok || soft != 80*1024*1024 || gc != 100 || interval != 120*time.Second {
		t.Fatalf("unexpected 128MB env result: ok=%v soft=%d gc=%d interval=%v", ok, soft, gc, interval)
	}

	// 2. SOUT_MEM_LIMIT_MB 显式配置（>160MB 走自定义软上限）
	ok, soft, gc, _, _ = resolveLowMemoryProtection("freebsd", 300*1024*1024, 0)
	if !ok || soft != 300*1024*1024 || gc != 100 {
		t.Fatalf("unexpected 300MB env result: ok=%v soft=%d gc=%d", ok, soft, gc)
	}

	// 3. FreeBSD 无环境变量、无 /proc/meminfo 时启用 256MB 安全默认
	ok, soft, _, _, _ = resolveLowMemoryProtection("freebsd", 0, 0)
	if !ok || soft != 256*1024*1024 {
		t.Fatalf("expected FreeBSD default 256MB protection, got ok=%v soft=%d", ok, soft)
	}

	// 4. Linux 无环境变量、无探测值时保持默认不限制
	ok, _, _, _, _ = resolveLowMemoryProtection("linux", 0, 0)
	if ok {
		t.Fatalf("expected Linux with 0 detected memory not to trigger FreeBSD fallback")
	}

	// 5. 跨平台更新包名
	if got := releaseAssetName("freebsd", "amd64"); got != "sout-freebsd-amd64.tar.gz" {
		t.Fatalf("unexpected freebsd asset name: %s", got)
	}
	if got := releaseAssetName("linux", "arm64"); got != "sout-linux-arm64.tar.gz" {
		t.Fatalf("unexpected linux asset name: %s", got)
	}
}

func TestNonRootCertsAndLogsInWorkDir(t *testing.T) {
	resetPlatformStateForTest(t)

	tmpDir := t.TempDir()
	setRuntimeOptions(tmpDir, true)

	// 1. 自签证书落盘到 <workDir>/certs/ssc/<domain> 并被 GetAllCerts 发现
	certFile, keyFile, err := createSelfSignedCert("freebsd.example.com")
	if err != nil {
		t.Fatalf("createSelfSignedCert in non-root workDir failed: %v", err)
	}
	wantPrefix := filepath.Join(tmpDir, "certs", "ssc", "freebsd.example.com")
	if !strings.HasPrefix(certFile, wantPrefix) || !strings.HasPrefix(keyFile, wantPrefix) {
		t.Fatalf("cert files not placed inside workDir: cert=%s key=%s", certFile, keyFile)
	}
	if !isSelfSignedCertPath(certFile) {
		t.Fatalf("expected isSelfSignedCertPath(%q) to be true", certFile)
	}

	certs := GetAllCerts()
	found := false
	for _, c := range certs {
		if c.Domain == "freebsd.example.com" && c.Type == "self_signed" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected GetAllCerts() to find freebsd.example.com in %s, got %+v", tmpDir, certs)
	}

	// 2. 日志文件从 <workDir>/sout.log 读取（无需 journalctl 或 /var/log）
	logContent := "2026-12-24 12:00:00 [QuickTunnel] 内嵌隧道已连接\n2026-12-24 12:00:01 [Gateway] 动态端口已就绪\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "sout.log"), []byte(logContent), 0644); err != nil {
		t.Fatal(err)
	}
	gotLogs := fetchLogs("sout", 20)
	if !strings.Contains(gotLogs, "动态端口已就绪") {
		t.Fatalf("expected fetchLogs('sout') to read from workDir/sout.log, got: %q", gotLogs)
	}
}

func TestGatewaySoutPathBackfillAndNamedTunnelTokenUpdate(t *testing.T) {
	resetPlatformStateForTest(t)
	ShutdownGateway()
	defer ShutdownGateway()

	tmpDir := t.TempDir()
	setRuntimeOptions(tmpDir, true)
	basePathMu.Lock()
	basePathDir = tmpDir
	basePathCur = "/autopath88"
	basePathMu.Unlock()

	// 1. 预写 sout_path 为空的 gateway_meta.json（模拟首次安装脚本预生成场景），验证自动回填 currentBasePath() 并持久化
	meta := GatewayMeta{
		Enabled:      true,
		Mode:         "named_tunnel",
		Domain:       "demo.example.com",
		TunnelPort:   0,
		TunnelEngine: "sing-box",
		SoutPath:     "",
		SubPath:      "subdemo",
	}
	rawMeta, _ := json.MarshalIndent(meta, "", "  ")
	metaPath := filepath.Join(tmpDir, "gateway_meta.json")
	if err := os.WriteFile(metaPath, rawMeta, 0600); err != nil {
		t.Fatal(err)
	}

	ReloadGateway(tmpDir)

	st := GetGatewayStatus(tmpDir)
	if st["sout_path"] != "autopath88" {
		t.Fatalf("expected sout_path to be backfilled as 'autopath88', got %v", st["sout_path"])
	}
	persisted, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var updatedMeta GatewayMeta
	if err := json.Unmarshal(persisted, &updatedMeta); err != nil {
		t.Fatal(err)
	}
	if updatedMeta.SoutPath != "autopath88" {
		t.Fatalf("expected persisted gateway_meta.json sout_path='autopath88', got %q", updatedMeta.SoutPath)
	}

	// 2. 验证 ensureEmbeddedNamedTunnelInbound 在已有 cf-tunnel-in 时，Token 或 Protocol 变更会被覆盖更新
	t.Run("named_tunnel_token_update", func(t *testing.T) {
		if buildEmbeddedCloudflaredInboundConfig("probe", "http2") == nil {
			t.Skip("当前构建未启用 with_cloudflared 标签，跳过 cf-tunnel-in 同步校验")
		}
		sbPath := filepath.Join(tmpDir, "singbox_config.json")
		initCfg := map[string]any{
			"inbounds": []any{
				map[string]any{
					"type":     "cloudflared",
					"tag":      "cf-tunnel-in",
					"token":    "old-token-value",
					"protocol": "quic",
				},
			},
			"outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
			"route":     map[string]any{"final": "direct"},
		}
		blob, _ := json.MarshalIndent(initCfg, "", "  ")
		if err := os.WriteFile(sbPath, blob, 0644); err != nil {
			t.Fatal(err)
		}

		ensureEmbeddedNamedTunnelInbound(tmpDir, "new-token-value", "http2")

		afterData, err := os.ReadFile(sbPath)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(afterData), `"new-token-value"`) || !strings.Contains(string(afterData), `"http2"`) {
			t.Fatalf("expected cf-tunnel-in token/protocol to be updated, got: %s", string(afterData))
		}
		if strings.Contains(string(afterData), `"old-token-value"`) {
			t.Fatalf("old token should have been replaced, got: %s", string(afterData))
		}
	})
}

func TestArgoZeroListenPortLinkGenerationAndGatewayWsPathTrim(t *testing.T) {
	sb := &SingBox{workDir: t.TempDir()}
	ibMap := map[string]any{
		"type":        "vless",
		"tag":         "vless-argo-test",
		"listen":      "127.0.0.1",
		"listen_port": float64(0),
		"transport": map[string]any{
			"type":                   "ws",
			"path":                   "/wsargo",
			"headers":                map[string]any{"Host": "argo.example.com"},
			"early_data_header_name": "Sec-WebSocket-Protocol",
			"max_early_data":         float64(2560),
		},
	}
	uMap := map[string]any{
		"name": "admin",
		"uuid": "11111111-2222-3333-4444-555555555555",
	}
	addrs := []NodeAddrItem{
		{
			Server:     "argo.example.com",
			ServerPort: 443,
			TLS: map[string]any{
				"enabled":     true,
				"server_name": "argo.example.com",
			},
		},
	}
	links := sb.buildLinksForUser("vless", "vless-argo-test", 0, ibMap, uMap, "1.2.3.4", addrs)
	if len(links) != 1 {
		t.Fatalf("expected 1 argo link when listenPort=0, got %d: %v", len(links), links)
	}
	if !strings.Contains(links[0], "@argo.example.com:443?") || !strings.Contains(links[0], "path=%2Fwsargo") {
		t.Fatalf("unexpected argo link: %s", links[0])
	}
}

func TestToolSingboxApplyTuicOnlyPreservesCloudflaredAndZeroPortArgo(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "singbox_config.json")
	initCfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":            "cloudflared",
				"tag":             "cf-tunnel-in",
				"protocol":        "http2",
				"edge_ip_version": 4,
				"token":           "dummy-token",
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-keep",
				"listen":      "127.0.0.1",
				"listen_port": 0,
			},
			map[string]any{
				"type":        "tuic",
				"tag":         "tuic-keep",
				"listen":      "::",
				"listen_port": 16555,
				"users":       []any{map[string]any{"name": "admin", "uuid": "u-1", "password": "p-1"}},
			},
		},
	}
	blob, _ := json.MarshalIndent(initCfg, "", "  ")
	if err := os.WriteFile(cfgPath, blob, 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SB_CONF", cfgPath)
	t.Setenv("WORK_DIR", tmpDir)
	t.Setenv("CERT_DOM", "example.com")
	t.Setenv("CERT_FILE", "/tmp/a.crt")
	t.Setenv("KEY_FILE", "/tmp/a.key")
	t.Setenv("TUIC_PORT", "")
	t.Setenv("HY2_PORT", "")
	t.Setenv("NODE_SERVER", "1.2.3.4")
	t.Setenv("IS_INSECURE", "true")
	t.Setenv("CONGESTION_CTRL", "bbr")

	toolSingboxApplyTuicHy2(nil)

	afterBlob, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var afterCfg struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(afterBlob, &afterCfg); err != nil {
		t.Fatal(err)
	}
	var hasCF, hasArgo, hasTuic, hasHy2 bool
	for _, ib := range afterCfg.Inbounds {
		switch ib["tag"] {
		case "cf-tunnel-in":
			hasCF = true
		case "vless-argo-keep":
			hasArgo = true
		case "tuic-keep":
			hasTuic = true
		}
		if ib["type"] == "hysteria2" {
			hasHy2 = true
		}
	}
	if !hasCF || !hasArgo || !hasTuic {
		t.Fatalf("expected cf-tunnel-in, vless-argo-keep, and tuic-keep to be preserved, got: %s", string(afterBlob))
	}
	if hasHy2 {
		t.Fatalf("should not synthesize zero-port hysteria2 when HY2_PORT is unset, got: %s", string(afterBlob))
	}
}

func TestSingleStackNetworkModeLocksTunnelSlotsAndEdgeIPVersion(t *testing.T) {
	t.Run("ipv4_only_locks_all_slots_to_v4", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "network_mode"), []byte("ipv4_only\n"), 0600); err != nil {
			t.Fatal(err)
		}
		slots := ensureDefaultTunnelSlotsForDir(dir, nil, "quic")
		if len(slots) != 4 {
			t.Fatalf("expected 4 slots, got %d", len(slots))
		}
		for i, s := range slots {
			if s.IPVersion != 4 {
				t.Fatalf("slot %d expected IPVersion=4 in ipv4_only mode, got %d", i, s.IPVersion)
			}
		}
	})

	t.Run("ipv6_only_locks_all_slots_to_v6", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "network_mode"), []byte("ipv6_only\n"), 0600); err != nil {
			t.Fatal(err)
		}
		slots := ensureDefaultTunnelSlotsForDir(dir, nil, "quic")
		for i, s := range slots {
			if s.IPVersion != 6 {
				t.Fatalf("slot %d expected IPVersion=6 in ipv6_only mode, got %d", i, s.IPVersion)
			}
		}
	})

	t.Run("dual_stack_keeps_alternating_v4_v6", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "network_mode"), []byte("dual_stack\n"), 0600); err != nil {
			t.Fatal(err)
		}
		slots := ensureDefaultTunnelSlotsForDir(dir, nil, "quic")
		if slots[0].IPVersion != 4 || slots[1].IPVersion != 6 || slots[2].IPVersion != 4 || slots[3].IPVersion != 6 {
			t.Fatalf("expected alternating 4/6/4/6 in dual_stack, got %+v", slots)
		}
	})
}

func TestDynamicLoopbackNodeEditPreferredDomainWithoutFixedPort(t *testing.T) {
	dir := t.TempDir()
	sbPath := filepath.Join(dir, "singbox_config.json")
	cfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-dyn",
				"listen":      "127.0.0.1",
				"listen_port": 0,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"transport": map[string]any{
					"type":                   "ws",
					"path":                   "/wsargo",
					"headers":                map[string]any{"Host": "tunnel.example.com"},
					"early_data_header_name": "Sec-WebSocket-Protocol",
					"max_early_data":         2560,
				},
			},
		},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"final": "direct"},
	}
	blob, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(sbPath, blob, 0644); err != nil {
		t.Fatal(err)
	}

	sb := &SingBox{workDir: dir, configPath: sbPath}
	detail, err := sb.NodeDetail(1000)
	if err != nil {
		t.Fatalf("NodeDetail failed: %v", err)
	}
	if !detail.DynamicLoopback || detail.Listen != "127.0.0.1" || detail.ListenPort != 0 {
		t.Fatalf("expected dynamic_loopback=true with 127.0.0.1:0, got %+v", detail)
	}

	// 动态回环模式更新优选域名，不触碰固定端口
	err = sb.UpdateNodeConfig(1000, "127.0.0.1", 0, []NodeAddrItem{
		{Server: "cdn-opt.example.com", ServerPort: 443},
	}, true, "tunnel.example.com", nil)
	if err != nil {
		t.Fatalf("UpdateNodeConfig failed: %v", err)
	}

	links := sb.InboundBranchLinks(1000, 0, "vless-argo-dyn", "1.2.3.4")
	if len(links) != 1 || !strings.Contains(links[0], "@cdn-opt.example.com:443?") || !strings.Contains(links[0], "sni=tunnel.example.com") {
		t.Fatalf("unexpected updated argo link: %v", links)
	}
}

func TestDynamicLoopbackFlagPriorityAndInitBaseNodes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SOUT_DIR", dir)
	t.Setenv("SOUT_NON_ROOT", "")
	t.Setenv("SOUT_RESTRICTED_PORTS", "")

	// 1. Linux root 无标志文件时默认为 false
	runtimeCfgMu.Lock()
	origOS := runtimeGOOSOverride
	origNR := runtimeNonRoot
	origWD := runtimeWorkDir
	runtimeGOOSOverride = "linux"
	runtimeNonRoot = false
	runtimeWorkDir = dir
	runtimeCfgMu.Unlock()
	defer func() {
		runtimeCfgMu.Lock()
		runtimeGOOSOverride = origOS
		runtimeNonRoot = origNR
		runtimeWorkDir = origWD
		runtimeCfgMu.Unlock()
	}()

	if isRestrictedPortEnv() {
		t.Fatalf("expected false on linux root without dynamic_loopback flag")
	}

	// 2. workDir/dynamic_loopback=1 在 Linux root 下开启
	if err := os.WriteFile(filepath.Join(dir, "dynamic_loopback"), []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !isRestrictedPortEnv() {
		t.Fatalf("expected true when dynamic_loopback=1 on linux root")
	}

	// 3. 显式环境变量 SOUT_RESTRICTED_PORTS 在无标志文件时生效，但 workDir/dynamic_loopback 持久化配置优先级最高
	runtimeCfgMu.Lock()
	runtimeGOOSOverride = "freebsd"
	runtimeCfgMu.Unlock()
	_ = os.Remove(filepath.Join(dir, "dynamic_loopback"))
	t.Setenv("SOUT_RESTRICTED_PORTS", "0")
	if isRestrictedPortEnv() {
		t.Fatalf("expected explicit SOUT_RESTRICTED_PORTS=0 to override freebsd default when flag file absent")
	}
	if err := setDynamicLoopbackFlag(dir, true); err != nil {
		t.Fatal(err)
	}
	if !isRestrictedPortEnv() {
		t.Fatalf("expected setDynamicLoopbackFlag(true) to enable dynamic loopback")
	}
	if err := setDynamicLoopbackFlag(dir, false); err != nil {
		t.Fatal(err)
	}
	if isRestrictedPortEnv() {
		t.Fatalf("expected setDynamicLoopbackFlag(false) to disable dynamic loopback even on freebsd")
	}
}

func TestApplyGlobalDynamicLoopback_SyncsArgoAndGateway(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SOUT_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "panel_mode"), []byte("sing-box\n"), 0644); err != nil {
		t.Fatal(err)
	}

	sbPath := filepath.Join(dir, "singbox_config.json")
	cfg := map[string]any{
		"inbounds": []any{
			map[string]any{
				"type":        "vless",
				"tag":         "vless-argo-sync",
				"listen":      "127.0.0.1",
				"listen_port": 2082,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555"}},
				"transport":   map[string]any{"type": "ws", "path": "/wsargo", "headers": map[string]any{"Host": "demo.example.com"}},
			},
			map[string]any{
				"type":        "vless",
				"tag":         "vless-reality-keep",
				"listen":      "::",
				"listen_port": 44590,
				"users":       []any{map[string]any{"name": "admin", "uuid": "11111111-2222-3333-4444-555555555555", "flow": "xtls-rprx-vision"}},
				"tls":         map[string]any{"enabled": true, "server_name": "apple.com", "reality": map[string]any{"enabled": true}},
			},
		},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
		"route":     map[string]any{"final": "direct"},
	}
	blob, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(sbPath, blob, 0644); err != nil {
		t.Fatal(err)
	}

	metaPath := filepath.Join(dir, "gateway_meta.json")
	meta := map[string]any{
		"enabled":     false,
		"sout_port":   43322,
		"node_port":   2082,
		"tunnel_port": 8081,
		"sout_path":   "sout",
		"ws_path":     "wsargo",
	}
	metaBlob, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(metaPath, metaBlob, 0600); err != nil {
		t.Fatal(err)
	}

	// 1. 开启全局动态回环：vless-argo 切为 127.0.0.1:0，reality 保持 44590，gateway_meta 同步为 0
	if err := applyGlobalDynamicLoopback(dir, true, 0); err != nil {
		t.Fatalf("applyGlobalDynamicLoopback(true) failed: %v", err)
	}
	var afterOn map[string]any
	b1, _ := os.ReadFile(sbPath)
	_ = json.Unmarshal(b1, &afterOn)
	inbs1 := afterOn["inbounds"].([]any)
	if int(getFloat(inbs1[0].(map[string]any)["listen_port"])) != 0 {
		t.Fatalf("expected argo listen_port=0 after enabling dynamic loopback, got %v", inbs1[0])
	}
	if int(getFloat(inbs1[1].(map[string]any)["listen_port"])) != 44590 {
		t.Fatalf("expected reality port 44590 untouched, got %v", inbs1[1])
	}
	var meta1 map[string]any
	mb1, _ := os.ReadFile(metaPath)
	_ = json.Unmarshal(mb1, &meta1)
	if int(getFloat(meta1["sout_port"])) != 0 || int(getFloat(meta1["node_port"])) != 0 {
		t.Fatalf("expected gateway_meta sout_port=0 and node_port=0, got %+v", meta1)
	}

	// 2. 关闭全局动态回环：vless-argo 自动恢复为非 0 固定本地端口，gateway_meta 同步恢复
	if err := applyGlobalDynamicLoopback(dir, false, 43322); err != nil {
		t.Fatalf("applyGlobalDynamicLoopback(false) failed: %v", err)
	}
	var afterOff map[string]any
	b2, _ := os.ReadFile(sbPath)
	_ = json.Unmarshal(b2, &afterOff)
	inbs2 := afterOff["inbounds"].([]any)
	restoredPort := int(getFloat(inbs2[0].(map[string]any)["listen_port"]))
	if restoredPort <= 0 || restoredPort > 65535 {
		t.Fatalf("expected argo restored to valid fixed port, got %d", restoredPort)
	}
	var meta2 map[string]any
	mb2, _ := os.ReadFile(metaPath)
	_ = json.Unmarshal(mb2, &meta2)
	if int(getFloat(meta2["sout_port"])) != 43322 || int(getFloat(meta2["node_port"])) != restoredPort {
		t.Fatalf("expected gateway_meta sout_port=43322 and node_port=%d, got %+v", restoredPort, meta2)
	}
}
