package main

// Build with: -tags "with_gvisor with_quic with_utls with_wireguard with_cloudflared netgo osusergo".
// OpenVPN system:false requires gVisor; QUIC is supported for extensions.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	stdlog "log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	sbox "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	sbcertificate "github.com/sagernet/sing-box/adapter/certificate"
	sbendpoint "github.com/sagernet/sing-box/adapter/endpoint"
	sbinbound "github.com/sagernet/sing-box/adapter/inbound"
	sboutbound "github.com/sagernet/sing-box/adapter/outbound"
	sbservice "github.com/sagernet/sing-box/adapter/service"
	C "github.com/sagernet/sing-box/constant"
	sbdns "github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/openvpn"
	"github.com/sagernet/sing-box/protocol/socks"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
	"github.com/sagernet/sing-box/protocol/wireguard"
	SBJSON "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

const (
	soutDynamicOutboundType = "sout-dynamic"
	dnsStrategyPreferIPv4   = "prefer_ipv4"
	dnsStrategyPreferIPv6   = "prefer_ipv6"
	defaultSoutDataDirPath  = "/var/lib/sout"
)

const outboundDNSStrategyCacheTTL = 30 * time.Second

var (
	globalEngineMu sync.Mutex
	globalEngine   *embeddedEngine

	outboundDNSStrategyCacheMu  sync.Mutex
	outboundDNSStrategyCacheDir string
	outboundDNSStrategyCacheVal string
	outboundDNSStrategyCacheAt  time.Time
)

type ipLookupFunc func(ctx context.Context, network, host string) ([]netip.Addr, error)

// resolveOutboundDNSStrategyForDir 根据 dataDir/network_mode 判定出站 DNS 策略：
// 仅当内容为 ipv6_only 时返回 prefer_ipv6；双栈、ipv4_only、文件缺失或其它值一律默认 prefer_ipv4。
func resolveOutboundDNSStrategyForDir(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return dnsStrategyPreferIPv4
	}
	data, err := os.ReadFile(filepath.Join(dataDir, "network_mode"))
	if err != nil {
		return dnsStrategyPreferIPv4
	}
	if strings.EqualFold(strings.TrimSpace(string(data)), "ipv6_only") {
		return dnsStrategyPreferIPv6
	}
	return dnsStrategyPreferIPv4
}

func defaultSoutDataDir() string {
	if mgr := getGlobalManager(); mgr != nil && strings.TrimSpace(mgr.workDir) != "" {
		return mgr.workDir
	}
	return getWorkDir()
}

func resolveDNSStrategyFor(dataDir string, bypassCache bool) string {
	if strings.TrimSpace(dataDir) != "" {
		return resolveOutboundDNSStrategyForDir(dataDir)
	}
	dir := defaultSoutDataDir()
	if !bypassCache {
		outboundDNSStrategyCacheMu.Lock()
		if outboundDNSStrategyCacheDir == dir && outboundDNSStrategyCacheVal != "" && time.Since(outboundDNSStrategyCacheAt) < outboundDNSStrategyCacheTTL {
			val := outboundDNSStrategyCacheVal
			outboundDNSStrategyCacheMu.Unlock()
			return val
		}
		outboundDNSStrategyCacheMu.Unlock()
	}

	val := resolveOutboundDNSStrategyForDir(dir)
	outboundDNSStrategyCacheMu.Lock()
	outboundDNSStrategyCacheDir = dir
	outboundDNSStrategyCacheVal = val
	outboundDNSStrategyCacheAt = time.Now()
	outboundDNSStrategyCacheMu.Unlock()
	return val
}

func buildEmbeddedDNSConfig(strategy string) map[string]any {
	if strategy != dnsStrategyPreferIPv6 {
		strategy = dnsStrategyPreferIPv4
	}
	return map[string]any{
		"strategy": strategy,
		"servers": []any{
			map[string]any{
				"tag":  "default-dns",
				"type": "local",
			},
		},
	}
}

func getEmbeddedEngine() *embeddedEngine {
	globalEngineMu.Lock()
	defer globalEngineMu.Unlock()
	return globalEngine
}

func getOrInitEmbeddedEngine(listenIP string) (*embeddedEngine, error) {
	globalEngineMu.Lock()
	defer globalEngineMu.Unlock()
	if globalEngine != nil {
		return globalEngine, nil
	}
	engine, err := newEmbeddedEngine(listenIP)
	if err != nil {
		return nil, err
	}
	globalEngine = engine
	return engine, nil
}

// embeddedEngine 管理双 sing-box 内核实例架构（Inbound Box 与 Outbound Box 物理生命周期彻底解耦）。
// TunnelProvider 抽象隧道源，供内嵌引擎反向查询槽位与候选隧道
type TunnelProvider interface {
	GetTunnel(slot int) *Tunnel
	AllTunnels() []*Tunnel
}

// inboundBox 承载所有公网入站业务与 Cloudflare QUIC 隧道，出口固定指向 sout-dynamic，永久不重启；
// outboundBox 专职承载 OpenVPN/WireGuard 出口与本地认证 SOCKS5，随节点状态增删切换独立重建。
type embeddedEngine struct {
	mu sync.Mutex

	inboundCtx  context.Context
	outboundCtx context.Context

	inboundBox  *sbox.Box
	outboundBox *sbox.Box

	routes            map[string]embeddedRoute
	userRoutes        map[string]embeddedRoute
	inboundConfigs    map[string]map[string]any
	inboundHash       [32]byte
	activeTunnels     map[int]*Tunnel
	provider          TunnelProvider
	chainUpstreamTag  string
	chainUpstreamSlot int
	listenIP          string
	dataDir           string
	lookupIP          ipLookupFunc

	boundPortsMu sync.RWMutex
	boundPorts   map[string]int
}

type portCaptureLogger struct {
	log.ContextLogger
	onPort func(port int)
}

func (l *portCaptureLogger) Info(args ...any) {
	if l.onPort != nil && len(args) >= 2 {
		if msg, ok := args[0].(string); ok && strings.Contains(msg, "tcp server started at") {
			if p := extractTCPPortFromArg(args[1]); p > 0 {
				l.onPort(p)
			}
		}
	}
	if l.ContextLogger != nil {
		l.ContextLogger.Info(args...)
	}
}

func extractTCPPortFromArg(v any) int {
	switch a := v.(type) {
	case *net.TCPAddr:
		return a.Port
	case net.Addr:
		_, portStr, err := net.SplitHostPort(a.String())
		if err == nil {
			if p, err2 := strconv.Atoi(portStr); err2 == nil && p > 0 {
				return p
			}
		}
	case string:
		_, portStr, err := net.SplitHostPort(strings.TrimSpace(a))
		if err == nil {
			if p, err2 := strconv.Atoi(portStr); err2 == nil && p > 0 {
				return p
			}
		}
	}
	return 0
}

func registerPortCapturingSOCKSInbound(registry *sbinbound.Registry, onPort func(tag string, port int)) {
	sbinbound.Register[option.SocksInboundOptions](registry, C.TypeSOCKS,
		func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.SocksInboundOptions) (adapter.Inbound, error) {
			wrapped := &portCaptureLogger{
				ContextLogger: logger,
				onPort: func(p int) {
					if onPort != nil {
						onPort(tag, p)
					}
				},
			}
			return socks.NewInbound(ctx, router, wrapped, tag, options)
		})
}

func registerPortCapturingVLESSInbound(registry *sbinbound.Registry, onPort func(tag string, port int)) {
	sbinbound.Register[option.VLESSInboundOptions](registry, C.TypeVLESS,
		func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.VLESSInboundOptions) (adapter.Inbound, error) {
			wrapped := &portCaptureLogger{
				ContextLogger: logger,
				onPort: func(p int) {
					if onPort != nil {
						onPort(tag, p)
					}
				},
			}
			return vless.NewInbound(ctx, router, wrapped, tag, options)
		})
}

func (e *embeddedEngine) setBoundPort(tag string, port int) {
	if e == nil || tag == "" || port <= 0 {
		return
	}
	e.boundPortsMu.Lock()
	if e.boundPorts == nil {
		e.boundPorts = make(map[string]int)
	}
	e.boundPorts[tag] = port
	e.boundPortsMu.Unlock()
}

func (e *embeddedEngine) GetBoundPort(tag string) int {
	if e == nil || tag == "" {
		return 0
	}
	e.boundPortsMu.RLock()
	defer e.boundPortsMu.RUnlock()
	return e.boundPorts[tag]
}

// BoundPortForWSPath 查找当前内嵌 inboundBox 中匹配指定 WebSocket path 的本地入站实际监听端口（支持 listen_port: 0 动态回源）
func (e *embeddedEngine) BoundPortForWSPath(wsPath string) int {
	if e == nil {
		return 0
	}
	cleanTarget := strings.Trim(strings.TrimSpace(wsPath), "/")
	if cleanTarget == "" {
		return 0
	}
	e.mu.Lock()
	var matchedTags []string
	for tag, cfg := range e.inboundConfigs {
		if cfg == nil {
			continue
		}
		tr, ok := cfg["transport"].(map[string]any)
		if !ok || tr == nil {
			continue
		}
		if tType, _ := tr["type"].(string); !strings.EqualFold(tType, "ws") {
			continue
		}
		p, _ := tr["path"].(string)
		if strings.Trim(strings.TrimSpace(p), "/") == cleanTarget {
			matchedTags = append(matchedTags, tag)
		}
	}
	e.mu.Unlock()

	sort.Strings(matchedTags)
	for _, tag := range matchedTags {
		if port := e.GetBoundPort(tag); port > 0 {
			return port
		}
	}
	return 0
}

func (e *embeddedEngine) SetTunnelProvider(p TunnelProvider) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.provider = p
}

type embeddedRoute struct {
	endpoint string
	direct   bool
	block    bool
}

type soutDynamicOutboundOptions struct{}

type soutDynamicOutbound struct {
	sboutbound.Adapter
	engine *embeddedEngine
}

func newEmbeddedEngine(listenIP string) (*embeddedEngine, error) {
	if listenIP == "" || listenIP == "0.0.0.0" {
		listenIP = "127.0.0.1"
	}
	engine := &embeddedEngine{
		routes:         make(map[string]embeddedRoute),
		userRoutes:     make(map[string]embeddedRoute),
		inboundConfigs: make(map[string]map[string]any),
		activeTunnels:  make(map[int]*Tunnel),
		listenIP:       listenIP,
		boundPorts:     make(map[string]int),
	}

	// 1. 初始化 inboundCtx：注册所有入站协议、sout-dynamic 动态出站以及本地 DNS
	inboundInbounds := sbinbound.NewRegistry()
	inboundOutbounds := sboutbound.NewRegistry()
	inboundEndpoints := sbendpoint.NewRegistry()
	inboundDNS := sbdns.NewTransportRegistry()

	registerPortCapturingSOCKSInbound(inboundInbounds, engine.setBoundPort)
	registerPortCapturingVLESSInbound(inboundInbounds, engine.setBoundPort)
	vmess.RegisterInbound(inboundInbounds)
	trojan.RegisterInbound(inboundInbounds)
	hysteria2.RegisterInbound(inboundInbounds)
	tuic.RegisterInbound(inboundInbounds)
	registerCloudflaredInbound(inboundInbounds)

	sboutbound.Register[soutDynamicOutboundOptions](inboundOutbounds, soutDynamicOutboundType,
		func(_ context.Context, _ adapter.Router, _ log.ContextLogger, tag string, _ soutDynamicOutboundOptions) (adapter.Outbound, error) {
			return &soutDynamicOutbound{
				Adapter: sboutbound.NewAdapter(soutDynamicOutboundType, tag, []string{N.NetworkTCP, N.NetworkUDP}, nil),
				engine:  engine,
			}, nil
		})
	direct.RegisterOutbound(inboundOutbounds)
	local.RegisterTransport(inboundDNS)

	engine.inboundCtx = sbox.Context(
		context.Background(),
		inboundInbounds,
		inboundOutbounds,
		inboundEndpoints,
		inboundDNS,
		sbservice.NewRegistry(),
		sbcertificate.NewRegistry(),
	)

	// 2. 初始化 outboundCtx：注册出口协议 (openvpn, wireguard, socks inbound, direct outbound, local dns)
	outboundInbounds := sbinbound.NewRegistry()
	outboundOutbounds := sboutbound.NewRegistry()
	outboundEndpoints := sbendpoint.NewRegistry()
	outboundDNS := sbdns.NewTransportRegistry()

	openvpn.RegisterEndpoint(outboundEndpoints)
	wireguard.RegisterEndpoint(outboundEndpoints)
	registerPortCapturingSOCKSInbound(outboundInbounds, engine.setBoundPort)
	direct.RegisterOutbound(outboundOutbounds)
	local.RegisterTransport(outboundDNS)

	engine.outboundCtx = sbox.Context(
		context.Background(),
		outboundInbounds,
		outboundOutbounds,
		outboundEndpoints,
		outboundDNS,
		sbservice.NewRegistry(),
		sbcertificate.NewRegistry(),
	)

	// 3. 启动空的初始 inboundBox 与 outboundBox
	engine.mu.Lock()
	defer engine.mu.Unlock()

	if err := engine.rebuildInboundBoxLocked(); err != nil {
		return nil, fmt.Errorf("创建初始 inboundBox 失败: %w", err)
	}
	if err := engine.rebuildOutboundBoxLocked(); err != nil {
		_ = safeCloseBox(engine.inboundBox)
		return nil, fmt.Errorf("创建初始 outboundBox 失败: %w", err)
	}


	return engine, nil
}

func validateInboundTLSFiles(cfg map[string]any, tag string) bool {
	if cfg == nil {
		return false
	}
	typ, _ := cfg["type"].(string)
	if typ == "cloudflared" || strings.HasPrefix(tag, "cf-tunnel") {
		return true
	}

	tlsRaw, ok := cfg["tls"]
	if !ok || tlsRaw == nil {
		return true
	}
	tlsMap, ok := tlsRaw.(map[string]any)
	if !ok || tlsMap == nil {
		return true
	}
	enabled, hasEnabled := tlsMap["enabled"].(bool)
	if hasEnabled && !enabled {
		return true
	}

	// Reality 模式不需要外部证书文件，直接放行
	if realityRaw, ok := tlsMap["reality"]; ok && realityRaw != nil {
		if realityMap, ok := realityRaw.(map[string]any); ok {
			if rEnabled, _ := realityMap["enabled"].(bool); rEnabled {
				return true
			}
		}
	}

	// 校验 certificate_path
	if certPath, ok := tlsMap["certificate_path"].(string); ok && certPath != "" {
		if fi, err := os.Stat(certPath); err != nil || fi.IsDir() {
			stdlog.Printf("[sing-box] 入站 [%s] 证书文件不存在 (%s)，已自动临时跳过该入站以保护 Cloudflare 隧道及核心服务", tag, certPath)
			return false
		}
	}

	// 校验 key_path
	if keyPath, ok := tlsMap["key_path"].(string); ok && keyPath != "" {
		if fi, err := os.Stat(keyPath); err != nil || fi.IsDir() {
			stdlog.Printf("[sing-box] 入站 [%s] 私钥文件不存在 (%s)，已自动临时跳过该入站以保护 Cloudflare 隧道及核心服务", tag, keyPath)
			return false
		}
	}

	return true
}

func (e *embeddedEngine) rebuildInboundBoxLocked() error {
	inboundsRaw := make([]any, 0, len(e.inboundConfigs))
	var tags []string
	for tag := range e.inboundConfigs {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		cfg := e.inboundConfigs[tag]
		if !validateInboundTLSFiles(cfg, tag) {
			continue
		}
		typ, _ := cfg["type"].(string)
		if users, ok := cfg["users"].([]any); ok {
			for _, u := range users {
				if uMap, ok := u.(map[string]any); ok {
					if typ == "vless" || typ == "vmess" {
						delete(uMap, "password")
					} else if typ == "hysteria2" || typ == "hy2" || typ == "trojan" || typ == "shadowsocks" || typ == "ss" {
						delete(uMap, "uuid")
						delete(uMap, "flow")
					}
				}
			}
		}
		inboundsRaw = append(inboundsRaw, cfg)
	}

	dnsConfig := buildEmbeddedDNSConfig(resolveDNSStrategyFor(e.dataDir, true))

	buildBoxConfig := func(inboundsList []any) map[string]any {
		return map[string]any{
			"log": map[string]any{
				"level":     "warn",
				"timestamp": true,
			},
			"dns":      dnsConfig,
			"inbounds": inboundsList,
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
						"outbound": soutDynamicOutboundType,
					},
				},
				"final": soutDynamicOutboundType,
			},
		}
	}

	boxConfig := buildBoxConfig(inboundsRaw)

	opt, err := decodeSingBoxOptions[option.Options](e.inboundCtx, boxConfig)
	if err != nil {
		return fmt.Errorf("解析 inboundBox 配置失败: %w", err)
	}

	newBox, err := sbox.New(sbox.Options{
		Context: e.inboundCtx,
		Options: opt,
	})
	if err != nil {
		// 容灾兜底救援：若全量入站构建失败，但配置了 cf-tunnel-in，则启动最小化应急隧道以保证管理通道与 Cloudflare 隧道绝不瘫痪
		if cfCfg, hasCF := e.inboundConfigs["cf-tunnel-in"]; hasCF {
			stdlog.Printf("[sing-box] 警告: 全量 inboundBox 创建失败 (%v)，立即启动最小化应急隧道保护...", err)
			emergencyBoxConfig := map[string]any{
				"log": map[string]any{"level": "warn", "timestamp": true},
				"dns": dnsConfig,
				"inbounds": []any{cfCfg},
				"outbounds": []any{
					map[string]any{"type": "direct", "tag": "direct"},
					map[string]any{"type": soutDynamicOutboundType, "tag": soutDynamicOutboundType},
				},
				"route": map[string]any{
					"rules": []any{
						map[string]any{"inbound": []any{"cf-tunnel-in"}, "outbound": soutDynamicOutboundType},
					},
					"final": "direct",
				},
			}
			if emOpt, emErr := decodeSingBoxOptions[option.Options](e.inboundCtx, emergencyBoxConfig); emErr == nil {
				if emBox, emErr2 := sbox.New(sbox.Options{Context: e.inboundCtx, Options: emOpt}); emErr2 == nil {
					if emErr3 := emBox.Start(); emErr3 == nil {
						if e.inboundBox != nil {
							_ = safeCloseBox(e.inboundBox)
						}
						e.inboundBox = emBox
						stdlog.Printf("[sing-box] 最小化应急隧道已成功启动，Web 面板与 Cloudflare 隧道连接已恢复！")
						return nil
					}
				}
			}
		}
		return fmt.Errorf("创建 inboundBox 失败: %w", err)
	}

	oldBox := e.inboundBox
	if oldBox != nil {
		_ = safeCloseBox(oldBox)
		e.inboundBox = nil
	}

	if err := startBoxWithRetry(newBox); err != nil {
		// 受限端口环境优雅回退：若本地回环入站（如 vless-argo）因固定端口触发 EPERM/EACCES，自动降级为 listen_port=0 重试
		if isBindPermissionError(err) && isRestrictedPortEnv() {
			_ = safeCloseBox(newBox)
			fallbackInbounds := make([]any, 0, len(inboundsRaw))
			downgraded := false
			for _, raw := range inboundsRaw {
				ibMap, ok := raw.(map[string]any)
				if !ok {
					fallbackInbounds = append(fallbackInbounds, raw)
					continue
				}
				clone := make(map[string]any, len(ibMap))
				for k, v := range ibMap {
					clone[k] = v
				}
				listenStr, _ := clone["listen"].(string)
				if (listenStr == "127.0.0.1" || listenStr == "::1" || listenStr == "localhost") && int(getFloat(clone["listen_port"])) > 0 {
					clone["listen"] = "127.0.0.1"
					clone["listen_port"] = 0
					downgraded = true
				}
				fallbackInbounds = append(fallbackInbounds, clone)
			}
			if downgraded {
				stdlog.Printf("[sing-box] 固定回源端口触发权限拒绝 (%v)，自动将本地回环入站降级为 127.0.0.1:0 重试", err)
				if fbOpt, fbErr := decodeSingBoxOptions[option.Options](e.inboundCtx, buildBoxConfig(fallbackInbounds)); fbErr == nil {
					if fbBox, fbErr2 := sbox.New(sbox.Options{Context: e.inboundCtx, Options: fbOpt}); fbErr2 == nil {
						if fbErr3 := startBoxWithRetry(fbBox); fbErr3 == nil {
							e.inboundBox = fbBox
							return nil
						}
						_ = safeCloseBox(fbBox)
					}
				}
			}
		}
		return fmt.Errorf("启动 inboundBox 失败: %w", err)
	}

	e.inboundBox = newBox
	return nil
}

func (e *embeddedEngine) rebuildOutboundBoxLocked() error {
	endpointsRaw := make([]any, 0, len(e.activeTunnels))
	endpointInboundTags := make([]any, 0, len(e.activeTunnels))
	inboundsRaw := make([]any, 0, len(e.activeTunnels))
	socksRules := make([]any, 0, len(e.activeTunnels))

	nextRoutes := cloneEmbeddedRoutes(e.routes)

	var slots []int
	for s := range e.activeTunnels {
		slots = append(slots, s)
	}
	sort.Ints(slots)

	activeEndpointTags := make(map[string]bool, len(slots))

	for _, slot := range slots {
		tunnel := e.activeTunnels[slot]
		isWG := tunnel.CustomProto == "wireguard" || tunnel.Node.Protocol == "wireguard"
		endpointTag := fmt.Sprintf("soutopenvpn%d", slot)
		if isWG {
			endpointTag = fmt.Sprintf("soutwireguard%d", slot)
		}
		activeEndpointTags[endpointTag] = true
		if tunnel.Node.HostName != "" {
			activeEndpointTags["sout"+sanitizeTag(tunnel.Node.HostName)] = true
		}

		if tunnel.Kind == "custom" && !isWG {
			// 自定义节点由独立 sing-box 进程监听本地端口，已登记 tags，不注入 outboundBox endpoints
			continue
		}
		socksTag := fmt.Sprintf("soutsocks%d", slot)

		var endpointConfig map[string]any
		var err error
		if isWG {
			endpointConfig, err = wireguardEndpoint(tunnel.Node.Config, endpointTag)
			if err != nil {
				return fmt.Errorf("转换 WireGuard 配置失败: %w", err)
			}
		} else {
			endpointConfig, err = openVPNEndpoint(tunnel.Node.Config, endpointTag)
			if err != nil {
				return fmt.Errorf("转换 VPN Gate 配置失败: %w", err)
			}
		}

		if endpointTag != e.chainUpstreamTag && !tunnel.IsChainUpstream && e.chainUpstreamTag != "" && activeEndpointTags[e.chainUpstreamTag] {
			endpointConfig["detour"] = e.chainUpstreamTag
		}

		endpointsRaw = append(endpointsRaw, endpointConfig)
		endpointInboundTags = append(endpointInboundTags, endpointTag)

		if tunnel.Port > 0 || isRestrictedPortEnv() {
			listenPort := tunnel.Port
			if listenPort < 0 {
				listenPort = 0
			}
			socksConfig := map[string]any{
				"type":        "socks",
				"tag":         socksTag,
				"listen":      e.listenIP,
				"listen_port": listenPort,
			}
			cred := tunnel.Cred
			if cred.User != "" && cred.Pass != "" {
				socksConfig["users"] = []any{
					map[string]any{
						"username": cred.User,
						"password": cred.Pass,
					},
				}
			}
			inboundsRaw = append(inboundsRaw, socksConfig)

			socksRules = append(socksRules, map[string]any{
				"inbound":  []any{socksTag},
				"outbound": endpointTag,
			})
			nextRoutes[socksTag] = embeddedRoute{endpoint: endpointTag}
		} else {
			delete(nextRoutes, socksTag)
		}
	}

	rulesRaw := buildOutboundBoxRouteRules(endpointInboundTags, socksRules)

	// 统一维护 routes 与 userRoutes 中的 block / unblock 状态
	for tag, r := range nextRoutes {
		if strings.HasPrefix(r.endpoint, "soutopenvpn") || strings.HasPrefix(r.endpoint, "soutwireguard") {
			if activeEndpointTags[r.endpoint] {
				nextRoutes[tag] = embeddedRoute{endpoint: r.endpoint, block: false}
			} else {
				nextRoutes[tag] = embeddedRoute{endpoint: r.endpoint, block: true}
			}
		}
	}
	// 清理已失效且未在 activeTunnels 中的 socksTag
	for tag := range nextRoutes {
		if strings.HasPrefix(tag, "soutsocks") {
			var slot int
			if _, err := fmt.Sscanf(tag, "soutsocks%d", &slot); err == nil {
				if _, active := e.activeTunnels[slot]; !active {
					delete(nextRoutes, tag)
				}
			}
		}
	}
	e.routes = nextRoutes

	if e.userRoutes != nil {
		nextUsers := cloneEmbeddedRoutes(e.userRoutes)
		for u, r := range nextUsers {
			if strings.HasPrefix(r.endpoint, "soutopenvpn") || strings.HasPrefix(r.endpoint, "soutwireguard") {
				if activeEndpointTags[r.endpoint] {
					nextUsers[u] = embeddedRoute{endpoint: r.endpoint, block: false}
				} else {
					nextUsers[u] = embeddedRoute{endpoint: r.endpoint, block: true}
				}
			}
		}
		e.userRoutes = nextUsers
	}

	dnsConfig := buildEmbeddedDNSConfig(resolveDNSStrategyFor(e.dataDir, true))

	boxConfig := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"dns":       dnsConfig,
		"endpoints": endpointsRaw,
		"inbounds":  inboundsRaw,
		"outbounds": []any{
			map[string]any{
				"type": "direct",
				"tag":  "direct",
			},
		},
		"route": map[string]any{
			"rules": rulesRaw,
			"final": "direct",
		},
	}

	opt, err := decodeSingBoxOptions[option.Options](e.outboundCtx, boxConfig)
	if err != nil {
		return fmt.Errorf("解析 outboundBox 配置失败: %w", err)
	}

	newBox, err := sbox.New(sbox.Options{
		Context: e.outboundCtx,
		Options: opt,
	})
	if err != nil {
		return fmt.Errorf("创建 outboundBox 失败: %w", err)
	}

	// 先安全关闭旧的 outboundBox 释放监听端口
	oldBox := e.outboundBox
	if oldBox != nil {
		_ = safeCloseBox(oldBox)
		e.outboundBox = nil
	}

	if err := startBoxWithRetry(newBox); err != nil {
		// 若 SOCKS5 固定端口触发 EPERM/EACCES，降级全部 SOCKS5 监听为 127.0.0.1:0 重建并回写实际端口
		if isBindPermissionError(err) && len(inboundsRaw) > 0 {
			_ = safeCloseBox(newBox)
			fbInbounds := make([]any, 0, len(inboundsRaw))
			for _, raw := range inboundsRaw {
				ibMap, ok := raw.(map[string]any)
				if !ok {
					fbInbounds = append(fbInbounds, raw)
					continue
				}
				clone := make(map[string]any, len(ibMap))
				for k, v := range ibMap {
					clone[k] = v
				}
				clone["listen"] = "127.0.0.1"
				clone["listen_port"] = 0
				fbInbounds = append(fbInbounds, clone)
			}
			boxConfig["inbounds"] = fbInbounds
			stdlog.Printf("[sing-box] SOCKS5 出口监听遇到权限拒绝 (%v)，自动回退至 127.0.0.1:0 动态端口", err)
			if fbOpt, fbErr := decodeSingBoxOptions[option.Options](e.outboundCtx, boxConfig); fbErr == nil {
				if fbBox, fbErr2 := sbox.New(sbox.Options{Context: e.outboundCtx, Options: fbOpt}); fbErr2 == nil {
					if fbErr3 := startBoxWithRetry(fbBox); fbErr3 == nil {
						newBox = fbBox
						err = nil
					} else {
						_ = safeCloseBox(fbBox)
						err = fbErr3
					}
				}
			}
		}
		if err != nil {
			return fmt.Errorf("启动 outboundBox 失败: %w", err)
		}
	}

	e.outboundBox = newBox

	// 将内核动态分配的实际 SOCKS5 端口同步回写到对应 Tunnel.Port
	for _, slot := range slots {
		tunnel := e.activeTunnels[slot]
		if tunnel == nil {
			continue
		}
		socksTag := fmt.Sprintf("soutsocks%d", slot)
		if bound := e.GetBoundPort(socksTag); bound > 0 {
			tunnel.mu.Lock()
			if tunnel.Port <= 0 || tunnel.Port != bound {
				tunnel.Port = bound
			}
			tunnel.mu.Unlock()
		}
	}
	return nil
}

func (e *embeddedEngine) addTunnel(tunnel *Tunnel) error {
	if tunnel == nil {
		return fmt.Errorf("tunnel 不能为空")
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	e.activeTunnels[tunnel.Slot] = tunnel
	return e.rebuildOutboundBoxLocked()
}

func (e *embeddedEngine) removeTunnel(tunnel *Tunnel) {
	if tunnel == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	delete(e.activeTunnels, tunnel.Slot)
	_ = e.rebuildOutboundBoxLocked()
}

func (e *embeddedEngine) setChainUpstream(slot int, tag string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.chainUpstreamSlot == slot && e.chainUpstreamTag == tag {
		return
	}
	e.chainUpstreamSlot = slot
	e.chainUpstreamTag = tag
	_ = e.rebuildOutboundBoxLocked()
}

func (e *embeddedEngine) SyncInbounds(inbounds []map[string]any) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	hash, tagMap, err := computeInboundsHash(inbounds)
	if err != nil {
		return fmt.Errorf("计算入站配置全局哈希失败: %w", err)
	}

	// 若哈希与 e.inboundHash 相同且 e.inboundBox != nil，直接返回 nil，连 inboundBox 都不重启！
	if hash == e.inboundHash && e.inboundBox != nil {
		return nil
	}

	e.inboundConfigs = tagMap
	e.inboundHash = hash
	return e.rebuildInboundBoxLocked()
}

func computeInboundsHash(inbounds []map[string]any) ([32]byte, map[string]map[string]any, error) {
	tagMap := make(map[string]map[string]any, len(inbounds))
	var tags []string
	for _, raw := range inbounds {
		if raw == nil {
			continue
		}
		tag, _ := raw["tag"].(string)
		typ, _ := raw["type"].(string)
		if tag == "" || typ == "" {
			continue
		}
		tagMap[tag] = raw
		tags = append(tags, tag)
	}
	sort.Strings(tags)

	hasher := sha256.New()
	for _, t := range tags {
		blob, err := json.Marshal(tagMap[t])
		if err != nil {
			return [32]byte{}, nil, err
		}
		hasher.Write([]byte(t))
		hasher.Write(blob)
	}
	var res [32]byte
	copy(res[:], hasher.Sum(nil))
	return res, tagMap, nil
}

func (e *embeddedEngine) SyncRoutes(routes map[string]embeddedRoute, userRoutes map[string]embeddedRoute) {
	e.mu.Lock()
	defer e.mu.Unlock()

	nextRoutes := make(map[string]embeddedRoute, len(routes)+len(e.activeTunnels))
	for k, v := range routes {
		nextRoutes[k] = v
	}
	for slot, t := range e.activeTunnels {
		if t.Port > 0 {
			socksTag := fmt.Sprintf("soutsocks%d", slot)
			endpointTag := fmt.Sprintf("soutopenvpn%d", slot)
			if t.CustomProto == "wireguard" || t.Node.Protocol == "wireguard" {
				endpointTag = fmt.Sprintf("soutwireguard%d", slot)
			}
			nextRoutes[socksTag] = embeddedRoute{endpoint: endpointTag}
		}
	}
	e.routes = nextRoutes

	nextUsers := make(map[string]embeddedRoute, len(userRoutes))
	for k, v := range userRoutes {
		nextUsers[k] = v
	}
	e.userRoutes = nextUsers
}

func (o *soutDynamicOutbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	dialer, destination, err := o.endpointFor(ctx, destination)
	if err != nil {
		return nil, err
	}
	return dialer.DialContext(ctx, network, destination)
}

func (o *soutDynamicOutbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	dialer, destination, err := o.endpointFor(ctx, destination)
	if err != nil {
		return nil, err
	}
	return dialer.ListenPacket(ctx, destination)
}

func (o *soutDynamicOutbound) ListenPacketWithDestination(ctx context.Context, destination M.Socksaddr) (net.PacketConn, netip.Addr, error) {
	dialer, resolved, err := o.endpointFor(ctx, destination)
	if err != nil {
		return nil, netip.Addr{}, err
	}
	if packetDialer, ok := dialer.(interface {
		ListenPacketWithDestination(ctx context.Context, destination M.Socksaddr) (net.PacketConn, netip.Addr, error)
	}); ok {
		return packetDialer.ListenPacketWithDestination(ctx, resolved)
	}
	pc, err := dialer.ListenPacket(ctx, resolved)
	if err != nil {
		return nil, netip.Addr{}, err
	}
	if destination.IsDomain() && resolved.IsIP() {
		return pc, resolved.Addr, nil
	}
	return pc, netip.Addr{}, nil
}

func buildOutboundBoxRouteRules(endpointInboundTags []any, socksRules []any) []any {
	rules := make([]any, 0, len(socksRules)+2)
	if len(endpointInboundTags) > 0 {
		rules = append(rules, map[string]any{
			"inbound": endpointInboundTags,
			"action":  "reject",
			"method":  "drop",
		})
	}
	rules = append(rules, map[string]any{
		"ip_cidr": []any{"255.255.255.255/32", "224.0.0.0/4", "ff00::/8"},
		"action":  "reject",
		"method":  "drop",
	})
	rules = append(rules, socksRules...)
	return rules
}

func (o *soutDynamicOutbound) endpointFor(ctx context.Context, destination M.Socksaddr) (N.Dialer, M.Socksaddr, error) {
	metadata := adapter.ContextFrom(ctx)
	if metadata == nil || metadata.Inbound == "" {
		return nil, destination, fmt.Errorf("sout 路由缺少入站标识")
	}
	if isEmbeddedEndpointInbound(metadata.Inbound) {
		return nil, destination, fmt.Errorf("已拦截隧道出口 %s 的反向入站流量", metadata.Inbound)
	}
	if isBroadcastOrMulticastDestination(destination) {
		return nil, destination, fmt.Errorf("已拦截受限广播或多播目标流量: %s", destination.String())
	}

	// 特殊入站豁免：Cloudflare 隧道入站是纯反向代理回源流量，必须直连本机/局域网服务，严禁走代理出口；
	// 当内置网关运行在动态端口（如 127.0.0.1:0）时，自动将远端配置的回源地址重定向到网关实际端口。
	if strings.EqualFold(metadata.Inbound, "cf-tunnel-in") || strings.HasPrefix(metadata.Inbound, "cf-tunnel") || strings.HasPrefix(metadata.Inbound, "cloudflared") {
		return N.SystemDialer, rewriteCloudflaredGatewayDestination(destination), nil
	}

	// 本地回环与局域网私有地址直接走本机系统直连
	if isLocalOrPrivateDestination(destination) {
		return N.SystemDialer, destination, nil
	}

	o.engine.mu.Lock()
	var route embeddedRoute
	var found bool

	// 1. 优先匹配认证用户级路由（分流用户 soutu...）
	if metadata.User != "" && o.engine.userRoutes != nil {
		route, found = o.engine.userRoutes[metadata.User]
	}
	// 2. 若未匹配到用户路由，使用入站级路由
	if !found && o.engine.routes != nil {
		route, found = o.engine.routes[metadata.Inbound]
	}
	outboundBox := o.engine.outboundBox
	dataDir := o.engine.dataDir
	lookupIP := o.engine.lookupIP
	o.engine.mu.Unlock()

	if route.block {
		return nil, destination, fmt.Errorf("入站 %s 绑定的出口当前不可用", metadata.Inbound)
	}

	isDirect := !found || route.direct || route.endpoint == "" || route.endpoint == "direct"
	if isDirect {
		// 本地回环与局域网私有地址兜底直连，严禁被全局前置链截胡
		if isLocalOrPrivateDestination(destination) {
			return N.SystemDialer, destination, nil
		}

		// 全局前置链式出站自适应：
		// 若存在已激活且运行中的全局前置链隧道 (例如 WARP)，未被专门分流的直连流量自动通过该前置链发出；
		// 若未开启前置链或前置链未就绪，走 VPS 原生直连出站。
		o.engine.mu.Lock()
		chainSlot := o.engine.chainUpstreamSlot
		chainTag := o.engine.chainUpstreamTag
		var chainTunnel *Tunnel
		if chainSlot > 0 {
			chainTunnel = o.engine.activeTunnels[chainSlot]
		}
		if chainTunnel == nil && chainTag != "" {
			for _, t := range o.engine.activeTunnels {
				if t.IsChainUpstream {
					chainTunnel = t
					break
				}
			}
		}
		o.engine.mu.Unlock()

		if chainTunnel != nil && chainTunnel.Status == "up" {
			if chainTag == "" {
				if chainTunnel.CustomProto == "wireguard" || chainTunnel.Node.Protocol == "wireguard" {
					chainTag = fmt.Sprintf("soutwireguard%d", chainTunnel.Slot)
				} else if chainTunnel.Kind == "custom" {
					chainTag = "sout" + sanitizeTag(chainTunnel.Node.HostName)
				} else {
					chainTag = fmt.Sprintf("soutopenvpn%d", chainTunnel.Slot)
				}
			}
			route = embeddedRoute{endpoint: chainTag}
		} else {
			if destination.IsDomain() {
				return &preferIPDirectDialer{
					base:     N.SystemDialer,
					strategy: resolveDNSStrategyFor(dataDir, false),
					lookup:   lookupIP,
				}, destination, nil
			}
			return N.SystemDialer, destination, nil
		}
	}

	if outboundBox != nil {
		if endpoint, found := outboundBox.Endpoint().Get(route.endpoint); found {
			isWG := strings.HasPrefix(route.endpoint, "soutwireguard")
			resolved, err := resolveEndpointDestination(ctx, lookupIP, destination, isWG, resolveDNSStrategyFor(dataDir, false))
			if err != nil {
				return nil, destination, err
			}
			return endpoint, resolved, nil
		}
	}

	// 兜底自愈 / 本地转发：如果内存 Endpoint 尚未就绪或属于独立监听的自定义节点，通过本地 SOCKS5 端口直接转发
	o.engine.mu.Lock()
	var fallbackTunnel *Tunnel
	slotFromUser := parseSlotFromClientName(metadata.User)
	if slotFromUser > 0 {
		if t, ok := o.engine.activeTunnels[slotFromUser]; ok && t != nil && t.Port > 0 {
			fallbackTunnel = t
		}
		if fallbackTunnel == nil && o.engine.provider != nil {
			if t := o.engine.provider.GetTunnel(slotFromUser); t != nil && t.Port > 0 {
				fallbackTunnel = t
				o.engine.activeTunnels[slotFromUser] = t
			}
		}
	}
	if fallbackTunnel == nil {
		// 先收集所有候选隧道（合并 activeTunnels 和 provider.AllTunnels）
		candidates := make(map[int]*Tunnel)
		for s, t := range o.engine.activeTunnels {
			if t != nil && t.Port > 0 {
				candidates[s] = t
			}
		}
		if o.engine.provider != nil {
			for _, t := range o.engine.provider.AllTunnels() {
				if t != nil && t.Port > 0 {
					candidates[t.Slot] = t
				}
			}
		}
		for _, t := range candidates {
			epTag := fmt.Sprintf("soutopenvpn%d", t.Slot)
			if t.CustomProto == "wireguard" || t.Node.Protocol == "wireguard" {
				epTag = fmt.Sprintf("soutwireguard%d", t.Slot)
			}
			customTag := "sout" + sanitizeTag(t.Node.HostName)
			cleanHost := sanitizeTag(t.Node.HostName)
			if epTag == route.endpoint || customTag == route.endpoint ||
				(t.Kind == "custom" && cleanHost != "" && strings.Contains(route.endpoint, cleanHost)) ||
				(cleanHost != "" && strings.Contains(sanitizeTag(route.endpoint), cleanHost)) {
				fallbackTunnel = t
				if _, ok := o.engine.activeTunnels[t.Slot]; !ok {
					o.engine.activeTunnels[t.Slot] = t
				}
				break
			}
		}
	}
	listenIP := o.engine.listenIP
	o.engine.mu.Unlock()

	if fallbackTunnel != nil {
		cred := fallbackTunnel.credential()
		return &socksFallbackDialer{
			serverAddr: fmt.Sprintf("%s:%d", listenIP, fallbackTunnel.Port),
			username:   cred.User,
			password:   cred.Pass,
		}, destination, nil
	}

	if metadata.User != "" {
		return nil, destination, fmt.Errorf("分流用户 %s (入站 %s) 指定出口 %s 不可用或未就绪", metadata.User, metadata.Inbound, route.endpoint)
	}
	return nil, destination, fmt.Errorf("入站 %s 指定出口 %s 不可用或未就绪", metadata.Inbound, route.endpoint)
}

type socksFallbackDialer struct {
	serverAddr string
	username   string
	password   string
}

func orderResolvedIPs(addresses []netip.Addr, strategy string) []netip.Addr {
	if len(addresses) == 0 {
		return nil
	}
	v4 := make([]netip.Addr, 0, len(addresses))
	v6 := make([]netip.Addr, 0, len(addresses))
	seen := make(map[netip.Addr]struct{}, len(addresses))
	for _, raw := range addresses {
		if !raw.IsValid() {
			continue
		}
		addr := raw.Unmap()
		if _, dup := seen[addr]; dup {
			continue
		}
		seen[addr] = struct{}{}
		if addr.Is4() {
			v4 = append(v4, addr)
		} else if addr.Is6() {
			v6 = append(v6, addr)
		}
	}
	ordered := make([]netip.Addr, 0, len(v4)+len(v6))
	if strategy == dnsStrategyPreferIPv6 {
		ordered = append(ordered, v6...)
		ordered = append(ordered, v4...)
	} else {
		ordered = append(ordered, v4...)
		ordered = append(ordered, v6...)
	}
	return ordered
}

func resolveDomainIPsByStrategy(ctx context.Context, lookup ipLookupFunc, fqdn, lookupNet, strategy string) ([]netip.Addr, error) {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	if lookupNet == "" {
		lookupNet = "ip"
	}
	host := strings.TrimSuffix(strings.TrimSpace(fqdn), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		addr := ip.Unmap()
		if lookupNet == "ip4" && !addr.Is4() {
			return nil, nil
		}
		if lookupNet == "ip6" && !addr.Is6() {
			return nil, nil
		}
		return []netip.Addr{addr}, nil
	}
	addresses, err := lookup(ctx, lookupNet, fqdn)
	if err != nil {
		return nil, err
	}
	return orderResolvedIPs(addresses, strategy), nil
}

func resolveEndpointDestination(ctx context.Context, lookup ipLookupFunc, destination M.Socksaddr, isWG bool, strategy string) (M.Socksaddr, error) {
	if !isWG {
		if destination.IsIPv6() {
			return destination, fmt.Errorf("当前出口不支持 IPv6，已安全阻断以防真实 IPv6 泄露")
		}
		if destination.IsDomain() {
			host := strings.TrimSuffix(strings.TrimSpace(destination.Fqdn), ".")
			if ip, err := netip.ParseAddr(host); err == nil {
				addr := ip.Unmap()
				if addr.Is6() {
					return destination, fmt.Errorf("当前出口不支持 IPv6，已安全阻断以防真实 IPv6 泄露")
				}
				if addr.Is4() {
					return M.SocksaddrFrom(addr, destination.Port), nil
				}
			}
			addrs, err := resolveDomainIPsByStrategy(ctx, lookup, destination.Fqdn, "ip4", dnsStrategyPreferIPv4)
			if err != nil {
				return destination, fmt.Errorf("解析域名 %s 的 IPv4 地址失败（当前出口不支持 IPv6）: %w", destination.Fqdn, err)
			}
			for _, addr := range addrs {
				if addr.Is4() {
					return M.SocksaddrFrom(addr, destination.Port), nil
				}
			}
			return destination, fmt.Errorf("域名 %s 无可用 IPv4 地址且当前出口不支持 IPv6，已安全阻断以防真实 IPv6 泄露", destination.Fqdn)
		}
		return destination, nil
	}

	if destination.IsDomain() {
		addrs, err := resolveDomainIPsByStrategy(ctx, lookup, destination.Fqdn, "ip", strategy)
		if err != nil {
			return destination, err
		}
		if len(addrs) == 0 {
			return destination, fmt.Errorf("域名 %s 未解析到可用 IP 地址", destination.Fqdn)
		}
		return M.SocksaddrFrom(addrs[0], destination.Port), nil
	}
	return destination, nil
}

// preferIPDirectDialer 为直连域名目标提供 IPv4/IPv6 优先解析与自动回退拨号。
// 裸 IP、未指定地址及本地/私有地址直接透传给底层 SystemDialer。
type preferIPDirectDialer struct {
	base     N.Dialer
	strategy string
	lookup   ipLookupFunc
}

func (d *preferIPDirectDialer) baseDialer() N.Dialer {
	if d != nil && d.base != nil {
		return d.base
	}
	return N.SystemDialer
}

func (d *preferIPDirectDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	base := d.baseDialer()
	if !destination.IsValid() || !destination.IsDomain() || isLocalOrPrivateDestination(destination) {
		return base.DialContext(ctx, network, destination)
	}
	lookupNet := "ip"
	switch {
	case strings.HasSuffix(network, "4"):
		lookupNet = "ip4"
	case strings.HasSuffix(network, "6"):
		lookupNet = "ip6"
	}
	addrs, err := resolveDomainIPsByStrategy(ctx, d.lookup, destination.Fqdn, lookupNet, d.strategy)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("域名 %s 未解析到可用 IP 地址", destination.Fqdn)
	}
	var lastErr error
	for _, addr := range addrs {
		if ctx.Err() != nil {
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, ctx.Err()
		}
		conn, dialErr := base.DialContext(ctx, network, M.SocksaddrFrom(addr, destination.Port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func (d *preferIPDirectDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	conn, _, err := d.ListenPacketWithDestination(ctx, destination)
	return conn, err
}

func (d *preferIPDirectDialer) ListenPacketWithDestination(ctx context.Context, destination M.Socksaddr) (net.PacketConn, netip.Addr, error) {
	base := d.baseDialer()
	if !destination.IsValid() || !destination.IsDomain() || isLocalOrPrivateDestination(destination) {
		pc, err := base.ListenPacket(ctx, destination)
		return pc, netip.Addr{}, err
	}
	addrs, err := resolveDomainIPsByStrategy(ctx, d.lookup, destination.Fqdn, "ip", d.strategy)
	if err != nil {
		return nil, netip.Addr{}, err
	}
	if len(addrs) == 0 {
		return nil, netip.Addr{}, fmt.Errorf("域名 %s 未解析到可用 IP 地址", destination.Fqdn)
	}
	var lastErr error
	for _, addr := range addrs {
		if ctx.Err() != nil {
			if lastErr != nil {
				return nil, netip.Addr{}, lastErr
			}
			return nil, netip.Addr{}, ctx.Err()
		}
		pc, listenErr := base.ListenPacket(ctx, M.SocksaddrFrom(addr, destination.Port))
		if listenErr == nil {
			return pc, addr, nil
		}
		lastErr = listenErr
	}
	return nil, netip.Addr{}, lastErr
}

func (d *socksFallbackDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	var auth *proxy.Auth
	if d.username != "" && d.password != "" {
		auth = &proxy.Auth{User: d.username, Password: d.password}
	}
	dialer, err := proxy.SOCKS5("tcp", d.serverAddr, auth, proxy.Direct)
	if err != nil {
		return nil, err
	}
	if ctxDialer, ok := dialer.(proxy.ContextDialer); ok {
		return ctxDialer.DialContext(ctx, network, destination.String())
	}
	return dialer.Dial(network, destination.String())
}

func (d *socksFallbackDialer) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return nil, fmt.Errorf("SOCKS5 fallback 暂不支持 UDP 代理")
}

func isEmbeddedEndpointInbound(tag string) bool {
	return strings.HasPrefix(tag, "soutopenvpn") || strings.HasPrefix(tag, "sout-openvpn-") || strings.HasPrefix(tag, "fanoutopenvpn") || strings.HasPrefix(tag, "fanout-openvpn-") || strings.HasPrefix(tag, "soutwireguard") || strings.HasPrefix(tag, "sout-wireguard-")
}

func isBroadcastOrMulticastAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if addr.Is4() && addr == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return true
	}
	return addr.IsMulticast()
}

func isBroadcastOrMulticastDestination(dst M.Socksaddr) bool {
	if dst.IsIP() {
		return isBroadcastOrMulticastAddr(dst.Addr)
	}
	if dst.IsDomain() {
		host := strings.ToLower(strings.TrimSuffix(dst.Fqdn, "."))
		if ip, err := netip.ParseAddr(host); err == nil {
			return isBroadcastOrMulticastAddr(ip)
		}
	}
	return false
}

func isLocalOrPrivateDestination(dst M.Socksaddr) bool {
	if dst.IsDomain() {
		host := strings.ToLower(strings.TrimSuffix(dst.Fqdn, "."))
		if host == "localhost" || strings.HasSuffix(host, ".local") {
			return true
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
		}
		return false
	}
	if dst.IsIP() {
		addr := dst.Addr
		return addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified()
	}
	return false
}

func (e *embeddedEngine) dialTunnel(ctx context.Context, tunnel *Tunnel, network, address string) (net.Conn, error) {
	e.mu.Lock()
	outboundBox := e.outboundBox
	slot := tunnel.Slot
	endpointTag := fmt.Sprintf("soutopenvpn%d", slot)
	if tunnel.CustomProto == "wireguard" || tunnel.Node.Protocol == "wireguard" {
		endpointTag = fmt.Sprintf("soutwireguard%d", slot)
	}
	e.mu.Unlock()

	if outboundBox == nil {
		return nil, fmt.Errorf("内嵌出口引擎未就绪")
	}
	endpoint, found := outboundBox.Endpoint().Get(endpointTag)
	if !found {
		return nil, fmt.Errorf("出口 endpoint %s 未运行", endpointTag)
	}
	destination := M.ParseSocksaddr(address)
	if !destination.IsValid() {
		return nil, fmt.Errorf("目标地址无效: %s", address)
	}
	if destination.IsDomain() {
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", destination.Fqdn)
		if err != nil || len(addresses) == 0 {
			return nil, fmt.Errorf("解析 IPv4 目标失败: %w", err)
		}
		destination = M.SocksaddrFrom(addresses[0], destination.Port)
	}
	return endpoint.DialContext(ctx, network, destination)
}

func (e *embeddedEngine) HasInbound(tag string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.inboundConfigs[tag]
	return ok
}

func (e *embeddedEngine) hasTunnel(slot int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.activeTunnels[slot]
	return ok && e.outboundBox != nil
}

func (e *embeddedEngine) portAvailable(port int) bool {
	listener, err := net.Listen("tcp4", net.JoinHostPort(e.listenIP, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

func (e *embeddedEngine) close() error {
	e.mu.Lock()
	inBox := e.inboundBox
	e.inboundBox = nil
	outBox := e.outboundBox
	e.outboundBox = nil
	e.mu.Unlock()

	globalEngineMu.Lock()
	if globalEngine == e {
		globalEngine = nil
	}
	globalEngineMu.Unlock()

	var wg sync.WaitGroup
	if inBox != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = safeCloseBox(inBox)
		}()
	}
	if outBox != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = safeCloseBox(outBox)
		}()
	}
	wg.Wait()
	return nil
}

func startBoxWithRetry(box *sbox.Box) error {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		lastErr = box.Start()
		if lastErr == nil {
			return nil
		}
		if !strings.Contains(lastErr.Error(), "address already in use") {
			return lastErr
		}
		time.Sleep(200 * time.Millisecond)
	}
	return lastErr
}

func safeCloseBox(box *sbox.Box) error {
	if box == nil {
		return nil
	}
	closeDone := make(chan struct{})
	go func() {
		_ = box.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(5 * time.Second):
	}
	return nil
}

func wireguardEndpoint(configJSON, tag string) (map[string]any, error) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(configJSON), &raw); err != nil {
		return nil, fmt.Errorf("解析 WireGuard 配置 JSON 失败: %w", err)
	}

	server, _ := raw["server"].(string)

	var serverPort int
	switch p := raw["server_port"].(type) {
	case float64:
		serverPort = int(p)
	case int:
		serverPort = p
	case string:
		serverPort, _ = strconv.Atoi(p)
	}

	privKey, _ := raw["private_key"].(string)
	pubKey, _ := raw["peer_public_key"].(string)
	preSharedKey, _ := raw["pre_shared_key"].(string)
	reservedRaw, _ := raw["reserved"].([]any)
	localAddressRaw, _ := raw["local_address"].([]any)

	mtu := 1420
	switch m := raw["mtu"].(type) {
	case float64:
		if m > 0 {
			mtu = int(m)
		}
	case int:
		if m > 0 {
			mtu = m
		}
	}

	keepalive := 15
	if kVal, ok := raw["persistent_keepalive_interval"].(float64); ok && kVal > 0 {
		keepalive = int(kVal)
	} else if kVal, ok := raw["persistent_keepalive_interval"].(int); ok && kVal > 0 {
		keepalive = kVal
	}

	peer := map[string]any{
		"address":                        server,
		"port":                           serverPort,
		"public_key":                     pubKey,
		"allowed_ips":                    []string{"0.0.0.0/0", "::/0"},
		"persistent_keepalive_interval": keepalive,
	}
	if preSharedKey != "" {
		peer["pre_shared_key"] = preSharedKey
	}
	if len(reservedRaw) > 0 {
		var reserved []uint8
		for _, v := range reservedRaw {
			switch num := v.(type) {
			case float64:
				reserved = append(reserved, uint8(num))
			case int:
				reserved = append(reserved, uint8(num))
			}
		}
		if len(reserved) > 0 {
			peer["reserved"] = reserved
		}
	}

	var addresses []string
	for _, v := range localAddressRaw {
		if s, ok := v.(string); ok && s != "" {
			addresses = append(addresses, s)
		}
	}
	if len(addresses) == 0 {
		addresses = []string{"10.0.0.2/32"}
	}

	endpoint := map[string]any{
		"type":        "wireguard",
		"tag":         tag,
		"system":      false,
		"address":     addresses,
		"private_key": privKey,
		"mtu":         mtu,
		"peers":       []any{peer},
	}
	return endpoint, nil
}

func cloneEmbeddedRoutes(routes map[string]embeddedRoute) map[string]embeddedRoute {
	copyRoutes := make(map[string]embeddedRoute, len(routes))
	for tag, route := range routes {
		copyRoutes[tag] = route
	}
	return copyRoutes
}

func decodeSingBoxOptions[T any](ctx context.Context, raw map[string]any) (T, error) {
	var out T
	blob, err := json.Marshal(raw)
	if err != nil {
		return out, err
	}
	if err := SBJSON.UnmarshalContext(ctx, blob, &out); err != nil {
		return out, err
	}
	return out, nil
}
