package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	sbox "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	SBJSON "github.com/sagernet/sing/common/json"
)

// SocksCred 是一条隧道的 SOCKS5 访问凭据。
type SocksCred struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// Tunnel 是一条运行中的隧道。
// 在用户态架构下，VPN Gate 出口由内嵌的 sing-box 1.14 (gVisor) 提供免 TUN/免 root 的 OpenVPN endpoint 与本地认证 SOCKS5 监听。
type Tunnel struct {
	Slot           int       `json:"slot"`
	Port           int       `json:"port"`
	Node           Node      `json:"node"`
	Status         string    `json:"status"` // starting | up | failed | stopped
	ExitIP         string    `json:"exit_ip"`
	Err            string    `json:"err,omitempty"`
	Since          time.Time `json:"since"`
	Cred           SocksCred `json:"cred"`
	Kind           string    `json:"kind,omitempty"`    // "vpngate" | "custom"
	IPType         string    `json:"ip_type,omitempty"` // "residential" | "datacenter"
	ISP            string    `json:"isp,omitempty"`
	CustomHost     string    `json:"custom_host,omitempty"`
	CustomPort     int       `json:"custom_port,omitempty"`
	CustomUser     string    `json:"custom_user,omitempty"`
	CustomPass     string    `json:"custom_pass,omitempty"`
	CustomProto    string    `json:"custom_proto,omitempty"` // "socks5" | "http" | "https"
	TargetPoolType string    `json:"target_pool_type,omitempty"` // "residential" | "datacenter" | "all"
	TargetRegion   string    `json:"target_region,omitempty"`    // 国家代码或源 (如 "US", "JP", "ALL")
	TargetSourceID string    `json:"target_source_id,omitempty"` // 源 ID
	HistoryHosts   []string  `json:"history_hosts,omitempty"`
	IsChainUpstream bool     `json:"is_chain_upstream,omitempty"`

	engine      *embeddedEngine
	listener    net.Listener
	boxInstance *sbox.Box
	ready       chan struct{} // 非 nil 表示 VPN Gate 出口正在后台等待握手就绪
	mu          sync.Mutex
}

func (t *Tunnel) setEngine(engine *embeddedEngine) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.engine = engine
}

// markReadyLocked 通知后台就绪等待者停止（幂等，需持有 t.mu）。
func (t *Tunnel) markReadyLocked() {
	if t.ready == nil {
		return
	}
	select {
	case <-t.ready:
		// 已关闭
	default:
		close(t.ready)
	}
}

func (t *Tunnel) credential() SocksCred {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Cred
}

func (t *Tunnel) setCredential(c SocksCred) error {
	t.mu.Lock()
	t.Cred = c
	engine := t.engine
	kind := t.Kind
	isWG := t.CustomProto == "wireguard" || t.Node.Protocol == "wireguard"
	t.mu.Unlock()

	if (kind != "custom" || isWG) && engine != nil {
		return engine.addTunnel(t)
	}
	return nil
}

func (t *Tunnel) switchPort(newPort int) error {
	t.mu.Lock()
	if t.Port == newPort {
		t.mu.Unlock()
		return nil
	}
	t.Port = newPort
	engine := t.engine
	kind := t.Kind
	isWG := t.CustomProto == "wireguard" || t.Node.Protocol == "wireguard"
	t.mu.Unlock()

	if kind == "custom" && !isWG {
		t.stop()
		return t.startCustom()
	}
	if engine != nil {
		return engine.addTunnel(t)
	}
	return nil
}

func (t *Tunnel) recordHost(oldHost string) {
	if oldHost == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, h := range t.HistoryHosts {
		if h == oldHost {
			return
		}
	}
	t.HistoryHosts = append(t.HistoryHosts, oldHost)
}

func (t *Tunnel) dial(network, addr string) (net.Conn, error) {
	t.mu.Lock()
	engine := t.engine
	t.mu.Unlock()
	if engine == nil {
		return nil, fmt.Errorf("内嵌 sing-box 未就绪")
	}
	return engine.dialTunnel(context.Background(), t, network, addr)
}

func (t *Tunnel) start(dir string) error {
	t.mu.Lock()
	t.Status = "starting"
	t.Err = ""
	engine := t.engine
	t.mu.Unlock()

	if t.Kind == "custom" && t.CustomProto != "wireguard" && t.Node.Protocol != "wireguard" {
		err := t.startCustom()
		if err == nil && engine != nil {
			_ = engine.addTunnel(t)
		}
		return err
	}

	// VPN Gate 用户态 OpenVPN 隧道
	if engine == nil {
		t.mu.Lock()
		t.Status = "failed"
		t.Err = "内嵌 sing-box 引擎未初始化"
		t.mu.Unlock()
		return fmt.Errorf("%s", t.Err)
	}

	if err := engine.addTunnel(t); err != nil {
		t.mu.Lock()
		t.Status = "failed"
		t.Err = fmt.Sprintf("启动用户态出口失败: %v", err)
		t.mu.Unlock()
		return err
	}

	// 轮询等待出口 endpoint 握手完成并探测出口真实 IP (最多等待 25 秒)
	exitIP, err := t.waitExitIP(25 * time.Second)
	if err != nil {
		if engine != nil {
			engine.removeTunnel(t)
		}
		t.mu.Lock()
		t.Status = "failed"
		t.Err = fmt.Sprintf("探测出口 IP 失败: %v", err)
		t.mu.Unlock()
		return err
	}

	t.mu.Lock()
	t.ExitIP = exitIP
	t.Status = "up"
	t.Since = time.Now()
	t.Err = ""
	t.mu.Unlock()
	return nil
}

func (t *Tunnel) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 通知后台就绪等待者退出，避免它对已停止的出口继续探测
	t.markReadyLocked()

	if t.boxInstance != nil {
		_ = t.boxInstance.Close()
		t.boxInstance = nil
	}

	if t.Kind == "custom" && t.CustomProto != "wireguard" && t.Node.Protocol != "wireguard" {
		if t.listener != nil {
			_ = t.listener.Close()
			t.listener = nil
		}
	}
	if t.engine != nil {
		t.engine.removeTunnel(t)
	}

	t.Status = "stopped"
	t.ExitIP = ""
}

func (t *Tunnel) probeExitIP(timeout time.Duration) (string, error) {
	if t.Kind == "custom" && t.CustomProto != "wireguard" && t.Node.Protocol != "wireguard" {
		return t.probeCustomExitIP()
	}

	// 每个探测源只给较短超时：必须让全部源都有机会被尝试，
	// 否则单个不可达的源会吃光整个等待预算，导致 SOCKS5 回退永远执行不到。
	const perSource = 2500 * time.Millisecond
	var lastErr error
	for _, u := range []string{"http://whatismyip.akamai.com", "http://checkip.amazonaws.com", "http://icanhazip.com", "http://api.ipify.org", "http://ifconfig.me/ip", "https://api.ipify.org"} {
		ip, err := t.probeViaHTTP(u, perSource)
		if err == nil && ip != "" {
			return ip, nil
		}
		if err != nil {
			lastErr = err
		}
	}

	// 回退：走本地 SOCKS5 端口探测（走完整隧道链路，最能反映真实可用性）
	if ip, err := t.probeCustomExitIP(); err == nil && ip != "" {
		return ip, nil
	} else if err != nil {
		lastErr = err
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("所有出口 IP 探测源均无有效 IPv4 响应")
	}
	return "", lastErr
}

// probeViaHTTP 通过指定 URL 经隧道链路探测出口 IPv4。
func (t *Tunnel) probeViaHTTP(u string, timeout time.Duration) (string, error) {
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
			return t.dial(network, addr)
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport, Timeout: timeout}
	resp, err := client.Get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("探测源 %s 响应异常", u)
	}
	ip := strings.TrimSpace(string(body))
	if parsed := net.ParseIP(ip); parsed != nil && parsed.To4() != nil {
		return parsed.String(), nil
	}
	return "", fmt.Errorf("探测源 %s 未返回有效 IPv4", u)
}

func (t *Tunnel) waitExitIP(timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	first := true
	for time.Now().Before(deadline) {
		// 首次探测紧凑重试（首轮很快，用于"创建时就能立刻就绪"的快路径）
		if !first {
			time.Sleep(800 * time.Millisecond)
		}
		first = false
		if ip, err := t.probeExitIP(2500 * time.Millisecond); err == nil {
			return ip, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("超时")
	}
	return "", fmt.Errorf("等待出口握手就绪失败: %w", lastErr)
}


func (t *Tunnel) probeCustomExitIP() (string, error) {
	// 自定义代理通过本地监听端口建立 HTTP 客户端探测
	proxyURL, err := url.Parse(fmt.Sprintf("socks5://%s:%s@127.0.0.1:%d", t.Cred.User, t.Cred.Pass, t.Port))
	if err != nil {
		return "", err
	}

	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		DisableKeepAlives: true,
		DialContext: (&net.Dialer{
			Timeout:   6 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
	}

	for _, u := range []string{"http://whatismyip.akamai.com", "http://checkip.amazonaws.com", "https://checkip.amazonaws.com", "http://ifconfig.me", "http://icanhazip.com", "http://api.ipify.org"} {
		resp, err := client.Get(u)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		if err != nil {
			continue
		}
		ipStr := strings.TrimSpace(string(body))
		if ip := net.ParseIP(ipStr); ip != nil && ip.To4() != nil {
			return ip.String(), nil
		}
	}

	// 若本地 SOCKS5 端口探测超时，回退尝试通过 ProbeCustomProxy 进行上游直连探测
	if t.CustomHost != "" && t.CustomPort > 0 {
		proxyAddr := fmt.Sprintf("%s:%d", t.CustomHost, t.CustomPort)
		if ip, _, _, _, pErr := ProbeCustomProxy(proxyAddr, t.CustomProto, t.CustomUser, t.CustomPass, 8*time.Second); pErr == nil && ip != "" {
			return ip, nil
		}
	}

	return "", fmt.Errorf("自定义代理探测出口 IP 失败")
}

func (t *Tunnel) startSingBoxCustom() error {
	var obMap map[string]any
	if err := json.Unmarshal([]byte(t.Node.Config), &obMap); err != nil {
		t.Status = "failed"
		t.Err = fmt.Sprintf("解析 sing-box 配置失败: %v", err)
		return err
	}

	tag := fmt.Sprintf("custom-out-%d", t.Slot)
	obMap["tag"] = tag

	listenPort := t.Port
	if listenPort < 0 {
		listenPort = 0
	}

	buildCustomBox := func(port int) (*sbox.Box, *int, error) {
		var capturedPort int
		inboundMap := map[string]any{
			"type":        "socks",
			"tag":         fmt.Sprintf("socks-in-%d", t.Slot),
			"listen":      "127.0.0.1",
			"listen_port": port,
		}
		if t.Cred.User != "" && t.Cred.Pass != "" {
			inboundMap["users"] = []any{
				map[string]any{
					"username": t.Cred.User,
					"password": t.Cred.Pass,
				},
			}
		}

		boxConfig := map[string]any{
			"log": map[string]any{
				"level": "warn",
			},
			"inbounds":  []any{inboundMap},
			"outbounds": []any{obMap},
			"route": map[string]any{
				"rules": []any{
					map[string]any{
						"ip_cidr": []any{"255.255.255.255/32", "224.0.0.0/4", "ff00::/8"},
						"action":  "reject",
						"method":  "drop",
					},
				},
				"final": tag,
			},
		}

		ctx := newCustomSingBoxContextWithPortCapture(context.Background(), func(_ string, p int) {
			if p > 0 {
				capturedPort = p
			}
		})
		var opt option.Options
		blob, err := json.Marshal(boxConfig)
		if err != nil {
			return nil, nil, err
		}
		if err := SBJSON.UnmarshalContext(ctx, blob, &opt); err != nil {
			return nil, nil, fmt.Errorf("配置转换失败: %w", err)
		}
		inst, err := sbox.New(sbox.Options{
			Context: ctx,
			Options: opt,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("创建 sing-box 失败: %w", err)
		}
		return inst, &capturedPort, nil
	}

	boxInstance, capturedPortPtr, err := buildCustomBox(listenPort)
	if err != nil {
		t.Status = "failed"
		t.Err = err.Error()
		return err
	}

	if err := boxInstance.Start(); err != nil {
		if listenPort > 0 && isBindPermissionError(err) {
			_ = boxInstance.Close()
			if fbInst, fbPortPtr, fbErr := buildCustomBox(0); fbErr == nil {
				if fbStartErr := fbInst.Start(); fbStartErr == nil {
					boxInstance = fbInst
					capturedPortPtr = fbPortPtr
					err = nil
				} else {
					_ = fbInst.Close()
					err = fbStartErr
				}
			}
		}
		if err != nil {
			return fmt.Errorf("启动 sing-box 失败: %w", err)
		}
	}

	t.mu.Lock()
	if t.boxInstance != nil {
		_ = t.boxInstance.Close()
	}
	t.boxInstance = boxInstance
	if capturedPortPtr != nil && *capturedPortPtr > 0 {
		t.Port = *capturedPortPtr
	}
	t.mu.Unlock()

	exitIP, err := t.waitExitIP(15 * time.Second)
	if err != nil {
		t.stop()
		t.mu.Lock()
		t.Status = "failed"
		t.Err = fmt.Sprintf("探测出口 IP 失败: %v", err)
		t.mu.Unlock()
		return err
	}

	t.mu.Lock()
	t.ExitIP = exitIP
	t.Status = "up"
	t.Since = time.Now()
	t.Err = ""
	t.mu.Unlock()
	if t.engine != nil {
		_ = t.engine.addTunnel(t)
	}
	return nil
}

func (t *Tunnel) startCustom() error {
	if t.Node.Config != "" {
		return t.startSingBoxCustom()
	}

	port := t.Port
	if port < 0 {
		port = 0
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	l, err := net.Listen("tcp4", addr)
	if err != nil && port > 0 && isBindPermissionError(err) {
		l, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		t.Status = "failed"
		t.Err = fmt.Sprintf("监听端口 %d 失败: %v", t.Port, err)
		return err
	}
	if tcpAddr, ok := l.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		t.mu.Lock()
		t.Port = tcpAddr.Port
		t.mu.Unlock()
	}
	t.listener = l

	targetAddr := fmt.Sprintf("%s:%d", t.CustomHost, t.CustomPort)
	go func() {
		for {
			clientConn, err := l.Accept()
			if err != nil {
				return
			}
			go t.handleCustomForward(clientConn, targetAddr)
		}
	}()

	exitIP, err := t.probeExitIP(8 * time.Second)
	if err != nil {
		_ = l.Close()
		t.listener = nil
		t.Status = "failed"
		t.Err = fmt.Sprintf("探测出口 IP 失败: %v", err)
		return err
	}

	t.ExitIP = exitIP
	t.Status = "up"
	t.Since = time.Now()
	t.Err = ""
	if t.engine != nil {
		_ = t.engine.addTunnel(t)
	}
	return nil
}

func (t *Tunnel) handleCustomForward(clientConn net.Conn, targetAddr string) {
	defer clientConn.Close()
	_ = clientConn.SetDeadline(time.Now().Add(30 * time.Second))

	// 1. 本地 SOCKS5 认证握手
	buf := make([]byte, 258)
	if _, err := io.ReadFull(clientConn, buf[:2]); err != nil || buf[0] != 0x05 {
		return
	}
	nmethods := int(buf[1])
	methods := make([]byte, nmethods)
	if _, err := io.ReadFull(clientConn, methods); err != nil {
		return
	}

	// 检查是否需要用户名密码认证
	t.mu.Lock()
	wantUser := t.Cred.User
	wantPass := t.Cred.Pass
	customProto := t.CustomProto
	customUser := t.CustomUser
	customPass := t.CustomPass
	t.mu.Unlock()

	if wantUser != "" && wantPass != "" {
		_, _ = clientConn.Write([]byte{0x05, 0x02}) // USER/PASS

		// 最大长度：1(ver) + 1(ulen) + 255(user) + 1(plen) + 255(pass) = 513 字节
		authBuf := make([]byte, 516)
		if _, err := io.ReadFull(clientConn, authBuf[:2]); err != nil || authBuf[0] != 0x01 {
			return
		}
		ulen := int(authBuf[1])
		if _, err := io.ReadFull(clientConn, authBuf[2:2+ulen]); err != nil {
			return
		}
		user := string(authBuf[2 : 2+ulen])

		plenOffset := 2 + ulen
		if _, err := io.ReadFull(clientConn, authBuf[plenOffset:plenOffset+1]); err != nil {
			return
		}
		plen := int(authBuf[plenOffset])
		passOffset := plenOffset + 1
		if _, err := io.ReadFull(clientConn, authBuf[passOffset:passOffset+plen]); err != nil {
			return
		}
		pass := string(authBuf[passOffset : passOffset+plen])

		if user != wantUser || pass != wantPass {
			_, _ = clientConn.Write([]byte{0x01, 0x01}) // 认证失败
			return
		}
		_, _ = clientConn.Write([]byte{0x01, 0x00}) // 认证成功
	} else {
		_, _ = clientConn.Write([]byte{0x05, 0x00}) // NO AUTH
	}

	// 2. 读取客户端请求
	reqBuf := make([]byte, 4)
	if _, err := io.ReadFull(clientConn, reqBuf); err != nil || reqBuf[0] != 0x05 || reqBuf[1] != 0x01 {
		return // 仅支持 CONNECT
	}

	var dstHost string
	switch reqBuf[3] {
	case 0x01: // IPv4
		ipBuf := make([]byte, 4)
		if _, err := io.ReadFull(clientConn, ipBuf); err != nil {
			return
		}
		dstHost = net.IP(ipBuf).String()
	case 0x03: // Domain
		lenBuf := make([]byte, 1)
		if _, err := io.ReadFull(clientConn, lenBuf); err != nil {
			return
		}
		dBuf := make([]byte, int(lenBuf[0]))
		if _, err := io.ReadFull(clientConn, dBuf); err != nil {
			return
		}
		dstHost = string(dBuf)
	case 0x04: // IPv6
		ipBuf := make([]byte, 16)
		if _, err := io.ReadFull(clientConn, ipBuf); err != nil {
			return
		}
		dstHost = net.IP(ipBuf).String()
	default:
		return
	}

	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(clientConn, portBuf); err != nil {
		return
	}
	dstPort := int(portBuf[0])<<8 | int(portBuf[1])
	_ = clientConn.SetDeadline(time.Time{})

	// 3. 连接远端上游代理并完成握手
	dstAddr := net.JoinHostPort(dstHost, strconv.Itoa(dstPort))
	targetConn, err := dialUpstreamProxy(targetAddr, customProto, customUser, customPass, dstAddr, 15*time.Second)
	if err != nil {
		_, _ = clientConn.Write([]byte{0x05, 0x04, 0x00, 0x01, 0, 0, 0, 0, 0, 0}) // Host unreachable
		return
	}
	defer targetConn.Close()

	// 响应客户端 CONNECT 成功
	_, _ = clientConn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})

	// 4. 双向流量转发：任一侧断开后立即关闭双端连接唤醒对端阻塞读，避免协程泄漏
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(targetConn, clientConn)
		_ = targetConn.Close()
		_ = clientConn.Close()
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, targetConn)
		_ = clientConn.Close()
		_ = targetConn.Close()
	}()
	wg.Wait()
}
