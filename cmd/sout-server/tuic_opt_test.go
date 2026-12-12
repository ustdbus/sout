package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing-box/option"
)

func TestCreateInbound_TuicZeroRTT(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "singbox_config.json")
	if err := initDefaultSingBoxConfig(cfgPath); err != nil {
		t.Fatalf("initDefaultSingBoxConfig 失败: %v", err)
	}

	eng, err := newEmbeddedEngine("127.0.0.1")
	if err != nil {
		t.Fatalf("newEmbeddedEngine 失败: %v", err)
	}
	defer eng.close()

	sb := &SingBox{
		configPath: cfgPath,
		workDir:    tmpDir,
		engine:     eng,
	}

	created, err := sb.CreateInbound(NewInboundSpec{
		Protocol:   "tuic",
		Port:       28443,
		Remark:     "tuic-test",
		Security:   "tls",
		ServerName: "example.com",
		CertFile:   filepath.Join(tmpDir, "missing-cert.pem"),
		KeyFile:    filepath.Join(tmpDir, "missing-key.pem"),
	}, nil)
	if err != nil {
		t.Fatalf("CreateInbound(tuic) 失败: %v", err)
	}
	if created.Protocol != "tuic" || created.Port != 28443 {
		t.Fatalf("返回结果异常: %+v", created)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("读取配置文件失败: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("反序列化配置失败: %v", err)
	}
	inbounds, _ := cfg["inbounds"].([]any)
	if len(inbounds) != 1 {
		t.Fatalf("期望 1 个入站，实际 %d", len(inbounds))
	}
	ib, _ := inbounds[0].(map[string]any)
	if ib["type"] != "tuic" {
		t.Fatalf("期望 type=tuic，实际 %v", ib["type"])
	}
	if ib["congestion_control"] != "bbr" {
		t.Errorf("期望 congestion_control=bbr，实际 %v", ib["congestion_control"])
	}
	if v, ok := ib["zero_rtt_handshake"].(bool); !ok || !v {
		t.Errorf("期望 zero_rtt_handshake=true，实际 %v (ok=%v)", ib["zero_rtt_handshake"], ok)
	}
	tlsMap, _ := ib["tls"].(map[string]any)
	alpnRaw, _ := tlsMap["alpn"].([]any)
	if len(alpnRaw) != 1 || alpnRaw[0] != "h3" {
		t.Errorf("期望 tls.alpn=[h3]，实际 %v", alpnRaw)
	}

	// 验证配置结构能被真实 sing-box option.Options 反序列化并保留 ZeroRTTHandshake
	opt, err := decodeSingBoxOptions[option.Options](eng.inboundCtx, map[string]any{
		"inbounds": []any{ib},
	})
	if err != nil {
		t.Fatalf("sing-box 反序列化 TUIC inbound 失败: %v", err)
	}
	if len(opt.Inbounds) != 1 {
		t.Fatalf("期望解码出 1 个入站，实际 %d", len(opt.Inbounds))
	}
	tuicOpt, ok := opt.Inbounds[0].Options.(*option.TUICInboundOptions)
	if !ok {
		t.Fatalf("期望 *option.TUICInboundOptions，实际 %T", opt.Inbounds[0].Options)
	}
	if !tuicOpt.ZeroRTTHandshake {
		t.Errorf("期望 sing-box TUICInboundOptions.ZeroRTTHandshake=true，实际 false")
	}
	if tuicOpt.CongestionControl != "bbr" {
		t.Errorf("期望 sing-box TUICInboundOptions.CongestionControl=bbr，实际 %q", tuicOpt.CongestionControl)
	}
}

func TestToolSingboxApplyTuicHy2_ZeroRTT(t *testing.T) {
	findTuicInbound := func(t *testing.T, cfgPath string) map[string]any {
		t.Helper()
		data, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", cfgPath, err)
		}
		var conf map[string]any
		if err := json.Unmarshal(data, &conf); err != nil {
			t.Fatalf("解析 %s 失败: %v", cfgPath, err)
		}
		inbounds, _ := conf["inbounds"].([]any)
		for _, item := range inbounds {
			if m, ok := item.(map[string]any); ok && m["type"] == "tuic" {
				return m
			}
		}
		t.Fatalf("配置中未找到 tuic 入站")
		return nil
	}

	t.Run("新建TUIC入站默认开启zero_rtt_handshake", func(t *testing.T) {
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "config.json")
		if err := initDefaultSingBoxConfig(cfgPath); err != nil {
			t.Fatalf("initDefaultSingBoxConfig 失败: %v", err)
		}
		t.Setenv("WORK_DIR", tmpDir)
		t.Setenv("SB_CONF", cfgPath)
		t.Setenv("TUIC_PORT", "24443")
		t.Setenv("HY2_PORT", "24444")
		t.Setenv("TUIC_UUID", "11111111-2222-3333-4444-555555555555")
		t.Setenv("TUIC_PASS", "tuicpass1")
		t.Setenv("HY2_PASS", "hy2pass1")
		t.Setenv("CERT_DOM", "example.com")
		t.Setenv("CERT_FILE", "/tmp/cert.pem")
		t.Setenv("KEY_FILE", "/tmp/key.pem")
		t.Setenv("NODE_SERVER", "203.0.113.10")
		t.Setenv("IS_INSECURE", "false")
		t.Setenv("CONGESTION_CTRL", "bbr")

		toolSingboxApplyTuicHy2(nil)

		ib := findTuicInbound(t, cfgPath)
		if v, ok := ib["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("期望 zero_rtt_handshake=true，实际 %v (ok=%v)", ib["zero_rtt_handshake"], ok)
		}
		if ib["congestion_control"] != "bbr" {
			t.Errorf("期望 congestion_control=bbr，实际 %v", ib["congestion_control"])
		}
		tlsMap, _ := ib["tls"].(map[string]any)
		alpnRaw, _ := tlsMap["alpn"].([]any)
		if len(alpnRaw) != 1 || alpnRaw[0] != "h3" {
			t.Errorf("期望 tls.alpn=[h3]，实际 %v", alpnRaw)
		}
	})

	t.Run("更新既有显式关闭zero_rtt_handshake的TUIC入站保留false", func(t *testing.T) {
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "config.json")
		initial := map[string]any{
			"inbounds": []any{
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-abcd",
					"listen":             "::",
					"listen_port":        25555,
					"congestion_control": "bbr",
					"zero_rtt_handshake": false,
					"users": []any{
						map[string]any{
							"name":     "admin",
							"uuid":     "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
							"password": "keep-password",
						},
					},
				},
			},
		}
		b, _ := json.MarshalIndent(initial, "", "  ")
		if err := os.WriteFile(cfgPath, b, 0644); err != nil {
			t.Fatalf("写入初始配置失败: %v", err)
		}

		t.Setenv("WORK_DIR", tmpDir)
		t.Setenv("SB_CONF", cfgPath)
		t.Setenv("TUIC_PORT", "0")
		t.Setenv("HY2_PORT", "25556")
		t.Setenv("TUIC_UUID", "")
		t.Setenv("TUIC_PASS", "")
		t.Setenv("HY2_PASS", "hy2pass2")
		t.Setenv("CERT_DOM", "example.com")
		t.Setenv("CERT_FILE", "/tmp/cert.pem")
		t.Setenv("KEY_FILE", "/tmp/key.pem")
		t.Setenv("NODE_SERVER", "203.0.113.10")
		t.Setenv("IS_INSECURE", "false")
		t.Setenv("CONGESTION_CTRL", "bbr")

		toolSingboxApplyTuicHy2(nil)

		ib := findTuicInbound(t, cfgPath)
		if v, ok := ib["zero_rtt_handshake"].(bool); !ok || v {
			t.Errorf("期望保留显式 zero_rtt_handshake=false，实际 %v (ok=%v)", ib["zero_rtt_handshake"], ok)
		}
		if int(getFloat(ib["listen_port"])) != 25555 {
			t.Errorf("期望继承端口 25555，实际 %v", ib["listen_port"])
		}
		users, _ := ib["users"].([]any)
		if len(users) != 1 {
			t.Fatalf("期望保留 1 个用户，实际 %d", len(users))
		}
		u0, _ := users[0].(map[string]any)
		if u0["uuid"] != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" || u0["password"] != "keep-password" {
			t.Errorf("用户凭据未继承: %+v", u0)
		}
	})
}

func TestToolSUIApplyTuicHy2_ZeroRTT(t *testing.T) {
	runCase := func(t *testing.T, actionMode string, existingInbounds []map[string]any) map[string]any {
		t.Helper()
		var savedTuic map[string]any

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/tls":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"obj": map[string]any{
						"tls": []any{
							map[string]any{"id": 7, "name": "example.com"},
						},
					},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/inbounds":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"obj": map[string]any{
						"inbounds": existingInbounds,
					},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/clients":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"obj": map[string]any{"clients": []any{}},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/save":
				_ = r.ParseForm()
				if r.FormValue("object") == "inbounds" {
					var payload map[string]any
					if err := json.Unmarshal([]byte(r.FormValue("data")), &payload); err == nil {
						if payload["type"] == "tuic" {
							savedTuic = payload
						}
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			}
		}))
		defer srv.Close()

		t.Setenv("SUI_API", srv.URL)
		t.Setenv("SUI_TOKEN", "test-token")
		t.Setenv("CERT_DOMAIN", "example.com")
		t.Setenv("CERT_FILE", "/tmp/cert.pem")
		t.Setenv("KEY_FILE", "/tmp/key.pem")
		t.Setenv("IS_INSECURE", "false")
		t.Setenv("ACTION_MODE", actionMode)
		t.Setenv("PUBLIC_IP", "203.0.113.10")
		t.Setenv("CONGESTION_CONTROL", "bbr")
		t.Setenv("TUIC_PORT", "26443")
		t.Setenv("HY2_PORT", "26444")

		toolSUIApplyTuicHy2(nil)
		if savedTuic == nil {
			t.Fatalf("未捕获到 s-ui 保存 TUIC 入站的请求")
		}
		return savedTuic
	}

	t.Run("新建s-ui TUIC入站开启zero_rtt_handshake", func(t *testing.T) {
		payload := runCase(t, "create_both", nil)
		if v, ok := payload["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("期望 zero_rtt_handshake=true，实际 %v (ok=%v)", payload["zero_rtt_handshake"], ok)
		}
		if payload["congestion_control"] != "bbr" {
			t.Errorf("期望 congestion_control=bbr，实际 %v", payload["congestion_control"])
		}
	})

	t.Run("更新既有缺失zero_rtt_handshake的s-ui TUIC入站自动补齐true", func(t *testing.T) {
		payload := runCase(t, "change_existing_only", []map[string]any{
			{"id": 12, "type": "tuic", "tag": "tuic-1234", "listen_port": 26443},
		})
		if v, ok := payload["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("期望自动补齐 zero_rtt_handshake=true，实际 %v (ok=%v)", payload["zero_rtt_handshake"], ok)
		}
	})

	t.Run("更新既有显式false的s-ui TUIC入站保留false", func(t *testing.T) {
		payload := runCase(t, "change_existing_only", []map[string]any{
			{"id": 12, "type": "tuic", "tag": "tuic-1234", "listen_port": 26443, "zero_rtt_handshake": false},
		})
		if v, ok := payload["zero_rtt_handshake"].(bool); !ok || v {
			t.Errorf("期望保留显式 zero_rtt_handshake=false，实际 %v (ok=%v)", payload["zero_rtt_handshake"], ok)
		}
	})
}

func TestEnsureTuicZeroRTTHandshake_AndLoadConfigMigration(t *testing.T) {
	t.Run("纯函数补齐缺失字段、尊重显式false且保持幂等", func(t *testing.T) {
		cfg := map[string]any{
			"inbounds": []any{
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-legacy",
					"listen":             "::",
					"listen_port":        23456,
					"congestion_control": "bbr",
					"users": []any{
						map[string]any{"name": "admin", "uuid": "11111111-1111-1111-1111-111111111111", "password": "secret"},
					},
					"tls": map[string]any{
						"enabled":          true,
						"server_name":      "example.com",
						"alpn":             []any{"h3"},
						"certificate_path": "/etc/ssl/cert.pem",
						"key_path":         "/etc/ssl/key.pem",
					},
				},
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-explicit-off",
					"listen":             "::",
					"listen_port":        23457,
					"congestion_control": "bbr",
					"zero_rtt_handshake": false,
				},
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-nil",
					"listen":             "::",
					"listen_port":        23458,
					"zero_rtt_handshake": nil,
				},
				map[string]any{
					"type":        "hysteria2",
					"tag":         "hysteria2-keep",
					"listen_port": 23459,
				},
			},
		}

		if changed := ensureTuicZeroRTTHandshake(cfg); !changed {
			t.Fatalf("期望首次迁移返回 changed=true")
		}
		// 再次调用必须幂等返回 false
		if changed := ensureTuicZeroRTTHandshake(cfg); changed {
			t.Fatalf("期望二次调用幂等返回 changed=false")
		}

		inbounds := cfg["inbounds"].([]any)
		ibLegacy := inbounds[0].(map[string]any)
		if v, ok := ibLegacy["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("legacy TUIC 未补齐 zero_rtt_handshake=true: %v", ibLegacy["zero_rtt_handshake"])
		}
		if ibLegacy["listen_port"] != 23456 || ibLegacy["congestion_control"] != "bbr" {
			t.Errorf("legacy TUIC 原有字段被破坏: %+v", ibLegacy)
		}
		users := ibLegacy["users"].([]any)
		u0 := users[0].(map[string]any)
		if u0["uuid"] != "11111111-1111-1111-1111-111111111111" || u0["password"] != "secret" {
			t.Errorf("legacy TUIC 用户凭据被破坏: %+v", u0)
		}
		tlsMap := ibLegacy["tls"].(map[string]any)
		if tlsMap["certificate_path"] != "/etc/ssl/cert.pem" || tlsMap["key_path"] != "/etc/ssl/key.pem" {
			t.Errorf("legacy TUIC 证书字段被破坏: %+v", tlsMap)
		}

		ibOff := inbounds[1].(map[string]any)
		if v, ok := ibOff["zero_rtt_handshake"].(bool); !ok || v {
			t.Errorf("显式 false 的 TUIC 入站不应被覆盖: %v", ibOff["zero_rtt_handshake"])
		}

		ibNil := inbounds[2].(map[string]any)
		if v, ok := ibNil["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("nil 的 TUIC 入站应补齐为 true: %v", ibNil["zero_rtt_handshake"])
		}

		ibHy2 := inbounds[3].(map[string]any)
		if _, exists := ibHy2["zero_rtt_handshake"]; exists {
			t.Errorf("非 TUIC 入站不应被添加 zero_rtt_handshake 字段")
		}
	})

	t.Run("SingBox.loadConfig自动自愈落盘并保持幂等", func(t *testing.T) {
		tmpDir := t.TempDir()
		cfgPath := filepath.Join(tmpDir, "singbox_config.json")
		initial := map[string]any{
			"log": map[string]any{"level": "warn", "timestamp": true},
			"inbounds": []any{
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-old",
					"listen":             "::",
					"listen_port":        24001,
					"congestion_control": "bbr",
					"users": []any{
						map[string]any{"name": "admin", "uuid": "22222222-2222-2222-2222-222222222222", "password": "pw1"},
					},
					"tls": map[string]any{
						"enabled":          true,
						"server_name":      "example.com",
						"alpn":             []any{"h3"},
						"certificate_path": filepath.Join(tmpDir, "nonexistent.crt"),
						"key_path":         filepath.Join(tmpDir, "nonexistent.key"),
					},
				},
				map[string]any{
					"type":               "tuic",
					"tag":                "tuic-disabled",
					"listen":             "::",
					"listen_port":        24002,
					"congestion_control": "bbr",
					"zero_rtt_handshake": false,
					"users": []any{
						map[string]any{"name": "admin", "uuid": "33333333-3333-3333-3333-333333333333", "password": "pw2"},
					},
					"tls": map[string]any{
						"enabled":          true,
						"server_name":      "example.com",
						"alpn":             []any{"h3"},
						"certificate_path": filepath.Join(tmpDir, "nonexistent.crt"),
						"key_path":         filepath.Join(tmpDir, "nonexistent.key"),
					},
				},
			},
			"route": map[string]any{
				"rules": ensureSingBoxRouteRules(nil, nil, []string{"tuic-old", "tuic-disabled"}),
				"final": "direct",
			},
		}
		b, _ := json.MarshalIndent(initial, "", "  ")
		if err := os.WriteFile(cfgPath, b, 0644); err != nil {
			t.Fatalf("写入配置文件失败: %v", err)
		}

		eng, err := newEmbeddedEngine("127.0.0.1")
		if err != nil {
			t.Fatalf("newEmbeddedEngine 失败: %v", err)
		}
		defer eng.close()

		sb := &SingBox{
			configPath: cfgPath,
			workDir:    tmpDir,
			engine:     eng,
		}

		cfg, err := sb.loadConfig()
		if err != nil {
			t.Fatalf("loadConfig 失败: %v", err)
		}
		inbounds := cfg["inbounds"].([]any)
		ib0 := inbounds[0].(map[string]any)
		ib1 := inbounds[1].(map[string]any)
		if v, ok := ib0["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("loadConfig 未给 tuic-old 补齐 zero_rtt_handshake=true: %v", ib0["zero_rtt_handshake"])
		}
		if v, ok := ib1["zero_rtt_handshake"].(bool); !ok || v {
			t.Errorf("loadConfig 错误覆盖了 tuic-disabled 的 false: %v", ib1["zero_rtt_handshake"])
		}

		// 验证已写回磁盘且未损坏用户凭据
		diskBytes, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("读取落盘配置失败: %v", err)
		}
		var diskCfg map[string]any
		if err := json.Unmarshal(diskBytes, &diskCfg); err != nil {
			t.Fatalf("解析落盘配置失败: %v", err)
		}
		diskInbounds := diskCfg["inbounds"].([]any)
		d0 := diskInbounds[0].(map[string]any)
		d1 := diskInbounds[1].(map[string]any)
		if v, ok := d0["zero_rtt_handshake"].(bool); !ok || !v {
			t.Errorf("磁盘配置中 tuic-old 应为 zero_rtt_handshake=true，实际 %v", d0["zero_rtt_handshake"])
		}
		if v, ok := d1["zero_rtt_handshake"].(bool); !ok || v {
			t.Errorf("磁盘配置中 tuic-disabled 应为 zero_rtt_handshake=false，实际 %v", d1["zero_rtt_handshake"])
		}
		if ensureTuicZeroRTTHandshake(diskCfg) {
			t.Errorf("落盘后再次检查应幂等返回 false")
		}
	})
}

func TestTuicLinkAndOutboundRoundTrip(t *testing.T) {
	sb := &SingBox{}

	// 1. SingBox 链接生成：开启 zero_rtt_handshake 时携带 reduce_rtt=1
	ibOn := map[string]any{
		"type":               "tuic",
		"tag":                "tuic-r1",
		"listen_port":        28443,
		"congestion_control": "bbr",
		"zero_rtt_handshake": true,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": "example.com",
			"alpn":        []any{"h3"},
		},
	}
	user := map[string]any{
		"name":     "admin",
		"uuid":     "44444444-4444-4444-4444-444444444444",
		"password": "tuic-secret-pass",
	}
	addrs := []NodeAddrItem{
		{
			Server:     "203.0.113.10",
			ServerPort: 28443,
			TLS: map[string]any{
				"enabled":     true,
				"server_name": "example.com",
				"insecure":    false,
			},
		},
	}

	linksOn := sb.buildLinksForUser("tuic", "tuic-r1", 28443, ibOn, user, "203.0.113.10", addrs)
	if len(linksOn) != 1 {
		t.Fatalf("期望生成 1 条链接，实际 %d", len(linksOn))
	}
	uOn, err := url.Parse(linksOn[0])
	if err != nil {
		t.Fatalf("解析生成的 TUIC 链接失败: %v", err)
	}
	if uOn.Query().Get("reduce_rtt") != "1" {
		t.Errorf("期望开启 zero_rtt_handshake 的链接包含 reduce_rtt=1，实际链接: %s", linksOn[0])
	}
	if uOn.Query().Get("congestion_control") != "bbr" || uOn.Query().Get("alpn") != "h3" {
		t.Errorf("链接关键参数异常: %s", linksOn[0])
	}

	// 2. SingBox 链接生成：显式关闭 zero_rtt_handshake 时不携带 reduce_rtt
	ibOff := map[string]any{
		"type":               "tuic",
		"tag":                "tuic-r0",
		"listen_port":        28443,
		"congestion_control": "bbr",
		"zero_rtt_handshake": false,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": "example.com",
			"alpn":        []any{"h3"},
		},
	}
	linksOff := sb.buildLinksForUser("tuic", "tuic-r0", 28443, ibOff, user, "203.0.113.10", addrs)
	if len(linksOff) != 1 {
		t.Fatalf("期望生成 1 条链接，实际 %d", len(linksOff))
	}
	uOff, err := url.Parse(linksOff[0])
	if err != nil {
		t.Fatalf("解析关闭 0-RTT 的 TUIC 链接失败: %v", err)
	}
	if uOff.Query().Get("reduce_rtt") != "" {
		t.Errorf("期望关闭 zero_rtt_handshake 的链接不含 reduce_rtt，实际链接: %s", linksOff[0])
	}

	// 3. SUI buildLinksFromInbound 测试
	suiPanel := &SUI{}
	clientCfgJSON := []byte(`{"tuic":{"name":"admin","uuid":"55555555-5555-5555-5555-555555555555","password":"sui-tuic-pass"}}`)
	addrsJSON := []byte(`[{"server":"203.0.113.10","server_port":29443,"tls":{"enabled":true,"server_name":"example.com"}}]`)
	outOnJSON := []byte(`{"type":"tuic","tag":"tuic-sui","listen_port":29443,"congestion_control":"bbr","zero_rtt_handshake":true,"tls":{"enabled":true,"server_name":"example.com"}}`)
	outOffJSON := []byte(`{"type":"tuic","tag":"tuic-sui","listen_port":29443,"congestion_control":"bbr","zero_rtt_handshake":false,"tls":{"enabled":true,"server_name":"example.com"}}`)

	suiLinksOn := suiPanel.buildLinksFromInbound(outOnJSON, addrsJSON, clientCfgJSON, "203.0.113.10", "tuic-sui")
	if len(suiLinksOn) != 1 {
		t.Fatalf("期望 SUI 生成 1 条链接，实际 %d", len(suiLinksOn))
	}
	uSuiOn, err := url.Parse(suiLinksOn[0])
	if err != nil {
		t.Fatalf("解析 SUI TUIC 链接失败: %v", err)
	}
	if uSuiOn.Query().Get("reduce_rtt") != "1" {
		t.Errorf("期望 SUI 开启 0-RTT 时链接包含 reduce_rtt=1，实际: %s", suiLinksOn[0])
	}

	suiLinksOff := suiPanel.buildLinksFromInbound(outOffJSON, addrsJSON, clientCfgJSON, "203.0.113.10", "tuic-sui")
	if len(suiLinksOff) != 1 {
		t.Fatalf("期望 SUI 生成 1 条链接，实际 %d", len(suiLinksOff))
	}
	uSuiOff, err := url.Parse(suiLinksOff[0])
	if err != nil {
		t.Fatalf("解析 SUI 关闭 0-RTT 链接失败: %v", err)
	}
	if uSuiOff.Query().Get("reduce_rtt") != "" {
		t.Errorf("期望 SUI 关闭 0-RTT 时链接不含 reduce_rtt，实际: %s", suiLinksOff[0])
	}

	// 4. 往返解析：parseTuicURL 解析生成的含 reduce_rtt=1 链接，并验证 sing-box Outbound 解码
	nodeOn, err := parseTuicURL(linksOn[0])
	if err != nil {
		t.Fatalf("parseTuicURL(linksOn) 失败: %v", err)
	}
	if nodeOn.Protocol != "tuic" || nodeOn.Port != 28443 || nodeOn.User != "44444444-4444-4444-4444-444444444444" || nodeOn.Pass != "tuic-secret-pass" {
		t.Fatalf("往返解析基础字段异常: %+v", nodeOn)
	}
	var outMap map[string]any
	if err := json.Unmarshal([]byte(nodeOn.Config), &outMap); err != nil {
		t.Fatalf("解析 nodeOn.Config 失败: %v", err)
	}
	if v, ok := outMap["zero_rtt_handshake"].(bool); !ok || !v {
		t.Errorf("期望往返解析后 outbound 包含 zero_rtt_handshake=true，实际 %v (ok=%v)", outMap["zero_rtt_handshake"], ok)
	}

	// 验证真实 sing-box OutboundOptions 解码
	sbCtx := newCustomSingBoxContext(context.Background())
	opt, err := decodeSingBoxOptions[option.Options](sbCtx, map[string]any{
		"outbounds": []any{outMap},
	})
	if err != nil {
		t.Fatalf("sing-box 反序列化 TUIC outbound 失败: %v", err)
	}
	if len(opt.Outbounds) != 1 {
		t.Fatalf("期望解码出 1 个出站，实际 %d", len(opt.Outbounds))
	}
	tuicOut, ok := opt.Outbounds[0].Options.(*option.TUICOutboundOptions)
	if !ok {
		t.Fatalf("期望 *option.TUICOutboundOptions，实际 %T", opt.Outbounds[0].Options)
	}
	if !tuicOut.ZeroRTTHandshake {
		t.Errorf("期望 TUICOutboundOptions.ZeroRTTHandshake=true，实际 false")
	}
	if tuicOut.CongestionControl != "bbr" {
		t.Errorf("期望 TUICOutboundOptions.CongestionControl=bbr，实际 %q", tuicOut.CongestionControl)
	}

	// 5. 兼容 zero_rtt_handshake=1 与关闭场景
	nodeAlt, err := parseTuicURL("tuic://66666666-6666-6666-6666-666666666666:pwd@203.0.113.10:443?sni=example.com&alpn=h3&zero_rtt_handshake=1#TUIC-Alt")
	if err != nil {
		t.Fatalf("parseTuicURL(zero_rtt_handshake=1) 失败: %v", err)
	}
	var altMap map[string]any
	_ = json.Unmarshal([]byte(nodeAlt.Config), &altMap)
	if v, ok := altMap["zero_rtt_handshake"].(bool); !ok || !v {
		t.Errorf("期望 zero_rtt_handshake=1 解析为 true，实际 %v", altMap["zero_rtt_handshake"])
	}

	nodeOff, err := parseTuicURL(linksOff[0])
	if err != nil {
		t.Fatalf("parseTuicURL(linksOff) 失败: %v", err)
	}
	var offMap map[string]any
	_ = json.Unmarshal([]byte(nodeOff.Config), &offMap)
	if v, ok := offMap["zero_rtt_handshake"].(bool); ok && v {
		t.Errorf("期望不含 reduce_rtt 的链接不开启 zero_rtt_handshake，实际 %v", offMap["zero_rtt_handshake"])
	}
}
