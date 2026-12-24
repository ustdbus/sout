package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// version 由构建时通过 -ldflags 注入。
var version = "v5.4.0"

var (
	cgroupV2Path    = "/sys/fs/cgroup/memory.max"
	cgroupV1Path    = "/sys/fs/cgroup/memory/memory.limit_in_bytes"
	procMeminfoPath = "/proc/meminfo"
)

// parseCgroupV2 尝试从 cgroup v2 读取内存上限 (字节)
// 忽略 "max" 或无效内容，仅在包含有效数字时返回
func parseCgroupV2(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	content := strings.TrimSpace(string(data))
	if content == "" || strings.EqualFold(content, "max") {
		return 0
	}
	val, err := strconv.ParseInt(content, 10, 64)
	if err == nil && val > 0 && val < (int64(1)<<50) {
		return val
	}
	return 0
}

// parseCgroupV1 尝试从 cgroup v1 读取 memory.limit_in_bytes (字节)
// 若无限制通常包含超大数值 (如 9223372036854771712)，仅在小于 1<<50 时认定为有效限额
func parseCgroupV1(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return 0
	}
	if uval, err := strconv.ParseUint(content, 10, 64); err == nil && uval > 0 && uval < (uint64(1)<<50) {
		return int64(uval)
	}
	return 0
}

// parseProcMeminfo 兜底读取 /proc/meminfo 中的 MemTotal (单位 kB 转换为字节数)
func parseProcMeminfo(path string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "MemTotal:") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "MemTotal:"))
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				kb, err := strconv.ParseInt(fields[0], 10, 64)
				if err == nil && kb > 0 && kb < (int64(1)<<53) {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

// detectMemoryLimitFromPaths 按优先级依次探测 cgroup v2 -> cgroup v1 -> /proc/meminfo
func detectMemoryLimitFromPaths(v2, v1, meminfo string) int64 {
	if limit := parseCgroupV2(v2); limit > 0 {
		return limit
	}
	if limit := parseCgroupV1(v1); limit > 0 {
		return limit
	}
	if limit := parseProcMeminfo(meminfo); limit > 0 {
		return limit
	}
	return 0
}

// detectMemoryLimit 探测宿主机或容器分配的真实物理/硬性内存限制 (字节)
func detectMemoryLimit() int64 {
	return detectMemoryLimitFromPaths(cgroupV2Path, cgroupV1Path, procMeminfoPath)
}

// applyLowMemoryProtectionWithStop 应用自适应低内存保护策略，提供 stopCh 便于单元测试控制生命周期
func applyLowMemoryProtectionWithStop(limitBytes int64, stopCh <-chan struct{}) (bool, int64, int, time.Duration) {
	if limitBytes <= 0 {
		return false, 0, 0, 0
	}

	var (
		memLimit     int64
		gcPercent    int
		freeInterval time.Duration
		tierName     string
	)

	if limitBytes <= 80*1024*1024 {
		// <= 80MB (典型 64MB 容器, 防 OOM 优先)
		memLimit = 45 * 1024 * 1024
		gcPercent = 80
		freeInterval = 300 * time.Second
		tierName = "<=80MB (极低内存模式, 典型 64MB 容器, 防 OOM 优先)"
	} else if limitBytes <= 160*1024*1024 {
		// <= 160MB (典型 128MB 容器, 兼顾满血吞吐与防 OOM, 留足 42MB 系统缓冲)
		memLimit = 80 * 1024 * 1024
		gcPercent = 100
		freeInterval = 120 * time.Second // 定期主动向操作系统归还空闲物理内存页，消除单向棘轮积累
		tierName = "<=160MB (标准轻量模式, 典型 128MB 容器, 满血吞吐与防 OOM)"
	} else {
		// 大于 160MB：保持 Go 默认行为，不设额外限制
		return false, 0, 0, 0
	}

	debug.SetMemoryLimit(memLimit)
	debug.SetGCPercent(gcPercent)

	if freeInterval > 0 {
		// 仅在极低内存（如 64MB）下启动后台协程，温和归还空闲物理内存
		go func() {
			ticker := time.NewTicker(freeInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					debug.FreeOSMemory()
				case <-stopCh:
					return
				}
			}
		}()
	}

	log.Printf("[内存保护] 检测到内存限制: %.2f MB (%d 字节)，已启用 %s [SetMemoryLimit=%d MB, GOGC=%d, FreeOSMemory 周期=%v]",
		float64(limitBytes)/(1024*1024), limitBytes, tierName, memLimit/(1024*1024), gcPercent, freeInterval)
	return true, memLimit, gcPercent, freeInterval
}

// parseEnvMemoryLimitMB 从环境变量 SOUT_MEM_LIMIT_MB 读取显式内存上限（单位 MB -> 字节）
func parseEnvMemoryLimitMB() int64 {
	raw := strings.TrimSpace(os.Getenv("SOUT_MEM_LIMIT_MB"))
	if raw == "" {
		return 0
	}
	mb, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || mb <= 0 || mb > (1<<30) {
		return 0
	}
	return mb * 1024 * 1024
}

// resolveLowMemoryProtection 结合 SOUT_MEM_LIMIT_MB、宿主机探测值与平台默认值，决定是否启用内存保护。
// 返回 (shouldApply, effectiveSoftLimitBytes, gcPercent, freeInterval, reason)。
func resolveLowMemoryProtection(goos string, envBytes, detectedBytes int64) (bool, int64, int, time.Duration, string) {
	if envBytes > 0 {
		if envBytes <= 80*1024*1024 {
			return true, 45 * 1024 * 1024, 80, 300 * time.Second, "SOUT_MEM_LIMIT_MB (<=80MB 极低内存模式)"
		}
		if envBytes <= 160*1024*1024 {
			return true, 80 * 1024 * 1024, 100, 120 * time.Second, "SOUT_MEM_LIMIT_MB (<=160MB 标准轻量模式)"
		}
		// 显式指定大于 160MB 的内存软上限（例如 256/320）：按用户指定值应用软限制
		return true, envBytes, 100, 180 * time.Second, "SOUT_MEM_LIMIT_MB (自定义软上限)"
	}

	if detectedBytes > 0 {
		return false, 0, 0, 0, ""
	}

	// FreeBSD 无 /proc/meminfo 与 cgroup：在未显式指定 SOUT_MEM_LIMIT_MB 时启用安全默认软上限（256MB）
	if goos == "freebsd" {
		return true, 256 * 1024 * 1024, 100, 180 * time.Second, "FreeBSD 默认低内存保护 (256MB 软上限)"
	}
	return false, 0, 0, 0, ""
}

// initLowMemoryProtection 初始化自适应极低内存保护与物理内存快速返还机制
func initLowMemoryProtection() {
	envBytes := parseEnvMemoryLimitMB()
	limit := detectMemoryLimit()
	if applied, softLimit, gcPct, interval, reason := resolveLowMemoryProtection(currentGOOS(), envBytes, limit); applied {
		debug.SetMemoryLimit(softLimit)
		debug.SetGCPercent(gcPct)
		if interval > 0 {
			go func() {
				ticker := time.NewTicker(interval)
				defer ticker.Stop()
				for range ticker.C {
					debug.FreeOSMemory()
				}
			}()
		}
		log.Printf("[内存保护] 已启用 %s [SetMemoryLimit=%d MB, GOGC=%d, FreeOSMemory 周期=%v]",
			reason, softLimit/(1024*1024), gcPct, interval)
		return
	}
	applyLowMemoryProtectionWithStop(limit, nil)
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "tool" {
		runTool(os.Args[2:])
		return
	}

	defaultNonRoot := currentGOOS() == "freebsd" || isTruthyEnv("SOUT_NON_ROOT")
	defaultDir := defaultWorkDir()
	defaultWebPort := 43322
	if envWeb := strings.TrimSpace(os.Getenv("SOUT_WEB_PORT")); envWeb != "" {
		if p, err := strconv.Atoi(envWeb); err == nil && p >= 0 && p <= 65535 {
			defaultWebPort = p
		}
	} else if defaultNonRoot {
		defaultWebPort = 0
	}

	var (
		webPort      = flag.Int("web", defaultWebPort, "Web 管理端口（0 表示自动绑定 127.0.0.1:0 并将端口写入 web.port）")
		webListen    = flag.String("web-listen", "", "Web 面板监听地址（如 127.0.0.1 或 0.0.0.0；留空沿用配置）")
		maxSlots     = flag.Int("max", 20, "最多同时运行的隧道数")
		workDir      = flag.String("dir", defaultDir, "工作目录（支持环境变量 SOUT_DIR；FreeBSD 非 root 默认 $HOME/sout）")
		nonRootFlag  = flag.Bool("non-root", defaultNonRoot, "非 root 模式（跳过 root 检查并将全部数据落到 workDir；FreeBSD 默认启用）")
		quickTunnel  = flag.Bool("quick-tunnel", isTruthyEnv("SOUT_QUICK_TUNNEL"), "启用内嵌 Cloudflare 快速临时隧道（免域名/免公网端口）")
		tunnelToken  = flag.String("tunnel-token", "", "Cloudflare 固定隧道 Token（支持环境变量 SOUT_TUNNEL_TOKEN）")
		tunnelDomain = flag.String("tunnel-domain", "", "Cloudflare 固定隧道域名（支持环境变量 SOUT_TUNNEL_DOMAIN）")
	)
	publicIP := flag.String("ip", "", "母机公网 IPv4，用于分享链接/SOCKS5 地址；留空则自动探测")
	showVersion := flag.Bool("version", false, "显示版本后退出")
	flag.Parse()

	if *showVersion {
		fmt.Println("sout", version)
		return
	}

	initLowMemoryProtection()
	initLogCapture()

	dirExplicit := false
	portExplicit := false
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "dir":
			dirExplicit = true
		case "web":
			portExplicit = true
		}
	})

	nonRoot := *nonRootFlag || currentGOOS() == "freebsd" || isTruthyEnv("SOUT_NON_ROOT")
	if !dirExplicit && nonRoot && *workDir == linuxDefaultWorkDir {
		homeDir, _ := os.UserHomeDir()
		*workDir = defaultWorkDirFor(currentGOOS(), true, os.Getenv("SOUT_DIR"), homeDir)
	}
	if !portExplicit && nonRoot && os.Getenv("SOUT_WEB_PORT") == "" && *webPort == 43322 {
		*webPort = 0
	}

	setRuntimeOptions(*workDir, nonRoot)

	if *publicIP == "" {
		*publicIP = os.Getenv("SOUT_PUBLIC_IP")
		if *publicIP == "" {
			*publicIP = os.Getenv("FANOUT_PUBLIC_IP")
		}
	}

	if !isNonRootMode() && os.Geteuid() != 0 {
		log.Fatal("需要 root 权限（服务监听与状态管理）；如需在非 root 环境运行，请传 -non-root 或设置 SOUT_NON_ROOT=1")
	}

	// 自动平滑迁移历史工作目录（仅限 Linux root 默认路径）
	if !isNonRootMode() && *workDir == linuxDefaultWorkDir {
		if _, err := os.Stat("/var/lib/fanout"); err == nil {
			if _, err2 := os.Stat(linuxDefaultWorkDir); os.IsNotExist(err2) {
				_ = os.Rename("/var/lib/fanout", linuxDefaultWorkDir)
			}
		}
	}

	if err := os.MkdirAll(*workDir, 0700); err != nil {
		log.Fatalf("创建工作目录失败: %v", err)
	}
	if usesWorkDirSubpaths(*workDir) {
		_ = os.MkdirAll(logRootDir(*workDir), 0700)
	}
	setPublicIPOverride(*publicIP)
	go hostPublicIP() // 预热探测，别让首个请求阻塞

	auth, created, err := NewAuth(*workDir)
	if err != nil {
		log.Fatalf("初始化访问口令失败: %v", err)
	}
	if created {
		log.Printf("已生成访问口令，见 %s", filepath.Join(*workDir, "password"))
	}

	bpCreated, err := initBasePath(*workDir)
	if err != nil {
		log.Fatalf("初始化访问路径失败: %v", err)
	}
	if bpCreated {
		log.Printf("已生成访问路径，见 %s", filepath.Join(*workDir, "basepath"))
	}

	if os.Getenv("SOUT_WEB_PORT") != "" {
		portExplicit = true
	}
	webCfg, err := loadWebSettings(*workDir, *webPort, portExplicit)
	if err != nil {
		log.Fatalf("加载 Web 设置失败: %v", err)
	}
	listenOverride := strings.TrimSpace(*webListen)
	if listenOverride == "" {
		listenOverride = strings.TrimSpace(os.Getenv("SOUT_WEB_LISTEN"))
	}
	if listenOverride == "" {
		listenOverride = strings.TrimSpace(os.Getenv("SOUT_LISTEN_ADDR"))
	}
	if listenOverride != "" {
		if norm, nerr := normalizeListenAddr(listenOverride); nerr == nil && norm != webCfg.ListenAddr {
			webCfg.ListenAddr = norm
			webSettingsMu.Lock()
			webSettingsCur = webCfg
			webSettingsMu.Unlock()
			_ = saveWebSettings()
		}
	}

	// 若通过命令行或环境变量启用了快速临时隧道/固定隧道，自动初始化 gateway_meta.json
	tok := strings.TrimSpace(*tunnelToken)
	if tok == "" {
		tok = strings.TrimSpace(os.Getenv("SOUT_TUNNEL_TOKEN"))
	}
	dom := strings.TrimSpace(*tunnelDomain)
	if dom == "" {
		dom = strings.TrimSpace(os.Getenv("SOUT_TUNNEL_DOMAIN"))
	}
	if *quickTunnel || tok != "" {
		bootstrapGatewayConfig(*workDir, *quickTunnel, tok, dom)
	}

	// 立即拉起内置反代网关，接管隧道回源端口
	InitGateway(*workDir)
	InitCredentials(*workDir)

	configurePanel(*workDir)
	if p, err := openPanel(); err != nil {
		log.Printf("节点链接后端暂不可用（可在 Web 界面查看原因）: %v", err)
	} else {
		log.Printf("节点链接后端: %s", p.Describe())
	}

	initCustomStore(*workDir)
	initBranchToggle(*workDir)
	mgr := NewManager(*maxSlots, *workDir)

	go func() {
		_, cachedFetched := mgr.Nodes()
		hasCache := !cachedFetched.IsZero()
		if hasCache {
			if n, err := mgr.restoreState(); err != nil {
				log.Printf("恢复上次状态失败: %v", err)
			} else if n > 0 {
				log.Printf("正在恢复上次的 %d 条隧道", n)
			}
		}
		log.Printf("正在拉取节点列表...")
		if n, err := mgr.RefreshNodes(); err != nil {
			log.Printf("拉取失败（可在 Web 界面重试）: %v", err)
		} else {
			log.Printf("已获取 %d 个节点", n)
		}
		if !hasCache {
			if n, err := mgr.restoreState(); err != nil {
				log.Printf("恢复上次状态失败: %v", err)
			} else if n > 0 {
				log.Printf("正在恢复上次的 %d 条隧道", n)
			}
		}
		go mgr.WatchHealth()
		go mgr.WatchExitReady()
	}()
	go startCertRenewalDaemon(*workDir)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		log.Println("收到退出信号，正在快速清理服务...")
		go func() {
			time.Sleep(2 * time.Second)
			log.Println("清理超时，强制退出")
			os.Exit(0)
		}()
		ShutdownGateway()
		removePortFile(*workDir, "web.port")
		mgr.Shutdown()
		closePanel()
		os.Exit(0)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/api/nodes", apiNodes(mgr))
	mux.HandleFunc("/api/tunnels", apiTunnels(mgr))
	mux.HandleFunc("/api/start", apiStart(mgr))
	mux.HandleFunc("/api/stop", apiStop(mgr))
	mux.HandleFunc("/api/swap", apiSwap(mgr))
	mux.HandleFunc("/api/cred", apiCred(mgr))
	mux.HandleFunc("/api/refresh", apiRefresh(mgr))
	mux.HandleFunc("/api/regions", apiRegions(mgr))
	mux.HandleFunc("/api/provision", apiProvision(mgr))
	mux.HandleFunc("/api/node/add_branch", apiAddNodeBranch(mgr))
	mux.HandleFunc("/api/node/detail", apiNodeDetail)
	mux.HandleFunc("/api/node/update", apiNodeUpdate(mgr))
	mux.HandleFunc("/api/node/delete", apiNodeDeleteHandler(mgr))
	mux.HandleFunc("/api/jobs", apiJobs(mgr))
	mux.HandleFunc("/api/jobs/dismiss", apiJobDismiss(mgr))
	mux.HandleFunc("/api/exits", apiExits(mgr))
	mux.HandleFunc("/api/exit/chain_toggle", apiExitChainToggle(mgr))
	mux.HandleFunc("/api/xui", apiXUIStatus)
	mux.HandleFunc("/api/xui/inbounds", apiXUIInbounds(mgr))
	mux.HandleFunc("/api/xui/bind", apiXUIBind(mgr))
	mux.HandleFunc("/api/xui/clone", apiXUIClone(mgr))
	mux.HandleFunc("/api/xui/detail", apiXUIDetail)
	mux.HandleFunc("/api/xui/links", apiXUILinks)
	mux.HandleFunc("/api/xui/delete", apiXUIDelete(mgr))
	mux.HandleFunc("/api/panel/inbound/new", apiInboundCreate(mgr))
	mux.HandleFunc("/api/panel/inbound/update", apiInboundUpdate(mgr))
	mux.HandleFunc("/api/panel/client/add", apiClientAdd(mgr))
	mux.HandleFunc("/api/panel/client/del", apiClientDelete(mgr))
	mux.HandleFunc("/api/panel/client/reset", apiClientReset(mgr))
	StartAutoUpdateWorker(mgr)

	mux.HandleFunc("/api/branch/toggle", apiBranchToggle(mgr))
	mux.HandleFunc("/api/custom/socks/add", apiCustomSocksAdd(mgr))
	mux.HandleFunc("/api/custom/socks/batch-add", apiCustomSocksBatchAdd(mgr))
	mux.HandleFunc("/api/custom/socks/test", apiCustomSocksTest)
	mux.HandleFunc("/api/custom/source/add", apiCustomSourceAdd)
	mux.HandleFunc("/api/custom/source/list", apiCustomSourceList(mgr))
	mux.HandleFunc("/api/custom/source/delete", apiCustomSourceDelete)
	mux.HandleFunc("/api/custom/source/toggle", apiCustomSourceToggle)
	mux.HandleFunc("/api/custom/source/settings", apiCustomSourceUpdateSettings)
	mux.HandleFunc("/api/custom/source/refresh", apiCustomSourceRefresh(mgr))
	mux.HandleFunc("/api/custom/source/import", apiCustomSourceImport(mgr))
	mux.HandleFunc("/api/custom/warp/generate", apiCustomWARPGenerate(mgr))
	mux.HandleFunc("/api/logs", apiLogsHandler)
	mux.HandleFunc("/api/tunnel", apiTunnelHandler)
	mux.HandleFunc("/api/node/preset_info", apiNodePresetInfoHandler)
	mux.HandleFunc("/api/node/create_preset", apiNodeCreatePresetHandler(mgr))
	mux.HandleFunc("/api/certs", apiCertsHandler)
	mux.HandleFunc("/api/cert/apply", apiCertApplyHandler)
	mux.HandleFunc("/api/cert/delete", apiCertDeleteHandler)

	mux.HandleFunc("/sub", handleSub(mgr))
	mux.HandleFunc("/sub/", handleSub(mgr))

	srv := newWebServer(StripBasePath(auth.Wrap(mux)))
	mux.HandleFunc("/api/settings", apiSettings(auth, srv))
	mux.HandleFunc("/api/update/check", apiUpdateCheck)
	mux.HandleFunc("/api/update/status", apiUpdateStatus)
	mux.HandleFunc("/api/update/apply", apiUpdateApply)

	log.Printf("管理界面: %s://<本机IP>%s%s/ (os=%s, non_root=%v, dir=%s)", webCfg.schemeString(), webCfg.effectiveListenAddr(), currentBasePath(), runtime.GOOS, isNonRootMode(), *workDir)
	if isRestrictedPortEnv() {
		log.Printf("动态端口模式已启用：本地监听支持 127.0.0.1:0 自动分配及权限拒绝自动回退")
	} else {
		log.Printf("SOCKS5 端口在 %d-%d 之间随机分配", randPortMin, randPortMax)
	}
	if err := srv.serve(); err != nil {
		log.Fatal(err)
	}
}

func bootstrapGatewayConfig(workDir string, quickTunnel bool, token, domain string) {
	metaPath := filepath.Join(workDir, "gateway_meta.json")
	var meta GatewayMeta
	if data, err := os.ReadFile(metaPath); err == nil {
		_ = json.Unmarshal(data, &meta)
	}
	bp := strings.Trim(currentBasePath(), "/")
	if bp == "" {
		bp = "sout"
	}
	meta.Enabled = true
	meta.TunnelEngine = "sing-box"
	if meta.SoutPath == "" {
		meta.SoutPath = bp
	}
	if meta.SubPath == "" {
		meta.SubPath = "sub-" + genRandHex(4)
	}
	if meta.WsPath == "" {
		meta.WsPath = "wsargo"
	}
	if meta.Protocol == "" {
		meta.Protocol = "quic"
	}
	if isRestrictedPortEnv() && meta.TunnelPort == 0 {
		meta.TunnelPort = 0
	} else if !isRestrictedPortEnv() && meta.TunnelPort <= 0 {
		meta.TunnelPort = 8081
	}

	if token != "" {
		meta.Mode = "named_tunnel"
		meta.TunnelToken = token
		if domain != "" {
			meta.Domain = domain
		}
	} else if quickTunnel {
		meta.Mode = "quick_tunnel"
		meta.TunnelToken = ""
	}
	if out, err := json.MarshalIndent(meta, "", "  "); err == nil {
		_ = atomicWriteFile(metaPath, out, 0600)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func apiNodes(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodes, fetched := m.Nodes()
		if len(nodes) > 200 {
			nodes = nodes[:200]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"nodes":   nodes,
			"fetched": fetched,
		})
	}
}

func apiTunnels(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, m.Tunnels())
	}
}

func apiStart(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.URL.Query().Get("host")
		if host == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 host 参数"})
			return
		}
		nodes, _ := m.Nodes()
		for _, n := range nodes {
			if n.HostName == host {
				t, err := m.Start(n)
				if err != nil {
					writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, http.StatusOK, t)
				return
			}
		}
		if globalCustomStore != nil {
			globalCustomStore.mu.RLock()
			for _, cn := range globalCustomStore.Nodes {
				if cn.HostName == host || cn.ID == host || cn.Host == host {
					ipType := "datacenter"
					if cn.IPType != "" {
						ipType = cn.IPType
					}
					if ipType != "datacenter" {
						ipType = "datacenter"
					}

					cCode := cn.CountryCode
					if cCode == "" {
						cCode = "CUSTOM"
					}
					cName := cn.Country
					if cName == "" {
						cName = "自定义节点"
					}
					node := Node{
						HostName:    cn.HostName,
						IP:          cn.Host,
						Country:     cName,
						CountryCode: cCode,
						Ping:        cn.Ping,
						SpeedMbps:   cn.SpeedMbps,
						IPType:      ipType,
						ISP:         cn.ISP,
						Kind:        "custom",
						Port:        cn.Port,
						User:        cn.User,
						Pass:        cn.Pass,
						Protocol:    cn.Protocol,
						Remark:      cn.Remark,
						SourceID:    cn.SourceID,
						Config:      cn.Config,
					}
					globalCustomStore.mu.RUnlock()
					t, err := m.Start(node)
					if err != nil {
						writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
						return
					}
					writeJSON(w, http.StatusOK, t)
					return
				}
			}
			globalCustomStore.mu.RUnlock()
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "节点不存在，可能列表已过期"})
	}
}

func apiStop(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slot, err := strconv.Atoi(r.URL.Query().Get("slot"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 参数无效"})
			return
		}
		if err := m.Stop(slot); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "已停止"})
	}
}

func apiRefresh(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n, err := m.RefreshNodes()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		m.ReviveFailedTunnels()
		writeJSON(w, http.StatusOK, map[string]int{"count": n})
	}
}

func apiSwap(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slot, err := strconv.Atoi(r.URL.Query().Get("slot"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 参数无效"})
			return
		}
		if err := m.Swap(slot); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "正在换节点"})
	}
}

func apiRegions(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		poolType := r.URL.Query().Get("type")
		writeJSON(w, http.StatusOK, m.Regions(poolType))
	}
}

func apiCred(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var slot int
		var user, pass string
		var port int

		if r.Method == http.MethodPost {
			var body struct {
				Slot int    `json:"slot"`
				User string `json:"user"`
				Pass string `json:"pass"`
				Port int    `json:"port"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				_ = r.ParseForm()
				slot, _ = strconv.Atoi(r.FormValue("slot"))
				user = r.FormValue("user")
				pass = r.FormValue("pass")
				port, _ = strconv.Atoi(r.FormValue("port"))
			} else {
				slot = body.Slot
				user = body.User
				pass = body.Pass
				port = body.Port
			}
		} else {
			q := r.URL.Query()
			var err error
			slot, err = strconv.Atoi(q.Get("slot"))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 参数无效"})
				return
			}
			user = q.Get("user")
			pass = q.Get("pass")
			port, _ = strconv.Atoi(q.Get("port"))
		}

		if slot <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 参数无效"})
			return
		}

		cred, finalPort, err := m.UpdateTunnelConfig(slot, SocksCred{
			User: strings.TrimSpace(user),
			Pass: strings.TrimSpace(pass),
		}, port)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   "已保存",
			"user": cred.User,
			"pass": cred.Pass,
			"port": finalPort,
		})
	}
}

func apiSettings(auth *Auth, srv *webServer) http.HandlerFunc {
	type settingsReq struct {
		Password        *string `json:"password"`
		BasePath        *string `json:"base_path"`
		Port            *int    `json:"port"`
		ListenAddr      *string `json:"listen_addr"`
		PanelURL        *string `json:"panel_url"`
		SSLEnabled      *bool   `json:"ssl_enabled"`
		SSLDomain       *string `json:"ssl_domain"`
		SSLCert         *string `json:"ssl_cert"`
		SSLKey          *string `json:"ssl_key"`
		DynamicLoopback *bool   `json:"dynamic_loopback"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		workDir := resolveWorkDir(currentBasePathDir())
		if r.Method == http.MethodPost {
			var in settingsReq
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
				return
			}
			if in.Password != nil && *in.Password != "" {
				if err := auth.SetPassword(*in.Password); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
			}
			if in.BasePath != nil {
				oldBP := strings.Trim(currentBasePath(), "/")
				newBP, err := setBasePath(*in.BasePath)
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
				cleanNewBP := strings.Trim(newBP, "/")
				if cleanNewBP != "" {
					syncGatewayBasePath(workDir, oldBP, cleanNewBP)
				}
			}
			if in.PanelURL != nil {
				u := strings.TrimSpace(*in.PanelURL)
				u = strings.TrimRight(u, "/")
				next := getWebSettings()
				next.PanelURL = u
				webSettingsMu.Lock()
				webSettingsCur = next
				webSettingsMu.Unlock()
				_ = saveWebSettings()
			}

			gwEnabled := false
			if gwSt := GetGatewayStatus(workDir); gwSt != nil {
				if en, ok := gwSt["enabled"].(bool); ok && en {
					gwEnabled = true
				}
			}

			dynToggled := false
			if in.DynamicLoopback != nil {
				desired := *in.DynamicLoopback
				if desired && getActivePanelMode(workDir) == "s-ui" {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "动态回环端口配置仅适用于内嵌 sing-box 模式"})
					return
				}
				if err := setDynamicLoopbackFlag(workDir, desired); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存动态回环配置失败: " + err.Error()})
					return
				}
				dynToggled = true
				if desired && gwEnabled {
					zero := 0
					loopback := "127.0.0.1"
					in.Port = &zero
					in.ListenAddr = &loopback
				} else if !desired {
					curCfg := getWebSettings()
					if (in.Port == nil || *in.Port <= 0) && curCfg.Port <= 0 {
						defP := 43322
						in.Port = &defP
					}
				}
			}

			if in.Port != nil || in.ListenAddr != nil || in.SSLEnabled != nil || in.SSLDomain != nil || in.SSLCert != nil || in.SSLKey != nil {
				next := getWebSettings()
				if in.Port != nil {
					next.Port = *in.Port
				}
				if in.ListenAddr != nil {
					next.ListenAddr = *in.ListenAddr
				}
				if in.SSLEnabled != nil {
					next.SSLEnabled = *in.SSLEnabled
				}
				if in.SSLDomain != nil {
					next.SSLDomain = strings.TrimSpace(*in.SSLDomain)
				}
				if in.SSLCert != nil {
					next.SSLCert = strings.TrimSpace(*in.SSLCert)
				}
				if in.SSLKey != nil {
					next.SSLKey = strings.TrimSpace(*in.SSLKey)
				}
				if err := srv.applyWebSettings(next); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
			}

			if dynToggled {
				if err := applyGlobalDynamicLoopback(workDir, *in.DynamicLoopback, getWebSettings().Port); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "同步动态回环配置失败: " + err.Error()})
					return
				}
				invalidateInbounds()
			}
		}

		cfg := getWebSettings()
		listen := cfg.ListenAddr
		if listen == "" {
			listen = "0.0.0.0"
		}
		gwStatus := GetGatewayStatus(workDir)
		gwEnabled := false
		if gwStatus != nil {
			if en, ok := gwStatus["enabled"].(bool); ok && en {
				gwEnabled = true
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"base_path":        currentBasePath(),
			"port":             cfg.Port,
			"actual_port":      srv.getActualPort(),
			"listen_addr":      listen,
			"panel_url":        cfg.PanelURL,
			"ssl_enabled":      cfg.SSLEnabled,
			"ssl_domain":       cfg.SSLDomain,
			"ssl_cert":         cfg.SSLCert,
			"ssl_key":          cfg.SSLKey,
			"scheme":           cfg.schemeString(),
			"has_password":     true,
			"sub_token":        auth.subToken(),
			"version":          version,
			"panel_mode":       getActivePanelMode(workDir),
			"dynamic_loopback": isRestrictedPortEnv(),
			"gateway_enabled":  gwEnabled,
			"tunnel":           gwStatus,
		})
	}
}

// applyGlobalDynamicLoopback 在「系统设置」中切换动态回环端口时，统一同步内嵌 sing-box 的 vless-argo 入站与 gateway_meta.json
func applyGlobalDynamicLoopback(workDir string, enabled bool, webPort int) error {
	workDir = resolveWorkDir(workDir)
	var syncedNodePort = -1

	if getActivePanelMode(workDir) != "s-ui" {
		if sb, err := DetectSingBox(workDir); err == nil {
			sb.mu.Lock()
			cfg, loadErr := sb.loadConfig()
			if loadErr == nil {
				inbounds, _ := cfg["inbounds"].([]any)
				usedPorts := make(map[int]bool)
				for _, raw := range inbounds {
					if m, ok := raw.(map[string]any); ok {
						if p := int(getFloat(m["listen_port"])); p > 0 {
							usedPorts[p] = true
						}
					}
				}
				cfgChanged := false
				for _, raw := range inbounds {
					m, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					tag, _ := m["tag"].(string)
					typ, _ := m["type"].(string)
					tagLower := strings.ToLower(tag)
					typLower := strings.ToLower(typ)
					isWS := false
					if tr, ok := m["transport"].(map[string]any); ok && tr != nil {
						if tt, _ := tr["type"].(string); strings.ToLower(tt) == "ws" {
							isWS = true
						}
					}
					isCdnTLS := isSingBoxCdnTLSInboundMap(m)
					isArgo := !isCdnTLS && (strings.Contains(tagLower, "argo") || (typLower == "vless" && isWS && m["tls"] == nil))
					if !isArgo {
						continue
					}

					curListen, _ := m["listen"].(string)
					curPort := int(getFloat(m["listen_port"]))
					if enabled {
						if curListen != "127.0.0.1" || curPort != 0 {
							m["listen"] = "127.0.0.1"
							m["listen_port"] = float64(0)
							cfgChanged = true
						}
						syncedNodePort = 0
					} else {
						targetPort := curPort
						if targetPort <= 0 {
							targetPort = 2082
							if usedPorts[targetPort] || !portAvailable(targetPort) {
								targetPort = findFreePortExcluding(0, usedPorts)
							}
							m["listen"] = "127.0.0.1"
							m["listen_port"] = float64(targetPort)
							cfgChanged = true
						}
						syncedNodePort = targetPort
					}
					break
				}
				if cfgChanged {
					if saveErr := sb.saveConfig(cfg); saveErr != nil {
						sb.mu.Unlock()
						return saveErr
					}
				}
			}
			sb.mu.Unlock()
		}
	}

	// 同步 gateway_meta.json 中的 sout_port 与 node_port 并热重载反代网关
	metaPath := filepath.Join(workDir, "gateway_meta.json")
	if data, err := os.ReadFile(metaPath); err == nil {
		var meta map[string]any
		if json.Unmarshal(data, &meta) == nil {
			metaChanged := false
			if enabled {
				if int(getFloat(meta["sout_port"])) != 0 && webPort == 0 {
					meta["sout_port"] = 0
					metaChanged = true
				}
				if syncedNodePort == 0 && int(getFloat(meta["node_port"])) != 0 {
					meta["node_port"] = 0
					metaChanged = true
				}
			} else {
				if webPort > 0 && int(getFloat(meta["sout_port"])) != webPort {
					meta["sout_port"] = webPort
					metaChanged = true
				}
				if syncedNodePort > 0 && int(getFloat(meta["node_port"])) != syncedNodePort {
					meta["node_port"] = syncedNodePort
					metaChanged = true
				}
			}
			if metaChanged {
				if out, err := json.MarshalIndent(meta, "", "  "); err == nil {
					_ = atomicWriteFile(metaPath, out, 0600)
				}
			}
			ReloadGateway(workDir)
		}
	}
	return nil
}

func syncGatewayBasePath(dir, oldBP, newBP string) {
	if newBP == "" {
		return
	}
	dir = resolveWorkDir(dir)
	cleanNew := strings.Trim(newBP, "/")
	cleanOld := strings.Trim(oldBP, "/")

	// 1. 同步更新 gateway_meta.json
	metaPath := filepath.Join(dir, "gateway_meta.json")
	if data, err := os.ReadFile(metaPath); err == nil {
		var meta map[string]any
		if err := json.Unmarshal(data, &meta); err == nil {
			cur, _ := meta["sout_path"].(string)
			curClean := strings.Trim(cur, "/")
			if cleanOld == "" || curClean == cleanOld || curClean == "" || curClean != cleanNew {
				meta["sout_path"] = cleanNew
				if out, err := json.MarshalIndent(meta, "", "  "); err == nil {
					_ = atomicWriteFile(metaPath, out, 0600)
				}
			}
		}
	}
	// 清理已废弃的旧版本 caddy_meta.json 遗留文件
	_ = os.Remove(filepath.Join(dir, "caddy_meta.json"))

	// 2. 动态热重载 sout-server 内置轻量反代网关
	ReloadGateway(dir)
}

func findSoutScript() string {
	var candidates []string
	if envScript := strings.TrimSpace(os.Getenv("SOUT_SCRIPT_PATH")); envScript != "" {
		candidates = append(candidates, envScript)
	}
	wd := getWorkDir()
	if wd != "" {
		candidates = append(candidates,
			filepath.Join(wd, "sout.sh"),
			filepath.Join(wd, "s.sh"),
			filepath.Join(wd, "bin", "sout"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "sout.sh"),
			filepath.Join(exeDir, "s.sh"),
			filepath.Join(exeDir, "sout"),
		)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "sout"),
			filepath.Join(home, "bin", "sout"),
		)
	}
	if !isNonRootMode() {
		candidates = append(candidates,
			"/usr/local/bin/sout",
			"/usr/local/bin/s",
			"/etc/sout/s.sh",
			"/usr/local/bin/f",
			"/etc/sout/f.sh",
		)
	}
	candidates = append(candidates,
		"./sout.sh",
		"./s.sh",
		"s.sh",
		"./f.sh",
		"f.sh",
	)
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

func apiTunnelHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, GetGatewayStatus(currentBasePathDir()))
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请使用 GET 或 POST"})
		return
	}

	var req struct {
		Action     string `json:"action"` // "save", "restart", "delete", "update_slot", "update_sui_tunnel"
		Domain     string `json:"domain"`
		Token      string `json:"token"`
		Port       int    `json:"port"`
		Protocol   string `json:"protocol"` // "quic" 或 "http2"
		SlotIndex  int    `json:"slot_index"`
		IPVersion  int    `json:"ip_version"` // 0(自动), 4(IPv4), 6(IPv6)
		SetPrimary bool   `json:"set_primary"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数解析错误: " + err.Error()})
		return
	}

	if req.Action == "update_sui_tunnel" {
		proto := strings.ToLower(strings.TrimSpace(req.Protocol))
		if proto != "quic" && proto != "http2" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "协议仅支持 quic 或 http2"})
			return
		}
		if req.IPVersion != 0 && req.IPVersion != 4 && req.IPVersion != 6 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "IP 版本仅支持 0(自动)、4 或 6"})
			return
		}

		workDir := currentBasePathDir()
		sClient, err := NewLightSUI(workDir)
		if err != nil {
			sClient, err = DetectSUI(workDir)
		}
		if err != nil || sClient == nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("连接 s-ui API 失败: %v", err)})
			return
		}
		if err := sClient.UpdateCloudflaredInbound(proto, req.IPVersion); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		metaPath := filepath.Join(workDir, "gateway_meta.json")
		if data, rerr := os.ReadFile(metaPath); rerr == nil {
			var meta GatewayMeta
			if json.Unmarshal(data, &meta) == nil {
				meta.Protocol = proto
				if blob, merr := json.MarshalIndent(meta, "", "  "); merr == nil {
					_ = atomicWriteFile(metaPath, blob, 0600)
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已通过 s-ui API 更新隧道全局配置并触发重载",
			"status":  GetGatewayStatus(workDir),
		})
		return
	}

	if req.Action == "update_slot" {
		if req.SlotIndex < 0 || req.SlotIndex >= 4 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "隧道槽位索引必须在 0-3 之间"})
			return
		}
		if req.IPVersion != 0 && req.IPVersion != 4 && req.IPVersion != 6 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "IP 版本仅支持 0(自动)、4 或 6"})
			return
		}

		workDir := currentBasePathDir()
		metaPath := filepath.Join(workDir, "gateway_meta.json")
		var meta GatewayMeta
		data, err := os.ReadFile(metaPath)
		if err != nil || json.Unmarshal(data, &meta) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未检测到已配置的隧道元数据"})
			return
		}

		meta.TunnelSlots = ensureDefaultTunnelSlotsForDir(workDir, meta.TunnelSlots, meta.Protocol)
		proto := strings.ToLower(strings.TrimSpace(req.Protocol))
		if proto != "" && proto != "quic" && proto != "http2" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "协议仅支持 quic 或 http2"})
			return
		}
		if proto != "" {
			meta.TunnelSlots[req.SlotIndex].Protocol = proto
		} else {
			proto = meta.TunnelSlots[req.SlotIndex].Protocol
		}
		meta.TunnelSlots[req.SlotIndex].IPVersion = req.IPVersion
		if req.SetPrimary {
			meta.PrimarySlot = req.SlotIndex
		}

		blob, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "序列化配置失败: " + err.Error()})
			return
		}
		tmp := metaPath + ".tmp"
		if err := os.WriteFile(tmp, blob, 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存配置失败: " + err.Error()})
			return
		}
		if err := os.Rename(tmp, metaPath); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "提交配置失败: " + err.Error()})
			return
		}

		updateCloudflaredSlotConfig(req.SlotIndex, proto, req.IPVersion, req.SetPrimary)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("已更新隧道 #%d 配置", req.SlotIndex+1),
			"status":  GetGatewayStatus(workDir),
		})
		return
	}

	// 在非 root / FreeBSD 模式下直接走纯 Go 内嵌网关与 sing-cloudflared 编排，不依赖 root 权限的 s.sh
	if isNonRootMode() || currentGOOS() == "freebsd" {
		handleEmbeddedTunnelAction(w, req.Action, req.Domain, req.Token, req.Port, req.Protocol)
		return
	}

	scriptPath := findSoutScript()
	if scriptPath == "" {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "未找到 sout 管理脚本 (/usr/local/bin/sout 或 s.sh)"})
		return
	}

	switch req.Action {
	case "restart":
		var cmd *exec.Cmd
		if hasCmd("bash") {
			cmd = exec.Command("bash", scriptPath, "restart_tunnel")
		} else {
			cmd = exec.Command("sh", scriptPath, "restart_tunnel")
		}
		cmd.Env = append(os.Environ(), "SOUT_CALLED_FROM_WEB=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": fmt.Sprintf("重启隧道失败: %v, 输出: %s", err, string(out)),
			})
			return
		}
		ReloadGateway(currentBasePathDir())
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "隧道已成功重启",
			"status":  GetGatewayStatus(currentBasePathDir()),
		})

	case "delete":
		var cmd *exec.Cmd
		if hasCmd("bash") {
			cmd = exec.Command("bash", scriptPath, "disable_tunnel", "force")
		} else {
			cmd = exec.Command("sh", scriptPath, "disable_tunnel", "force")
		}
		cmd.Env = append(os.Environ(), "SOUT_CALLED_FROM_WEB=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": fmt.Sprintf("关闭隧道失败: %v, 输出: %s", err, string(out)),
			})
			return
		}
		ShutdownGateway()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"restarting": true,
			"message":    "隧道已关闭，正在恢复直连模式...",
		})
		go func() {
			time.Sleep(500 * time.Millisecond)
			restartSelf()
		}()

	case "save":
		port := req.Port
		if port <= 0 || port > 65535 {
			port = 8081
		}
		domain := strings.TrimSpace(req.Domain)
		token := strings.TrimSpace(req.Token)
		protocol := strings.ToLower(strings.TrimSpace(req.Protocol))
		if protocol != "http2" {
			protocol = "quic"
		}

		// 读取当前保存的网关元数据，以便在仅修改端口或协议时沿用已有配置
		var oldMeta GatewayMeta
		metaPath := filepath.Join(currentBasePathDir(), "gateway_meta.json")
		if data, err := os.ReadFile(metaPath); err == nil {
			_ = json.Unmarshal(data, &oldMeta)
		}

		// 若原本已有隧道，且用户提交的 token 为空、或保持为掩码(包含...或***)、或与原 token 一致，则沿用原有的真实完整 Token
		if oldMeta.Enabled && oldMeta.TunnelToken != "" {
			if token == "" || strings.Contains(token, "...") || strings.Contains(token, "***") || token == oldMeta.TunnelToken {
				token = oldMeta.TunnelToken
				if domain == "" {
					domain = oldMeta.Domain
				}
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		var cmd *exec.Cmd
		if hasCmd("bash") {
			cmd = exec.CommandContext(ctx, "bash", scriptPath, "setup_tunnel", domain, token, strconv.Itoa(port))
		} else {
			cmd = exec.CommandContext(ctx, "sh", scriptPath, "setup_tunnel", domain, token, strconv.Itoa(port))
		}
		cmd.Env = append(os.Environ(), "SOUT_CALLED_FROM_WEB=1", "TUNNEL_PROTOCOL="+protocol)
		out, err := cmd.CombinedOutput()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"error": fmt.Sprintf("配置隧道失败: %v, 输出: %s", err, string(out)),
			})
			return
		}

		ReloadGateway(currentBasePathDir())
		latestStatus := GetGatewayStatus(currentBasePathDir())
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"restarting": true,
			"message":    "隧道配置已应用，服务正在重启生效...",
			"status":     latestStatus,
		})
		go func() {
			time.Sleep(800 * time.Millisecond)
			restartSelf()
		}()

	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未知 action: " + req.Action})
	}
}

// handleEmbeddedTunnelAction 在非 root / FreeBSD 环境下纯 Go 原生管理网关与内嵌 Cloudflare 隧道（支持动态端口回源与热重载）
func handleEmbeddedTunnelAction(w http.ResponseWriter, action, domain, token string, port int, protocol string) {
	workDir := resolveWorkDir(currentBasePathDir())
	metaPath := filepath.Join(workDir, "gateway_meta.json")

	switch action {
	case "restart":
		ReloadGateway(workDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "内置网关与隧道已重新加载",
			"status":  GetGatewayStatus(workDir),
		})

	case "delete":
		_ = os.Remove(metaPath)
		_ = os.Remove(filepath.Join(workDir, "quick_tunnel.domain"))
		if sb, err := DetectSingBox(workDir); err == nil {
			sb.mu.Lock()
			if cfg, err := sb.loadConfig(); err == nil {
				if inbs, ok := cfg["inbounds"].([]any); ok {
					var filtered []any
					for _, raw := range inbs {
						if m, ok := raw.(map[string]any); ok {
							t, _ := m["tag"].(string)
							tp, _ := m["type"].(string)
							if t == "cf-tunnel-in" || tp == "cloudflared" {
								continue
							}
						}
						filtered = append(filtered, raw)
					}
					cfg["inbounds"] = filtered
					_ = sb.saveConfig(cfg)
				}
			}
			sb.mu.Unlock()
		}
		ShutdownGateway()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "内置隧道已关闭",
			"status":  GetGatewayStatus(workDir),
		})

	case "save":
		if port < 0 || port > 65535 {
			port = 0
		}
		domain = strings.TrimSpace(domain)
		token = strings.TrimSpace(token)
		protocol = normalizeTunnelProto(protocol, "quic")

		var oldMeta GatewayMeta
		if data, err := os.ReadFile(metaPath); err == nil {
			_ = json.Unmarshal(data, &oldMeta)
		}
		if oldMeta.Enabled && oldMeta.TunnelToken != "" {
			if token == "" || strings.Contains(token, "...") || strings.Contains(token, "***") || token == oldMeta.TunnelToken {
				token = oldMeta.TunnelToken
				if domain == "" {
					domain = oldMeta.Domain
				}
			}
		}

		bp := strings.Trim(currentBasePath(), "/")
		if bp == "" {
			bp = oldMeta.SoutPath
		}
		if bp == "" {
			bp = "sout"
		}
		subPath := oldMeta.SubPath
		if subPath == "" {
			subPath = "sub-" + genRandHex(4)
		}
		wsPath := oldMeta.WsPath
		if wsPath == "" {
			wsPath = "wsargo"
		}
		soutPort := getActualWebPort()
		if soutPort <= 0 {
			soutPort = oldMeta.SoutPort
		}

		meta := oldMeta
		meta.Enabled = true
		meta.TunnelEngine = "sing-box"
		meta.TunnelPort = port
		meta.SoutPort = soutPort
		meta.SoutPath = bp
		meta.SubPath = subPath
		meta.WsPath = wsPath
		meta.Protocol = protocol
		if token != "" {
			meta.Mode = "named_tunnel"
			meta.TunnelToken = token
			meta.Domain = domain
		} else {
			meta.Mode = "quick_tunnel"
			meta.TunnelToken = ""
			meta.Domain = ""
		}

		blob, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "序列化网关配置失败: " + err.Error()})
			return
		}
		if err := atomicWriteFile(metaPath, blob, 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存网关配置失败: " + err.Error()})
			return
		}

		// 若配置了固定隧道 Token，热更新内嵌 sing-box 的 cf-tunnel-in 入站
		if sb, err := DetectSingBox(workDir); err == nil {
			sb.mu.Lock()
			if cfg, err := sb.loadConfig(); err == nil {
				inbs, _ := cfg["inbounds"].([]any)
				var nextInbs []any
				for _, raw := range inbs {
					if m, ok := raw.(map[string]any); ok {
						t, _ := m["tag"].(string)
						tp, _ := m["type"].(string)
						if t == "cf-tunnel-in" || tp == "cloudflared" {
							continue
						}
					}
					nextInbs = append(nextInbs, raw)
				}
				if token != "" {
					if cfCfg := buildEmbeddedCloudflaredInboundConfig(token, protocol); cfCfg != nil {
						if hostEdgeIP := hostTunnelEdgeIPVersion(workDir); hostEdgeIP == 4 || hostEdgeIP == 6 {
							cfCfg["edge_ip_version"] = hostEdgeIP
						}
						nextInbs = append(nextInbs, cfCfg)
					}
				}
				cfg["inbounds"] = nextInbs
				_ = sb.saveConfig(cfg)
			}
			sb.mu.Unlock()
		}

		ReloadGateway(workDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "内置网关与隧道配置已热生效",
			"status":  GetGatewayStatus(workDir),
		})

	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未知 action: " + action})
	}
}



func apiUpdateCheck(w http.ResponseWriter, r *http.Request) {
	st, err := checkUpdate()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "检查更新失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func apiUpdateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, GetUpdateProgress())
}

func apiUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "用 POST"})
		return
	}
	started, msg := StartAsyncUpdate()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      started,
		"message": msg,
		"status":  GetUpdateProgress(),
	})
}

func apiExits(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, m.ExitsOf())
	}
}

func apiExitChainToggle(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		slotStr := r.URL.Query().Get("slot")
		if slotStr == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 不能为空"})
			return
		}
		slot, err := strconv.Atoi(slotStr)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "slot 参数无效"})
			return
		}
		active, err := m.ToggleChainUpstream(slot)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "active": active, "slot": slot})
	}
}

func apiProvision(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		count, err := strconv.Atoi(q.Get("count"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "count 参数无效"})
			return
		}
		tpl := 0
		if s := q.Get("template"); s != "" {
			if tpl, err = strconv.Atoi(s); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "template 参数无效"})
				return
			}
		}
		poolType := q.Get("type")
		if poolType == "" {
			poolType = "all"
		}
		job, err := m.Provision(ProvisionRequest{
			Region: q.Get("region"), Count: count, TemplateID: tpl, PoolType: poolType,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"job": job.ID()})
	}
}

// apiAddNodeBranch 为指定基础节点添加一个出站分支（从已有隧道或新建地区）
func apiAddNodeBranch(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		tplID, err := strconv.Atoi(q.Get("template_id"))
		if err != nil || tplID <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "template_id 参数无效"})
			return
		}
		host := strings.TrimSpace(q.Get("host"))
		region := strings.TrimSpace(q.Get("region"))

		if host != "" {
			tunnels := m.Tunnels()
			p, err := openPanel()
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
				return
			}
			ports, err := p.CloneToTunnels(tplID, []string{host}, tunnels)
			invalidateInbounds()
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "created": ports})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "created": ports})
			return
		}

		if region != "" {
			job, err := m.Provision(ProvisionRequest{
				Region: region, Count: 1, TemplateID: tplID,
			})
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"job": job.ID()})
			return
		}

		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 host 或 region 参数"})
	}
}

func apiJobs(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, m.jobs.Views())
	}
}

func apiJobDismiss(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m.jobs.Dismiss(r.URL.Query().Get("id"))
		writeJSON(w, http.StatusOK, map[string]string{"ok": "已关闭"})
	}
}

func apiXUIStatus(w http.ResponseWriter, r *http.Request) {
	p, err := openPanel()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available": false,
			"reason":    err.Error(),
		})
		return
	}
	resp := map[string]any{
		"available":  true,
		"kind":       p.Kind(),
		"describe":   p.Describe(),
		"can_create": true,
	}
	writeJSON(w, http.StatusOK, resp)
}


func apiXUIInbounds(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := cachedInbounds(liveHosts(m))
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, list)
	}
}

func liveHosts(m *Manager) map[string]bool {
	live := map[string]bool{}
	for _, t := range m.Tunnels() {
		if t.Status == "up" {
			live[sanitizeTag(t.Node.HostName)] = true
		}
	}
	return live
}

func apiXUIBind(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tag := r.URL.Query().Get("tag")
		if tag == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 tag 参数"})
			return
		}
		host := r.URL.Query().Get("host")
		x, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		if err := x.Bind(tag, host, m.Tunnels()); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		invalidateInbounds()
		writeJSON(w, http.StatusOK, map[string]string{"ok": "已更新"})
	}
}

func apiXUIClone(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 参数无效"})
			return
		}

		tunnels := m.Tunnels()
		var hosts []string
		if raw := r.URL.Query().Get("hosts"); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				if h := strings.TrimSpace(part); h != "" {
					hosts = append(hosts, h)
				}
			}
		} else {
			for _, t := range tunnels {
				if t.Status == "up" {
					hosts = append(hosts, t.Node.HostName)
				}
			}
		}
		if len(hosts) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "没有可用的隧道"})
			return
		}

		x, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		ports, err := x.CloneToTunnels(id, hosts, tunnels)
		invalidateInbounds()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "created": ports})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"created": ports})
	}
}

func apiXUIDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 参数无效"})
		return
	}
	x, err := openPanel()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		host = publicHost(r)
	}
	detail, err := x.InboundDetail(id, host)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func publicHost(r *http.Request) string {
	if ip := hostPublicIP(); ip != "" {
		return ip
	}
	host := r.Host
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	if host == "" || host == "127.0.0.1" || host == "localhost" {
		return "<服务器IP>"
	}
	return host
}

func apiXUILinks(w http.ResponseWriter, r *http.Request) {
	x, err := openPanel()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}

	var ids []int
	if raw := r.URL.Query().Get("ids"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				ids = append(ids, n)
			}
		}
	} else {
		list, err := x.Inbounds(nil)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		for _, ib := range list {
			ids = append(ids, ib.ID)
		}
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "没有可导出的入站"})
		return
	}

	host := r.URL.Query().Get("host")
	if host == "" {
		host = publicHost(r)
	}
	links, err := x.InboundLinks(ids, host)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "links": links})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": links})
}

func apiBranchToggle(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		var req struct {
			Tag     string `json:"tag"`
			Port    int    `json:"port"`
			Enabled *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			_ = r.ParseForm()
			req.Tag = r.FormValue("tag")
			req.Port, _ = strconv.Atoi(r.FormValue("port"))
			if enStr := r.FormValue("enabled"); enStr != "" {
				val := enStr == "1" || strings.EqualFold(enStr, "true")
				req.Enabled = &val
			}
		}
		if req.Tag == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 tag 参数"})
			return
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if err := setBranchEnabled(req.Tag, req.Port, enabled); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		invalidateInbounds()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": enabled, "tag": req.Tag, "port": req.Port})
	}
}

func apiXUIDelete(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var ids []int
		for _, part := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				ids = append(ids, n)
			}
		}
		if len(ids) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "没有指定要删除的入站"})
			return
		}
		x, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		err = x.DeleteInbounds(ids, m.Tunnels())
		invalidateInbounds()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"deleted": len(ids)})
	}
}

func apiInboundUpdate(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		q := r.URL.Query()
		id, err := strconv.Atoi(q.Get("id"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 参数无效"})
			return
		}

		var patch InboundPatch
		if v := q.Get("port"); v != "" {
			port, err := strconv.Atoi(v)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "端口无效"})
				return
			}
			patch.Port = &port
		}
		if q.Has("remark") {
			remark := q.Get("remark")
			patch.Remark = &remark
		}
		if v := q.Get("enable"); v != "" {
			enable := v == "1"
			patch.Enable = &enable
		}

		err = p.UpdateInbound(id, patch, m.Tunnels())
		invalidateInbounds()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "已保存"})
	}
}

func apiNodeDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 参数无效"})
		return
	}
	p, err := openPanel()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	detail, err := p.NodeDetail(id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func apiNodeUpdate(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		var req struct {
			ID              int            `json:"id"`
			Listen          string         `json:"listen"`
			ListenPort      int            `json:"listen_port"`
			DynamicLoopback bool           `json:"dynamic_loopback"`
			TLSEnabled      bool           `json:"tls_enabled"`
			SNI             string         `json:"sni"`
			CertDomain      string         `json:"cert_domain,omitempty"`
			CertFile        string         `json:"cert_file,omitempty"`
			KeyFile         string         `json:"key_file,omitempty"`
			CertType        string         `json:"cert_type,omitempty"`
			Addrs           []NodeAddrItem `json:"addrs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体 JSON 解析失败: " + err.Error()})
			return
		}
		if req.ID <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少或无效的 id"})
			return
		}
		// 动态回环端口独立分支：锁定 127.0.0.1:0，不走固定端口 (1-65535) 校验
		if req.DynamicLoopback {
			req.Listen = "127.0.0.1"
			req.ListenPort = 0
		} else {
			if req.Listen != "::" && req.Listen != "127.0.0.1" && req.Listen != "0.0.0.0" && req.Listen != "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "监听地址仅支持 :: 或 127.0.0.1"})
				return
			}
			if req.ListenPort <= 0 || req.ListenPort > 65535 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "监听端口必须在 1-65535 之间"})
				return
			}
		}

		p, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}

		// 若为 TUIC / Hysteria2 节点且指定了证书切换，仅独立更新当前编辑节点的 TLS 证书
		curDetail, _ := p.NodeDetail(req.ID)
		if curDetail != nil && curDetail.IsTuicHy2 && req.CertDomain != "" {
			certDomain := strings.TrimSpace(req.CertDomain)
			certFile := strings.TrimSpace(req.CertFile)
			keyFile := strings.TrimSpace(req.KeyFile)
			certType := strings.TrimSpace(req.CertType)
			workDir := resolveWorkDir(currentBasePathDir())
			if certType == "" {
				if isSelfSignedCertPath(certFile) {
					certType = "self_signed"
				} else {
					certType = "acme"
				}
			}
			isInsecure := (certType == "self_signed")
			if certFile == "" || keyFile == "" {
				if certType == "self_signed" {
					certFile = filepath.Join(sscCertRootDir(workDir), certDomain, "fullchain.pem")
					keyFile = filepath.Join(sscCertRootDir(workDir), certDomain, "privkey.pem")
				} else {
					certFile = filepath.Join(acmeCertRootDir(workDir), certDomain, "fullchain.pem")
					keyFile = filepath.Join(acmeCertRootDir(workDir), certDomain, "privkey.pem")
				}
			}
			if err := updateSingleQuicCert(workDir, req.ID, certDomain, certFile, keyFile, isInsecure); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新节点 TLS 证书失败: " + err.Error()})
				return
			}
			req.TLSEnabled = true
			req.SNI = certDomain
		} else if curDetail != nil && curDetail.IsCdnTLS {
			// vless-cdn-tls 独立换绑证书（绝不触碰 TUIC / Hysteria2 节点，且保留 alpn=["http/1.1"] 与 pinSHA256=""）
			rawCertDomain := cleanPresetDomain(req.CertDomain)
			certFile := strings.TrimSpace(req.CertFile)
			keyFile := strings.TrimSpace(req.KeyFile)
			certType := strings.TrimSpace(req.CertType)

			sniDomain := cleanPresetDomain(req.SNI)
			if sniDomain != "" {
				if err := validateCdnDomain(sniDomain); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
			} else {
				if rawCertDomain != "" && !strings.Contains(rawCertDomain, "*") {
					sniDomain = rawCertDomain
				} else if curDetail.SNI != "" {
					sniDomain = cleanPresetDomain(curDetail.SNI)
				} else if curDetail.CertDomain != "" && !strings.Contains(curDetail.CertDomain, "*") {
					sniDomain = cleanPresetDomain(curDetail.CertDomain)
				}
			}
			if sniDomain != "" {
				if err := validateCdnDomain(sniDomain); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
			}

			hasCertInput := rawCertDomain != "" || (certFile != "" && keyFile != "")
			if hasCertInput {
				workDir := resolveWorkDir(currentBasePathDir())
				if certType == "" {
					if isSelfSignedCertPath(certFile) {
						certType = "self_signed"
					} else if isACMECertPath(certFile) {
						certType = "acme"
					}
				}
				if (certFile == "" || keyFile == "") && rawCertDomain != "" {
					if certType == "self_signed" {
						certFile = filepath.Join(sscCertRootDir(workDir), rawCertDomain, "fullchain.pem")
						keyFile = filepath.Join(sscCertRootDir(workDir), rawCertDomain, "privkey.pem")
					} else {
						cf, kf := findLocalACMECertForDomain(rawCertDomain)
						if cf != "" && kf != "" {
							certFile = cf
							keyFile = kf
						} else {
							certFile = filepath.Join(acmeCertRootDir(workDir), rawCertDomain, "fullchain.pem")
							keyFile = filepath.Join(acmeCertRootDir(workDir), rawCertDomain, "privkey.pem")
						}
					}
				}
				if certFile != "" && keyFile != "" {
					certChanged := certFile != curDetail.CertFile || keyFile != curDetail.KeyFile || sniDomain != curDetail.SNI || !curDetail.ServerHasTLS
					if certChanged {
						if err := validateCdnDomain(sniDomain); err != nil {
							writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
							return
						}
						workDir := currentBasePathDir()
						if err := updateCdnTLSCert(workDir, req.ID, sniDomain, certFile, keyFile); err != nil {
							writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新 VLESS-CDN-TLS 证书失败: " + err.Error()})
							return
						}
					}
				}
			}
			req.TLSEnabled = true
			if sniDomain != "" {
				req.SNI = sniDomain
			}
		}

		var cleanedAddrs []NodeAddrItem
		for _, a := range req.Addrs {
			cleanedAddrs = append(cleanedAddrs, sanitizeNodeAddrItem(a, req.ListenPort))
		}
		req.Addrs = cleanedAddrs

		if err := p.UpdateNodeConfig(req.ID, req.Listen, req.ListenPort, req.Addrs, req.TLSEnabled, req.SNI, m.Tunnels()); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		invalidateInbounds()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "msg": "节点配置与证书已更新生效"})
	}
}

func clientAction(m *Manager, what string,
	do func(p Panel, id int, email string, tunnels []*Tunnel) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		id, err := strconv.Atoi(r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 参数无效"})
			return
		}
		err = do(p, id, r.URL.Query().Get("email"), m.Tunnels())
		invalidateInbounds()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": what})
	}
}

func apiClientAdd(m *Manager) http.HandlerFunc {
	return clientAction(m, "已添加", func(p Panel, id int, email string, t []*Tunnel) error {
		return p.AddClient(id, email, t)
	})
}

func apiClientDelete(m *Manager) http.HandlerFunc {
	return clientAction(m, "已删除", func(p Panel, id int, email string, t []*Tunnel) error {
		return p.DeleteClient(id, email, t)
	})
}

func apiClientReset(m *Manager) http.HandlerFunc {
	return clientAction(m, "已重置", func(p Panel, id int, email string, t []*Tunnel) error {
		return p.ResetClient(id, email, t)
	})
}

func apiInboundCreate(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}

		q := r.URL.Query()
		port, _ := strconv.Atoi(q.Get("port"))
		ib, err := p.CreateInbound(NewInboundSpec{
			Protocol: q.Get("protocol"),
			Network:  q.Get("network"),
			Port:     port,
			Remark:   q.Get("remark"),
			Path:     q.Get("path"),
			Host:     q.Get("host"),
			Security: q.Get("security"),
			Vision:   q.Get("vision") == "1",

			ServerName: q.Get("sni"),
			CertFile:   q.Get("cert"),
			KeyFile:    q.Get("key"),

			Dest:        q.Get("dest"),
			ServerNames: q.Get("server_names"),
			ShortID:     q.Get("sid"),
			Fingerprint: q.Get("fp"),
		}, m.Tunnels())
		invalidateInbounds()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":       ib.ID,
			"port":     ib.Port,
			"protocol": ib.Protocol,
			"remark":   ib.Remark,
			"network":  ib.Network,
			"security": ib.Security,
		})
	}
}

// handleSub 返回包含所有节点（直连与家宽分流）的完整订阅
func handleSub(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		view := m.ExitsOf()

		var allLinks []string
		for _, n := range view.Nodes {
			for _, b := range n.Branches {
				for _, l := range b.Links {
					l = strings.TrimSpace(l)
					if l != "" {
						allLinks = append(allLinks, l)
					}
				}
			}
		}

		rawText := strings.Join(allLinks, "\n")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Profile-Update-Interval", "1")
		w.Header().Set("Subscription-Userinfo", "upload=0; download=0; total=1073741824000; expire=0")

		// 仅在显式请求 ?raw=1 时输出明文（便于排查），默认全部输出与 s-ui 一致的标准 Base64 订阅
		isRaw := r.URL.Query().Get("raw") == "1" || r.URL.Query().Get("b64") == "0"
		if isRaw {
			_, _ = w.Write([]byte(rawText + "\n"))
			return
		}

		b64 := base64.StdEncoding.EncodeToString([]byte(rawText))
		_, _ = w.Write([]byte(b64))
	}
}

func apiCustomSocksTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Content  string `json:"content"`
		RawURL   string `json:"raw_url"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Pass     string `json:"pass"`
		Protocol string `json:"protocol"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	input := strings.TrimSpace(req.Content)
	if input == "" {
		input = strings.TrimSpace(req.RawURL)
	}

	var node *CustomNode
	var err error
	if input != "" {
		node, err = ParseAnyNode(input)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析节点失败: %v", err)})
			return
		}
	} else {
		proto := strings.ToLower(strings.TrimSpace(req.Protocol))
		if proto == "" {
			proto = "socks5"
		}
		if req.Host == "" || req.Port <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "主机地址与端口不能为空"})
			return
		}
		raw := fmt.Sprintf("%s://%s:%d", proto, req.Host, req.Port)
		if req.User != "" || req.Pass != "" {
			raw = fmt.Sprintf("%s://%s:%s@%s:%d", proto, url.QueryEscape(req.User), url.QueryEscape(req.Pass), req.Host, req.Port)
		}
		node, err = ParseAnyNode(raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析节点配置失败: %v", err)})
			return
		}
	}

	exitIP, ping, ipType, isp, err := ProbeAnyNode(node, 12*time.Second)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("连通性测试失败: %v", err)})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"exit_ip":      exitIP,
		"ping":         ping,
		"ip_type":      ipType,
		"isp":          isp,
		"host":         node.Host,
		"port":         node.Port,
		"user":         node.User,
		"pass":         node.Pass,
		"protocol":     node.Protocol,
		"country":      node.Country,
		"country_code": node.CountryCode,
	})
}

func apiCustomSocksAdd(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		var req struct {
			Content     string `json:"content"`
			RawURL      string `json:"raw_url"`
			Host        string `json:"host"`
			Port        int    `json:"port"`
			User        string `json:"user"`
			Pass        string `json:"pass"`
			Protocol    string `json:"protocol"`
			Remark      string `json:"remark"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			Config      string `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		input := strings.TrimSpace(req.Content)
		if input == "" {
			input = strings.TrimSpace(req.RawURL)
		}

		var node *CustomNode
		var err error
		if input != "" {
			node, err = ParseAnyNode(input)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析节点失败: %v", err)})
				return
			}
		} else {
			proto := strings.ToLower(strings.TrimSpace(req.Protocol))
			if proto == "" {
				proto = "socks5"
			}
			if req.Host == "" || req.Port <= 0 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "主机地址与端口不能为空"})
				return
			}
			raw := fmt.Sprintf("%s://%s:%d", proto, req.Host, req.Port)
			if req.User != "" || req.Pass != "" {
				raw = fmt.Sprintf("%s://%s:%s@%s:%d", proto, url.QueryEscape(req.User), url.QueryEscape(req.Pass), req.Host, req.Port)
			}
			node, err = ParseAnyNode(raw)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析节点配置失败: %v", err)})
				return
			}
		}

		if req.Remark != "" {
			node.Remark = req.Remark
		}
		if req.Country != "" {
			node.Country = req.Country
			node.CountryCode = req.CountryCode
		}

		exitIP, ping, ipType, isp, err := ProbeAnyNode(node, 12*time.Second)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("连接节点失败: %v", err)})
			return
		}

		if node.Country == "" || node.Country == "自定义" {
			infC, infCC := inferCountryFromRemark(node.Remark)
			if infC != "自定义" {
				node.Country = infC
				node.CountryCode = infCC
			} else {
				node.Country = "自定义"
				node.CountryCode = "CUSTOM"
			}
		}

		node.ExitIP = exitIP
		node.Ping = ping
		node.IPType = ipType
		node.ISP = isp

		nodeCopy := *node
		if globalCustomStore != nil {
			globalCustomStore.mu.Lock()
			globalCustomStore.Nodes[nodeCopy.ID] = &nodeCopy
			globalCustomStore.mu.Unlock()
			_ = globalCustomStore.save()
		}

		t, err := m.AddCustomExit(nodeCopy)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"slot":     t.Slot,
			"port":     t.Port,
			"exit_ip":  exitIP,
			"ip_type":  ipType,
			"isp":      isp,
			"protocol": node.Protocol,
		})
	}
}

// apiCustomSocksBatchAdd 支持批量导入节点或解析外部订阅内容并一键建立出口
func apiCustomSocksBatchAdd(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		var req struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		raw := strings.TrimSpace(req.Content)
		if raw == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "导入内容不能为空"})
			return
		}

		var nodes []CustomNode
		var err error
		if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
			// 如果输入的是单一 URL 且不是代理协议链接，优先尝试在线拉取订阅
			if !strings.Contains(raw, "@") && !strings.Contains(raw, "\n") {
				nodes, err = FetchSourceNodes(raw, 15*time.Second)
			}
		}

		if len(nodes) == 0 {
			nodes, err = ParseSubscriptionContent(raw)
		}
		if err != nil || len(nodes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析失败: %v", err)})
			return
		}

		addedCount := 0
		skippedCount := 0
		var addedList []map[string]any
		for _, n := range nodes {
			// 过滤当前不支持建立原生出站隧道的协议（例如 masque 等特殊协议）
			if n.Protocol != "http" && n.Protocol != "https" && n.Protocol != "socks5" && n.Protocol != "socks" && n.Protocol != "wireguard" && n.Protocol != "" {
				skippedCount++
				continue
			}
			t, err := m.AddCustomExit(n)
			if err != nil {
				continue
			}
			addedCount++
			addedList = append(addedList, map[string]any{
				"slot":        t.Slot,
				"port":        t.Port,
				"remark":      n.Remark,
				"country":     n.Country,
				"protocol":    n.Protocol,
				"host":        n.Host,
				"server_port": n.Port,
			})
		}

		if addedCount == 0 {
			if skippedCount > 0 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析到 %d 个节点，但协议暂不受当前面板原生出站支持 (如 MASQUE)", skippedCount)})
				return
			}
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "未能建立出口，可能端口池已满或节点不可达"})
			return
		}

		msg := fmt.Sprintf("成功解析并建立了 %d 个自定义出口隧道", addedCount)
		if skippedCount > 0 {
			msg += fmt.Sprintf(" (另有 %d 个特殊协议节点已跳过)", skippedCount)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"added":   addedCount,
			"total":   len(nodes),
			"skipped": skippedCount,
			"nodes":   addedList,
			"message": msg,
		})
	}
}

func apiCustomSourceAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.URL = strings.TrimSpace(req.URL)
	req.Content = strings.TrimSpace(req.Content)

	if req.Name == "" {
		if req.URL != "" && (strings.HasPrefix(req.URL, "http://") || strings.HasPrefix(req.URL, "https://")) {
			req.Name = "在线订阅-" + time.Now().Format("0102-1504")
		} else {
			req.Name = "批量导入节点-" + time.Now().Format("0102-1504")
		}
	}

	var nodes []CustomNode
	var err error
	autoUpdate := true
	updateIntervalM := 60
	sourceType := "online"

	if req.Content != "" || (!strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") && req.URL != "") {
		// 文本批量导入模式
		parseText := req.Content
		if parseText == "" {
			parseText = req.URL
		}
		nodes, err = ParseSubscriptionContent(parseText)
		if err != nil || len(nodes) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("解析订阅内容或节点列表失败: %v", err)})
			return
		}
		autoUpdate = false
		updateIntervalM = 0
		sourceType = "batch"
		if req.URL == "" || !strings.HasPrefix(req.URL, "http") {
			req.URL = fmt.Sprintf("本地导入 (%d 个节点)", len(nodes))
		}
	} else {
		// 在线 URL 模式
		if req.URL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "订阅链接不能为空"})
			return
		}
		nodes, err = FetchSourceNodes(req.URL, 15*time.Second)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("拉取订阅源失败: %v", err)})
			return
		}
	}

	resCount := 0
	dchCount := 0
	for _, n := range nodes {
		if n.IPType == "datacenter" {
			dchCount++
		} else {
			resCount++
		}
	}

	id := fmt.Sprintf("src-%d", time.Now().Unix())
	src := &CustomSource{
		ID:               id,
		Name:             req.Name,
		URL:              req.URL,
		Count:            len(nodes),
		Enabled:          true, // 默认添加时启用
		AutoUpdate:       autoUpdate,
		UpdateIntervalM:  updateIntervalM,
		ResidentialCount: resCount,
		DatacenterCount:  dchCount,
		UpdatedAt:        time.Now(),
	}

	if globalCustomStore != nil {
		globalCustomStore.mu.Lock()
		globalCustomStore.Sources[id] = src
		for _, n := range nodes {
			nodeCopy := n
			nodeCopy.SourceID = id
			key := fmt.Sprintf("%s:%s", id, nodeCopy.ID)
			globalCustomStore.Nodes[key] = &nodeCopy
		}
		globalCustomStore.mu.Unlock()
		_ = globalCustomStore.save()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"id":                id,
		"count":             len(nodes),
		"residential_count": resCount,
		"datacenter_count":  dchCount,
		"type":              sourceType,
	})
}

func apiCustomSourceToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 不能为空"})
		return
	}
	if id == "builtin-vpngate" {
		cur := isVPNGateEnabled()
		newVal := !cur
		_ = setVPNGateEnabled(newVal)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": newVal})
		return
	}
	if globalCustomStore == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "存储未初始化"})
		return
	}
	globalCustomStore.mu.Lock()
	src, ok := globalCustomStore.Sources[id]
	if !ok {
		globalCustomStore.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该源"})
		return
	}
	src.Enabled = !src.Enabled
	enabled := src.Enabled
	globalCustomStore.mu.Unlock()
	_ = globalCustomStore.save()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": enabled})
}

func apiCustomSourceUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	var req struct {
		ID              string  `json:"id"`
		Name            *string `json:"name"`
		URL             *string `json:"url"`
		AutoUpdate      *bool   `json:"auto_update"`
		UpdateIntervalM *int    `json:"update_interval_m"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数无效"})
		return
	}
	if globalCustomStore == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "存储未初始化"})
		return
	}
	globalCustomStore.mu.Lock()
	src, ok := globalCustomStore.Sources[req.ID]
	if !ok {
		globalCustomStore.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该源"})
		return
	}
	if req.AutoUpdate != nil {
		src.AutoUpdate = *req.AutoUpdate
	}
	if req.UpdateIntervalM != nil && *req.UpdateIntervalM > 0 {
		src.UpdateIntervalM = *req.UpdateIntervalM
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		src.Name = strings.TrimSpace(*req.Name)
	}

	urlChanged := false
	newURL := ""
	if req.URL != nil {
		trimmed := strings.TrimSpace(*req.URL)
		if trimmed != src.URL {
			urlChanged = true
			newURL = trimmed
		}
	}
	globalCustomStore.mu.Unlock()

	if urlChanged {
		if newURL == "" {
			globalCustomStore.mu.Lock()
			src.URL = ""
			src.Count = 0
			src.ResidentialCount = 0
			src.DatacenterCount = 0
			src.Enabled = false
			for k, n := range globalCustomStore.Nodes {
				if n.SourceID == req.ID {
					delete(globalCustomStore.Nodes, k)
				}
			}
			globalCustomStore.mu.Unlock()
			_ = globalCustomStore.save()
		} else {
			nodes, err := FetchSourceNodes(newURL, 15*time.Second)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("拉取新订阅失败: %v", err)})
				return
			}
			resCount := 0
			dchCount := 0
			for _, n := range nodes {
				if n.IPType == "datacenter" {
					dchCount++
				} else {
					resCount++
				}
			}
			globalCustomStore.mu.Lock()
			src.URL = newURL
			src.Count = len(nodes)
			src.ResidentialCount = resCount
			src.DatacenterCount = dchCount
			src.Enabled = true
			src.UpdatedAt = time.Now()
			for k, n := range globalCustomStore.Nodes {
				if n.SourceID == req.ID {
					delete(globalCustomStore.Nodes, k)
				}
			}
			for _, n := range nodes {
				nodeCopy := n
				nodeCopy.SourceID = req.ID
				key := fmt.Sprintf("%s:%s", req.ID, nodeCopy.ID)
				globalCustomStore.Nodes[key] = &nodeCopy
			}
			globalCustomStore.mu.Unlock()
			_ = globalCustomStore.save()
		}
	} else {
		_ = globalCustomStore.save()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                true,
		"url":               src.URL,
		"count":             src.Count,
		"auto_update":       src.AutoUpdate,
		"update_interval_m": src.UpdateIntervalM,
	})
}

func apiCustomSourceList(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		type SourceItem struct {
			ID               string    `json:"id"`
			Name             string    `json:"name"`
			URL              string    `json:"url"`
			Count            int       `json:"count"`
			Enabled          bool      `json:"enabled"`
			AutoUpdate       bool      `json:"auto_update"`
			UpdateIntervalM  int       `json:"update_interval_m"`
			ResidentialCount int       `json:"residential_count"`
			DatacenterCount  int       `json:"datacenter_count"`
			UpdatedAt        time.Time `json:"updated_at"`
			IsBuiltin        bool      `json:"is_builtin"`
			IsPreset         bool      `json:"is_preset"`
			Type             string    `json:"type"`
		}

		nodes, fetched := m.Nodes()
		vpngateItem := SourceItem{
			ID:               "builtin-vpngate",
			Name:             "VPN Gate 官方全球家宽源",
			URL:              "https://www.vpngate.net/api/iphone/",
			Count:            len(nodes),
			Enabled:          isVPNGateEnabled(),
			AutoUpdate:       true,
			UpdateIntervalM:  60,
			ResidentialCount: len(nodes),
			DatacenterCount:  0,
			UpdatedAt:        fetched,
			IsBuiltin:        true,
			IsPreset:         true,
			Type:             "vpngate",
		}

		presetMap := map[string]*SourceItem{
			"warp": {
				ID:              "preset-warp",
				Name:            "WARP",
				URL:             "",
				Count:           0,
				Enabled:         false,
				AutoUpdate:      true,
				UpdateIntervalM: 60,
				IsBuiltin:       false,
				IsPreset:        true,
				Type:            "warp",
			},
			"windscribe": {
				ID:              "preset-windscribe",
				Name:            "Windscribe",
				URL:             "",
				Count:           0,
				Enabled:         false,
				AutoUpdate:      true,
				UpdateIntervalM: 60,
				IsBuiltin:       false,
				IsPreset:        true,
				Type:            "socks5",
			},
			"opera": {
				ID:              "preset-opera",
				Name:            "Opera",
				URL:             "",
				Count:           0,
				Enabled:         false,
				AutoUpdate:      true,
				UpdateIntervalM: 60,
				IsBuiltin:       false,
				IsPreset:        true,
				Type:            "socks5",
			},
			"proton": {
				ID:              "preset-proton",
				Name:            "Proton",
				URL:             "",
				Count:           0,
				Enabled:         false,
				AutoUpdate:      true,
				UpdateIntervalM: 60,
				IsBuiltin:       false,
				IsPreset:        true,
				Type:            "socks5",
			},
		}

		var others []SourceItem

		if globalCustomStore != nil {
			globalCustomStore.mu.RLock()
			for _, s := range globalCustomStore.Sources {
				resCount := 0
				dchCount := 0
				for _, n := range globalCustomStore.Nodes {
					if n.SourceID == s.ID {
						if n.IPType == "datacenter" {
							dchCount++
						} else {
							resCount++
						}
					}
				}
				if resCount == 0 && dchCount == 0 && s.Count > 0 {
					dchCount = s.Count
				}
				resCount = 0 // 第三方商业源均为机房，无家宽
				s.ResidentialCount = 0
				s.DatacenterCount = dchCount

				sType := "socks5"
				if strings.Contains(s.ID, "warp") || strings.Contains(strings.ToLower(s.Name), "warp") {
					sType = "warp"
				}

				item := SourceItem{
					ID:               s.ID,
					Name:             s.Name,
					URL:              s.URL,
					Count:            s.Count,
					Enabled:          s.Enabled,
					AutoUpdate:       s.AutoUpdate,
					UpdateIntervalM:  s.UpdateIntervalM,
					ResidentialCount: resCount,
					DatacenterCount:  dchCount,
					UpdatedAt:        s.UpdatedAt,
					IsBuiltin:        false,
					IsPreset:         false,
					Type:             sType,
				}

				lowerName := strings.ToLower(s.Name)
				lowerID := strings.ToLower(s.ID)
				matched := ""
				if strings.Contains(lowerID, "warp") || strings.Contains(lowerName, "warp") {
					matched = "warp"
					item.Name = "WARP"
				} else if strings.Contains(lowerID, "windscribe") || strings.Contains(lowerName, "windscribe") {
					matched = "windscribe"
					item.Name = "Windscribe"
				} else if strings.Contains(lowerID, "opera") || strings.Contains(lowerName, "opera") {
					matched = "opera"
					item.Name = "Opera"
				} else if strings.Contains(lowerID, "proton") || strings.Contains(lowerName, "proton") {
					matched = "proton"
					item.Name = "Proton"
				}

				if matched != "" {
					item.IsPreset = true
					existing := presetMap[matched]
					if existing == nil || existing.Count == 0 || (s.ID == "preset-"+matched && item.Count > 0) || item.Count > existing.Count {
						presetMap[matched] = &item
					}
				} else {
					others = append(others, item)
				}
			}
			globalCustomStore.mu.RUnlock()
		}

		// 智能识别：若 presetMap["warp"] 节点数为 0，但当前活跃隧道中已存在正在运行的 WARP 出口，自动识别并展示就绪状态
		warpPreset := presetMap["warp"]
		if warpPreset != nil && warpPreset.Count == 0 {
			for _, t := range m.Tunnels() {
				if t.Status == "up" || t.Status == "starting" {
					hostLower := strings.ToLower(t.Node.HostName)
					remkLower := strings.ToLower(t.Node.Remark)
					if t.CustomProto == "wireguard" || strings.Contains(hostLower, "warp") || strings.Contains(remkLower, "warp") || strings.Contains(strings.ToLower(t.CustomHost), "cloudflare") {
						warpPreset.Count = 1
						warpPreset.DatacenterCount = 1
						warpPreset.ResidentialCount = 0
						warpPreset.Enabled = true
						warpPreset.URL = "本机原生出站运行中"
						warpPreset.UpdatedAt = time.Now()
						break
					}
				}
			}
		}

		// 固定顺序：VPN Gate、WARP、Windscribe、Opera、Proton，其余后置
		list := []SourceItem{
			vpngateItem,
			*presetMap["warp"],
			*presetMap["windscribe"],
			*presetMap["opera"],
			*presetMap["proton"],
		}
		list = append(list, others...)
		writeJSON(w, http.StatusOK, list)

	}
}

func apiCustomWARPGenerate(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		node, err := RegisterWARPAccount()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if globalCustomStore != nil {
			globalCustomStore.mu.Lock()
			src, ok := globalCustomStore.Sources["preset-warp"]
			if !ok {
				src = &CustomSource{
					ID:              "preset-warp",
					Name:            "WARP",
					AutoUpdate:      true,
					UpdateIntervalM: 60,
				}
				globalCustomStore.Sources["preset-warp"] = src
			}
			src.Count = 1
			src.Enabled = true
			src.DatacenterCount = 1
			src.ResidentialCount = 0
			src.UpdatedAt = time.Now()
			src.URL = "本机原生创建 (Cloudflare 官方账号)"

			for k, n := range globalCustomStore.Nodes {
				if n.SourceID == "preset-warp" {
					delete(globalCustomStore.Nodes, k)
				}
			}
			nodeCopy := *node
			key := fmt.Sprintf("preset-warp:%s", nodeCopy.ID)
			globalCustomStore.Nodes[key] = &nodeCopy
			globalCustomStore.mu.Unlock()
			_ = globalCustomStore.save()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已成功在本地为 Cloudflare WARP 免费申请账号并创建原生 WireGuard 节点",
			"node":    node,
		})
	}
}

func apiCustomSourceDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 不能为空"})
		return
	}
	if id == "builtin-vpngate" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "系统内置源不允许删除"})
		return
	}
	isPresetSource := strings.HasPrefix(id, "preset-")
	if !isPresetSource && globalCustomStore != nil {
		globalCustomStore.mu.RLock()
		if s, ok := globalCustomStore.Sources[id]; ok {
			lower := strings.ToLower(s.Name + " " + s.ID)
			if strings.Contains(lower, "warp") || strings.Contains(lower, "windscribe") || strings.Contains(lower, "opera") || strings.Contains(lower, "proton") {
				isPresetSource = true
			}
		}
		globalCustomStore.mu.RUnlock()
	}

	if isPresetSource {
		if globalCustomStore != nil {
			globalCustomStore.mu.Lock()
			src, ok := globalCustomStore.Sources[id]
			if ok {
				src.URL = ""
				src.Count = 0
				src.Enabled = false
				src.ResidentialCount = 0
				src.DatacenterCount = 0
			}
			for k, n := range globalCustomStore.Nodes {
				if n.SourceID == id {
					delete(globalCustomStore.Nodes, k)
				}
			}
			globalCustomStore.mu.Unlock()
			_ = globalCustomStore.save()
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "预置源已重置清空"})
		return
	}
	if globalCustomStore != nil {
		globalCustomStore.mu.Lock()
		delete(globalCustomStore.Sources, id)
		for k, n := range globalCustomStore.Nodes {
			if n.SourceID == id {
				delete(globalCustomStore.Nodes, k)
			}
		}
		globalCustomStore.mu.Unlock()
		_ = globalCustomStore.save()
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "已删除"})
}

func apiCustomSourceRefresh(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		id := r.URL.Query().Get("id")
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 不能为空"})
			return
		}
		if id == "builtin-vpngate" {
			count, err := m.RefreshNodes()
			if err != nil {
				writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("刷新官方源失败: %v", err)})
				return
			}
			m.ReviveFailedTunnels()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": count})
			return
		}
		if globalCustomStore == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "存储未初始化"})
			return
		}
		globalCustomStore.mu.RLock()
		src, ok := globalCustomStore.Sources[id]
		globalCustomStore.mu.RUnlock()
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该源"})
			return
		}

		nodes, err := FetchSourceNodes(src.URL, 12*time.Second)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("拉取源失败: %v", err)})
			return
		}

		resCount := 0
		dchCount := 0
		for _, n := range nodes {
			if n.IPType == "datacenter" {
				dchCount++
			} else {
				resCount++
			}
		}

		globalCustomStore.mu.Lock()
		src.Count = len(nodes)
		src.ResidentialCount = resCount
		src.DatacenterCount = dchCount
		src.UpdatedAt = time.Now()
		for k, n := range globalCustomStore.Nodes {
			if n.SourceID == id {
				delete(globalCustomStore.Nodes, k)
			}
		}
		for _, n := range nodes {
			nodeCopy := n
			nodeCopy.SourceID = id
			key := fmt.Sprintf("%s:%s", id, nodeCopy.ID)
			globalCustomStore.Nodes[key] = &nodeCopy
		}
		globalCustomStore.mu.Unlock()
		_ = globalCustomStore.save()

		m.ReviveFailedTunnels()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(nodes)})
	}
}

func apiCustomSourceImport(m *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		id := r.URL.Query().Get("id")
		if id == "" || globalCustomStore == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id 不能为空"})
			return
		}
		globalCustomStore.mu.RLock()
		var candidateNodes []CustomNode
		for _, n := range globalCustomStore.Nodes {
			if n.SourceID == id {
				candidateNodes = append(candidateNodes, *n)
			}
		}
		globalCustomStore.mu.RUnlock()

		if len(candidateNodes) == 0 {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "该源暂无节点"})
			return
		}

		type probeResult struct {
			node   CustomNode
			exitIP string
			ping   int
		}

		resCh := make(chan probeResult, 1)
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		maxCandidates := 25
		if len(candidateNodes) < maxCandidates {
			maxCandidates = len(candidateNodes)
		}

		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		found := make(chan struct{})

		for i := 0; i < maxCandidates; i++ {
			node := candidateNodes[i]
			wg.Add(1)
			go func(n CustomNode) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					return
				case <-found:
					return
				}
				defer func() { <-sem }()

				remoteAddr := fmt.Sprintf("%s:%d", n.Host, n.Port)
				var ip string
				var ping int
				var err error
				if n.Protocol == "wireguard" {
					ip = n.Host
					ping = 50
				} else {
					ip, ping, _, _, err = ProbeCustomProxy(remoteAddr, n.Protocol, n.User, n.Pass, 3500*time.Millisecond)
				}
				if err == nil && ip != "" {
					select {
					case resCh <- probeResult{node: n, exitIP: ip, ping: ping}:
						close(found)
					default:
					}
				}
			}(node)
		}

		go func() {
			wg.Wait()
			close(resCh)
		}()

		res, ok := <-resCh
		if !ok || res.exitIP == "" {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "该源前 25 个候选节点均超时或离线，请尝试刷新源"})
			return
		}

		res.node.ExitIP = res.exitIP
		res.node.Ping = res.ping
		t, err := m.AddCustomExit(res.node)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"slot":    t.Slot,
			"port":    t.Port,
			"exit_ip": res.exitIP,
			"remark":  res.node.Remark,
		})
	}
}

