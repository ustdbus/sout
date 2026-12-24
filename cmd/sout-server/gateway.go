package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

// TunnelSlotMeta 代表单条 Cloudflare 隧道通道的持久化配置
type TunnelSlotMeta struct {
	Index     int    `json:"index"`
	Protocol  string `json:"protocol"`   // "quic" | "http2"
	IPVersion int    `json:"ip_version"` // 0(自动) | 4 | 6
	EdgeAddr  string `json:"edge_addr,omitempty"`
}

// TunnelSlotInfo 代表返回给前端的单条 Cloudflare 隧道完整状态与配置
type TunnelSlotInfo struct {
	Index        int    `json:"index"`
	Connected    bool   `json:"connected"`
	Protocol     string `json:"protocol"`
	CfgProtocol  string `json:"cfg_protocol"`
	IPVersion    int    `json:"ip_version"`
	CfgIPVersion int    `json:"cfg_ip_version"`
	EdgeAddr     string `json:"edge_addr"`
	Retries      int    `json:"retries"`
	Streams      uint64 `json:"streams"`
	LastActive   int64  `json:"last_active"`
	IsPrimary    bool   `json:"is_primary"`
}

// GatewayMeta 代表轻量网关分流元数据结构
type GatewayMeta struct {
	Enabled      bool             `json:"enabled"`
	Mode         string           `json:"mode"`
	Domain       string           `json:"domain"`
	TunnelToken  string           `json:"tunnel_token"`
	TunnelPort   int              `json:"tunnel_port"`
	TunnelEngine string           `json:"tunnel_engine,omitempty"`
	SoutPort     int              `json:"sout_port"`
	SoutPath     string           `json:"sout_path"`
	SuiPort      int              `json:"sui_port"`
	SuiPath      string           `json:"sui_path"`
	SuiUser      string           `json:"sui_user"`
	SubPort      int              `json:"sub_port"`
	SubPath      string           `json:"sub_path"`
	NodePort     int              `json:"node_port"`
	WsPath       string           `json:"ws_path"`
	Protocol     string           `json:"protocol"`
	TunnelSlots  []TunnelSlotMeta `json:"tunnel_slots,omitempty"`
	PrimarySlot  int              `json:"primary_slot"`
}

// CaddyMeta 保持向下兼容
type CaddyMeta = GatewayMeta

type GatewayManager struct {
	mu             sync.Mutex
	workDir        string
	servers        []*http.Server
	port           int // 实际监听端口（支持 127.0.0.1:0 内核动态分配）
	configuredPort int // gateway_meta.json 中配置的 tunnel_port（0 表示动态）
	meta           *GatewayMeta
	quickTunnel    *embeddedQuickTunnel
	quickDomain    string
}

var globalGateway = &GatewayManager{}

func isQuickTunnelMode(mode string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "quick", "quick_tunnel", "temporary", "temp", "trycloudflare":
		return true
	default:
		return false
	}
}

func getGatewayRuntimePorts() (actualPort, configuredPort int, running bool) {
	globalGateway.mu.Lock()
	defer globalGateway.mu.Unlock()
	return globalGateway.port, globalGateway.configuredPort, len(globalGateway.servers) > 0
}

func getActiveQuickTunnelDomain() string {
	globalGateway.mu.Lock()
	defer globalGateway.mu.Unlock()
	if globalGateway.quickTunnel != nil {
		if h := globalGateway.quickTunnel.Hostname(); h != "" {
			return h
		}
	}
	return globalGateway.quickDomain
}

// rewriteCloudflaredGatewayDestination 在内置轻量网关使用动态端口（TunnelPort=0 或 EPERM 回退）时，
// 将 Cloudflare 远端下发的本机回源目标（例如 127.0.0.1:8081 / localhost:8081）自动重写为网关实际监听端口。
func rewriteCloudflaredGatewayDestination(dst M.Socksaddr) M.Socksaddr {
	actualPort, configuredPort, running := getGatewayRuntimePorts()
	if !running || actualPort <= 0 || !dst.IsValid() {
		return dst
	}
	if int(dst.Port) == actualPort {
		return dst
	}
	isLoopback := false
	if dst.IsIP() {
		isLoopback = dst.Addr.Unmap().IsLoopback()
	} else if dst.IsDomain() {
		h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(dst.Fqdn), "."))
		if h == "localhost" {
			isLoopback = true
		} else if ip, err := netip.ParseAddr(h); err == nil {
			isLoopback = ip.Unmap().IsLoopback()
		}
	}
	if !isLoopback {
		return dst
	}
	// 情况 1：显式配置了动态端口 (TunnelPort == 0)，所有回环回源流量统一重定向至网关实际端口
	// 情况 2：配置了固定端口 (如 8081) 但因 EPERM 回退至动态端口，仅重定向命中原配置端口的流量
	if configuredPort == 0 || (configuredPort > 0 && configuredPort != actualPort && int(dst.Port) == configuredPort) {
		return M.SocksaddrFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), uint16(actualPort))
	}
	return dst
}

// notifyGatewayWebPort 在 Web 管理服务拿到实际监听端口（特别是 -web 0 动态端口）后，热更新网关反代目标。
func notifyGatewayWebPort(workDir string, webPort int) {
	if webPort <= 0 {
		return
	}
	globalGateway.mu.Lock()
	if globalGateway.meta == nil || !globalGateway.meta.Enabled {
		globalGateway.mu.Unlock()
		return
	}
	wd := workDir
	if wd == "" {
		wd = globalGateway.workDir
	}
	// 当网关元数据未指定 sout_port 或 Web 以动态端口启动时，自动刷新反代路由处理器
	needUpdate := globalGateway.meta.SoutPort <= 0 || getWebSettings().Port == 0
	if needUpdate {
		globalGateway.meta.SoutPort = webPort
		if len(globalGateway.servers) > 0 {
			handler := buildGatewayHandler(globalGateway.meta, wd)
			for _, s := range globalGateway.servers {
				s.Handler = handler
			}
			log.Printf("[Gateway] 已同步 Web 面板动态端口至内置网关 (SoutPort: %d)", webPort)
		}
	}
	globalGateway.mu.Unlock()
}

// InitGateway 在主程序启动时初始化并拉起轻量反代网关
func InitGateway(workDir string) {
	globalGateway.mu.Lock()
	globalGateway.workDir = workDir
	globalGateway.mu.Unlock()

	ReloadGateway(workDir)
}

// ShutdownGateway 优雅关闭网关
func ShutdownGateway() {
	globalGateway.mu.Lock()
	defer globalGateway.mu.Unlock()
	stopGatewayLocked()
	log.Println("[Gateway] 内置轻量反代网关已关闭")
}

// ReloadGateway 根据 gateway_meta.json 动态重载或重启网关
func ReloadGateway(workDir string) {
	globalGateway.mu.Lock()
	defer globalGateway.mu.Unlock()

	workDir = resolveWorkDir(workDir)
	prevWorkDir := globalGateway.workDir
	globalGateway.workDir = workDir

	metaPath := filepath.Join(workDir, "gateway_meta.json")
	data, err := os.ReadFile(metaPath)
	if err != nil {
		// 历史存量平滑迁移：若存在旧版 caddy_meta.json，自动无缝迁移重命名为 gateway_meta.json
		legacyPath := filepath.Join(workDir, "caddy_meta.json")
		if legacyData, lerr := os.ReadFile(legacyPath); lerr == nil {
			_ = os.WriteFile(metaPath, legacyData, 0600)
			_ = os.Remove(legacyPath)
			data = legacyData
			err = nil
		}
	}
	if err != nil {
		stopGatewayLocked()
		return
	}

	var meta GatewayMeta
	if err := json.Unmarshal(data, &meta); err != nil || !meta.Enabled || meta.TunnelPort < 0 {
		stopGatewayLocked()
		return
	}

	// 规范化路径，移除多余的前导和末尾斜杠
	meta.SoutPath = strings.Trim(meta.SoutPath, "/")
	meta.SuiPath = strings.Trim(meta.SuiPath, "/")
	meta.SubPath = strings.Trim(meta.SubPath, "/")
	meta.WsPath = strings.Trim(meta.WsPath, "/")
	if meta.SoutPath == "" {
		bp := strings.Trim(currentBasePath(), "/")
		if bp == "" {
			if rawBP, berr := os.ReadFile(filepath.Join(workDir, "basepath")); berr == nil {
				bp = strings.Trim(strings.TrimSpace(string(rawBP)), "/")
			}
		}
		if bp != "" {
			meta.SoutPath = bp
			if out, merr := json.MarshalIndent(meta, "", "  "); merr == nil {
				_ = atomicWriteFile(metaPath, out, 0600)
			}
		}
	}
	if meta.SoutPort <= 0 {
		if wp := getActualWebPort(); wp > 0 {
			meta.SoutPort = wp
		}
	}
	meta.TunnelSlots = ensureDefaultTunnelSlotsForDir(workDir, meta.TunnelSlots, meta.Protocol)
	syncCloudflaredSlotDefaults(meta.TunnelSlots, meta.PrimarySlot)

	globalGateway.meta = &meta

	// 如果已经在运行且工作目录与配置端口未变，只需热更新路由处理器与内嵌隧道状态
	handler := buildGatewayHandler(&meta, workDir)
	if len(globalGateway.servers) > 0 && globalGateway.port > 0 && prevWorkDir == workDir &&
		(globalGateway.port == meta.TunnelPort || (meta.TunnelPort == 0 && globalGateway.configuredPort == 0)) {
		for _, s := range globalGateway.servers {
			s.Handler = handler
		}
		_ = writePortFile(workDir, "gateway.port", globalGateway.port)
		ensureGatewayTunnelLocked(&meta, workDir, globalGateway.port)
		log.Printf("[Gateway] 内置轻量反代网关路由已热更新 (Port: %d)", globalGateway.port)
		return
	}

	stopGatewayLocked()

	// 同时监听 IPv4 (127.0.0.1) 与 IPv6 ([::1])，防止 cloudflared 解析 localhost 时命中 ::1 报 502。
	// 支持 TunnelPort == 0（由内核分配临时端口），以及固定端口遭遇 EPERM/EACCES 时自动回退至 127.0.0.1:0。
	var listeners []net.Listener
	actualPort := meta.TunnelPort
	ln4, err4 := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", meta.TunnelPort))
	if err4 != nil && meta.TunnelPort > 0 && isBindPermissionError(err4) {
		log.Printf("[Gateway] 监听固定回源端口 127.0.0.1:%d 被系统拒绝 (%v)，自动回退至 127.0.0.1:0 动态端口", meta.TunnelPort, err4)
		ln4, err4 = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err4 == nil {
		if tcpAddr, ok := ln4.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
			actualPort = tcpAddr.Port
		}
		listeners = append(listeners, ln4)
	} else {
		log.Printf("[Gateway] 监听 IPv4 回源端口失败 (127.0.0.1:%d): %v", meta.TunnelPort, err4)
	}

	if actualPort > 0 {
		if ln6, err := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", actualPort)); err == nil {
			listeners = append(listeners, ln6)
		}
	} else if len(listeners) == 0 {
		if ln6, err := net.Listen("tcp6", "[::1]:0"); err == nil {
			if tcpAddr, ok := ln6.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
				actualPort = tcpAddr.Port
			}
			listeners = append(listeners, ln6)
		}
	}

	if len(listeners) == 0 {
		log.Printf("[Gateway] 无法监听任何本地回源端口 (%d)", meta.TunnelPort)
		return
	}

	globalGateway.port = actualPort
	globalGateway.configuredPort = meta.TunnelPort
	if werr := writePortFile(workDir, "gateway.port", actualPort); werr != nil {
		log.Printf("[Gateway] 写入 gateway.port 失败: %v", werr)
	}

	for _, ln := range listeners {
		srv := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		globalGateway.servers = append(globalGateway.servers, srv)
		go func(l net.Listener, s *http.Server) {
			log.Printf("[Gateway] 内置轻量反代网关已成功接管 %s", l.Addr().String())
			if err := s.Serve(l); err != nil && err != http.ErrServerClosed {
				log.Printf("[Gateway] 服务运行异常 (%s): %v", l.Addr().String(), err)
			}
		}(ln, srv)
	}

	ensureGatewayTunnelLocked(&meta, workDir, actualPort)
}

func stopGatewayLocked() {
	if globalGateway.quickTunnel != nil {
		_ = globalGateway.quickTunnel.Close()
		globalGateway.quickTunnel = nil
	}
	if len(globalGateway.servers) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		for _, s := range globalGateway.servers {
			_ = s.Shutdown(ctx)
		}
		globalGateway.servers = nil
		globalGateway.port = 0
		globalGateway.configuredPort = 0
	}
	if globalGateway.workDir != "" {
		removePortFile(globalGateway.workDir, "gateway.port")
	}
}

// ensureGatewayTunnelLocked 在启用网关时确保内嵌快速临时隧道（或固定隧道 cf-tunnel-in）与实际动态端口自动联动
func ensureGatewayTunnelLocked(meta *GatewayMeta, workDir string, actualPort int) {
	if meta == nil || !meta.Enabled || actualPort <= 0 {
		return
	}
	originURL := fmt.Sprintf("http://127.0.0.1:%d", actualPort)

	// 1. 快速临时隧道模式（无 Token）：使用内嵌 sing-cloudflared 直接回源到网关实际动态端口
	if strings.TrimSpace(meta.TunnelToken) == "" && isQuickTunnelMode(meta.Mode) &&
		(meta.TunnelEngine == "sing-box" || isNonRootMode() || currentGOOS() == "freebsd") {
		if globalGateway.quickTunnel != nil && globalGateway.quickTunnel.OriginURL() == originURL {
			return
		}
		if globalGateway.quickTunnel != nil {
			_ = globalGateway.quickTunnel.Close()
			globalGateway.quickTunnel = nil
		}
		edgeIPVer := hostTunnelEdgeIPVersion(workDir)
		qt, err := startEmbeddedQuickTunnel(originURL, meta.Protocol, edgeIPVer, func(host string) {
			onQuickTunnelHostnameAssigned(workDir, host)
		})
		if err != nil {
			log.Printf("[Gateway] 启动内嵌 QuickTunnel 失败: %v", err)
			return
		}
		globalGateway.quickTunnel = qt
		return
	}

	// 非临时隧道模式下关闭旧的 QuickTunnel
	if globalGateway.quickTunnel != nil {
		_ = globalGateway.quickTunnel.Close()
		globalGateway.quickTunnel = nil
	}

	// 2. 固定隧道模式（有 Token）且使用内嵌 sing-box 引擎（或 FreeBSD / 非 root）：确保 cf-tunnel-in 已加载
	if strings.TrimSpace(meta.TunnelToken) != "" &&
		(meta.TunnelEngine == "sing-box" || isNonRootMode() || currentGOOS() == "freebsd") {
		go ensureEmbeddedNamedTunnelInbound(workDir, meta.TunnelToken, meta.Protocol)
	}
}

func onQuickTunnelHostnameAssigned(workDir, hostname string) {
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		return
	}
	globalGateway.mu.Lock()
	globalGateway.quickDomain = hostname
	if globalGateway.meta != nil {
		globalGateway.meta.Domain = hostname
	}
	soutPath := ""
	subPath := ""
	if globalGateway.meta != nil {
		soutPath = globalGateway.meta.SoutPath
		subPath = globalGateway.meta.SubPath
	}
	globalGateway.mu.Unlock()

	_ = atomicWriteFile(filepath.Join(workDir, "quick_tunnel.domain"), []byte(hostname+"\n"), 0600)

	metaPath := filepath.Join(workDir, "gateway_meta.json")
	if data, err := os.ReadFile(metaPath); err == nil {
		var meta GatewayMeta
		if json.Unmarshal(data, &meta) == nil && meta.Domain != hostname {
			meta.Domain = hostname
			if out, merr := json.MarshalIndent(meta, "", "  "); merr == nil {
				_ = atomicWriteFile(metaPath, out, 0600)
			}
		}
	}
	if soutPath != "" {
		log.Printf("[QuickTunnel] 公网管理面板: https://%s/%s/", hostname, strings.Trim(soutPath, "/"))
	}
	if subPath != "" {
		log.Printf("[QuickTunnel] 免密订阅链接: https://%s/%s", hostname, strings.Trim(subPath, "/"))
	}
}

func ensureEmbeddedNamedTunnelInbound(workDir, token, protocol string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	cfCfg := buildEmbeddedCloudflaredInboundConfig(token, protocol)
	if cfCfg == nil {
		return
	}
	hostEdgeIP := hostTunnelEdgeIPVersion(workDir)
	if hostEdgeIP == 4 || hostEdgeIP == 6 {
		cfCfg["edge_ip_version"] = hostEdgeIP
	}
	wantProto, _ := cfCfg["protocol"].(string)

	sb, err := DetectSingBox(workDir)
	if err != nil {
		return
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()
	cfg, err := sb.loadConfig()
	if err != nil {
		return
	}
	inbounds, _ := cfg["inbounds"].([]any)
	found := false
	changed := false
	for i, raw := range inbounds {
		if m, ok := raw.(map[string]any); ok {
			t, _ := m["tag"].(string)
			typ, _ := m["type"].(string)
			if t == "cf-tunnel-in" || typ == "cloudflared" {
				found = true
				curTok, _ := m["token"].(string)
				curProto, _ := m["protocol"].(string)
				curEdgeIP := int(getFloat(m["edge_ip_version"]))
				needEdgeSync := (hostEdgeIP == 4 || hostEdgeIP == 6) && curEdgeIP == 0
				if strings.TrimSpace(curTok) != token || strings.TrimSpace(curProto) != wantProto || needEdgeSync {
					if eiv, hasEiv := m["edge_ip_version"]; hasEiv && int(getFloat(eiv)) > 0 {
						cfCfg["edge_ip_version"] = eiv
					}
					inbounds[i] = cfCfg
					changed = true
				}
				break
			}
		}
	}
	if !found {
		inbounds = append(inbounds, cfCfg)
		changed = true
	}
	if changed {
		cfg["inbounds"] = inbounds
		if err := sb.saveConfig(cfg); err != nil {
			log.Printf("[Gateway] 自动同步内嵌 cf-tunnel-in 入站失败: %v", err)
		}
		return
	}
	// 配置未变但引擎尚未加载时补同步一次
	if eng := getEmbeddedEngine(); eng == nil || !eng.HasInbound("cf-tunnel-in") {
		_ = sb.syncToEmbedded(cfg)
	}
}

// buildGatewayHandler 构建网关分流路由
func buildGatewayHandler(meta *CaddyMeta, workDir string) http.Handler {
	// 复制元数据快照避免并发读写，并规范化路径避免前导斜杠导致 //wsargo 匹配失败
	metaSnap := *meta
	metaSnap.WsPath = strings.Trim(strings.TrimSpace(metaSnap.WsPath), "/")
	metaSnap.SoutPath = strings.Trim(strings.TrimSpace(metaSnap.SoutPath), "/")
	metaSnap.SubPath = strings.Trim(strings.TrimSpace(metaSnap.SubPath), "/")
	metaSnap.SuiPath = strings.Trim(strings.TrimSpace(metaSnap.SuiPath), "/")

	// 动态回源代理：实时解析本地 VLESS-Argo 动态端口（兼容 127.0.0.1:0）
	resolveNodePort := func() int {
		if eng := getEmbeddedEngine(); eng != nil && metaSnap.WsPath != "" {
			if dynPort := eng.BoundPortForWSPath(metaSnap.WsPath); dynPort > 0 {
				return dynPort
			}
		}
		return metaSnap.NodePort
	}
	nodeProxy := &httputil.ReverseProxy{
		FlushInterval: -1, // 零缓冲透传：实时支持 WebSocket 与 EarlyData 极速通信
		Director: func(req *http.Request) {
			p := resolveNodePort()
			req.URL.Scheme = "http"
			req.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(p))
		},
	}

	// 动态回源代理：实时解析 Web 管理面板端口（兼容 -web 0 动态端口）
	resolveSoutPort := func() int {
		if metaSnap.SoutPort > 0 && getWebSettings().Port != 0 {
			return metaSnap.SoutPort
		}
		if wp := getActualWebPort(); wp > 0 {
			return wp
		}
		if metaSnap.SoutPort > 0 {
			return metaSnap.SoutPort
		}
		return readPortFile(workDir, "web.port")
	}
	soutProxy := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			p := resolveSoutPort()
			req.URL.Scheme = "http"
			req.URL.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(p))
		},
	}

	var suiProxy *httputil.ReverseProxy
	if metaSnap.SuiPort > 0 {
		target, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", metaSnap.SuiPort))
		suiProxy = httputil.NewSingleHostReverseProxy(target)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path

		// 1. WebSocket 节点路由 (零缓冲透传，Go 原生支持 101 Switching Protocols)
		if metaSnap.WsPath != "" && (p == "/"+metaSnap.WsPath || strings.HasPrefix(p, "/"+metaSnap.WsPath+"/")) {
			if resolveNodePort() > 0 {
				nodeProxy.ServeHTTP(w, r)
				return
			}
			http.Error(w, "Node proxy unavailable", http.StatusBadGateway)
			return
		}

		// 2. 免密节点订阅接口
		if metaSnap.SubPath != "" && (p == "/"+metaSnap.SubPath || strings.HasPrefix(p, "/"+metaSnap.SubPath+"/")) {
			if resolveSoutPort() > 0 {
				// 获取 sout 密码以拼接免密订阅链接
				var pw string
				pwFiles := []string{filepath.Join(workDir, "password")}
				if !usesWorkDirSubpaths(workDir) {
					pwFiles = append(pwFiles, "/etc/sout/password")
				}
				for _, pf := range pwFiles {
					if b, err := os.ReadFile(pf); err == nil {
						pw = strings.TrimSpace(string(b))
						if pw != "" {
							break
						}
					}
				}
				targetPath := "/" + metaSnap.SoutPath + "/sub"
				if pw != "" {
					targetPath = "/" + metaSnap.SoutPath + "/sub=" + pw
				}
				// 保留子路径后缀（若有）
				subSuffix := strings.TrimPrefix(p, "/"+metaSnap.SubPath)
				if subSuffix != "" && subSuffix != "/" {
					targetPath += subSuffix
				}
				r.URL.Path = targetPath
				soutProxy.ServeHTTP(w, r)
				return
			}
			http.Error(w, "Sout proxy unavailable", http.StatusBadGateway)
			return
		}

		// 3. s-ui 管理面板
		if metaSnap.SuiPath != "" && metaSnap.SuiPort > 0 {
			if p == "/"+metaSnap.SuiPath {
				http.Redirect(w, r, "/"+metaSnap.SuiPath+"/", http.StatusPermanentRedirect)
				return
			}
			if strings.HasPrefix(p, "/"+metaSnap.SuiPath+"/") {
				if suiProxy != nil {
					suiProxy.ServeHTTP(w, r)
					return
				}
				http.Error(w, "s-ui proxy unavailable", http.StatusBadGateway)
				return
			}
		}

		// 4. sout 动态家宽管理面板 (严格安全隔离路径匹配，未授权及探测路径坚决不予跳转)
		if metaSnap.SoutPath != "" && resolveSoutPort() > 0 {
			if p == "/"+metaSnap.SoutPath {
				http.Redirect(w, r, "/"+metaSnap.SoutPath+"/", http.StatusPermanentRedirect)
				return
			}
			if strings.HasPrefix(p, "/"+metaSnap.SoutPath+"/") {
				soutProxy.ServeHTTP(w, r)
				return
			}
		}

		// 5. 其他未匹配路径（含根路径 /）直接掐断回源连接，触发 Cloudflare 原生 502 错误页，消除源站指纹
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		panic(http.ErrAbortHandler)
	})
}

// GetGatewayStatus 获取当前轻量网关与隧道的完整配置及运行状态
func GetGatewayStatus(workDir string) map[string]any {
	globalGateway.mu.Lock()
	gwRunning := len(globalGateway.servers) > 0
	gwPort := globalGateway.port
	quickRunning := globalGateway.quickTunnel != nil && globalGateway.quickTunnel.Running()
	quickDom := ""
	if globalGateway.quickTunnel != nil {
		quickDom = globalGateway.quickTunnel.Hostname()
	}
	if quickDom == "" {
		quickDom = globalGateway.quickDomain
	}
	if workDir == "" {
		workDir = globalGateway.workDir
	}
	globalGateway.mu.Unlock()

	workDir = resolveWorkDir(workDir)

	st := map[string]any{
		"gateway_running":     gwRunning,
		"gateway_port":        gwPort,
		"enabled":             false,
		"domain":              "",
		"tunnel_port":         8081,
		"tunnel_engine":       "",
		"sout_path":           "",
		"sub_path":            "",
		"sui_path":            "",
		"sui_user":            "",
		"ws_path":             "",
		"node_port":           0,
		"mode":                "",
		"token_masked":        "",
		"protocol":            "quic",
		"edge_ip_version":     0,
		"slot_mode":           "per_slot",
		"cloudflared_running": false,
		"password":            "",
		"panel_mode":          "sing-box",
	}

	// 优先读取当前面板运行模式，确保后续 s-ui / sing-box 分支判断准确
	pmPath := filepath.Join(workDir, "panel_mode")
	if pm, err := os.ReadFile(pmPath); err == nil {
		if trimmed := strings.TrimSpace(string(pm)); trimmed != "" {
			st["panel_mode"] = trimmed
		}
	}

	var loadedMeta *GatewayMeta
	metaPath := filepath.Join(workDir, "gateway_meta.json")
	data, err := os.ReadFile(metaPath)
	if err == nil {
		var meta GatewayMeta
		if json.Unmarshal(data, &meta) == nil {
			loadedMeta = &meta
			st["enabled"] = meta.Enabled
			dom := meta.Domain
			if dom == "" && quickDom != "" {
				dom = quickDom
			}
			st["domain"] = dom
			st["mode"] = meta.Mode
			st["configured_tunnel_port"] = meta.TunnelPort
			if meta.TunnelPort == 0 && gwPort > 0 {
				st["tunnel_port"] = gwPort
			} else {
				st["tunnel_port"] = meta.TunnelPort
			}
			if meta.TunnelEngine != "" {
				st["tunnel_engine"] = meta.TunnelEngine
			}
			resolvedSoutPort := meta.SoutPort
			if resolvedSoutPort <= 0 || getWebSettings().Port == 0 {
				if wp := getActualWebPort(); wp > 0 {
					resolvedSoutPort = wp
				} else if fp := readPortFile(workDir, "web.port"); fp > 0 {
					resolvedSoutPort = fp
				}
			}
			st["sout_port"] = resolvedSoutPort
			st["sout_path"] = meta.SoutPath
			st["sui_port"] = meta.SuiPort
			st["sui_path"] = meta.SuiPath
			st["sui_user"] = meta.SuiUser
			st["sub_port"] = meta.SubPort
			st["sub_path"] = meta.SubPath
			st["ws_path"] = meta.WsPath
			resolvedNodePort := meta.NodePort
			if resolvedNodePort <= 0 && strings.TrimSpace(meta.WsPath) != "" {
				if eng := getEmbeddedEngine(); eng != nil {
					if dp := eng.BoundPortForWSPath(meta.WsPath); dp > 0 {
						resolvedNodePort = dp
					}
				}
			}
			st["node_port"] = resolvedNodePort
			if meta.Protocol != "" {
				st["protocol"] = meta.Protocol
			}
			if len(meta.TunnelToken) > 16 {
				st["token_masked"] = meta.TunnelToken[:6] + "..." + meta.TunnelToken[len(meta.TunnelToken)-6:]
			} else if meta.TunnelToken != "" {
				st["token_masked"] = "******"
			}
		}
	}

	// 检查 sing-box 原生内置隧道识别与运行状态（涵盖内嵌 sing-box 与 s-ui 驱动内核）
	sbConfigPath := filepath.Join(workDir, "singbox_config.json")
	if !fileExists(sbConfigPath) && !usesWorkDirSubpaths(workDir) {
		sbConfigPath = "/etc/sing-box/config.json"
	}
	hasNativeTunnel := false
	if sbData, err := os.ReadFile(sbConfigPath); err == nil {
		sbContent := string(sbData)
		if strings.Contains(sbContent, `"cloudflared"`) || strings.Contains(sbContent, `"cf-tunnel-in"`) {
			hasNativeTunnel = true
		}
	}
	isSUI := false
	if st["panel_mode"] == "s-ui" {
		isSUI = true
	} else if !usesWorkDirSubpaths(workDir) {
		if _, err := os.Stat("/usr/local/s-ui/db/s-ui.db"); err == nil {
			isSUI = true
		}
	}
	if !hasNativeTunnel && isSUI {
		if eng, _ := st["tunnel_engine"].(string); eng == "sing-box" {
			hasNativeTunnel = true
		}
	}

	cfRunning := false
	if eng := getEmbeddedEngine(); eng != nil && eng.HasInbound("cf-tunnel-in") {
		hasNativeTunnel = true
		cfRunning = true
	}
	if quickRunning {
		hasNativeTunnel = true
		cfRunning = true
	}

	if hasNativeTunnel {
		st["tunnel_engine"] = "sing-box"
		if !cfRunning && currentGOOS() != "freebsd" {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if isSUI {
				if exec.CommandContext(ctx, "pgrep", "-f", "sui").Run() == nil {
					cfRunning = true
				}
			} else {
				if exec.CommandContext(ctx, "pgrep", "-f", "sout-server").Run() == nil {
					cfRunning = true
				}
			}
			cancel()
		}
		st["cloudflared_running"] = cfRunning

		// 若为 s-ui 且配置了原生隧道但对应服务未运行，后台自愈拉起（带 30s 冷却防风暴）
		if isSUI && currentGOOS() != "freebsd" && !isNonRootMode() && os.Geteuid() == 0 {
			if enabled, _ := st["enabled"].(bool); enabled && !cfRunning && shouldAttemptGatewayHeal() {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if _, err := exec.LookPath("systemctl"); err == nil {
						_ = exec.CommandContext(ctx, "systemctl", "start", "s-ui").Run()
					} else if _, err := exec.LookPath("rc-service"); err == nil {
						_ = exec.CommandContext(ctx, "rc-service", "s-ui", "start").Run()
					}
				}()
			}
		}
	} else {
		// 独立 cloudflared 进程运行状态检查
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		pidCandidates := []string{filepath.Join(workDir, "cloudflared.pid")}
		if !usesWorkDirSubpaths(workDir) {
			pidCandidates = append(pidCandidates, "/run/cloudflared.pid")
		}
		if hasCmd("pgrep") && exec.CommandContext(ctx, "pgrep", "-f", "cloudflared").Run() == nil {
			cfRunning = true
		} else {
			for _, pf := range pidCandidates {
				if data, err := os.ReadFile(pf); err == nil {
					pidStr := strings.TrimSpace(string(data))
					if pidStr != "" && exec.CommandContext(ctx, "kill", "-0", pidStr).Run() == nil {
						cfRunning = true
						break
					}
				}
			}
		}
		cancel()
		st["cloudflared_running"] = cfRunning

		// 只有在非 sing-box 模式且启用了隧道时，才尝试拉起 cloudflared（带 30s 冷却防风暴）
		if currentGOOS() != "freebsd" && !isNonRootMode() && os.Geteuid() == 0 {
			if enabled, _ := st["enabled"].(bool); enabled && !cfRunning && shouldAttemptGatewayHeal() {
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					if _, err := exec.LookPath("systemctl"); err == nil {
						_ = exec.CommandContext(ctx, "systemctl", "start", "cloudflared").Run()
					} else if _, err := exec.LookPath("rc-service"); err == nil {
						_ = exec.CommandContext(ctx, "rc-service", "cloudflared", "start").Run()
					}
				}()
			}
		}
	}

	// 已在函数开头读取 panel_mode；如为 s-ui 则通过 s-ui API 读取真实隧道参数与日志状态
	globalProto, _ := st["protocol"].(string)
	if isSUI {
		st["slot_mode"] = "sui_shared"
		if ov := fetchSUITunnelOverview(workDir, cfRunning); ov != nil && ov.HasInbound {
			st["protocol"] = ov.Protocol
			st["edge_ip_version"] = ov.EdgeIPVersion
			st["tunnel_slots"] = ov.Slots
			st["primary_slot"] = -1
			return st
		}
		// 若 s-ui API 暂未返回日志快照，仍按宿主机 network_mode 校准默认 IP 栈并隐藏虚假主用标记
		ipv6Only := isHostIPv6Only(workDir)
		var savedSlots []TunnelSlotMeta
		if loadedMeta != nil {
			savedSlots = loadedMeta.TunnelSlots
		}
		slots := buildTunnelSlotsStatusForDir(workDir, savedSlots, -1, globalProto, cfRunning)
		for i := range slots {
			slots[i].IsPrimary = false
			if ipv6Only && slots[i].CfgIPVersion == 0 {
				slots[i].IPVersion = 6
			}
		}
		st["tunnel_slots"] = slots
		st["primary_slot"] = -1
		return st
	}

	if hasNativeTunnel {
		st["slot_mode"] = "per_slot"
	} else {
		st["slot_mode"] = "external"
	}

	var savedSlots []TunnelSlotMeta
	primaryIdx := 0
	if loadedMeta != nil {
		savedSlots = loadedMeta.TunnelSlots
		if loadedMeta.PrimarySlot >= 0 && loadedMeta.PrimarySlot < 4 {
			primaryIdx = loadedMeta.PrimarySlot
		}
	}
	slots := buildTunnelSlotsStatusForDir(workDir, savedSlots, primaryIdx, globalProto, cfRunning)
	for i, sl := range slots {
		if sl.IsPrimary {
			primaryIdx = i
			break
		}
	}
	st["tunnel_slots"] = slots
	st["primary_slot"] = primaryIdx

	return st
}

var fetchSUITunnelOverview = defaultFetchSUITunnelOverview

func defaultFetchSUITunnelOverview(workDir string, cfRunning bool) *SUITunnelOverview {
	s, err := NewLightSUI(workDir)
	if err != nil || s == nil {
		return nil
	}
	ov, err := s.GetTunnelOverview(cfRunning)
	if err != nil {
		return nil
	}
	return ov
}

func isHostIPv6Only(workDir string) bool {
	return hostTunnelEdgeIPVersion(workDir) == 6
}

// hostTunnelEdgeIPVersion 按 workDir/network_mode 返回单栈宿主机应锁定的边缘 IP 版本：
// ipv4_only -> 4, ipv6_only -> 6, dual_stack 或文件缺失 -> 0 (保持默认双栈交替)。
func hostTunnelEdgeIPVersion(workDir string) int {
	if strings.TrimSpace(workDir) == "" {
		return 0
	}
	for _, name := range []string{"network_mode", "network_stack"} {
		b, err := os.ReadFile(filepath.Join(workDir, name))
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(string(b))) {
		case "ipv4_only":
			return 4
		case "ipv6_only":
			return 6
		case "dual_stack":
			return 0
		}
	}
	return 0
}

func normalizeTunnelProto(p, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "http2":
		return "http2"
	case "quic":
		return "quic"
	default:
		if strings.ToLower(strings.TrimSpace(fallback)) == "http2" {
			return "http2"
		}
		return "quic"
	}
}

func ensureDefaultTunnelSlots(existing []TunnelSlotMeta, globalProto string) []TunnelSlotMeta {
	return ensureDefaultTunnelSlotsForDir("", existing, globalProto)
}

func ensureDefaultTunnelSlotsForDir(workDir string, existing []TunnelSlotMeta, globalProto string) []TunnelSlotMeta {
	baseProto := normalizeTunnelProto(globalProto, "quic")
	hostEdgeIP := hostTunnelEdgeIPVersion(workDir)
	out := make([]TunnelSlotMeta, 4)
	for i := 0; i < 4; i++ {
		defaultIP := 4
		if hostEdgeIP == 4 || hostEdgeIP == 6 {
			defaultIP = hostEdgeIP
		} else if i%2 == 1 {
			defaultIP = 6
		}
		out[i] = TunnelSlotMeta{
			Index:     i,
			Protocol:  baseProto,
			IPVersion: defaultIP,
		}
		for _, item := range existing {
			if item.Index == i {
				out[i].Protocol = normalizeTunnelProto(item.Protocol, baseProto)
				if item.IPVersion == 4 || item.IPVersion == 6 || item.IPVersion == 0 {
					out[i].IPVersion = item.IPVersion
				}
				out[i].EdgeAddr = item.EdgeAddr
				break
			}
		}
	}
	return out
}

func buildTunnelSlotsStatus(saved []TunnelSlotMeta, primaryIdx int, globalProto string, cfRunning bool) []TunnelSlotInfo {
	return buildTunnelSlotsStatusForDir("", saved, primaryIdx, globalProto, cfRunning)
}

func buildTunnelSlotsStatusForDir(workDir string, saved []TunnelSlotMeta, primaryIdx int, globalProto string, cfRunning bool) []TunnelSlotInfo {
	cfgSlots := ensureDefaultTunnelSlotsForDir(workDir, saved, globalProto)
	hostEdgeIP := hostTunnelEdgeIPVersion(workDir)
	if live, ok := getCloudflaredSlotsSnapshot(); ok && len(live) > 0 {
		out := make([]TunnelSlotInfo, 4)
		for i := 0; i < 4; i++ {
			cfg := cfgSlots[i]
			if i < len(live) {
				l := live[i]
				if l.CfgProtocol == "" {
					l.CfgProtocol = cfg.Protocol
				}
				if l.CfgIPVersion == 0 {
					l.CfgIPVersion = cfg.IPVersion
				}
				if l.IPVersion == 0 {
					l.IPVersion = cfg.IPVersion
				}
				out[i] = l
			} else {
				out[i] = TunnelSlotInfo{
					Index:        i,
					Connected:    cfRunning,
					Protocol:     cfg.Protocol,
					CfgProtocol:  cfg.Protocol,
					IPVersion:    cfg.IPVersion,
					CfgIPVersion: cfg.IPVersion,
					EdgeAddr:     cfg.EdgeAddr,
					IsPrimary:    i == primaryIdx,
				}
			}
		}
		return out
	}

	out := make([]TunnelSlotInfo, 4)
	for i := 0; i < 4; i++ {
		cfg := cfgSlots[i]
		ipVer := cfg.IPVersion
		if ipVer == 0 {
			if hostEdgeIP == 4 || hostEdgeIP == 6 {
				ipVer = hostEdgeIP
			} else if i%2 == 0 {
				ipVer = 4
			} else {
				ipVer = 6
			}
		}
		out[i] = TunnelSlotInfo{
			Index:        i,
			Connected:    cfRunning,
			Protocol:     cfg.Protocol,
			CfgProtocol:  cfg.Protocol,
			IPVersion:    ipVer,
			CfgIPVersion: cfg.IPVersion,
			EdgeAddr:     cfg.EdgeAddr,
			IsPrimary:    i == primaryIdx,
		}
	}
	return out
}

var (
	gatewayHealMu   sync.Mutex
	lastGatewayHeal time.Time
)

func shouldAttemptGatewayHeal() bool {
	gatewayHealMu.Lock()
	defer gatewayHealMu.Unlock()
	if time.Since(lastGatewayHeal) < 30*time.Second {
		return false
	}
	lastGatewayHeal = time.Now()
	return true
}

