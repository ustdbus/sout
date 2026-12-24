package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	singboxConfigDefault = "/etc/sing-box/config.json"
	singboxBinaryDefault = "/usr/local/bin/sing-box"
)

// SingBox 结构体，直接通过单内嵌 sing-box 内核在内存态管理入站与出站路由
type SingBox struct {
	configPath  string
	workDir     string
	engine      *embeddedEngine
	mu          sync.Mutex
	restartMu   sync.Mutex
	lastTunnels []*Tunnel
}

var _ Panel = (*SingBox)(nil)

func (sb *SingBox) Kind() string { return "sing-box" }

func (sb *SingBox) Describe() string {
	return "内嵌 sing-box v1.14.9"
}

func (sb *SingBox) getEngine() *embeddedEngine {
	if sb.engine != nil {
		return sb.engine
	}
	sb.engine, _ = getOrInitEmbeddedEngine("127.0.0.1")
	return sb.engine
}

func (sb *SingBox) addrsFilePath() string {
	return filepath.Join(sb.workDir, "singbox_inbound_addrs.json")
}

func (sb *SingBox) loadInboundAddrs() map[string][]NodeAddrItem {
	res := make(map[string][]NodeAddrItem)
	data, err := os.ReadFile(sb.addrsFilePath())
	if err == nil {
		_ = json.Unmarshal(data, &res)
	}
	return res
}

func (sb *SingBox) loadRawInboundAddrs() map[string][]map[string]any {
	res := make(map[string][]map[string]any)
	data, err := os.ReadFile(sb.addrsFilePath())
	if err == nil {
		_ = json.Unmarshal(data, &res)
	}
	return res
}


func (sb *SingBox) saveRawInboundAddrs(m map[string][]map[string]any) {
	_ = os.MkdirAll(sb.workDir, 0755)
	b, _ := json.MarshalIndent(m, "", "  ")
	_ = atomicWriteFile(sb.addrsFilePath(), b, 0644)
}

func (sb *SingBox) branchBindingsPath() string {
	sb.workDir = resolveWorkDir(sb.workDir)
	return filepath.Join(sb.workDir, "singbox_branch_bindings.json")
}

func (sb *SingBox) loadBranchBindings() []branchBinding {
	blob, err := os.ReadFile(sb.branchBindingsPath())
	if err != nil {
		legacyPath := filepath.Join(sb.workDir, "branch_bindings.json")
		legacyBlob, err2 := os.ReadFile(legacyPath)
		if err2 == nil {
			var legacyList []branchBinding
			if err3 := json.Unmarshal(legacyBlob, &legacyList); err3 == nil {
				_ = os.WriteFile(sb.branchBindingsPath(), legacyBlob, 0600)
				_ = os.Rename(legacyPath, legacyPath+".migrated")
				return legacyList
			}
		}
		return nil
	}
	var list []branchBinding
	_ = json.Unmarshal(blob, &list)
	return list
}

func (sb *SingBox) saveBranchBinding(binding branchBinding) {
	list := sb.loadBranchBindings()
	var updated []branchBinding
	exists := false
	for _, b := range list {
		if b.TemplateID == binding.TemplateID && (b.Host == binding.Host || sanitizeTag(b.Host) == sanitizeTag(binding.Host)) {
			updated = append(updated, binding)
			exists = true
		} else {
			updated = append(updated, b)
		}
	}
	if !exists {
		updated = append(updated, binding)
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err == nil {
		_ = atomicWriteFile(sb.branchBindingsPath(), data, 0600)
	}
}

func (sb *SingBox) saveAllBranchBindings(list []branchBinding) {
	data, err := json.MarshalIndent(list, "", "  ")
	if err == nil {
		_ = atomicWriteFile(sb.branchBindingsPath(), data, 0600)
	}
}

func (sb *SingBox) removeBranchBinding(templateID int, hostTag string, slot int) {
	list := sb.loadBranchBindings()
	var updated []branchBinding
	for _, b := range list {
		match := false
		tplMatch := (templateID <= 0 || b.TemplateID == templateID)
		if tplMatch {
			if slot > 0 && b.Slot == slot {
				match = true
			}
			if hostTag != "" {
				hClean := strings.TrimSpace(hostTag)
				if b.Host == hClean || sanitizeTag(b.Host) == sanitizeTag(hClean) ||
					hClean == fmt.Sprintf("_s%d", b.Slot) || hClean == fmt.Sprintf("s%d", b.Slot) ||
					(isSplitUser(hClean) && parseSlotFromClientName(hClean) == b.Slot) {
					match = true
				}
			}
			if slot <= 0 && hostTag == "" {
				match = true
			}
		}
		if !match {
			updated = append(updated, b)
		}
	}
	sb.saveAllBranchBindings(updated)
}

// DetectSingBox 探测并初始化单内嵌 sing-box 接管后端
func DetectSingBox(workDir string) (*SingBox, error) {
	workDir = resolveWorkDir(workDir)
	candidates := singboxConfigCandidates(workDir)

	var foundPath string
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			foundPath = p
			break
		}
	}

	targetPath := filepath.Join(workDir, "singbox_config.json")
	if foundPath == "" {
		foundPath = targetPath
		if err := initDefaultSingBoxConfig(foundPath); err != nil {
			return nil, fmt.Errorf("初始化 sing-box 配置文件失败: %w", err)
		}
	}

	if currentGOOS() != "freebsd" && !isNonRootMode() && os.Geteuid() == 0 {
		if hasCmd("systemctl") && dirExists("/run/systemd/system") {
			_ = exec.Command("systemctl", "stop", "sing-box").Run()
			_ = exec.Command("systemctl", "disable", "sing-box").Run()
		}
		if hasCmd("rc-service") {
			_ = exec.Command("rc-service", "sing-box", "stop").Run()
			_ = exec.Command("rc-update", "del", "sing-box", "default").Run()
		}
		// 彻底杀死任何残留的独立外部 sing-box 进程，避免占用端口
		_ = exec.Command("pkill", "-9", "-f", "supervise-daemon.*sing-box").Run()
		_ = exec.Command("pkill", "-9", "-f", "sing-box run").Run()
	}

	eng := getEmbeddedEngine()
	if eng == nil {
		var err error
		eng, err = getOrInitEmbeddedEngine("127.0.0.1")
		if err != nil {
			return nil, fmt.Errorf("初始化内嵌 sing-box 引擎失败: %w", err)
		}
	}

	sb := &SingBox{
		configPath: foundPath,
		workDir:    workDir,
		engine:     eng,
	}
	if cfg, err := sb.loadConfig(); err == nil {
		_ = sb.syncToEmbedded(cfg)
	}
	return sb, nil
}


func initDefaultSingBoxConfig(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	defaultCfg := map[string]any{
		"log": map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		"inbounds": []any{},
		"outbounds": []any{
			map[string]any{
				"type": "direct",
				"tag":  "direct",
			},
			map[string]any{
				"type": "block",
				"tag":  "block",
			},
		},
		"route": map[string]any{
			"rules":                 ensureSingBoxRouteRules(nil, nil, nil),
			"final":                 "direct",
			"auto_detect_interface": true,
		},
	}
	data, err := json.MarshalIndent(defaultCfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func (sb *SingBox) healCloudflareQuickTunnel(cfg map[string]any) bool {
	hasTryCF := false
	var oldDomain string
	inboundsRaw, _ := cfg["inbounds"].([]any)
	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			if trMap, ok := ibMap["transport"].(map[string]any); ok {
				if hdrs, ok := trMap["headers"].(map[string]any); ok {
					if h, ok := hdrs["Host"].(string); ok && strings.HasSuffix(h, ".trycloudflare.com") {
						hasTryCF = true
						oldDomain = h
						break
					}
				}
			}
		}
	}
	if !hasTryCF {
		return false
	}

	latestDomain := getActiveQuickTunnelDomain()
	if latestDomain == "" && sb.workDir != "" {
		if b, rerr := os.ReadFile(filepath.Join(sb.workDir, "quick_tunnel.domain")); rerr == nil {
			latestDomain = strings.TrimSpace(string(b))
		}
	}
	if latestDomain == "" && canUseJournalctl() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sh", "-c", "journalctl -u cloudflared -b -n 50 --no-pager 2>/dev/null | grep -oE 'https://[a-zA-Z0-9-]+\\.trycloudflare\\.com' | tail -1 | sed 's|https://||' | tr -d ' \\r\\n'").Output()
		if err == nil && len(out) > 0 {
			latestDomain = strings.TrimSpace(string(out))
		}
	}
	if latestDomain == "" || latestDomain == oldDomain {
		return false
	}

	log.Printf("[singbox] 检测到 Cloudflare 临时隧道域名由 %s 漂移为 %s，正在自动校准...", oldDomain, latestDomain)

	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			if trMap, ok := ibMap["transport"].(map[string]any); ok {
				if hdrs, ok := trMap["headers"].(map[string]any); ok {
					if h, ok := hdrs["Host"].(string); ok && strings.HasSuffix(h, ".trycloudflare.com") {
						hdrs["Host"] = latestDomain
					}
				}
			}
		}
	}

	rawAddrsMap := sb.loadRawInboundAddrs()
	for _, items := range rawAddrsMap {
		for _, it := range items {
			if tlsObj, ok := it["tls"].(map[string]any); ok && tlsObj != nil {
				if sn, ok := tlsObj["server_name"].(string); ok && strings.HasSuffix(sn, ".trycloudflare.com") {
					tlsObj["server_name"] = latestDomain
				}
			}
		}
	}
	b, _ := json.MarshalIndent(rawAddrsMap, "", "  ")
	_ = os.WriteFile(sb.addrsFilePath(), b, 0644)

	return true
}

// parseTemplateIDFromClientName 从 soutu%d 或 soutu%d_s%d 中解析入站模板 ID
func parseTemplateIDFromClientName(name string) int {
	if !strings.HasPrefix(name, "soutu") {
		return 0
	}
	rest := name[5:]
	var numStr strings.Builder
	for i := 0; i < len(rest); i++ {
		if rest[i] >= '0' && rest[i] <= '9' {
			numStr.WriteByte(rest[i])
		} else {
			break
		}
	}
	if numStr.Len() > 0 {
		if id, err := strconv.Atoi(numStr.String()); err == nil && id > 0 {
			return id
		}
	}
	return 0
}

// resolveSlotForLegacyUser 解析旧命名格式分流用户对应的 slot 编号
func resolveSlotForLegacyUser(userName string, tplID int, bindings []branchBinding, tunnels []*Tunnel) int {
	if s := parseSlotFromClientName(userName); s > 0 {
		return s
	}

	prefix := fmt.Sprintf("soutu%d", tplID)
	hostPart := strings.TrimPrefix(userName, prefix)

	// 1. 从持久化绑定中匹配
	for _, b := range bindings {
		if b.TemplateID == tplID || b.TemplateID <= 0 {
			if b.Slot > 0 {
				if hostPart != "" && (b.Host == hostPart || sanitizeTag(b.Host) == sanitizeTag(hostPart) || strings.Contains(hostPart, sanitizeTag(b.Host)) || strings.Contains(userName, sanitizeTag(b.Host))) {
					return b.Slot
				}
			}
		}
	}

	// 2. 从活跃隧道中匹配
	for _, t := range tunnels {
		if t != nil && t.Slot > 0 {
			h := t.Node.HostName
			if hostPart != "" && (h == hostPart || sanitizeTag(h) == sanitizeTag(hostPart) || strings.Contains(hostPart, sanitizeTag(h)) || strings.Contains(userName, sanitizeTag(h))) {
				return t.Slot
			}
		}
	}

	// 3. 若持久化绑定中该模板已有有效 slot，沿用首个 slot
	for _, b := range bindings {
		if (b.TemplateID == tplID || b.TemplateID <= 0) && b.Slot > 0 {
			return b.Slot
		}
	}

	// 4. 默认首个分流对应 slot 1
	return 1
}

// cleanupAndMigrateLegacyClients 扫描清理存量旧格式分流客户端（soutu%d[host]），继承旧凭据至对应 slot，消除重复节点
func (sb *SingBox) cleanupAndMigrateLegacyClients(cfg map[string]any) bool {
	if cfg == nil {
		return false
	}

	inboundsRaw, ok := cfg["inbounds"].([]any)
	if !ok || len(inboundsRaw) == 0 {
		return false
	}

	bindings := sb.loadBranchBindings()
	tunnels := sb.lastTunnels
	changed := false
	migratedMap := make(map[string]string) // oldUserName -> canonicalName

	for idx, ibRaw := range inboundsRaw {
		ibMap, ok := ibRaw.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := ibMap["type"].(string)
		if typ == "cloudflared" || typ == "direct" || typ == "block" {
			continue
		}

		usersRaw, ok := ibMap["users"].([]any)
		if !ok || len(usersRaw) == 0 {
			continue
		}

		baseID := (idx + 1) * 1000
		markRemove := make(map[string]bool)

		for _, uRaw := range usersRaw {
			uMap, ok := uRaw.(map[string]any)
			if !ok {
				continue
			}
			userName, _ := uMap["name"].(string)
			// 仅处理旧格式分流用户 soutu%d[host]（非 _s%d 结尾）
			if !strings.HasPrefix(userName, "soutu") || parseSlotFromClientName(userName) > 0 {
				continue
			}

			tplID := parseTemplateIDFromClientName(userName)
			if tplID <= 0 {
				tplID = baseID
			}

			slot := resolveSlotForLegacyUser(userName, tplID, bindings, tunnels)
			if slot <= 0 {
				slot = 1
			}

			canonicalName := fmt.Sprintf("soutu%d_s%d", tplID, slot)
			oldUUID, _ := uMap["uuid"].(string)
			oldPass, _ := uMap["password"].(string)
			if oldUUID == "" && oldPass != "" {
				oldUUID = oldPass
			}
			if oldPass == "" && oldUUID != "" {
				oldPass = oldUUID
			}

			// 继承并固化旧客户端凭据到 slot
			if oldUUID != "" || oldPass != "" {
				AdoptLegacySlotCredentials(slot, oldUUID, oldPass, userName)
			}

			// 检查同一 inbound 下是否已存在规范客户端
			var canonicalUser map[string]any
			for _, otherRaw := range usersRaw {
				if otherMap, ok := otherRaw.(map[string]any); ok {
					if otherMap["name"] == canonicalName {
						canonicalUser = otherMap
						break
					}
				}
			}

			if canonicalUser != nil {
				// 若同一 inbound 下已存在对应的规范客户端 soutu%d_s%d，同步更新其 UUID 与 Password
				if oldUUID != "" {
					canonicalUser["uuid"] = oldUUID
				}
				if oldPass != "" {
					canonicalUser["password"] = oldPass
				}
				markRemove[userName] = true
			} else {
				// 若尚不存在规范客户端，直接重命名为规范名
				uMap["name"] = canonicalName
				if oldUUID != "" {
					uMap["uuid"] = oldUUID
				}
				if oldPass != "" {
					uMap["password"] = oldPass
				}
			}

			migratedMap[userName] = canonicalName
			changed = true
		}

		// 净化 users 数组：移除待删除旧用户，并按用户名去重
		var cleanUsers []any
		seenNames := make(map[string]bool)
		for _, uRaw := range usersRaw {
			uMap, ok := uRaw.(map[string]any)
			if !ok {
				cleanUsers = append(cleanUsers, uRaw)
				continue
			}
			name, _ := uMap["name"].(string)
			if markRemove[name] {
				changed = true
				continue
			}
			if name != "" && seenNames[name] {
				changed = true
				continue
			}
			if name != "" {
				seenNames[name] = true
			}
			// 严格按协议净化字段，杜绝非法字段导致 sing-box 反序列化崩溃
			if typ == "vless" || typ == "vmess" {
				delete(uMap, "password")
			} else if typ == "hysteria2" || typ == "hy2" || typ == "trojan" || typ == "shadowsocks" || typ == "ss" {
				delete(uMap, "uuid")
				delete(uMap, "flow")
			}
			cleanUsers = append(cleanUsers, uMap)
		}
		ibMap["users"] = cleanUsers
	}

	// 同步净化 route.rules：替换旧用户名并清理冗余规则
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw != nil {
		rulesRaw, _ := routeRaw["rules"].([]any)
		var newRules []any
		routedUsers := make(map[string]bool)

		for _, rItem := range rulesRaw {
			rMap, ok := rItem.(map[string]any)
			if !ok {
				newRules = append(newRules, rItem)
				continue
			}

			authUsersRaw, hasAuth := rMap["auth_user"].([]any)
			if !hasAuth || len(authUsersRaw) == 0 {
				newRules = append(newRules, rMap)
				continue
			}

			var cleanAuthUsers []any
			for _, u := range authUsersRaw {
				uStr, ok := u.(string)
				if !ok || uStr == "" {
					continue
				}

				if canonical, exists := migratedMap[uStr]; exists {
					uStr = canonical
					changed = true
				} else if strings.HasPrefix(uStr, "soutu") && parseSlotFromClientName(uStr) == 0 {
					tplID := parseTemplateIDFromClientName(uStr)
					if tplID <= 0 {
						tplID = 1000
					}
					slot := resolveSlotForLegacyUser(uStr, tplID, bindings, tunnels)
					canonical := fmt.Sprintf("soutu%d_s%d", tplID, slot)
					uStr = canonical
					changed = true
				}

				if !routedUsers[uStr] {
					routedUsers[uStr] = true
					cleanAuthUsers = append(cleanAuthUsers, uStr)
				} else {
					changed = true
				}
			}

			if len(cleanAuthUsers) > 0 {
				rMap["auth_user"] = cleanAuthUsers
				newRules = append(newRules, rMap)
			} else {
				// 冗余规则被清理
				changed = true
			}
		}

		ensuredRules := ensureSingBoxRouteRules(newRules, extractConfigEndpointTags(cfg), extractConfigInboundTags(cfg))
		if !jsonRulesEqual(rulesRaw, ensuredRules) {
			changed = true
		}
		routeRaw["rules"] = ensuredRules
	} else {
		cfg["route"] = map[string]any{
			"rules": ensureSingBoxRouteRules(nil, extractConfigEndpointTags(cfg), extractConfigInboundTags(cfg)),
			"final": "direct",
		}
		changed = true
	}

	return changed
}

// ensureSingBoxRouteRules 维护 sout 单机模式下的原生 sing-box 路由守卫规则：
// 1. 置顶丢弃双向隧道 Endpoint 反向入站流量与受限广播/多播地址段（action: reject, method: drop）；
// 2. 次顶层保留 localhost 与 ip_is_private 直连规则，确保高于业务分流但低于反向隧道/广播拦截。
func ensureSingBoxRouteRules(rules []any, endpointTags []string, activeInboundTags []string) []any {
	knownSet := make(map[string]bool, len(endpointTags))
	for _, t := range endpointTags {
		knownSet[t] = true
	}
	inboundSet := make(map[string]bool, len(activeInboundTags))
	for _, t := range activeInboundTags {
		inboundSet[t] = true
	}

	var rest []any
	for _, r := range rules {
		m, ok := r.(map[string]any)
		if !ok {
			rest = append(rest, r)
			continue
		}
		if isManagedBroadcastDropRule(m) || isManagedEndpointDropRule(m, knownSet, inboundSet) || isManagedLocalhostDirectRule(m) || isManagedPrivateIPDirectRule(m) {
			continue
		}
		rest = append(rest, r)
	}

	hasCustomLocal, hasCustomPriv := hasCustomLocalhostOrPrivateDirect(rest)
	header := make([]any, 0, 4+len(rest))
	if len(endpointTags) > 0 {
		header = append(header, map[string]any{
			"inbound": toAnyStringSlice(endpointTags),
			"action":  "reject",
			"method":  "drop",
		})
	}
	header = append(header, map[string]any{
		"ip_cidr": toAnyStringSlice(broadcastMulticastCIDRs),
		"action":  "reject",
		"method":  "drop",
	})
	if !hasCustomLocal {
		header = append(header, map[string]any{
			"domain":   []any{"localhost"},
			"outbound": "direct",
		})
	}
	if !hasCustomPriv {
		header = append(header, map[string]any{
			"ip_is_private": true,
			"outbound":      "direct",
		})
	}
	return append(header, rest...)
}

func (sb *SingBox) loadConfig() (map[string]any, error) {
	data, err := os.ReadFile(sb.configPath)
	if err != nil {
		// 仅在 Linux root 默认模式下平滑读取旧的 /etc/sing-box/config.json
		if !usesWorkDirSubpaths(sb.workDir) {
			if oldData, err2 := os.ReadFile("/etc/sing-box/config.json"); err2 == nil {
				var cfg map[string]any
				if json.Unmarshal(oldData, &cfg) == nil {
					_ = sb.saveConfig(cfg)
					return cfg, nil
				}
			}
		}
		return nil, fmt.Errorf("读取 sing-box 配置失败: %w", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("解析 sing-box 配置 JSON 失败: %w", err)
	}
	changed := false
	if sb.healCloudflareQuickTunnel(cfg) {
		changed = true
	}
	if sb.cleanupAndMigrateLegacyClients(cfg) {
		changed = true
	}
	if changed {
		_ = sb.saveConfig(cfg)
	}
	return cfg, nil
}

func (sb *SingBox) saveConfig(cfg map[string]any) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	_ = os.MkdirAll(filepath.Dir(sb.configPath), 0755)
	if err := atomicWriteFile(sb.configPath, data, 0644); err != nil {
		return fmt.Errorf("保存 sing-box 配置文件失败: %w", err)
	}

	// 单内嵌内核架构：直接在内存态热同步入站与分流路由，零重启、不断流
	return sb.syncToEmbedded(cfg)
}

func (sb *SingBox) syncToEmbedded(cfg map[string]any) error {
	eng := sb.getEngine()
	if eng == nil {
		return fmt.Errorf("内嵌 sing-box 未就绪")
	}

	sb.cleanupAndMigrateLegacyClients(cfg)

	inboundsRaw, _ := cfg["inbounds"].([]any)
	var inboundsToSync []map[string]any
	routes := make(map[string]embeddedRoute)
	userRoutes := make(map[string]embeddedRoute)

	for _, item := range inboundsRaw {
		ibMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tag, _ := ibMap["tag"].(string)
		typ, _ := ibMap["type"].(string)
		if tag == "" || typ == "" {
			continue
		}
		inboundsToSync = append(inboundsToSync, ibMap)
		routes[tag] = embeddedRoute{direct: true}
	}

	// 映射分流规则
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw != nil {
		rulesRaw, _ := routeRaw["rules"].([]any)
		for _, rItem := range rulesRaw {
			rMap, ok := rItem.(map[string]any)
			if !ok {
				continue
			}
			outbound, _ := rMap["outbound"].(string)
			authUsers, _ := rMap["auth_user"].([]any)
			for _, u := range authUsers {
				uStr, ok := u.(string)
				if !ok || uStr == "" {
					continue
				}
				if outbound == "direct" || outbound == "" {
					userRoutes[uStr] = embeddedRoute{direct: true}
				} else if outbound == "block" {
					userRoutes[uStr] = embeddedRoute{block: true}
				} else {
					slot := parseSlotFromClientName(uStr)
					if slot > 0 {
						var targetTunnel *Tunnel
						for _, t := range sb.lastTunnels {
							if t != nil && t.Slot == slot {
								targetTunnel = t
								break
							}
						}
						if targetTunnel == nil && eng != nil {
							eng.mu.Lock()
							if t, ok := eng.activeTunnels[slot]; ok && t != nil {
								targetTunnel = t
							}
							eng.mu.Unlock()
						}

						epTag := outbound
						if targetTunnel != nil {
							if targetTunnel.Kind == "custom" && targetTunnel.CustomProto != "wireguard" && targetTunnel.Node.Protocol != "wireguard" {
								epTag = outbound
							} else if targetTunnel.CustomProto == "wireguard" || targetTunnel.Node.Protocol == "wireguard" {
								epTag = fmt.Sprintf("soutwireguard%d", slot)
							} else {
								epTag = fmt.Sprintf("soutopenvpn%d", slot)
							}
						} else {
							if !strings.HasPrefix(outbound, "soutopenvpn") && !strings.HasPrefix(outbound, "soutwireguard") {
								epTag = outbound
							} else {
								epTag = fmt.Sprintf("soutopenvpn%d", slot)
							}
						}
						userRoutes[uStr] = embeddedRoute{endpoint: epTag}
					} else {
						var epTag string
						for _, t := range sb.lastTunnels {
							hTag := "sout" + sanitizeTag(t.Node.HostName)
							if hTag == outbound || ("sout" + t.Node.HostName) == outbound {
								if t.Kind == "custom" && t.CustomProto != "wireguard" && t.Node.Protocol != "wireguard" {
									epTag = outbound
								} else if t.CustomProto == "wireguard" || t.Node.Protocol == "wireguard" {
									epTag = fmt.Sprintf("soutwireguard%d", t.Slot)
								} else {
									epTag = fmt.Sprintf("soutopenvpn%d", t.Slot)
								}
								break
							}
						}
						if epTag != "" {
							userRoutes[uStr] = embeddedRoute{endpoint: epTag}
						} else {
							if outbound != "" && outbound != "direct" && outbound != "block" {
								userRoutes[uStr] = embeddedRoute{endpoint: outbound}
							} else {
								userRoutes[uStr] = embeddedRoute{block: true}
							}
						}
					}
				}
			}
		}
	}

	if err := eng.SyncInbounds(inboundsToSync); err != nil {
		log.Printf("[sing-box] 内嵌同步入站警告: %v", err)
	}

	eng.SyncRoutes(routes, userRoutes)
	return nil
}

// Inbounds 列出当前 sing-box 中的所有入站节点及其派生的分流分支
func (sb *SingBox) Inbounds(live map[string]bool) ([]Inbound, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	routeRaw, _ := cfg["route"].(map[string]any)
	var rulesRaw []any
	if routeRaw != nil {
		rulesRaw, _ = routeRaw["rules"].([]any)
	}

	// 构建 user -> outbound 路由映射表
	userRouteMap := make(map[string]string)
	for _, rAny := range rulesRaw {
		if rMap, ok := rAny.(map[string]any); ok {
			outbound, _ := rMap["outbound"].(string)
			if authUsers, ok := rMap["auth_user"].([]any); ok {
				for _, u := range authUsers {
					if uStr, ok := u.(string); ok {
						userRouteMap[uStr] = outbound
					}
				}
			}
		}
	}

	var result []Inbound
	for idx, ibRaw := range inboundsRaw {
		ibMap, ok := ibRaw.(map[string]any)
		if !ok {
			continue
		}

		baseID := (idx + 1) * 1000
		proto, _ := ibMap["type"].(string)
		tag, _ := ibMap["tag"].(string)
		if proto == "cloudflared" || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
			continue
		}
		port := int(getFloat(ibMap["listen_port"]))
		remark := tag
		if remark == "" {
			remark = fmt.Sprintf("%s-%d", proto, port)
		}

		// 主节点 (母节点)
		isCdnTLS := isSingBoxCdnTLSInboundMap(ibMap)
		result = append(result, Inbound{
			ID:       baseID,
			Port:     port,
			Protocol: proto,
			Remark:   remark,
			Enable:   true,
			Tag:      tag,
			IsBase:   true,
			IsCdnTLS: isCdnTLS,
		})

		// 扫描派生的分流用户 (Client 分支)
		usersRaw, _ := ibMap["users"].([]any)
		for cIdx, uRaw := range usersRaw {
			uMap, ok := uRaw.(map[string]any)
			if !ok {
				continue
			}
			userName, _ := uMap["name"].(string)
			if strings.HasPrefix(userName, "soutu") {
				outboundTag := userRouteMap[userName]
				if outboundTag == "" {
					continue
				}
				boundHost := strings.TrimPrefix(outboundTag, "sout")
				if boundHost == "" {
					continue
				}
				boundUp := false
				if live != nil && boundHost != "" {
					boundUp = live[boundHost] || live[sanitizeTag(boundHost)]
				}
				cRemark := ""
				bindings := sb.loadBranchBindings()
				userSlot := parseSlotFromClientName(userName)
				for _, b := range bindings {
					if b.TemplateID == baseID && (b.Host == boundHost || sanitizeTag(b.Host) == boundHost || strings.Contains(userName, sanitizeTag(b.Host)) || (userSlot > 0 && b.Slot == userSlot)) {
						if b.Remark != "" && !strings.Contains(strings.ToLower(b.Remark), "vpngate") {
							cRemark = b.Remark
							break
						}
						if globalCustomStore != nil {
							globalCustomStore.mu.RLock()
							if cn, ok := globalCustomStore.Nodes[b.Host]; ok && cn.Remark != "" {
								cRemark = cn.Remark
							}
							globalCustomStore.mu.RUnlock()
							if cRemark != "" {
								break
							}
						}
						rem := formatExitRemark(b.Region, b.PoolType, b.Host)
						if rem != "" && rem != "出站出口" && !strings.Contains(rem, "totallyacdn") {
							cRemark = rem
							break
						}
					}
				}
				if cRemark == "" && globalCustomStore != nil {
					globalCustomStore.mu.RLock()
					for h, cn := range globalCustomStore.Nodes {
						if (h == boundHost || sanitizeTag(h) == boundHost || strings.Contains(userName, sanitizeTag(h))) && cn.Remark != "" {
							cRemark = cn.Remark
							break
						}
					}
					globalCustomStore.mu.RUnlock()
				}
				if cRemark == "" || cRemark == "出站出口" || strings.Contains(cRemark, "totallyacdn") {
					rem := formatExitRemark("", "datacenter", boundHost)
					if rem != "" && rem != "出站出口" && rem != "出口机房" && !strings.Contains(rem, "totallyacdn") {
						cRemark = rem
					} else {
						cRemark = "出口分流"
					}
				}
				baseTag := getBaseTag(tag)
				cleanExit := cleanExitName(cRemark)
				branchTag := baseTag
				if cleanExit != "" {
					branchTag = fmt.Sprintf("%s (%s)", baseTag, cleanExit)
				}

				result = append(result, Inbound{
					ID:       baseID,
					ClientID: baseID + (cIdx + 1),
					Port:     port,
					Protocol: proto,
					Remark:   userName,
					Enable:   true,
					Tag:      branchTag,
					BoundTo:  boundHost,
					BoundUp:  boundUp,
					IsBase:   false,
				})
			}
		}
	}

	return result, nil
}

// InboundBranchLinks 专门为某个特定分流分支获取生成的链接（支持优选域名裂变）
func (sb *SingBox) InboundBranchLinks(baseID int, clientID int, clientTag string, publicHost string) []string {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (baseID / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return nil
	}
	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return nil
	}

	proto, _ := ibMap["type"].(string)
	tag, _ := ibMap["tag"].(string)
	port := int(getFloat(ibMap["listen_port"]))

	addrsMap := sb.loadInboundAddrs()
	addrs := addrsMap[tag]

	usersRaw, _ := ibMap["users"].([]any)
	isBaseBranch := (clientID == 0)

	for cIdx, uRaw := range usersRaw {
		uMap, ok := uRaw.(map[string]any)
		if !ok {
			continue
		}
		uName, _ := uMap["name"].(string)
		curClientID := baseID + (cIdx + 1)
		match := false

		if isBaseBranch {
			// 母节点直连分支：取 default 用户或第一个非 soutu 用户
			if uName == "default" || (!strings.HasPrefix(uName, "soutu") && cIdx == 0) {
				match = true
			}
		} else {
			// 家宽分流分支：精准匹配 clientID 或用户名
			if clientID > 0 && curClientID == clientID {
				match = true
			} else if clientTag != "" && uName != "" && (uName == clientTag || strings.Contains(clientTag, uName)) {
				match = true
			}
		}

		if match {
			return sb.buildLinksForUser(proto, tag, port, ibMap, uMap, publicHost, addrs, clientTag)
		}
	}

	// 兜底方案：母节点直连分支若上面未命中且有 users，默认直接取首个用户
	if isBaseBranch && len(usersRaw) > 0 {
		if uMap, ok := usersRaw[0].(map[string]any); ok {
			return sb.buildLinksForUser(proto, tag, port, ibMap, uMap, publicHost, addrs)
		}
	}

	return nil
}

// InboundDetail 获取指定入站的完整详情与分享链接
func (sb *SingBox) InboundDetail(id int, publicHost string) (*InboundDetail, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	baseID := (id / 1000) * 1000
	idx := (id / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return nil, fmt.Errorf("找不到对应的节点 (ID: %d)", id)
	}

	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("节点数据解析失败")
	}

	proto, _ := ibMap["type"].(string)
	tag, _ := ibMap["tag"].(string)
	port := int(getFloat(ibMap["listen_port"]))
	listen, _ := ibMap["listen"].(string)

	var clients []ClientInfo
	usersRaw, _ := ibMap["users"].([]any)
	for _, uRaw := range usersRaw {
		if uMap, ok := uRaw.(map[string]any); ok {
			email, _ := uMap["name"].(string)
			uuidStr, _ := uMap["uuid"].(string)
			if uuidStr == "" {
				uuidStr, _ = uMap["password"].(string)
			}
			clients = append(clients, ClientInfo{
				Email:  email,
				ID:     uuidStr,
				Enable: true,
			})
		}
	}

	tlsStr := "none"
	if tlsMap, ok := ibMap["tls"].(map[string]any); ok {
		if en, _ := tlsMap["enabled"].(bool); en {
			tlsStr = "tls"
		}
	}

	networkStr := "tcp"
	if transportMap, ok := ibMap["transport"].(map[string]any); ok {
		if tp, ok := transportMap["type"].(string); ok {
			networkStr = tp
		}
	} else if proto == "tuic" || proto == "hysteria2" {
		networkStr = "udp"
	}

	addrsMap := sb.loadInboundAddrs()
	addrs := addrsMap[tag]

	var targetUser map[string]any
	if id%1000 > 0 {
		cIdx := (id % 1000) - 1
		if cIdx >= 0 && cIdx < len(usersRaw) {
			targetUser, _ = usersRaw[cIdx].(map[string]any)
		}
	}
	if targetUser == nil && len(usersRaw) > 0 {
		targetUser, _ = usersRaw[0].(map[string]any)
	}

	var links []string
	if targetUser != nil {
		links = sb.buildLinksForUser(proto, tag, port, ibMap, targetUser, publicHost, addrs)
	}

	detail := &InboundDetail{
		Inbound: Inbound{
			ID:       baseID,
			Port:     port,
			Protocol: proto,
			Remark:   tag,
			Enable:   true,
			Tag:      tag,
			IsBase:   true,
		},
		Clients: clients,
		Links:   links,
		Listen:  listen,
		Network: networkStr,
		TLS:     tlsStr,
	}

	return detail, nil
}

// InboundLinks 生成指定入站/分支节点的客户端分享链接
func (sb *SingBox) InboundLinks(ids []int, publicHost string) ([]string, error) {
	var allLinks []string
	for _, id := range ids {
		detail, err := sb.InboundDetail(id, publicHost)
		if err == nil && detail != nil {
			allLinks = append(allLinks, detail.Links...)
		}
	}
	return allLinks, nil
}

func (sb *SingBox) buildLinksForUser(proto, tag string, listenPort int, ibMap, uMap map[string]any, publicHost string, addrs []NodeAddrItem, explicitTag ...string) []string {
	if listenPort <= 0 && len(addrs) == 0 && !strings.Contains(strings.ToLower(tag), "argo") {
		return nil
	}

	uName, _ := uMap["name"].(string)
	uuidStr, _ := uMap["uuid"].(string)
	passStr, _ := uMap["password"].(string)
	flowStr, _ := uMap["flow"].(string)

	slot := parseSlotFromClientName(uName)
	if slot > 0 {
		solidUUID, solidPass := GetOrCreateSlotCredentials(slot, uName)
		if solidUUID != "" {
			uuidStr = solidUUID
		}
		if solidPass != "" {
			passStr = solidPass
		}
	} else if uName == "default" || strings.HasPrefix(uName, "default") {
		directUUID := GetOrCreateDirectUUID(uuidStr)
		if directUUID != "" {
			uuidStr = directUUID
		}
	}

	if uuidStr == "" {
		uuidStr = passStr
	}
	if passStr == "" {
		passStr = uuidStr
	}

	// 确定基础备注名
	baseRemark := tag
	if len(explicitTag) > 0 && explicitTag[0] != "" {
		baseRemark = cleanRemarkTitle(explicitTag[0])
	} else if strings.HasPrefix(uName, "soutu") {
		matchedRemark := ""
		bindings := sb.loadBranchBindings()
		for _, b := range bindings {
			matched := false
			if slot > 0 && b.Slot == slot {
				matched = true
			} else if b.Host != "" && strings.Contains(uName, sanitizeTag(b.Host)) {
				matched = true
			}
			if matched {
				if b.Remark != "" && !strings.Contains(strings.ToLower(b.Remark), "vpngate") {
					matchedRemark = b.Remark
					break
				}
				if globalCustomStore != nil {
					globalCustomStore.mu.RLock()
					if cn, ok := globalCustomStore.Nodes[b.Host]; ok && cn.Remark != "" {
						matchedRemark = cn.Remark
					}
					globalCustomStore.mu.RUnlock()
					if matchedRemark != "" {
						break
					}
				}
				rem := formatExitRemark(b.Region, b.PoolType, b.Host)
				if rem != "" && rem != "出站出口" && !strings.Contains(rem, "totallyacdn") {
					matchedRemark = rem
					break
				}
			}
		}
		if matchedRemark == "" && globalCustomStore != nil {
			globalCustomStore.mu.RLock()
			for h, cn := range globalCustomStore.Nodes {
				if strings.Contains(uName, sanitizeTag(h)) && cn.Remark != "" {
					matchedRemark = cn.Remark
					break
				}
			}
			globalCustomStore.mu.RUnlock()
		}
		if matchedRemark == "" {
			rawHost := strings.TrimPrefix(uName, "soutu")
			for len(rawHost) > 0 && rawHost[0] >= '0' && rawHost[0] <= '9' {
				rawHost = rawHost[1:]
			}
			rem := formatExitRemark("", "datacenter", rawHost)
			if rem != "" && rem != "出站出口" && rem != "出口机房" && !strings.Contains(rem, "totallyacdn") {
				matchedRemark = rem
			}
		}
		baseTag := getBaseTag(tag)
		if matchedRemark != "" {
			cleanExit := cleanExitName(matchedRemark)
			if cleanExit != "" {
				baseRemark = fmt.Sprintf("%s (%s)", baseTag, cleanExit)
			} else {
				baseRemark = baseTag
			}
		} else {
			baseRemark = fmt.Sprintf("%s (出口分流)", baseTag)
		}
	}

	defaultHost := publicHost
	if defaultHost == "" || defaultHost == "127.0.0.1" || defaultHost == "::" {
		defaultHost = "127.0.0.1"
	}

	serverSNI := defaultHost
	serverAllowInsecure := "0"
	var realityPBK, realitySID string
	isReality := false
	serverHasTLS := false
	var serverALPN string

	if tlsMap, ok := ibMap["tls"].(map[string]any); ok {
		if en, _ := tlsMap["enabled"].(bool); en {
			serverHasTLS = true
		}
		if sn, ok := tlsMap["server_name"].(string); ok && sn != "" {
			serverSNI = sn
		}
		if insec, _ := tlsMap["insecure"].(bool); insec {
			serverAllowInsecure = "1"
		}
		if alpnArr, ok := tlsMap["alpn"].([]any); ok && len(alpnArr) > 0 {
			var alist []string
			for _, a := range alpnArr {
				if as, ok := a.(string); ok {
					alist = append(alist, as)
				}
			}
			serverALPN = strings.Join(alist, ",")
		}
		if rMap, ok := tlsMap["reality"].(map[string]any); ok {
			if en, _ := rMap["enabled"].(bool); en {
				isReality = true
				if clientR, ok := rMap["client"].(map[string]any); ok {
					realityPBK, _ = clientR["public_key"].(string)
					realitySID, _ = clientR["short_id"].(string)
				}
				if realityPBK == "" {
					realityPBK, _ = rMap["public_key"].(string)
				}
				// 若配置中无 public_key，使用 private_key 经 x25519 曲线自愈推导公钥
				if realityPBK == "" {
					if privStr, ok := rMap["private_key"].(string); ok && privStr != "" {
						privStr = strings.TrimSpace(privStr)
						privBytes, err := base64.RawURLEncoding.DecodeString(privStr)
						if err != nil {
							privBytes, err = base64.StdEncoding.DecodeString(privStr)
						}
						if err == nil && len(privBytes) == 32 {
							if priv, err := ecdh.X25519().NewPrivateKey(privBytes); err == nil {
								realityPBK = base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
							}
						}
					}
				}
				if realitySID == "" {
					if sids, ok := rMap["short_id"].([]any); ok && len(sids) > 0 {
						realitySID, _ = sids[0].(string)
					}
				}
			}
		}
	}

	transportType := "tcp"
	wsPath := ""
	wsHost := serverSNI
	maxEarlyData := 0
	earlyDataHeaderName := ""

	if trMap, ok := ibMap["transport"].(map[string]any); ok {
		if tp, ok := trMap["type"].(string); ok {
			transportType = tp
		}
		if pth, ok := trMap["path"].(string); ok {
			wsPath = pth
		}
		if hdrs, ok := trMap["headers"].(map[string]any); ok {
			if h, ok := hdrs["Host"].(string); ok && h != "" {
				wsHost = h
			} else if h, ok := hdrs["host"].(string); ok && h != "" {
				wsHost = h
			}
		}
		if wsHost == "" {
			if h, ok := trMap["host"].(string); ok && h != "" {
				wsHost = h
			}
		}
		if edName, ok := trMap["early_data_header_name"].(string); ok {
			earlyDataHeaderName = edName
		}
		if edMax, ok := trMap["max_early_data"].(float64); ok {
			maxEarlyData = int(edMax)
		} else if edMaxInt, ok := trMap["max_early_data"].(int); ok {
			maxEarlyData = edMaxInt
		}
	}

	finalWsPath := wsPath
	if transportType == "ws" && wsPath != "" {
		if maxEarlyData > 0 && (earlyDataHeaderName == "Sec-WebSocket-Protocol" || earlyDataHeaderName == "") {
			sep := "?"
			if strings.Contains(finalWsPath, "?") {
				sep = "&"
			}
			finalWsPath = fmt.Sprintf("%s%sed=%d", finalWsPath, sep, maxEarlyData)
		}
	}

	tagLower := strings.ToLower(tag)
	isCdnTLS := !isReality && strings.ToLower(proto) == "vless" && (strings.Contains(tagLower, "cdn") || (transportType == "ws" && serverHasTLS))

	isArgoWs := !serverHasTLS && !isCdnTLS && (proto == "vmess" || (proto == "vless" && (transportType == "ws" || strings.Contains(tagLower, "argo")))) && wsHost != "" && net.ParseIP(wsHost) == nil
	if !isArgoWs && !serverHasTLS && !isCdnTLS && strings.Contains(tagLower, "argo") {
		// 尝试从 gateway_meta.json 或 tunnel_domain 补齐域名
		if sb.workDir != "" {
			metaPath := filepath.Join(sb.workDir, "gateway_meta.json")
			if b, err := os.ReadFile(metaPath); err == nil {
				var meta struct {
					Domain string `json:"domain"`
				}
				if json.Unmarshal(b, &meta) == nil && meta.Domain != "" {
					wsHost = strings.TrimSpace(meta.Domain)
					isArgoWs = true
				}
			}
			if !isArgoWs {
				domPath := filepath.Join(sb.workDir, "tunnel_domain")
				if b, err := os.ReadFile(domPath); err == nil {
					d := strings.TrimSpace(string(b))
					if d != "" && net.ParseIP(d) == nil {
						wsHost = d
						isArgoWs = true
					}
				}
			}
		}
	}
	if isArgoWs {
		serverSNI = wsHost
	} else if isCdnTLS && (serverSNI == "" || net.ParseIP(serverSNI) != nil || serverSNI == "127.0.0.1") && wsHost != "" && net.ParseIP(wsHost) == nil {
		serverSNI = wsHost
	}

	if len(addrs) == 0 {
		serverAddr := defaultHost
		serverPort := listenPort
		if isArgoWs {
			serverAddr = wsHost
			serverPort = 443
		} else if isCdnTLS {
			if wsHost != "" && net.ParseIP(wsHost) == nil {
				serverAddr = wsHost
			} else if serverSNI != "" && net.ParseIP(serverSNI) == nil {
				serverAddr = serverSNI
			}
			serverPort = listenPort
		}
		addrs = []NodeAddrItem{
			{
				Server:     serverAddr,
				ServerPort: serverPort,
				Remark:     "",
			},
		}
	}

	var links []string
	for _, rawItem := range addrs {
		defaultP := listenPort
		if isArgoWs {
			defaultP = 443
		}
		item := sanitizeNodeAddrItem(rawItem, defaultP)
		connectHost := strings.TrimSpace(item.Server)
		if connectHost == "" {
			connectHost = defaultHost
		}
		connectPort := item.ServerPort
		if connectPort <= 0 {
			if isArgoWs {
				connectPort = 443
			} else {
				connectPort = listenPort
			}
		}
		if connectPort <= 0 {
			continue
		}

		remark := baseRemark
		if item.Remark != "" {
			remark = fmt.Sprintf("%s - %s", baseRemark, item.Remark)
		}

		// 判定该节点是否启用 TLS 以及提取 SNI/uTLS/ALPN
		itemSNI := serverSNI
		itemInsecure := serverAllowInsecure
		itemFP := ""
		itemALPN := serverALPN
		itemHasTLS := false

		if isReality {
			itemHasTLS = true
			itemFP = "chrome"
		} else if tlsMap, ok := ibMap["tls"].(map[string]any); ok {
			if en, _ := tlsMap["enabled"].(bool); en {
				itemHasTLS = true
			}
			if utlsMap, ok := tlsMap["utls"].(map[string]any); ok {
				if fpVal, ok := utlsMap["fingerprint"].(string); ok && fpVal != "" {
					itemFP = fpVal
				}
			}
		}

		// 合并 item.TLS 中的属性（Argo 隧道 / CDN 优选）
		if item.TLS != nil {
			if en, ok := item.TLS["enabled"].(bool); ok && en {
				itemHasTLS = true
			}
			if sName, ok := item.TLS["server_name"].(string); ok && sName != "" {
				sName = strings.TrimSpace(sName)
				// 若当前节点是 Reality，SNI 只能是伪装域名，严禁使用任何 IP 地址
				if isReality {
					if net.ParseIP(sName) == nil && !strings.Contains(sName, ":") {
						itemSNI = sName
					}
				} else {
					itemSNI = sName
				}
			}
			if insec, ok := item.TLS["insecure"].(bool); ok && insec {
				itemInsecure = "1"
			}
			if alpnArr, ok := item.TLS["alpn"].([]any); ok && len(alpnArr) > 0 {
				var alist []string
				for _, a := range alpnArr {
					if as, ok := a.(string); ok {
						alist = append(alist, as)
					}
				}
				itemALPN = strings.Join(alist, ",")
			}
			if utlsMap, ok := item.TLS["utls"].(map[string]any); ok {
				if fpVal, ok := utlsMap["fingerprint"].(string); ok && fpVal != "" {
					itemFP = fpVal
				}
			}
		}

		// 端口是 443 时默认开启 TLS
		if connectPort == 443 {
			itemHasTLS = true
		}

		// 走 Argo 隧道时，只要连接端口不是纯明文 80，默认强制开启 TLS（与原 VMess 逻辑完全对齐）
		if isArgoWs && connectPort != 80 {
			itemHasTLS = true
		}

		// vless-cdn-tls 套 CDN 节点：强制启用 TLS、补齐默认 ALPN http/1.1，且保留真实端口
		if isCdnTLS {
			itemHasTLS = true
			if itemALPN == "" {
				itemALPN = "http/1.1"
			}
		}

		// 若开启了 TLS（或 Reality），且 itemFP 为空，默认对齐 s-ui 规范，赋予 "chrome"
		if itemHasTLS && itemFP == "" {
			itemFP = "chrome"
		}

		// SNI 兜底：若当前是 Argo 或 CDN-TLS 节点且 itemSNI 为空或为 IP，强制使用真实域名
		if (isArgoWs || isCdnTLS) && (itemSNI == "" || net.ParseIP(itemSNI) != nil || itemSNI == "127.0.0.1" || itemSNI == "0.0.0.0") {
			if wsHost != "" && net.ParseIP(wsHost) == nil {
				itemSNI = wsHost
			} else if serverSNI != "" && net.ParseIP(serverSNI) == nil {
				itemSNI = serverSNI
			}
		} else if itemSNI == "" || itemSNI == "127.0.0.1" || itemSNI == "0.0.0.0" {
			if wsHost != "" && net.ParseIP(wsHost) == nil {
				itemSNI = wsHost
			} else if net.ParseIP(connectHost) == nil && !strings.Contains(connectHost, ":") {
				itemSNI = connectHost
			}
		}

		switch strings.ToLower(proto) {
		case "vmess":
			vmessTLS := "tls"
			if !itemHasTLS || connectPort == 80 {
				vmessTLS = ""
			}
			vmessObj := map[string]any{
				"v":    "2",
				"ps":   remark,
				"add":  connectHost,
				"port": connectPort,
				"id":   uuidStr,
				"aid":  0,
				"net":  transportType,
				"type": "none",
				"host": wsHost,
				"path": finalWsPath,
				"tls":  vmessTLS,
				"sni":  itemSNI,
			}
			if vmessTLS == "tls" && itemFP != "" {
				vmessObj["fp"] = itemFP
			}
			if itemALPN != "" {
				vmessObj["alpn"] = itemALPN
			}
			b, _ := json.Marshal(vmessObj)
			links = append(links, "vmess://"+base64.StdEncoding.EncodeToString(b))

		case "vless":
			v := url.Values{}
			v.Set("encryption", "none")
			v.Set("type", transportType)

			actualHost := connectHost
			if isReality {
				v.Set("security", "reality")
				v.Set("sni", itemSNI)
				v.Set("fp", itemFP)
				if realityPBK != "" {
					v.Set("pbk", realityPBK)
				}
				if realitySID != "" {
					v.Set("sid", realitySID)
				}
				if flowStr != "" {
					v.Set("flow", flowStr)
				}
				// Reality 节点是直连节点，绝不能使用回环地址或隧道回源域名
				if actualHost == "" || actualHost == "127.0.0.1" || actualHost == "0.0.0.0" || (wsHost != "" && actualHost == wsHost) {
					if connIP := hostConnectIP(); connIP != "" {
						actualHost = connIP
					}
				}
			} else if itemHasTLS {
				v.Set("security", "tls")
				v.Set("sni", itemSNI)
				if itemFP != "" {
					v.Set("fp", itemFP)
				}
				if itemALPN != "" {
					v.Set("alpn", itemALPN)
				}
				if itemInsecure == "1" {
					v.Set("allowInsecure", "1")
				}
				if flowStr != "" && transportType == "tcp" {
					v.Set("flow", flowStr)
				}
			} else {
				v.Set("security", "none")
			}

			if transportType == "ws" && finalWsPath != "" {
				v.Set("path", finalWsPath)
				hostToSet := wsHost
				if hostToSet == "" {
					hostToSet = itemSNI
				}
				if hostToSet != "" && net.ParseIP(hostToSet) == nil {
					v.Set("host", hostToSet)
				}
			}

			link := fmt.Sprintf("vless://%s@%s:%d?%s#%s",
				uuidStr, formatURLHost(actualHost), connectPort, v.Encode(), url.PathEscape(remark))
			links = append(links, link)

		case "trojan":
			v := url.Values{}
			if itemHasTLS {
				v.Set("security", "tls")
				v.Set("sni", itemSNI)
				if itemFP != "" {
					v.Set("fp", itemFP)
				}
				if itemALPN != "" {
					v.Set("alpn", itemALPN)
				}
				if itemInsecure == "1" {
					v.Set("allowInsecure", "1")
				}
			} else {
				v.Set("security", "none")
			}
			v.Set("type", transportType)
			if transportType == "ws" && finalWsPath != "" {
				v.Set("path", finalWsPath)
				if wsHost != "" {
					v.Set("host", wsHost)
				}
			}
			link := fmt.Sprintf("trojan://%s@%s:%d?%s#%s",
				passStr, formatURLHost(connectHost), connectPort, v.Encode(), url.PathEscape(remark))
			links = append(links, link)

		case "tuic":
			authPart := uuidStr
			if passStr != "" && passStr != uuidStr {
				authPart += ":" + passStr
			}
			tuicALPN := "h3"
			if itemALPN != "" {
				tuicALPN = itemALPN
			}
			targetHost := connectHost
			targetSNI := itemSNI
			if targetHost == "" || targetHost == "127.0.0.1" || targetHost == "0.0.0.0" {
				if connIP := hostConnectIP(); connIP != "" {
					targetHost = connIP
				}
			} else if net.ParseIP(targetHost) == nil {
				if connIP := hostConnectIP(); connIP != "" {
					if targetSNI == "" || targetSNI == "127.0.0.1" || targetSNI == "0.0.0.0" {
						targetSNI = targetHost
					}
					targetHost = connIP
				}
			}
			tuicCC := "bbr"
			if ccVal, ok := ibMap["congestion_control"].(string); ok && strings.TrimSpace(ccVal) != "" {
				tuicCC = strings.TrimSpace(ccVal)
			}
			tuicQuery := fmt.Sprintf("congestion_control=%s&alpn=%s&sni=%s&allow_insecure=%s",
				url.QueryEscape(tuicCC), url.QueryEscape(tuicALPN), url.PathEscape(targetSNI), itemInsecure)
			if zeroRTT, ok := ibMap["zero_rtt_handshake"].(bool); ok && zeroRTT {
				tuicQuery += "&reduce_rtt=1"
			}
			link := fmt.Sprintf("tuic://%s@%s:%d?%s#%s",
				authPart, formatURLHost(targetHost), connectPort, tuicQuery, url.PathEscape(remark))
			links = append(links, link)

		case "hysteria2", "hy2":
			authPart := passStr
			if authPart == "" {
				authPart = uuidStr
			}
			targetHost := connectHost
			targetSNI := itemSNI
			if targetHost == "" || targetHost == "127.0.0.1" || targetHost == "0.0.0.0" {
				if connIP := hostConnectIP(); connIP != "" {
					targetHost = connIP
				}
			} else if net.ParseIP(targetHost) == nil {
				if connIP := hostConnectIP(); connIP != "" {
					if targetSNI == "" || targetSNI == "127.0.0.1" || targetSNI == "0.0.0.0" {
						targetSNI = targetHost
					}
					targetHost = connIP
				}
			}
			link := fmt.Sprintf("hysteria2://%s@%s:%d?sni=%s&insecure=%s#%s",
				authPart, formatURLHost(targetHost), connectPort, url.PathEscape(targetSNI), itemInsecure, url.PathEscape(remark))
			links = append(links, link)

		case "shadowsocks", "ss":
			method, _ := ibMap["method"].(string)
			if method == "" {
				method = "2022-blake3-aes-128-gcm"
			}
			auth := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%s:%s", method, passStr)))
			link := fmt.Sprintf("ss://%s@%s:%d#%s", auth, formatURLHost(connectHost), connectPort, url.PathEscape(remark))
			links = append(links, link)
		}
	}

	return links
}

// resolveTemplateInbound 安全解析模板节点，自动跳过 cloudflared 隧道等非代理入站并自适应存量偏移
func resolveTemplateInbound(inboundsRaw []any, templateID int) (map[string]any, int, error) {
	idx := (templateID / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return nil, -1, fmt.Errorf("指定的模板节点不存在 (ID: %d)", templateID)
	}
	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return nil, -1, fmt.Errorf("节点数据无效")
	}
	typ, _ := ibMap["type"].(string)
	tag, _ := ibMap["tag"].(string)
	if typ == "cloudflared" || tag == "cf-tunnel-in" || typ == "direct" || typ == "block" {
		if idx+1 < len(inboundsRaw) {
			if nextMap, ok := inboundsRaw[idx+1].(map[string]any); ok {
				nextType, _ := nextMap["type"].(string)
				nextTag, _ := nextMap["tag"].(string)
				if nextType != "cloudflared" && nextTag != "cf-tunnel-in" && nextType != "direct" && nextType != "block" {
					return nextMap, idx + 1, nil
				}
			}
		}
		return nil, -1, fmt.Errorf("指定的模板节点为非代理入站 (类型: %s)", typ)
	}
	return ibMap, idx, nil
}

// CloneToTunnels 派生分流节点至目标隧道
func (sb *SingBox) CloneToTunnels(templateID int, hosts []string, tunnels []*Tunnel) ([]int, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	ibMap, _, err := resolveTemplateInbound(inboundsRaw, templateID)
	if err != nil {
		return nil, err
	}

	usersRaw, _ := ibMap["users"].([]any)

	routeRaw, ok := cfg["route"].(map[string]any)
	if !ok {
		routeRaw = map[string]any{"final": "direct", "rules": []any{}}
		cfg["route"] = routeRaw
	}
	rulesRaw, _ := routeRaw["rules"].([]any)

	createdPorts := []int{}

	for _, host := range hosts {
		var targetTunnel *Tunnel
		for _, t := range tunnels {
			if t.Node.HostName == host || sanitizeTag(t.Node.HostName) == sanitizeTag(host) || strings.HasPrefix(t.Node.HostName, host) || strings.HasPrefix(host, t.Node.HostName) {
				targetTunnel = t
				break
			}
		}

		slot := 0
		region := ""
		poolType := ""
		clientRemark := ""
		if targetTunnel != nil {
			slot = targetTunnel.Slot
			region = targetTunnel.TargetRegion
			if region == "" {
				region = targetTunnel.Node.CountryCode
			}
			poolType = targetTunnel.TargetPoolType
			if poolType == "" {
				poolType = targetTunnel.IPType
			}
			clientRemark = formatTunnelExitRemark(targetTunnel)
		}

		if slot <= 0 {
			for _, b := range sb.loadBranchBindings() {
				if b.Host == host || sanitizeTag(b.Host) == sanitizeTag(host) {
					if b.Slot > 0 {
						slot = b.Slot
						break
					}
				}
			}
		}

		// 持久化保存分流绑定记录，重启或隧道切换时自动自愈
		sb.saveBranchBinding(branchBinding{
			TemplateID: templateID,
			Slot:       slot,
			Host:       host,
			Region:     region,
			PoolType:   poolType,
			Remark:     clientRemark,
		})

		hTag := sanitizeTag(host)
		clientName := fmt.Sprintf("soutu%d_s%d", templateID, slot)
		if slot <= 0 {
			clientName = fmt.Sprintf("soutu%d%s", templateID, hTag)
		}

		// 检查是否已存在该客户端
		exists := false
		for _, u := range usersRaw {
			if uMap, ok := u.(map[string]any); ok {
				if uMap["name"] == clientName {
					exists = true
					break
				}
			}
		}

		if !exists {
			var sampleUser map[string]any
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok {
					sampleUser = uMap
					break
				}
			}
			ibType, _ := ibMap["type"].(string)
			newClient := makeSingboxUser(ibType, clientName, sampleUser, slot)
			usersRaw = append(usersRaw, newClient)
		}

		// 添加或更新 route.rules 规则 (针对 clientName 精准匹配)
		outboundTag := "sout" + hTag
		ruleFound := false
		for _, r := range rulesRaw {
			if rMap, ok := r.(map[string]any); ok {
				if authUsers, ok := rMap["auth_user"].([]any); ok {
					for _, au := range authUsers {
						if au == clientName {
							rMap["outbound"] = outboundTag
							ruleFound = true
							break
						}
					}
				}
				if ruleFound {
					break
				}
			}
		}
		if !ruleFound {
			newRule := map[string]any{
				"auth_user": []any{clientName},
				"outbound":  outboundTag,
			}
			rulesRaw = append([]any{newRule}, rulesRaw...)
		}

		createdPorts = append(createdPorts, int(getFloat(ibMap["listen_port"])))
	}

	ibMap["users"] = usersRaw
	routeRaw["rules"] = rulesRaw

	// 同步当前隧道的 SOCKS5 出站
	sb.syncOutboundsInternal(cfg, tunnels)

	if err := sb.saveConfig(cfg); err != nil {
		return nil, err
	}

	invalidateInbounds()
	return createdPorts, nil
}

// Bind 绑定入站 tag 到指定 host
func (sb *SingBox) Bind(inboundTag string, hostname string, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	routeRaw, ok := cfg["route"].(map[string]any)
	if !ok {
		return fmt.Errorf("路由配置缺失")
	}
	rulesRaw, _ := routeRaw["rules"].([]any)

	outboundTag := "sout" + sanitizeTag(hostname)
	found := false
	for _, r := range rulesRaw {
		if rMap, ok := r.(map[string]any); ok {
			if authUsers, ok := rMap["auth_user"].([]any); ok {
				for _, u := range authUsers {
					if u == inboundTag {
						rMap["outbound"] = outboundTag
						found = true
						break
					}
				}
			}
		}
	}

	if !found {
		newRule := map[string]any{
			"auth_user": []any{inboundTag},
			"outbound":  outboundTag,
		}
		rulesRaw = append([]any{newRule}, rulesRaw...)
		routeRaw["rules"] = rulesRaw
	}

	sb.syncOutboundsInternal(cfg, tunnels)
	return sb.saveConfig(cfg)
}

// Rebind 重绑定旧主机到新隧道
func (sb *SingBox) Rebind(oldHost string, target *Tunnel, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	oldHostTag := sanitizeTag(oldHost)
	newHostTag := sanitizeTag(target.Node.HostName)
	newTag := "sout" + newHostTag

	// 1. 同步更新持久化绑定记录 (同时精准匹配该 host 或对应的 slot 分支，杜绝换节点导致孤儿)
	bindings := sb.loadBranchBindings()
	var matchedBindings []branchBinding
	for i := range bindings {
		matched := false
		if oldHost != "" && (bindings[i].Host == oldHost || sanitizeTag(bindings[i].Host) == oldHostTag) {
			matched = true
		}
		if !matched && target.Slot > 0 && bindings[i].Slot == target.Slot {
			matched = true
		}
		if matched {
			bindings[i].Host = target.Node.HostName
			bindings[i].Slot = target.Slot
			reg := target.TargetRegion
			if reg == "" {
				reg = target.Node.CountryCode
			}
			if reg != "" {
				bindings[i].Region = reg
			}
			pt := target.TargetPoolType
			if pt == "" {
				pt = target.IPType
			}
			if pt != "" {
				bindings[i].PoolType = pt
			}
			bindings[i].Remark = formatTunnelExitRemark(target)
			matchedBindings = append(matchedBindings, bindings[i])
		}
	}
	sb.saveAllBranchBindings(bindings)

	// 2. 节点轮换零震荡：绝不删除旧 Client，绝不重新生成 UUID！
	// 只需更新 route 规则中的 outboundTag 以及内存态 userRoutes 指针
	inboundsRaw, _ := cfg["inbounds"].([]any)
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw == nil {
		routeRaw = map[string]any{"final": "direct", "rules": []any{}}
		cfg["route"] = routeRaw
	}
	rulesRaw, _ := routeRaw["rules"].([]any)

	for _, b := range matchedBindings {
		ibMap, _, err := resolveTemplateInbound(inboundsRaw, b.TemplateID)
		if err != nil {
			continue
		}
		clientName := fmt.Sprintf("soutu%d_s%d", b.TemplateID, target.Slot)

		// 保证 inbounds 中拥有该 client（若没有才使用固化凭据补齐，已有则 100% 恒定不变）
		usersRaw, _ := ibMap["users"].([]any)
		userExists := false
		for _, u := range usersRaw {
			if uMap, ok := u.(map[string]any); ok && uMap["name"] == clientName {
				userExists = true
				break
			}
		}
		if !userExists {
			var sampleUser map[string]any
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok {
					sampleUser = uMap
					break
				}
			}
			ibType, _ := ibMap["type"].(string)
			newClient := makeSingboxUser(ibType, clientName, sampleUser, target.Slot)
			usersRaw = append(usersRaw, newClient)
			ibMap["users"] = usersRaw
		}

		// 仅更新 route 规则中的 outboundTag 指向新出口
		ruleExists := false
		for _, r := range rulesRaw {
			if rMap, ok := r.(map[string]any); ok {
				if authUsers, ok := rMap["auth_user"].([]any); ok {
					for _, au := range authUsers {
						if au == clientName {
							rMap["outbound"] = newTag
							ruleExists = true
							break
						}
					}
				}
			}
			if ruleExists {
				break
			}
		}
		if !ruleExists {
			rulesRaw = append([]any{map[string]any{
				"auth_user": []any{clientName},
				"outbound":  newTag,
			}}, rulesRaw...)
		}
	}
	routeRaw["rules"] = rulesRaw

	sb.syncOutboundsInternal(cfg, tunnels)
	invalidateInbounds()
	return sb.saveConfig(cfg)
}

// ResyncOutbound 重新同步特定隧道出站
func (sb *SingBox) ResyncOutbound(t *Tunnel, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.lastTunnels = tunnels

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	sb.syncOutboundsInternal(cfg, tunnels)
	return sb.saveConfig(cfg)
}

func (sb *SingBox) syncOutboundsInternal(cfg map[string]any, tunnels []*Tunnel) {
	outboundsRaw, _ := cfg["outbounds"].([]any)
	var newOutbounds []any

	// 保留非 sout 相关的基础出站 (如 direct, block, dns 等)
	for _, o := range outboundsRaw {
		if oMap, ok := o.(map[string]any); ok {
			tag, _ := oMap["tag"].(string)
			if !strings.HasPrefix(tag, "sout") {
				newOutbounds = append(newOutbounds, o)
			}
		}
	}

	// 收集当前活跃或存在的所有有效 sout 出口 tag
	validSoutTags := make(map[string]bool)
	for _, t := range tunnels {
		addValidTag := func(h string) {
			h = strings.TrimSpace(h)
			if h != "" {
				validSoutTags["sout"+sanitizeTag(h)] = true
				validSoutTags["sout"+h] = true
			}
		}
		addValidTag(t.Node.HostName)
		addValidTag(t.Node.IP)
		addValidTag(t.CustomHost)
		addValidTag(t.ExitIP)
		for _, part := range strings.Split(t.Node.HostName, "-") {
			if net.ParseIP(part) != nil {
				addValidTag(part)
			}
		}

		if t.Status != "up" {
			continue
		}
		cred := t.credential()
		obTag := "sout" + sanitizeTag(t.Node.HostName)
		ob := map[string]any{
			"type":        "socks",
			"tag":         obTag,
			"server":      "127.0.0.1",
			"server_port": t.Port,
			"version":     "5",
		}
		if cred.User != "" && cred.Pass != "" {
			ob["username"] = cred.User
			ob["password"] = cred.Pass
		}
		newOutbounds = append(newOutbounds, ob)
	}

	// 关键保护：持久化绑定中记录的所有 host 均视为有效出站，绝对不能在换节点过渡期间作为孤儿丢弃
	bindings := sb.loadBranchBindings()
	for _, b := range bindings {
		if b.Host != "" {
			validSoutTags["sout"+sanitizeTag(b.Host)] = true
			validSoutTags["sout"+b.Host] = true
		}
	}

	cfg["outbounds"] = newOutbounds

	// 孤儿分流清理与自愈：
	// 如果某条路由规则指向的 outbound 为 "sout" 开头，但不在任何有效隧道及持久化绑定中，说明该出口已被彻底删除
	orphanUsers := make(map[string]bool)
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw == nil {
		routeRaw = map[string]any{"rules": []any{}}
		cfg["route"] = routeRaw
	}

	// 全局前置链式出站自适应：
	// 若存在已激活且运行中的全局前置链隧道 (例如 WARP)，基础直连默认路由 (route.final) 自动重定向至该前置链 SOCKS5 出站 (vps→warp→目标网站)；
	// 若未开启前置链或已取消，恢复默认 "direct" 直连原生出站。
	var chainTunnel *Tunnel
	for _, t := range tunnels {
		if t.IsChainUpstream && t.Status == "up" {
			chainTunnel = t
			break
		}
	}
	if chainTunnel != nil {
		routeRaw["final"] = "sout" + sanitizeTag(chainTunnel.Node.HostName)
	} else {
		routeRaw["final"] = "direct"
	}

	rulesRaw, _ := routeRaw["rules"].([]any)
	var keptRules []any
	for _, r := range rulesRaw {
		if rMap, ok := r.(map[string]any); ok {
			ob, _ := rMap["outbound"].(string)
			if strings.HasPrefix(ob, "sout") && !validSoutTags[ob] {
				// 孤儿规则：收集待清理的用户
				if authUsers, ok := rMap["auth_user"].([]any); ok {
					for _, u := range authUsers {
						if uStr, ok := u.(string); ok {
							orphanUsers[uStr] = true
						}
					}
				}
				continue // 丢弃孤儿路由规则
			}
		}
		keptRules = append(keptRules, r)
	}
	routeRaw["rules"] = ensureSingBoxRouteRules(keptRules, extractConfigEndpointTags(cfg), extractConfigInboundTags(cfg))

	// 建立有效用户路由映射
	validRoutedUsers := make(map[string]bool)
	if routeRaw != nil {
		if rulesRaw, ok := routeRaw["rules"].([]any); ok {
			for _, r := range rulesRaw {
				if rMap, ok := r.(map[string]any); ok {
					if authUsers, ok := rMap["auth_user"].([]any); ok {
						for _, u := range authUsers {
							if uStr, ok := u.(string); ok {
								validRoutedUsers[uStr] = true
							}
						}
					}
				}
			}
		}
	}

	// 从 inbounds 中彻底剔除孤儿用户（被判为孤儿、或者以 soutu 开头却没有对应有效路由规则的用户）
	inboundsRaw, _ := cfg["inbounds"].([]any)
	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			usersRaw, hasUsers := ibMap["users"].([]any)
			if !hasUsers || usersRaw == nil {
				continue
			}
			var keptUsers []any
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok {
					uName, _ := uMap["name"].(string)
					if orphanUsers[uName] {
						continue
					}
					// 如果是分流分支用户 soutu...，但没有任何指向它的有效路由，说明已无对应出口，作为孤儿清理
					if strings.HasPrefix(uName, "soutu") && !validRoutedUsers[uName] {
						continue
					}
					keptUsers = append(keptUsers, u)
				}
			}
			ibMap["users"] = keptUsers
		}
	}
}

// DeleteInbounds 删除指定入站或其派生的 Client
func (sb *SingBox) DeleteInbounds(ids []int, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	routeRaw, _ := cfg["route"].(map[string]any)

	for _, id := range ids {
		ibMap, tplIdx, err := resolveTemplateInbound(inboundsRaw, id)
		if err != nil {
			continue
		}

		if id%1000 > 0 {
			// 精准删除特定 Client 分流分支
			cIdx := (id % 1000) - 1
			if ok := true; ok {
				usersRaw, _ := ibMap["users"].([]any)
				if cIdx >= 0 && cIdx < len(usersRaw) {
					delUser, _ := usersRaw[cIdx].(map[string]any)
					delName, _ := delUser["name"].(string)

					// 移除该 user
					usersRaw = append(usersRaw[:cIdx], usersRaw[cIdx+1:]...)
					ibMap["users"] = usersRaw

					// 从 route.rules 移除对应规则
					if routeRaw != nil {
						rulesRaw, _ := routeRaw["rules"].([]any)
						var keptRules []any
						for _, r := range rulesRaw {
							if rMap, ok := r.(map[string]any); ok {
								authUsers, _ := rMap["auth_user"].([]any)
								match := false
								for _, au := range authUsers {
									if au == delName {
										match = true
										break
									}
								}
								if !match {
									keptRules = append(keptRules, r)
								}
							}
						}
						routeRaw["rules"] = keptRules
					}

					// 清理持久化绑定记录 (提取特定 client 关联的 hostTag 与 slot 进行精准清理)
					prefix := fmt.Sprintf("soutu%d", (tplIdx+1)*1000)
					delHostTag := strings.TrimPrefix(delName, prefix)
					slot := parseSlotFromClientName(delName)
					sb.removeBranchBinding((tplIdx+1)*1000, delHostTag, slot)
					removeBranchBinding(sb.workDir, (tplIdx+1)*1000, delHostTag, slot)
				}
			}
		}
	}

	// 处理母入站整体删除（连带清理下属分支路由/绑定/状态并重映射后续存活入站索引）
	baseDeleteSet := make(map[int]bool)
	for _, id := range ids {
		if id%1000 == 0 {
			baseDeleteSet[id] = true
		}
	}
	if len(baseDeleteSet) > 0 {
		sb.deleteBaseInboundsLocked(cfg, baseDeleteSet)
	}

	sb.syncOutboundsInternal(cfg, tunnels)
	return sb.saveConfig(cfg)
}

// deleteBaseInboundsLocked 删除一个或多个母入站，同时清理其分流分支路由/绑定/地址/开关状态，
// 并对因数组前移而 baseID 发生变化的存活母入站完成无损重映射，避免孤儿规则或索引错位。
func (sb *SingBox) deleteBaseInboundsLocked(cfg map[string]any, baseDeleteSet map[int]bool) int {
	inboundsRaw, _ := cfg["inbounds"].([]any)
	routeRaw, _ := cfg["route"].(map[string]any)

	var remainingInbounds []any
	var deletedTags []string
	deletedPorts := make(map[string]int)
	deletedUsers := make(map[string]bool)
	remappedIDs := make(map[int]int)       // oldBaseID -> newBaseID
	renamedUsers := make(map[string]string) // oldUserName -> newUserName
	removedBranches := 0

	for idx, ib := range inboundsRaw {
		oldBaseID := (idx + 1) * 1000
		if baseDeleteSet[oldBaseID] {
			if ibMap, ok := ib.(map[string]any); ok {
				tag, _ := ibMap["tag"].(string)
				port := int(getFloat(ibMap["listen_port"]))
				if tag != "" {
					deletedTags = append(deletedTags, tag)
					deletedPorts[tag] = port
				}
				if usersRaw, ok := ibMap["users"].([]any); ok {
					for _, uRaw := range usersRaw {
						if uMap, ok := uRaw.(map[string]any); ok {
							if uName, _ := uMap["name"].(string); isSplitUser(uName) {
								deletedUsers[uName] = true
								removedBranches++
							}
						}
					}
				}
			}
			continue
		}

		newBaseID := (len(remainingInbounds) + 1) * 1000
		if newBaseID != oldBaseID {
			remappedIDs[oldBaseID] = newBaseID
			if ibMap, ok := ib.(map[string]any); ok {
				oldPrefix := fmt.Sprintf("soutu%d", oldBaseID)
				newPrefix := fmt.Sprintf("soutu%d", newBaseID)
				if usersRaw, ok := ibMap["users"].([]any); ok {
					for _, uRaw := range usersRaw {
						if uMap, ok := uRaw.(map[string]any); ok {
							if uName, _ := uMap["name"].(string); strings.HasPrefix(uName, oldPrefix) {
								rest := strings.TrimPrefix(uName, oldPrefix)
								if rest == "" || rest[0] < '0' || rest[0] > '9' {
									newName := newPrefix + rest
									uMap["name"] = newName
									renamedUsers[uName] = newName
								}
							}
						}
					}
				}
			}
		}
		remainingInbounds = append(remainingInbounds, ib)
	}

	cfg["inbounds"] = remainingInbounds

	// 同步清理被删母入站的分支路由，并重映射前移存活入站的分支路由（先删后改，杜绝冲突）
	if routeRaw != nil && (len(deletedUsers) > 0 || len(renamedUsers) > 0) {
		rulesRaw, _ := routeRaw["rules"].([]any)
		var keptRules []any
		for _, r := range rulesRaw {
			rMap, ok := r.(map[string]any)
			if !ok {
				keptRules = append(keptRules, r)
				continue
			}
			authUsers, hasAuth := rMap["auth_user"].([]any)
			if !hasAuth {
				keptRules = append(keptRules, r)
				continue
			}
			var nextAuth []any
			for _, au := range authUsers {
				uStr, ok := au.(string)
				if !ok || uStr == "" {
					continue
				}
				if deletedUsers[uStr] {
					continue
				}
				if newName, ok := renamedUsers[uStr]; ok {
					uStr = newName
				}
				nextAuth = append(nextAuth, uStr)
			}
			if len(nextAuth) > 0 {
				rMap["auth_user"] = nextAuth
				keptRules = append(keptRules, rMap)
			}
		}
		routeRaw["rules"] = keptRules
	}

	// 更新持久化分流绑定：移除被删母入站，重映射前移存活入站的 TemplateID
	bindings := sb.loadBranchBindings()
	if len(bindings) > 0 {
		var updatedBindings []branchBinding
		for _, b := range bindings {
			if baseDeleteSet[b.TemplateID] {
				continue
			}
			if newID, ok := remappedIDs[b.TemplateID]; ok {
				b.TemplateID = newID
			}
			updatedBindings = append(updatedBindings, b)
		}
		sb.saveAllBranchBindings(updatedBindings)
	}
	for oldID := range baseDeleteSet {
		removeBranchBinding(sb.workDir, oldID, "", 0)
	}

	// 清理 singbox_inbound_addrs.json 与 disabled_branches.json
	if len(deletedTags) > 0 {
		rawAddrs := sb.loadRawInboundAddrs()
		addrsChanged := false
		for _, dt := range deletedTags {
			if _, exists := rawAddrs[dt]; exists {
				delete(rawAddrs, dt)
				addrsChanged = true
			}
			clearBranchTogglesByBaseTag(dt, deletedPorts[dt])
		}
		if addrsChanged {
			sb.saveRawInboundAddrs(rawAddrs)
		}
	}

	return removedBranches
}

// DeleteCdnTLSInbound 严格校验并删除单个 vless-cdn-tls 母节点及其关联分流分支与状态，然后热重载生效
func (sb *SingBox) DeleteCdnTLSInbound(id int, tunnels []*Tunnel) (*DeleteCdnTLSNodeResult, int, error) {
	if id <= 0 || id%1000 != 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("无效的节点 ID: %d", id)
	}

	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (id / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return nil, http.StatusNotFound, fmt.Errorf("节点不存在 (ID: %d)", id)
	}
	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return nil, http.StatusNotFound, fmt.Errorf("节点配置无效 (ID: %d)", id)
	}

	tag, _ := ibMap["tag"].(string)
	port := int(getFloat(ibMap["listen_port"]))
	if !isSingBoxCdnTLSInboundMap(ibMap) {
		return nil, http.StatusForbidden, fmt.Errorf("仅允许删除 vless-cdn-tls 类型的节点，禁止删除基础节点 (%s)", tag)
	}

	removedBranches := sb.deleteBaseInboundsLocked(cfg, map[int]bool{id: true})
	sb.syncOutboundsInternal(cfg, tunnels)
	if err := sb.saveConfig(cfg); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("保存并重载 sing-box 配置失败: %w", err)
	}
	invalidateInbounds()

	return &DeleteCdnTLSNodeResult{
		ID:              id,
		Tag:             tag,
		Port:            port,
		RemovedBranches: removedBranches,
	}, http.StatusOK, nil
}

// DeleteBranchesByHost 删除绑定到指定主机的分流分支
func (sb *SingBox) DeleteBranchesByHost(host string, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	hClean := strings.TrimSpace(host)
	if hClean == "" {
		return nil
	}
	hTag := sanitizeTag(hClean)

	targetTags := map[string]bool{
		"sout" + hTag:   true,
		"sout" + hClean: true,
	}

	// 尝试从 host 中提取 IPv4 地址
	for _, part := range strings.Split(hClean, "-") {
		part = strings.TrimSpace(part)
		if net.ParseIP(part) != nil {
			targetTags["sout"+sanitizeTag(part)] = true
		}
	}

	// 1. 查找所有指向被删除 outbound 的 auth_user 并移除对应路由规则
	targetUsers := make(map[string]bool)
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw != nil {
		rulesRaw, _ := routeRaw["rules"].([]any)
		var keptRules []any
		for _, r := range rulesRaw {
			if rMap, ok := r.(map[string]any); ok {
				ob, _ := rMap["outbound"].(string)
				if targetTags[ob] {
					if authUsers, ok := rMap["auth_user"].([]any); ok {
						for _, u := range authUsers {
							if uStr, ok := u.(string); ok {
								targetUsers[uStr] = true
							}
						}
					}
				} else {
					keptRules = append(keptRules, r)
				}
			}
		}
		routeRaw["rules"] = keptRules
	}

	// 2. 从所有 inbounds 的 users 列表中移除这些分流用户
	inboundsRaw, _ := cfg["inbounds"].([]any)
	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			usersRaw, hasUsers := ibMap["users"].([]any)
			if !hasUsers || usersRaw == nil {
				continue
			}
			var keptUsers []any
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok {
					uName, _ := uMap["name"].(string)
					// 如果命中 targetUsers，或者为 soutu 分流用户且包含 hTag
					if targetUsers[uName] || (strings.HasPrefix(uName, "soutu") && hTag != "" && strings.Contains(uName, hTag)) {
						continue
					}
					keptUsers = append(keptUsers, u)
				}
			}
			ibMap["users"] = keptUsers
		}
	}

	sb.removeBranchBinding(0, hClean, 0)
	sb.removeBranchBinding(0, hTag, 0)
	removeBranchBinding(sb.workDir, 0, hClean, 0)
	removeBranchBinding(sb.workDir, 0, hTag, 0)

	sb.syncOutboundsInternal(cfg, tunnels)
	invalidateInbounds()
	return sb.saveConfig(cfg)
}

// DeleteBranchesBySlot 当出口槽位被删除/停止时，级联删除绑定到该槽位上的所有分流分支客户端及路由规则，彻底杜绝自愈残留
func (sb *SingBox) DeleteBranchesBySlot(slot int, tunnels []*Tunnel) error {
	if slot <= 0 {
		return nil
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	slotSuffix := fmt.Sprintf("_s%d", slot)
	targetUsers := make(map[string]bool)

	// 先扫描所有 inbounds 收集匹配该 slot 的所有 Client 名称
	inboundsRaw, _ := cfg["inbounds"].([]any)
	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			if usersRaw, ok := ibMap["users"].([]any); ok {
				for _, u := range usersRaw {
					if uMap, ok := u.(map[string]any); ok {
						if uName, ok := uMap["name"].(string); ok && uName != "" {
							if strings.HasSuffix(uName, slotSuffix) || parseSlotFromClientName(uName) == slot {
								targetUsers[uName] = true
							}
						}
					}
				}
			}
		}
	}

	// 1. 从 route.rules 中完全移除包含属于该 slot 的分流路由
	routeRaw, _ := cfg["route"].(map[string]any)
	if routeRaw != nil {
		rulesRaw, _ := routeRaw["rules"].([]any)
		var keptRules []any
		for _, r := range rulesRaw {
			if rMap, ok := r.(map[string]any); ok {
				if authUsers, ok := rMap["auth_user"].([]any); ok {
					var keptAuth []any
					for _, au := range authUsers {
						if uStr, ok := au.(string); ok {
							if targetUsers[uStr] || strings.HasSuffix(uStr, slotSuffix) || parseSlotFromClientName(uStr) == slot {
								targetUsers[uStr] = true
							} else {
								keptAuth = append(keptAuth, au)
							}
						}
					}
					if len(keptAuth) > 0 {
						rMap["auth_user"] = keptAuth
						keptRules = append(keptRules, r)
					}
				} else {
					keptRules = append(keptRules, r)
				}
			}
		}
		routeRaw["rules"] = keptRules
	}

	// 2. 从所有 inbounds 中移除属于该 slot 的 Client
	for _, ib := range inboundsRaw {
		if ibMap, ok := ib.(map[string]any); ok {
			usersRaw, hasUsers := ibMap["users"].([]any)
			if !hasUsers || usersRaw == nil {
				continue
			}
			var keptUsers []any
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok {
					uName, _ := uMap["name"].(string)
					if targetUsers[uName] || strings.HasSuffix(uName, slotSuffix) || parseSlotFromClientName(uName) == slot {
						continue
					}
					keptUsers = append(keptUsers, u)
				}
			}
			ibMap["users"] = keptUsers
		}
	}

	// 3. 彻底从持久化文件中擦除该 slot 的所有分流绑定
	sb.removeBranchBinding(0, "", slot)
	removeBranchBinding(sb.workDir, 0, "", slot)

	sb.syncOutboundsInternal(cfg, tunnels)
	invalidateInbounds()
	return sb.saveConfig(cfg)
}

// CreateInbound 创建新的入站节点
func (sb *SingBox) CreateInbound(spec NewInboundSpec, tunnels []*Tunnel) (*CreatedInbound, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)

	port := spec.Port
	if port == 0 {
		port = 10000 + len(inboundsRaw) + 1
	}

	tag := spec.Remark
	if tag == "" {
		tag = fmt.Sprintf("%s-%d", spec.Protocol, port)
	}

	newIb := map[string]any{
		"type":        spec.Protocol,
		"tag":         tag,
		"listen":      "::",
		"listen_port": port,
	}

	defaultUser := makeSingboxUser(spec.Protocol, "default", nil)
	if spec.Protocol == "vless" && spec.Security == "reality" {
		defaultUser["flow"] = "xtls-rprx-vision"
	}
	newIb["users"] = []any{defaultUser}

	if spec.Protocol == "tuic" {
		newIb["congestion_control"] = "bbr"
	} else if spec.Protocol == "hysteria2" {
		newIb["ignore_client_bandwidth"] = true
	}

	if spec.Security == "tls" || spec.Security == "reality" {
		tlsMap := map[string]any{
			"enabled": true,
		}
		if spec.ServerName != "" {
			tlsMap["server_name"] = spec.ServerName
		}
		if spec.CertFile != "" {
			tlsMap["certificate_path"] = spec.CertFile
		}
		if spec.KeyFile != "" {
			tlsMap["key_path"] = spec.KeyFile
		}
		if spec.Protocol == "tuic" || spec.Protocol == "hysteria2" {
			tlsMap["alpn"] = []string{"h3"}
		}
		newIb["tls"] = tlsMap
	}

	if spec.Network != "" && spec.Network != "tcp" {
		tr := map[string]any{
			"type": spec.Network,
			"path": spec.Path,
		}
		if spec.Network == "ws" {
			tr["early_data_header_name"] = "Sec-WebSocket-Protocol"
			tr["max_early_data"] = 2560
			if spec.ServerName != "" {
				tr["headers"] = map[string]any{
					"Host": spec.ServerName,
				}
			}
		}
		newIb["transport"] = tr
	}

	cfg["inbounds"] = append(inboundsRaw, newIb)
	if err := sb.saveConfig(cfg); err != nil {
		return nil, err
	}

	newID := len(inboundsRaw) * 1000
	return &CreatedInbound{
		ID:       newID,
		Port:     port,
		Protocol: spec.Protocol,
		Remark:   tag,
		Network:  spec.Network,
		Security: spec.Security,
	}, nil
}

func (sb *SingBox) UpdateInbound(id int, patch InboundPatch, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (id / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return fmt.Errorf("节点不存在")
	}

	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return fmt.Errorf("节点配置无效")
	}

	if patch.Port != nil && *patch.Port > 0 {
		ibMap["listen_port"] = *patch.Port
	}
	if patch.Remark != nil && *patch.Remark != "" {
		ibMap["tag"] = *patch.Remark
	}

	return sb.saveConfig(cfg)
}

func (sb *SingBox) NodeDetail(id int) (*NodeDetailInfo, error) {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return nil, err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (id / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return nil, fmt.Errorf("节点不存在")
	}

	ibMap, _ := inboundsRaw[idx].(map[string]any)
	proto, _ := ibMap["type"].(string)
	tag, _ := ibMap["tag"].(string)
	if proto == "cloudflared" || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
		return nil, fmt.Errorf("该入站为底层隧道流量入口，非普通业务节点")
	}
	port := int(getFloat(ibMap["listen_port"]))
	listen, _ := ibMap["listen"].(string)

	serverHasTLS := false
	isReality := false
	isWS := false
	tlsEnabled := false
	sni := ""

	// 1. 服务端本身是否配置了证书或 Reality (由服务端直接做 TLS 终结)
	if tlsMap, ok := ibMap["tls"].(map[string]any); ok && tlsMap != nil {
		if en, _ := tlsMap["enabled"].(bool); en {
			tlsEnabled = true
			sni, _ = tlsMap["server_name"].(string)
			if _, hasCert := tlsMap["certificate_path"]; hasCert {
				serverHasTLS = true
			}
			if rMap, hasR := tlsMap["reality"].(map[string]any); hasR && rMap != nil {
				if rEn, _ := rMap["enabled"].(bool); rEn {
					serverHasTLS = true
					isReality = true
				}
			}
		}
	}

	// 2. 读取原始的客户端连接配置 (从 singbox_inbound_addrs.json)
	rawAddrsMap := sb.loadRawInboundAddrs()
	rawItems := rawAddrsMap[tag]
	if len(rawItems) > 0 {
		for _, rawItem := range rawItems {
			if tlsObj, ok := rawItem["tls"].(map[string]any); ok && tlsObj != nil {
				if en, ok := tlsObj["enabled"].(bool); ok && en {
					tlsEnabled = true
					if sni == "" {
						if s, ok := tlsObj["server_name"].(string); ok && s != "" {
							sni = s
						}
					}
					break
				}
			}
		}
	}

	// 3. 从 transport 传输层中提取 Host 作为 SNI 兜底
	if trMap, ok := ibMap["transport"].(map[string]any); ok && trMap != nil {
		if tp, _ := trMap["type"].(string); strings.ToLower(tp) == "ws" {
			isWS = true
		}
		if hdrs, ok := trMap["headers"].(map[string]any); ok && hdrs != nil {
			if h, ok := hdrs["Host"].(string); ok && h != "" {
				if sni == "" {
					sni = h
				}
				if listen == "127.0.0.1" && net.ParseIP(h) == nil {
					tlsEnabled = true
				}
			}
		}
	}

	protoLower := strings.ToLower(proto)
	tagLower := strings.ToLower(tag)
	if strings.Contains(tagLower, "reality") {
		isReality = true
	}
	isCdnTLS := !isReality && protoLower == "vless" && (strings.Contains(tagLower, "cdn") || (isWS && serverHasTLS))

	// 4. 组装标准 addrs 列表
	addrsMap := sb.loadInboundAddrs()
	addrs := addrsMap[tag]
	if addrs == nil {
		addrs = []NodeAddrItem{}
	}

	// 若未记录 addrs，自动根据节点类型回显连接地址
	// 双栈处理：本机有公网 IPv4 / IPv6 就分别回显；只有一个就只回显那一个；都没有则留空
	if len(addrs) == 0 {
		if isCdnTLS && sni != "" && port > 0 {
			// VLESS-CDN-TLS 节点：客户端默认连 CDN 域名 + 监听端口
			addrs = append(addrs, NodeAddrItem{
				Server:     sni,
				ServerPort: port,
			})
		} else if sni != "" && listen == "127.0.0.1" {
			// 隧道/Argo 节点：客户端应连隧道域名
			addrs = append(addrs, NodeAddrItem{
				Server:     sni,
				ServerPort: 443,
			})
		} else if port > 0 {
			// 直连公网节点（TUIC、Hysteria2、Reality 等）：仅在无任何记录时根据网络模式提供初始默认回显
			mode := detectNetworkMode()
			v4 := hostPublicIP()
			v6 := hostPublicIPv6()
			if v4 == "" && v6 == "" && sni != "" && net.ParseIP(sni) == nil {
				v4 = sni
			}
			if mode == "ipv6_only" {
				if v6 != "" {
					addrs = append(addrs, NodeAddrItem{Server: v6, ServerPort: port})
				}
			} else if mode == "dual_stack" {
				if v4 != "" {
					addrs = append(addrs, NodeAddrItem{Server: v4, ServerPort: port})
				}
				if v6 != "" {
					addrs = append(addrs, NodeAddrItem{Server: v6, ServerPort: port})
				}
			} else {
				if v4 != "" {
					addrs = append(addrs, NodeAddrItem{Server: v4, ServerPort: port})
				}
			}
		}
	}

	// 若 addrs 包含 443/8443 端口或域名，且未判定为 TLS，自动联动为开启客户端 TLS
	if !tlsEnabled && len(addrs) > 0 {
		for _, a := range addrs {
			if a.ServerPort == 443 || a.ServerPort == 8443 {
				tlsEnabled = true
				if sni == "" && net.ParseIP(a.Server) == nil {
					sni = a.Server
				}
				break
			}
		}
	}

	if tlsEnabled && sni == "" {
		for _, a := range addrs {
			if a.Server != "" && net.ParseIP(a.Server) == nil {
				sni = a.Server
				break
			}
		}
	}

	certDom := ""
	certFile := ""
	keyFile := ""
	certType := ""
	isTuicHy2 := false
	if protoLower == "tuic" || protoLower == "hysteria2" || protoLower == "hy2" ||
		strings.Contains(tagLower, "tuic") || strings.Contains(tagLower, "hy2") || strings.Contains(tagLower, "hysteria") {
		isTuicHy2 = true
	}

	if tlsMap, ok := ibMap["tls"].(map[string]any); ok && tlsMap != nil {
		if cp, ok := tlsMap["certificate_path"].(string); ok && cp != "" {
			certFile = cp
			if isSelfSignedCertPath(cp) {
				certType = "self_signed"
			} else if isACMECertPath(cp) {
				certType = "acme"
			} else {
				certType = "custom"
			}
		}
		if kp, ok := tlsMap["key_path"].(string); ok && kp != "" {
			keyFile = kp
		}
		if sn, ok := tlsMap["server_name"].(string); ok && sn != "" {
			certDom = sn
		}
	}
	if certDom == "" && sni != "" {
		certDom = sni
	}

	dynamicLoopback := (port == 0 && (listen == "127.0.0.1" || listen == "::1"))
	runtimePort := 0
	if port <= 0 {
		if eng := getEmbeddedEngine(); eng != nil {
			runtimePort = eng.GetBoundPort(tag)
		}
	}

	return &NodeDetailInfo{
		ID:              id,
		Name:            tag,
		Protocol:        proto,
		Listen:          listen,
		ListenPort:      port,
		DynamicLoopback: dynamicLoopback,
		RuntimePort:     runtimePort,
		TLSEnabled:      tlsEnabled,
		SNI:            sni,
		ServerHasTLS:   serverHasTLS,
		IsTuicHy2:      isTuicHy2,
		IsReality:      isReality,
		IsCdnTLS:       isCdnTLS,
		CertDomain:     certDom,
		CertFile:       certFile,
		KeyFile:        keyFile,
		CertType:       certType,
		AvailableCerts: GetAllCerts(),
		Addrs:          addrs,
	}, nil
}

func (sb *SingBox) UpdateNodeConfig(id int, listen string, listenPort int, addrs []NodeAddrItem, tlsEnabled bool, sni string, tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (id / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return fmt.Errorf("节点不存在")
	}

	ibMap, _ := inboundsRaw[idx].(map[string]any)
	proto, _ := ibMap["type"].(string)
	tag, _ := ibMap["tag"].(string)
	if proto == "cloudflared" || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
		return fmt.Errorf("禁止修改底层隧道入口配置")
	}

	origIbJSON, _ := json.Marshal(ibMap)

	if listen != "" {
		ibMap["listen"] = listen
	}
	if listen == "127.0.0.1" && listenPort == 0 {
		ibMap["listen_port"] = float64(0)
	} else if listenPort > 0 {
		ibMap["listen_port"] = float64(listenPort)
	}

	sni = strings.TrimSpace(sni)

	protoLower := strings.ToLower(proto)
	tagLower := strings.ToLower(tag)
	isWSInbound := false
	if trMap, ok := ibMap["transport"].(map[string]any); ok && trMap != nil {
		if tp, _ := trMap["type"].(string); strings.ToLower(tp) == "ws" {
			isWSInbound = true
		}
	}
	isRealityInbound := strings.Contains(tagLower, "reality")
	serverCertTLS := false
	serverCertSelfSigned := false
	if tlsMap, ok := ibMap["tls"].(map[string]any); ok && tlsMap != nil {
		if rMap, ok := tlsMap["reality"].(map[string]any); ok && rMap != nil {
			if rEn, _ := rMap["enabled"].(bool); rEn {
				isRealityInbound = true
			}
		}
		if cp, _ := tlsMap["certificate_path"].(string); cp != "" {
			serverCertTLS = true
			serverCertSelfSigned = isSelfSignedCertPath(cp)
		}
	}
	isCdnTLS := !isRealityInbound && protoLower == "vless" && (strings.Contains(tagLower, "cdn") || (isWSInbound && serverCertTLS))
	if isCdnTLS {
		tlsEnabled = true
	}

	// 若服务端原本有 tls 配置（如 Reality 或证书）
	if tlsMap, ok := ibMap["tls"].(map[string]any); ok && tlsMap != nil && len(tlsMap) > 0 {
		tlsMap["enabled"] = tlsEnabled
		if sni != "" {
			tlsMap["server_name"] = sni
		}
		if protoLower == "tuic" || protoLower == "hysteria2" {
			if _, hasALPN := tlsMap["alpn"]; !hasALPN {
				tlsMap["alpn"] = []string{"h3"}
			}
		} else if isCdnTLS {
			tlsMap["alpn"] = []string{"http/1.1"}
		}
		ibMap["tls"] = tlsMap
	}

	// 同步更新 transport.headers.Host 以及 WebSocket 早期数据加速
	if trMap, ok := ibMap["transport"].(map[string]any); ok && trMap != nil {
		if tp, _ := trMap["type"].(string); tp == "ws" {
			if _, hasED := trMap["early_data_header_name"]; !hasED {
				trMap["early_data_header_name"] = "Sec-WebSocket-Protocol"
				trMap["max_early_data"] = 2560
			}
		}
		if hdrs, ok := trMap["headers"].(map[string]any); ok && hdrs != nil {
			if sni != "" {
				hdrs["Host"] = sni
			}
		}
	}

	newIbJSON, _ := json.Marshal(ibMap)
	serverChanged := !bytes.Equal(origIbJSON, newIbJSON)

	// 持久化保存包含客户端 TLS 的完整 addrs 元数据
	rawAddrsMap := sb.loadRawInboundAddrs()
	var newRawItems []map[string]any
	for _, a := range addrs {
		sp := a.ServerPort
		if sp <= 0 {
			if tlsEnabled || listenPort <= 0 {
				sp = 443
			} else {
				sp = listenPort
			}
		}
		item := map[string]any{
			"server":      a.Server,
			"server_port": sp,
		}
		if a.Remark != "" {
			item["remark"] = a.Remark
		}
		if tlsEnabled {
			targetSNI := sni
			if targetSNI == "" && net.ParseIP(a.Server) == nil && !strings.Contains(a.Server, ":") {
				targetSNI = a.Server
			}
			insecureVal := false
			if (protoLower == "tuic" || protoLower == "hysteria2" || protoLower == "hy2") && serverCertSelfSigned {
				insecureVal = true
			}
			tlsObj := map[string]any{
				"enabled":     true,
				"server_name": targetSNI,
				"insecure":    insecureVal,
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			}
			if isCdnTLS {
				tlsObj["alpn"] = []string{"http/1.1"}
			}
			item["tls"] = tlsObj
		}
		newRawItems = append(newRawItems, item)
	}
	rawAddrsMap[tag] = newRawItems

	_ = os.MkdirAll(sb.workDir, 0755)
	b, _ := json.MarshalIndent(rawAddrsMap, "", "  ")
	_ = os.WriteFile(sb.addrsFilePath(), b, 0644)

	invalidateInbounds()

	// 若服务端核心配置无任何实质改动（纯优选域名/IP/备注更新），跳过 sing-box check 与重启
	if !serverChanged {
		return nil
	}

	return sb.saveConfig(cfg)
}

func (sb *SingBox) AddClient(id int, email string, tunnels []*Tunnel) error   { return nil }
func (sb *SingBox) DeleteClient(id int, email string, tunnels []*Tunnel) error { return nil }
func (sb *SingBox) ResetClient(id int, email string, tunnels []*Tunnel) error  { return nil }

func (sb *SingBox) OnTunnelsChanged(tunnels []*Tunnel) error {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.lastTunnels = tunnels

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}
	sb.syncOutboundsInternal(cfg, tunnels)

	// 自动从持久化绑定中自愈恢复家宽分流规则
	bindings := sb.loadBranchBindings()
	changed := false
	if len(bindings) > 0 {
		inboundsRaw, _ := cfg["inbounds"].([]any)
		routeRaw, ok := cfg["route"].(map[string]any)
		if !ok || routeRaw == nil {
			routeRaw = map[string]any{"final": "direct", "rules": []any{}}
			cfg["route"] = routeRaw
		}
		rulesRaw, _ := routeRaw["rules"].([]any)

		for _, b := range bindings {
			if b.TemplateID <= 0 {
				continue
			}
			ibMap, _, err := resolveTemplateInbound(inboundsRaw, b.TemplateID)
			if err != nil {
				continue
			}

			var targetTunnel *Tunnel
			for _, t := range tunnels {
				if t.Status != "up" {
					continue
				}
				if b.Slot > 0 {
					// 严格以 Slot 唯一性匹配，严禁凭空为已删除或未就绪的槽位创建分流
					if t.Slot == b.Slot {
						targetTunnel = t
						if b.Host != t.Node.HostName {
							b.Host = t.Node.HostName
							sb.saveBranchBinding(b)
						}
						break
					}
				} else if b.Host != "" {
					if t.Node.HostName == b.Host || sanitizeTag(t.Node.HostName) == sanitizeTag(b.Host) {
						targetTunnel = t
						b.Host = t.Node.HostName
						b.Slot = t.Slot
						sb.saveBranchBinding(b)
						break
					}
				}
			}
			if targetTunnel == nil || targetTunnel.Status != "up" {
				continue
			}

			hTag := sanitizeTag(targetTunnel.Node.HostName)
			clientName := fmt.Sprintf("soutu%d_s%d", b.TemplateID, targetTunnel.Slot)
			outboundTag := "sout" + hTag

			usersRaw, _ := ibMap["users"].([]any)
			userExists := false
			for _, u := range usersRaw {
				if uMap, ok := u.(map[string]any); ok && uMap["name"] == clientName {
					userExists = true
					break
				}
			}
			if !userExists {
				var sampleUser map[string]any
				for _, u := range usersRaw {
					if uMap, ok := u.(map[string]any); ok {
						sampleUser = uMap
						break
					}
				}
				ibType, _ := ibMap["type"].(string)
				newClient := makeSingboxUser(ibType, clientName, sampleUser, targetTunnel.Slot)
				usersRaw = append(usersRaw, newClient)
				ibMap["users"] = usersRaw
				changed = true
			}

			ruleFound := false
			for _, r := range rulesRaw {
				if rMap, ok := r.(map[string]any); ok {
					if authUsers, ok := rMap["auth_user"].([]any); ok {
						for _, au := range authUsers {
							if au == clientName {
								if rMap["outbound"] != outboundTag {
									rMap["outbound"] = outboundTag
									changed = true
								}
								ruleFound = true
								break
							}
						}
					}
					if ruleFound {
						break
					}
				}
			}
			if !ruleFound {
				rulesRaw = append([]any{map[string]any{
					"auth_user": []any{clientName},
					"outbound":  outboundTag,
				}}, rulesRaw...)
				routeRaw["rules"] = rulesRaw
				changed = true
			}
		}
	}

	if err := sb.saveConfig(cfg); err != nil {
		return err
	}
	if changed {
		invalidateInbounds()
	}
	return nil
}

func (sb *SingBox) Close() {}

func generateRandomPassword(length int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = charset[int(b[i])%len(charset)]
	}
	return string(b)
}

// makeSingboxUser 根据入站协议类型生成符合 sing-box 严格校验的合法 user 字典
func makeSingboxUser(proto, clientName string, sampleUser map[string]any, slotOpt ...int) map[string]any {
	proto = strings.ToLower(strings.TrimSpace(proto))
	u := map[string]any{
		"name": clientName,
	}

	slot := 0
	if len(slotOpt) > 0 && slotOpt[0] > 0 {
		slot = slotOpt[0]
	} else {
		slot = parseSlotFromClientName(clientName)
	}

	var fixedUUID, fixedPass string
	if slot > 0 {
		fixedUUID, fixedPass = GetOrCreateSlotCredentials(slot, clientName)
	} else if clientName == "default" || strings.HasPrefix(clientName, "default") {
		fixedUUID = GetOrCreateDirectUUID("")
		fixedPass = generateRandomPassword(16)
	} else {
		fixedUUID = generateUUID()
		fixedPass = generateRandomPassword(16)
	}

	switch proto {
	case "vmess":
		u["uuid"] = fixedUUID
		if sampleUser != nil {
			if aid, ok := sampleUser["alterId"]; ok {
				u["alterId"] = aid
			}
		}
	case "vless":
		u["uuid"] = fixedUUID
		if sampleUser != nil {
			if flow, ok := sampleUser["flow"].(string); ok && flow != "" {
				u["flow"] = flow
			}
		}
	case "tuic":
		u["uuid"] = fixedUUID
		u["password"] = fixedPass
	case "hysteria2", "hy2":
		u["password"] = fixedPass
	case "shadowsocks", "ss", "trojan":
		u["password"] = fixedPass
	default:
		if sampleUser != nil {
			_, hasUUID := sampleUser["uuid"]
			_, hasPass := sampleUser["password"]
			if hasUUID && !hasPass {
				u["uuid"] = fixedUUID
			} else if hasPass && !hasUUID {
				u["password"] = fixedPass
			} else {
				u["uuid"] = fixedUUID
				u["password"] = fixedPass
			}
		} else {
			u["uuid"] = fixedUUID
			u["password"] = fixedPass
		}
	}

	return u
}

func getFloat(val any) float64 {
	switch v := val.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	default:
		return 0
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
