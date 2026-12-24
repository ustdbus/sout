package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNodePresetHelpers(t *testing.T) {
	// 1. 测试端口查找
	port := findFreePort(0)
	if port <= 0 || port > 65535 {
		t.Errorf("findFreePort(0) 返回非法端口: %d", port)
	}

	// 2. 测试自签证书生成
	tmpDir := t.TempDir()
	certPath, keyPath, err := createSelfSignedCert("test.apple.com")
	if err != nil {
		t.Logf("生成自签证书测试环境无权限创建 /home/ssc，使用临时目录验证: %v", err)
	} else {
		if _, err := os.Stat(certPath); err != nil {
			t.Errorf("cert 文件不存在: %v", err)
		}
		if _, err := os.Stat(keyPath); err != nil {
			t.Errorf("key 文件不存在: %v", err)
		}
	}

	// 3. 测试 panel_mode 检测
	pmFile := filepath.Join(tmpDir, "panel_mode")
	_ = os.WriteFile(pmFile, []byte("s-ui\n"), 0644)
	if mode := getActivePanelMode(tmpDir); mode != "s-ui" {
		t.Errorf("期望 panel_mode 为 s-ui，实际: %s", mode)
	}

	_ = os.WriteFile(pmFile, []byte("sing-box\n"), 0644)
	if mode := getActivePanelMode(tmpDir); mode != "sing-box" {
		t.Errorf("期望 panel_mode 为 sing-box，实际: %s", mode)
	}

	// 4. 测试 X25519 密钥生成
	priv, pub := genX25519Keys()
	if priv == "" || pub == "" {
		t.Errorf("genX25519Keys 返回空密钥")
	}

	// 5. 测试预设节点存在检测 detectExistingPresets
	sbCfgContent := `{
		"inbounds": [
			{
				"type": "vless",
				"tag": "vless-argo-test123",
				"listen_port": 2082,
				"transport": {"type": "ws"}
			},
			{
				"type": "vless",
				"tag": "vless-reality-abc",
				"listen_port": 2083,
				"tls": {"enabled": true, "reality": {"enabled": true}}
			}
		]
	}`
	_ = os.WriteFile(filepath.Join(tmpDir, "singbox_config.json"), []byte(sbCfgContent), 0644)
	existing := detectExistingPresets(tmpDir)
	if !existing["vless_argo"].Exists {
		t.Errorf("期望 vless_argo 判定为存在，但实际未检测到")
	}
	if !existing["vless_reality"].Exists {
		t.Errorf("期望 vless_reality 判定为存在，但实际未检测到")
	}
	if existing["tuic"].Exists {
		t.Errorf("期望 tuic 判定为不存在，但实际检测到存在")
	}
	if existing["hysteria2"].Exists {
		t.Errorf("期望 hysteria2 判定为不存在，但实际检测到存在")
	}
	if existing["vless_cdn_tls"].Exists {
		t.Errorf("期望 vless_cdn_tls 判定为不存在，但实际检测到存在")
	}
}

func TestTuicAndHysteria2Unbound_DetectCreateAndCertUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "panel_mode"), []byte("sing-box\n"), 0644)
	origBase := getWorkDir()
	setBasePathDirForTest(t, tmpDir)
	defer setBasePathDirForTest(t, origBase)

	certTuic1, keyTuic1 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "tuic1"), "tuic1.example.test")
	certTuic2, keyTuic2 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "tuic2"), "tuic2.example.test")
	certHy2, keyHy2 := generateTestSelfSignedCert(t, filepath.Join(tmpDir, "hy2"), "hy2.example.test")

	// 初始化空 sing-box 配置
	cfgPath := filepath.Join(tmpDir, "singbox_config.json")
	if err := initDefaultSingBoxConfig(cfgPath); err != nil {
		t.Fatalf("initDefaultSingBoxConfig 失败: %v", err)
	}

	createHandler := apiNodeCreatePresetHandler(nil)
	postCreate := func(payload map[string]any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/node/create_preset", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		createHandler(rec, req)
		return rec
	}

	// 1. 单独创建 TUIC 节点（指定端口），不应自动附带创建 Hysteria2
	tuicPort := findFreePort(0)
	recTuic := postCreate(map[string]any{
		"preset":    "tuic",
		"port":      tuicPort,
		"cert_type": "custom",
		"domain":    "tuic1.example.test",
		"cert_file": certTuic1,
		"key_file":  keyTuic1,
	})
	if recTuic.Code != http.StatusOK {
		t.Fatalf("单独创建 TUIC 失败: status=%d body=%s", recTuic.Code, recTuic.Body.String())
	}

	existingAfterTuic := detectExistingPresets(tmpDir)
	if !existingAfterTuic["tuic"].Exists || existingAfterTuic["tuic"].Port != tuicPort {
		t.Fatalf("期望仅检测到 tuic(port=%d)，实际: %+v", tuicPort, existingAfterTuic["tuic"])
	}
	if existingAfterTuic["hysteria2"].Exists {
		t.Fatalf("仅创建 TUIC 时不应出现 hysteria2: %+v", existingAfterTuic["hysteria2"])
	}

	// 2. 再次创建 TUIC 应被防重拦截，但此时创建 Hysteria2 必须放行
	recDupTuic := postCreate(map[string]any{
		"preset":    "tuic",
		"cert_type": "custom",
		"domain":    "tuic1.example.test",
		"cert_file": certTuic1,
		"key_file":  keyTuic1,
	})
	if recDupTuic.Code != http.StatusBadRequest {
		t.Errorf("重复创建 TUIC 应返回 400，实际: %d body=%s", recDupTuic.Code, recDupTuic.Body.String())
	}

	hy2Port := findFreePortExcluding(0, map[int]bool{tuicPort: true})
	recHy2 := postCreate(map[string]any{
		"preset":    "hysteria2",
		"port":      hy2Port,
		"cert_type": "custom",
		"domain":    "hy2.example.test",
		"cert_file": certHy2,
		"key_file":  keyHy2,
	})
	if recHy2.Code != http.StatusOK {
		t.Fatalf("已有 TUIC 时独立创建 Hysteria2 失败: status=%d body=%s", recHy2.Code, recHy2.Body.String())
	}

	existingBoth := detectExistingPresets(tmpDir)
	if !existingBoth["tuic"].Exists || !existingBoth["hysteria2"].Exists || existingBoth["hysteria2"].Port != hy2Port {
		t.Fatalf("期望同时检测到独立的 tuic 和 hysteria2: tuic=%+v hy2=%+v", existingBoth["tuic"], existingBoth["hysteria2"])
	}

	// 3. 单独给 TUIC (id=1000) 换绑新证书，绝不能联动修改 Hysteria2 (id=2000)
	if err := updateSingleQuicCert(tmpDir, 1000, "tuic2.example.test", certTuic2, keyTuic2, true); err != nil {
		t.Fatalf("updateSingleQuicCert 失败: %v", err)
	}

	sb, err := DetectSingBox(tmpDir)
	if err != nil {
		t.Fatalf("DetectSingBox 失败: %v", err)
	}
	cfg, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig 失败: %v", err)
	}
	inbs, _ := cfg["inbounds"].([]any)
	if len(inbs) != 2 {
		t.Fatalf("期望正好 2 个入站(tuic + hysteria2)，实际: %d", len(inbs))
	}
	ibTuic := inbs[0].(map[string]any)
	ibHy2 := inbs[1].(map[string]any)
	if ibTuic["tls"].(map[string]any)["server_name"] != "tuic2.example.test" ||
		ibTuic["tls"].(map[string]any)["certificate_path"] != certTuic2 {
		t.Errorf("TUIC 证书未正确更新: %+v", ibTuic["tls"])
	}
	if ibHy2["tls"].(map[string]any)["server_name"] != "hy2.example.test" ||
		ibHy2["tls"].(map[string]any)["certificate_path"] != certHy2 {
		t.Errorf("更新 TUIC 证书不应联动修改 Hysteria2 证书: %+v", ibHy2["tls"])
	}

	// 4. 验证 toolSingboxApplyTuicHy2 的 TARGET_PROTO 隔离：仅更新 hysteria2 时不覆盖 tuic
	t.Setenv("WORK_DIR", tmpDir)
	t.Setenv("SB_CONF", cfgPath)
	t.Setenv("TARGET_PROTO", "hysteria2")
	t.Setenv("TUIC_PORT", "0")
	t.Setenv("HY2_PORT", "0")
	t.Setenv("CERT_DOM", "hy2-only.example.test")
	t.Setenv("CERT_FILE", certHy2)
	t.Setenv("KEY_FILE", keyHy2)
	t.Setenv("IS_INSECURE", "false")
	toolSingboxApplyTuicHy2(nil)

	cfg2, err := sb.loadConfig()
	if err != nil {
		t.Fatalf("reload config 失败: %v", err)
	}
	inbs2, _ := cfg2["inbounds"].([]any)
	var gotTuicSNI, gotHy2SNI string
	for _, raw := range inbs2 {
		m := raw.(map[string]any)
		tlsM, _ := m["tls"].(map[string]any)
		sni, _ := tlsM["server_name"].(string)
		switch m["type"] {
		case "tuic":
			gotTuicSNI = sni
		case "hysteria2":
			gotHy2SNI = sni
		}
	}
	if gotTuicSNI != "tuic2.example.test" {
		t.Errorf("TARGET_PROTO=hysteria2 不应修改 TUIC SNI，期望 tuic2.example.test，实际 %q", gotTuicSNI)
	}
	if gotHy2SNI != "hy2-only.example.test" {
		t.Errorf("TARGET_PROTO=hysteria2 应更新 Hysteria2 SNI，期望 hy2-only.example.test，实际 %q", gotHy2SNI)
	}
}

func setBasePathDirForTest(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("SOUT_DIR", dir)
	configurePanel(dir)
}
