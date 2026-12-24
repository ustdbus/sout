package main

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	suiDBPathDefault = "/usr/local/s-ui/db/s-ui.db"
	suiBinaryDefault = "/usr/local/s-ui/sui"
	suiTagPrefix     = "sout"
	suiTokenFile     = "sui-token"
)

var (
	cachedSUIToken     string
	cachedSUITokenMu   sync.Mutex
	suiBranchBindingMu sync.Mutex
)

// SUI 结构体，对接本机 s-ui 面板
type SUI struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	BasePath string `json:"base_path"`
	Scheme   string `json:"scheme"`
	token    string
	dbPath   string
	client   *http.Client
	workDir  string
}

func (s *SUI) Kind() string { return "s-ui" }

func (s *SUI) Describe() string {
	return fmt.Sprintf("接管本机 s-ui 面板（%s:%d）", s.Host, s.Port)
}

func (s *SUI) base() string {
	return fmt.Sprintf("%s://%s:%d%s", s.Scheme, s.Host, s.Port, s.BasePath)
}

func (s *SUI) APIRoot() string {
	return s.base() + "apiv2"
}

func (s *SUI) APIToken() string {
	return s.token
}

func localSUIClient() *http.Client {
	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}

func lightSUIClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}


func restartSUI() {
	if currentGOOS() == "freebsd" || isNonRootMode() || os.Geteuid() != 0 {
		return
	}
	if hasCmd("systemctl") && dirExists("/run/systemd/system") {
		_ = exec.Command("systemctl", "restart", "s-ui").Run()
	} else if hasCmd("rc-service") {
		_ = exec.Command("rc-service", "s-ui", "stop").Run()
		_ = exec.Command("rc-service", "s-ui", "zap").Run()
		time.Sleep(300 * time.Millisecond)
		_ = exec.Command("rc-service", "s-ui", "start").Run()
	} else if hasCmd("systemctl") {
		_ = exec.Command("systemctl", "restart", "s-ui").Run()
	}
}

func runSQLite(dbPath string, query string) (string, error) {
	if hasCmd("sqlite3") {
		out, err := exec.Command("sqlite3", dbPath, query).Output()
		if err == nil {
			return strings.TrimSpace(string(out)), nil
		}
	}
	res, err := runPureGoSQLite(dbPath, query)
	if err == nil && res != "" {
		return strings.TrimSpace(res), nil
	}
	return "", fmt.Errorf("执行 sqlite 查询失败且未找到 sqlite3: %w", err)
}

func runSQLiteJSON(dbPath string, query string) ([]byte, error) {
	if hasCmd("sqlite3") {
		out, err := exec.Command("sqlite3", "-json", dbPath, query).Output()
		if err == nil {
			return out, nil
		}
	}
	data, err := runPureGoSQLiteJSON(dbPath, query)
	if err == nil {
		return data, nil
	}
	return nil, fmt.Errorf("执行 sqlite JSON 查询失败且未找到 sqlite3: %w", err)
}


func (s *SUI) sqliteJSONQuery(query string) ([]byte, error) {
	return runSQLiteJSON(s.dbPath, query)
}

// DetectSUI 自动探测本机 s-ui 安装状态、端口、路径并提取或生成 Token
func DetectSUI(workDir string) (*SUI, error) {
	dbPath := suiDBPathDefault
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		altPath := "/etc/s-ui/s-ui.db"
		if _, err := os.Stat(altPath); err == nil {
			dbPath = altPath
		} else {
			return nil, fmt.Errorf("未检测到 s-ui 数据库文件")
		}
	}

	sqliteExec := func(query string) string {
		res, _ := runSQLite(dbPath, query)
		return res
	}

	// 自动自愈与校准 outbounds.options 的数据类型为 BLOB，彻底杜绝任何原因导致的类型为 text 触发 Go SQLite 驱动 Scan 错误
	_, _ = runSQLite(dbPath, "UPDATE outbounds SET options = CAST(options AS BLOB) WHERE typeof(options) != 'blob';")

	portStr := sqliteExec("SELECT value FROM settings WHERE key='webPort';")
	port := 2095
	if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
		port = p
	}

	basePath := sqliteExec("SELECT value FROM settings WHERE key='webPath';")
	if basePath == "" {
		basePath = "/app/"
	}
	if !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	if !strings.HasSuffix(basePath, "/") {
		basePath += "/"
	}

	scheme := "http"
	certFile := sqliteExec("SELECT value FROM settings WHERE key='webCertFile';")
	keyFile := sqliteExec("SELECT value FROM settings WHERE key='webKeyFile';")
	if certFile != "" && keyFile != "" {
		scheme = "https"
	}

	newSUI := func(token string) *SUI {
		return &SUI{
			Host:     "127.0.0.1",
			Port:     port,
			BasePath: basePath,
			Scheme:   scheme,
			token:    token,
			dbPath:   dbPath,
			client:   localSUIClient(),
			workDir:  workDir,
		}
	}

	cachedSUITokenMu.Lock()
	defer cachedSUITokenMu.Unlock()
	if cachedSUIToken != "" {
		s := newSUI(cachedSUIToken)
		if s.tokenValid() {
			s.cleanLegacyClonedInbounds()
			_ = s.cleanStaleRoutesAndClients(nil)
			s.syncSUIDatabaseLinks(hostPublicIP())
			return s, nil
		}
	}

	if workDir != "" {
		saved := readSavedTokenFile(workDir, suiTokenFile)
		if saved != "" {
			s := newSUI(saved)
			if s.tokenValid() {
				cachedSUIToken = saved
				s.cleanDuplicateTokens(saved)
				s.cleanLegacyClonedInbounds()
				s.syncSUIDatabaseLinks(hostPublicIP())
				return s, nil
			}
		}
	}

	// 检查数据库中现有所有未过期的 sout 令牌（优先测试最新的）
	tokenRowsJSON, err := runSQLiteJSON(dbPath, "SELECT id, token FROM tokens WHERE (desc='sout' OR desc='fanout') AND (expiry=0 OR expiry > "+strconv.FormatInt(time.Now().Unix(), 10)+") ORDER BY id DESC;")
	if err == nil && len(tokenRowsJSON) > 0 {
		var existingList []struct {
			ID    int    `json:"id"`
			Token string `json:"token"`
		}
		if json.Unmarshal(tokenRowsJSON, &existingList) == nil {
			for _, item := range existingList {
				if item.Token == "" {
					continue
				}
				s := newSUI(item.Token)
				if s.tokenValid() {
					cachedSUIToken = item.Token
					if workDir != "" {
						saveTokenFile(workDir, suiTokenFile, item.Token)
					}
					s.cleanDuplicateTokens(item.Token)
					s.cleanLegacyClonedInbounds()
					_ = s.cleanStaleRoutesAndClients(nil)
					s.syncSUIDatabaseLinks(hostPublicIP())
					return s, nil
				}
			}
		}
	}

	// 现存所有令牌均失效或不存在，先清理所有旧的 sout 令牌，彻底防止堆积
	_, _ = runSQLite(dbPath, "DELETE FROM tokens WHERE desc='sout' OR desc='fanout';")

	newToken := generateRandomToken(32)
	adminIDStr := sqliteExec("SELECT id FROM users LIMIT 1;")
	adminID := "1"
	if adminIDStr != "" {
		adminID = adminIDStr
	}
	_ = exec.Command("sqlite3", dbPath, fmt.Sprintf("INSERT INTO tokens (desc, token, expiry, user_id) VALUES ('sout', '%s', 0, %s);", newToken, adminID)).Run()

	restartSUI()
	time.Sleep(2 * time.Second)

	s := newSUI(newToken)
	cachedSUIToken = newToken
	if workDir != "" {
		saveTokenFile(workDir, suiTokenFile, newToken)
	}
	s.cleanLegacyClonedInbounds()
	s.syncSUIDatabaseLinks(hostPublicIP())

	return s, nil
}


func (s *SUI) cleanDuplicateTokens(keepToken string) {
	if s == nil || s.dbPath == "" || keepToken == "" {
		return
	}
	query := fmt.Sprintf("DELETE FROM tokens WHERE (desc='sout' OR desc='fanout') AND token != %q;", keepToken)
	_, _ = runSQLite(s.dbPath, query)
}

func readSavedTokenFile(workDir, filename string) string {
	blob, err := os.ReadFile(filepath.Join(workDir, filename))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(blob))
}

func saveTokenFile(workDir, filename, token string) {
	path := filepath.Join(workDir, filename)
	if err := os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
		log.Printf("保存 Token 失败: %v", err)
	}
}

func generateRandomToken(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[r.Intn(len(letters))]
	}
	return string(b)
}

func generateUUID() string {
	b := make([]byte, 16)
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	_, _ = r.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40 // Version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC4122
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (s *SUI) tokenValid() bool {
	_, err := s.callAPI(http.MethodGet, "inbounds", nil)
	return err == nil
}

func (s *SUI) callAPI(method, endpoint string, form url.Values) ([]byte, error) {
	fullURL := fmt.Sprintf("%s/apiv2/%s", strings.TrimSuffix(s.base(), "/"), strings.TrimPrefix(endpoint, "/"))
	var reqBody io.Reader
	if form != nil {
		reqBody = strings.NewReader(form.Encode())
	}

	req, err := http.NewRequest(method, fullURL, reqBody)
	if err != nil {
		return nil, err
	}

	pubIP := hostPublicIP()
	if pubIP != "" {
		req.Host = pubIP
		req.Header.Set("X-Forwarded-Host", pubIP)
	}

	req.Header.Set("Token", s.token)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 s-ui API (%s) 失败: %w", endpoint, err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var res struct {
		Success bool            `json:"success"`
		Msg     string          `json:"msg"`
		Obj     json.RawMessage `json:"obj"`
	}
	if err := json.Unmarshal(respData, &res); err != nil {
		return nil, fmt.Errorf("解析 s-ui 响应失败: %s", string(respData))
	}
	if !res.Success {
		return nil, fmt.Errorf("s-ui API 报错: %s", res.Msg)
	}

	return res.Obj, nil
}

// apiDeleteInbound 调用 s-ui 原生 API 删除入站，由 s-ui 原生处理级联删除与配置更新。
func (s *SUI) apiDeleteInbound(id int) error {
	dataBytes, _ := json.Marshal(id)
	form := url.Values{
		"object": {"inbounds"},
		"action": {"del"},
		"data":   {string(dataBytes)},
	}
	_, err := s.callAPI(http.MethodPost, "save", form)
	return err
}

// cleanLegacyClonedInbounds 自动清理早期版本克隆的多端口入站与遗留规则 (100% 走原生 API)
func (s *SUI) cleanLegacyClonedInbounds() {
	inbs, err := s.apiInbounds(0)
	if err != nil || len(inbs) == 0 {
		return
	}
	for _, inb := range inbs {
		tag, _ := inb["tag"].(string)
		if strings.Contains(tag, "家宽") || strings.Contains(tag, "机房") {
			if idVal, ok := inb["id"].(float64); ok {
				_ = s.apiDeleteInbound(int(idVal))
			}
		}
	}
}

type suiDBClient struct {
	ID       int             `json:"id"`
	Name     string          `json:"name"`
	Remark   string          `json:"remark"`
	Enable   any             `json:"enable"`
	Inbounds json.RawMessage `json:"inbounds"`
	Links    json.RawMessage `json:"links"`
	Config   json.RawMessage `json:"config"`
}

// apiClient 是 s-ui API 返回的客户端模型（GET /apiv2/clients）
type apiClient struct {
	ID       int             `json:"id"`
	Enable   bool            `json:"enable"`
	Name     string          `json:"name"`
	Config   json.RawMessage `json:"config"`
	Inbounds json.RawMessage `json:"inbounds"`
	Links    json.RawMessage `json:"links"`
	Remark   string          `json:"remark"`
	Desc     string          `json:"desc"`
	Group    string          `json:"group"`
	Volume   int64           `json:"volume"`
	Expiry   int64           `json:"expiry"`
	Up       int64           `json:"up"`
	Down     int64           `json:"down"`
	DelayStart bool          `json:"delayStart"`
	AutoReset bool           `json:"autoReset"`
	ResetDays int            `json:"resetDays"`
	NextReset int64          `json:"nextReset"`
	TotalUp   int64          `json:"totalUp"`
	TotalDown int64          `json:"totalDown"`
	CreatedAt int64          `json:"createdAt"`
	OnlineAt  int64          `json:"onlineAt"`
}

// apiSaveClient 调用 s-ui 自身的客户端保存接口，由 s-ui 生成/更新订阅链接。
func (s *SUI) apiSaveClient(act string, client map[string]any) error {
	dataBytes, err := json.Marshal(client)
	if err != nil {
		return err
	}
	form := url.Values{
		"object": {"clients"},
		"action": {act},
		"data":   {string(dataBytes)},
	}
	_, err = s.callAPI(http.MethodPost, "save", form)
	return err
}

// apiDeleteClient 调用 s-ui API 删除客户端，避免直接操作 SQLite。
func (s *SUI) apiDeleteClient(id int) error {
	dataBytes, _ := json.Marshal(id)
	form := url.Values{
		"object": {"clients"},
		"action": {"del"},
		"data":   {string(dataBytes)},
	}
	_, err := s.callAPI(http.MethodPost, "save", form)
	return err
}

// apiClients 通过 s-ui API 获取客户端列表；id>0 时返回单个客户端的完整信息。
func (s *SUI) apiClients(id int) ([]map[string]any, error) {
	endpoint := "clients"
	if id > 0 {
		endpoint = fmt.Sprintf("clients?id=%d", id)
	}
	obj, err := s.callAPI(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Clients []map[string]any `json:"clients"`
	}
	if err := json.Unmarshal(obj, &raw); err != nil {
		return nil, err
	}
	return raw.Clients, nil
}

// apiClientByName 在 s-ui 客户端列表中按名称查找。
func (s *SUI) apiClientByName(name string) (map[string]any, bool, error) {
	clients, err := s.apiClients(0)
	if err != nil {
		return nil, false, err
	}
	for _, c := range clients {
		if n, _ := c["name"].(string); n == name {
			return c, true, nil
		}
	}
	return nil, false, nil
}

// apiSaveInbound 调用 s-ui 自身的入站保存接口，由 s-ui 原生处理配置持久化、出站更新、订阅刷新与 sing-box 热重载。
func (s *SUI) apiSaveInbound(act string, inbound map[string]any) error {
	dataBytes, err := json.Marshal(inbound)
	if err != nil {
		return err
	}
	form := url.Values{
		"object": {"inbounds"},
		"action": {act},
		"data":   {string(dataBytes)},
	}
	_, err = s.callAPI(http.MethodPost, "save", form)
	return err
}

// apiInbounds 通过 s-ui API 获取入站列表；id>0 时返回单个入站的完整信息。
func (s *SUI) apiInbounds(id int) ([]map[string]any, error) {
	endpoint := "inbounds"
	if id > 0 {
		endpoint = fmt.Sprintf("inbounds?id=%d", id)
	}
	obj, err := s.callAPI(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(obj, &raw); err != nil {
		return nil, err
	}
	return raw.Inbounds, nil
}


func (s *SUI) getDBInboundIDs(inboundsRaw json.RawMessage) []int {
	var ids []int
	if len(inboundsRaw) == 0 {
		return ids
	}
	var str string
	if err := json.Unmarshal(inboundsRaw, &str); err == nil {
		_ = json.Unmarshal([]byte(str), &ids)
		return ids
	}
	_ = json.Unmarshal(inboundsRaw, &ids)
	return ids
}

func isSUIOutboundTag(outbound string) bool {
	return strings.HasPrefix(outbound, "sout") || strings.HasPrefix(outbound, "fanout")
}

func extractSUIHost(outbound string) string {
	if strings.HasPrefix(outbound, "sout-") {
		return strings.TrimPrefix(outbound, "sout-")
	}
	if strings.HasPrefix(outbound, "sout") {
		return strings.TrimPrefix(outbound, "sout")
	}
	if strings.HasPrefix(outbound, "fanout-") {
		return strings.TrimPrefix(outbound, "fanout-")
	}
	if strings.HasPrefix(outbound, "fanout") {
		return strings.TrimPrefix(outbound, "fanout")
	}
	return outbound
}

// getBoundUserRoutes 读取 sing-box 路由规则中按用户 (auth_user) 分流的映射
func (s *SUI) getBoundUserRoutes() (map[string]string, error) {
	configObj, err := s.callAPI(http.MethodGet, "config", nil)
	if err != nil {
		return nil, err
	}

	var cfg struct {
		Config struct {
			Route struct {
				Rules []map[string]any `json:"rules"`
			} `json:"route"`
		} `json:"config"`
	}
	if err := json.Unmarshal(configObj, &cfg); err != nil {
		return nil, err
	}

	bound := make(map[string]string)
	for _, rule := range cfg.Config.Route.Rules {
		outbound, _ := rule["outbound"].(string)
		if !isSUIOutboundTag(outbound) {
			continue
		}
		host := extractSUIHost(outbound)
		users := toSUITagSlice(rule["auth_user"])
		if len(users) == 0 {
			users = toSUITagSlice(rule["user"])
		}
		for _, u := range users {
			if u != "" {
				bound[u] = host
			}
		}
	}
	return bound, nil
}

// Inbounds 获取 s-ui 中的所有原生入站并按 Client 用户关联分流分支
func (s *SUI) Inbounds(live map[string]bool) ([]Inbound, error) {
	obj, err := s.callAPI(http.MethodGet, "inbounds", nil)
	if err != nil {
		return nil, err
	}

	type inbItem struct {
		ID         int             `json:"id"`
		Type       string          `json:"type"`
		Tag        string          `json:"tag"`
		Listen     string          `json:"listen"`
		ListenPort int             `json:"listen_port"`
		TLSID      any             `json:"tls_id"`
		Transport  map[string]any  `json:"transport"`
		OutJson    json.RawMessage `json:"out_json"`
	}
	var inboundsList []inbItem
	var rawWrap struct {
		Inbounds []inbItem `json:"inbounds"`
	}
	if err := json.Unmarshal(obj, &rawWrap); err == nil && len(rawWrap.Inbounds) > 0 {
		inboundsList = rawWrap.Inbounds
	} else {
		_ = json.Unmarshal(obj, &inboundsList)
	}

	realityTIDMap := s.getRealityTLSIDMap()

	clientRowsJSON, _ := s.sqliteJSONQuery("SELECT id, name, remark, enable, inbounds, links, config FROM clients;")
	var allClients []suiDBClient
	_ = json.Unmarshal(clientRowsJSON, &allClients)

	boundUserMap, err := s.getBoundUserRoutes()
	if err != nil {
		boundUserMap = make(map[string]string)
	}

	var list []Inbound
	for _, item := range inboundsList {
		if item.Type == "cloudflared" || item.Tag == "cf-tunnel-in" || strings.HasPrefix(item.Tag, "cf-tunnel") {
			continue
		}
		if isResidentialBranch(item.Tag) {
			continue // 忽略旧版克隆入站
		}

		isCdnTLS := isSUICdnTLSInboundMap(map[string]any{
			"id":          item.ID,
			"type":        item.Type,
			"tag":         item.Tag,
			"listen_port": item.ListenPort,
			"tls_id":      item.TLSID,
			"transport":   item.Transport,
		}, realityTIDMap)

		var matchedClients []suiDBClient
		for _, c := range allClients {
			ids := s.getDBInboundIDs(c.Inbounds)
			for _, idVal := range ids {
				if idVal == item.ID {
					matchedClients = append(matchedClients, c)
					break
				}
			}
		}

		if len(matchedClients) == 0 {
			// 没有找到 client 时，默认生成基础直连项
			list = append(list, Inbound{
				ID:       item.ID,
				Port:     item.ListenPort,
				Protocol: item.Type,
				Remark:   item.Tag,
				Enable:   true,
				Tag:      item.Tag,
				BoundTo:  "",
				IsBase:   true,
				IsCdnTLS: isCdnTLS,
			})
			continue
		}

		for _, c := range matchedClients {
			boundHost := boundUserMap[c.Name]
			isFanoutClient := strings.HasPrefix(c.Name, "soutu") || strings.HasPrefix(c.Name, "sout-u-") || strings.HasPrefix(c.Name, "fanoutu") || strings.HasPrefix(c.Name, "fanout-u-")
			isBase := !isFanoutClient && boundHost == ""
			branchTag := item.Tag
			if !isBase {
				cRem := cleanRemarkTitle(c.Remark)
				if cRem == "" || cRem == "出口机房" || cRem == "出站出口" || cRem == "出口分流" || (!strings.Contains(cRem, "家宽") && strings.Contains(cRem, "机房")) {
					bindings := loadBranchBindings(s.workDir)
					for _, b := range bindings {
						if b.TemplateID == item.ID && (b.Host == boundHost || sanitizeTag(b.Host) == sanitizeTag(boundHost) || strings.Contains(c.Name, sanitizeTag(b.Host))) {
							if b.Remark != "" {
								cRem = cleanRemarkTitle(b.Remark)
								break
							}
							rem := formatExitRemark(b.Region, b.PoolType, b.Host)
							if rem != "" && rem != "出站出口" && rem != "出口分流" {
								cRem = rem
								break
							}
						}
					}
				}
				baseTag := getBaseTag(item.Tag)
				if cRem != "" {
					cleanExit := cleanExitName(cRem)
					if cleanExit != "" {
						branchTag = fmt.Sprintf("%s (%s)", baseTag, cleanExit)
					} else {
						branchTag = baseTag
					}
				} else if boundHost != "" {
					cleanExit := cleanExitName(boundHost)
					if cleanExit != "" {
						branchTag = fmt.Sprintf("%s (%s)", baseTag, cleanExit)
					} else {
						branchTag = baseTag
					}
				} else {
					branchTag = fmt.Sprintf("%s (出口分流)", baseTag)
				}
			}

			list = append(list, Inbound{
				ID:       item.ID,
				ClientID: c.ID,
				Port:     item.ListenPort,
				Protocol: item.Type,
				Remark:   c.Name,
				Enable:   true,
				Tag:      branchTag,
				BoundTo:  boundHost,
				BoundUp:  live[boundHost],
				IsBase:   isBase,
				IsCdnTLS: isBase && isCdnTLS,
			})
		}
	}
	return list, nil
}

// BindUserRoute 在 sing-box 路由规则中为指定 Client 用户绑定出口隧道
func (s *SUI) BindUserRoute(userName string, hostname string, tunnels []*Tunnel) error {
	if err := s.syncOutbounds(tunnels); err != nil {
		return fmt.Errorf("同步 s-ui 出站失败: %w", err)
	}

	configObj, err := s.callAPI(http.MethodGet, "config", nil)
	if err != nil {
		return err
	}

	var cfg map[string]any
	if err := json.Unmarshal(configObj, &cfg); err != nil {
		return err
	}
	rawConfig, _ := cfg["config"].(map[string]any)
	if rawConfig == nil {
		rawConfig = make(map[string]any)
	}
	route, _ := rawConfig["route"].(map[string]any)
	if route == nil {
		route = make(map[string]any)
	}
	rules, _ := route["rules"].([]any)

	validOutboundTags := make(map[string]bool)
	validOutboundTags["direct"] = true
	validOutboundTags["block"] = true
	for _, t := range tunnels {
		if t.Node.HostName != "" {
			validOutboundTags[suiTagPrefix+sanitizeTag(t.Node.HostName)] = true
		}
	}

	newRules := make([]any, 0, len(rules)+1)
	for _, r := range rules {
		ruleMap, ok := r.(map[string]any)
		if !ok {
			newRules = append(newRules, r)
			continue
		}
		outbound, _ := ruleMap["outbound"].(string)
		action, _ := ruleMap["action"].(string)
		if action != "route" {
			newRules = append(newRules, r)
			continue
		}
		if isSUIOutboundTag(outbound) {
			// 如果该出站已经在当前活跃隧道中失效/不存在，直接丢弃该悬空规则
			if !validOutboundTags[outbound] && outbound != (suiTagPrefix+sanitizeTag(hostname)) {
				continue
			}
			users := toSUITagSlice(ruleMap["auth_user"])
			if len(users) == 0 {
				users = toSUITagSlice(ruleMap["user"])
			}
			var remainUsers []string
			for _, item := range users {
				if item != userName {
					remainUsers = append(remainUsers, item)
				}
			}
			if len(remainUsers) > 0 {
				ruleMap["auth_user"] = remainUsers
				delete(ruleMap, "user")
				ruleMap["action"] = "route"
				newRules = append(newRules, ruleMap)
			}
			continue
		}
		newRules = append(newRules, r)
	}

	if hostname != "" {
		newRules = append(newRules, map[string]any{
			"action":    "route",
			"auth_user": []string{userName},
			"outbound":  suiTagPrefix + sanitizeTag(hostname),
		})
	}

	newRules = ensureSUIRouteRules(newRules, s.collectEndpointTags(rawConfig), s.collectInboundTags(rawConfig))
	route["rules"] = newRules
	rawConfig["route"] = route

	configBytes, _ := json.Marshal(rawConfig)
	form := url.Values{
		"object": {"config"},
		"action": {"edit"},
		"data":   {string(configBytes)},
	}
	if _, err := s.callAPI(http.MethodPost, "save", form); err != nil {
		return fmt.Errorf("保存路由配置失败: %w", err)
	}

	return nil
}

func (s *SUI) Bind(inboundTag string, hostname string, tunnels []*Tunnel) error {
	return s.BindUserRoute(inboundTag, hostname, tunnels)
}

func (s *SUI) restartSingBox() {
	_, _ = s.callAPI(http.MethodPost, "restartSb", nil)
}

var broadcastMulticastCIDRs = []string{"255.255.255.255/32", "224.0.0.0/4", "ff00::/8"}

func toAnyStringSlice(items []string) []any {
	res := make([]any, len(items))
	for i, s := range items {
		res[i] = s
	}
	return res
}

func jsonRulesEqual(a, b []any) bool {
	if a == nil {
		a = []any{}
	}
	if b == nil {
		b = []any{}
	}
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

func extractConfigTagList(cfg map[string]any, field string) []string {
	if cfg == nil {
		return nil
	}
	rawItems, ok := cfg[field].([]any)
	if !ok || len(rawItems) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(rawItems))
	var tags []string
	for _, item := range rawItems {
		itemMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		tag, _ := itemMap["tag"].(string)
		tag = strings.TrimSpace(tag)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	sort.Strings(tags)
	return tags
}

func extractConfigEndpointTags(cfg map[string]any) []string {
	return extractConfigTagList(cfg, "endpoints")
}

func extractConfigInboundTags(cfg map[string]any) []string {
	return extractConfigTagList(cfg, "inbounds")
}

func (s *SUI) collectInboundTags(rawConfig map[string]any) []string {
	seen := make(map[string]bool)
	var tags []string
	addTag := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	for _, t := range extractConfigInboundTags(rawConfig) {
		addTag(t)
	}
	if s != nil && s.client != nil && s.Port > 0 {
		if ibObj, err := s.callAPI(http.MethodGet, "inbounds", nil); err == nil && len(ibObj) > 0 {
			type inboundItem struct {
				Tag string `json:"tag"`
			}
			var wrap struct {
				Inbounds []inboundItem `json:"inbounds"`
			}
			if json.Unmarshal(ibObj, &wrap) == nil && len(wrap.Inbounds) > 0 {
				for _, ib := range wrap.Inbounds {
					addTag(ib.Tag)
				}
			} else {
				var list []inboundItem
				if json.Unmarshal(ibObj, &list) == nil {
					for _, ib := range list {
						addTag(ib.Tag)
					}
				}
			}
		}
	}
	sort.Strings(tags)
	return tags
}

func (s *SUI) collectEndpointTags(rawConfig map[string]any) []string {
	seen := make(map[string]bool)
	var tags []string
	addTag := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			tags = append(tags, tag)
		}
	}
	for _, t := range extractConfigEndpointTags(rawConfig) {
		addTag(t)
	}
	if s != nil && s.client != nil && s.Port > 0 {
		if epObj, err := s.callAPI(http.MethodGet, "endpoints", nil); err == nil && len(epObj) > 0 {
			type endpointItem struct {
				Tag string `json:"tag"`
			}
			var wrap struct {
				Endpoints []endpointItem `json:"endpoints"`
			}
			if json.Unmarshal(epObj, &wrap) == nil && len(wrap.Endpoints) > 0 {
				for _, ep := range wrap.Endpoints {
					addTag(ep.Tag)
				}
			} else {
				var list []endpointItem
				if json.Unmarshal(epObj, &list) == nil {
					for _, ep := range list {
						addTag(ep.Tag)
					}
				}
			}
		}
	}
	sort.Strings(tags)
	return tags
}

func isManagedBroadcastDropRule(m map[string]any) bool {
	if len(m) != 3 {
		return false
	}
	action, _ := m["action"].(string)
	method, _ := m["method"].(string)
	if action != "reject" || method != "drop" {
		return false
	}
	cidrs := toSUITagSlice(m["ip_cidr"])
	if len(cidrs) != len(broadcastMulticastCIDRs) {
		return false
	}
	expected := map[string]bool{
		"255.255.255.255/32": true,
		"224.0.0.0/4":        true,
		"ff00::/8":           true,
	}
	for _, c := range cidrs {
		if !expected[c] {
			return false
		}
	}
	return true
}

func isManagedEndpointDropRule(m map[string]any, knownEndpointSet, activeInboundSet map[string]bool) bool {
	if len(m) != 3 {
		return false
	}
	action, _ := m["action"].(string)
	method, _ := m["method"].(string)
	if action != "reject" || method != "drop" {
		return false
	}
	inbounds := toSUITagSlice(m["inbound"])
	if len(inbounds) == 0 {
		return false
	}
	for _, inb := range inbounds {
		if activeInboundSet[inb] && !knownEndpointSet[inb] && !isEmbeddedEndpointInbound(inb) {
			return false
		}
	}
	return true
}

func isManagedLocalhostDirectRule(m map[string]any) bool {
	ob, _ := m["outbound"].(string)
	if ob != "direct" {
		return false
	}
	action, hasAction := m["action"].(string)
	if hasAction && action != "" && action != "route" {
		return false
	}
	expectedKeys := 2
	if _, exists := m["action"]; exists {
		expectedKeys = 3
	}
	if len(m) != expectedKeys {
		return false
	}
	doms := toSUITagSlice(m["domain"])
	return len(doms) == 1 && doms[0] == "localhost"
}

func isManagedPrivateIPDirectRule(m map[string]any) bool {
	ob, _ := m["outbound"].(string)
	if ob != "direct" {
		return false
	}
	action, hasAction := m["action"].(string)
	if hasAction && action != "" && action != "route" {
		return false
	}
	expectedKeys := 2
	if _, exists := m["action"]; exists {
		expectedKeys = 3
	}
	if len(m) != expectedKeys {
		return false
	}
	priv, ok := m["ip_is_private"].(bool)
	return ok && priv
}

func hasCustomLocalhostOrPrivateDirect(rules []any) (hasLocalhost, hasPrivate bool) {
	for _, r := range rules {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		ob, _ := m["outbound"].(string)
		if ob != "direct" {
			continue
		}
		if len(toSUITagSlice(m["inbound"])) > 0 || len(toSUITagSlice(m["auth_user"])) > 0 {
			continue
		}
		if priv, ok := m["ip_is_private"].(bool); ok && priv {
			hasPrivate = true
		}
		for _, s := range toSUITagSlice(m["domain"]) {
			if s == "localhost" {
				hasLocalhost = true
				break
			}
		}
	}
	return hasLocalhost, hasPrivate
}

// ensureSUIRouteRules 维护 s-ui 联动模式下的 sing-box 路由守卫规则（显式带 action 字段）：
// 1. 置顶拦截所有双向隧道 Endpoint 反向入站流量与受限广播/多播包（action: reject, method: drop）；
// 2. 次顶层确保 localhost 与 ip_is_private 直连规则，保护 cloudflared 本地回源不被全局前置链截胡。
func ensureSUIRouteRules(rules []any, endpointTags []string, activeInboundTags []string) []any {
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
		tagsCopy := append([]string(nil), endpointTags...)
		header = append(header, map[string]any{
			"action":  "reject",
			"method":  "drop",
			"inbound": tagsCopy,
		})
	}
	header = append(header, map[string]any{
		"action":  "reject",
		"method":  "drop",
		"ip_cidr": append([]string(nil), broadcastMulticastCIDRs...),
	})
	if !hasCustomLocal {
		header = append(header, map[string]any{
			"action":   "route",
			"domain":   []string{"localhost"},
			"outbound": "direct",
		})
	}
	if !hasCustomPriv {
		header = append(header, map[string]any{
			"action":        "route",
			"ip_is_private": true,
			"outbound":      "direct",
		})
	}
	return append(header, rest...)
}

func reconcileSUIBranchRoutes(rules []any, bindings []branchBinding, tunnels []*Tunnel, existingSplitUsers map[string]bool) []any {
	if len(bindings) == 0 || len(tunnels) == 0 {
		return rules
	}
	activeSlotOutbound := make(map[int]string, len(tunnels))
	for _, t := range tunnels {
		if t != nil && t.Slot > 0 && t.Status == "up" && t.Node.HostName != "" {
			activeSlotOutbound[t.Slot] = suiTagPrefix + sanitizeTag(t.Node.HostName)
		}
	}
	if len(activeSlotOutbound) == 0 {
		return rules
	}

	desired := make(map[string]string)
	for _, b := range bindings {
		if b.TemplateID <= 0 || b.Slot <= 0 {
			continue
		}
		obTag, ok := activeSlotOutbound[b.Slot]
		if !ok {
			continue
		}
		clientName := fmt.Sprintf("soutu%d_s%d", b.TemplateID, b.Slot)
		if existingSplitUsers != nil && !existingSplitUsers[clientName] {
			continue
		}
		desired[clientName] = obTag
	}
	if len(desired) == 0 {
		return rules
	}

	satisfied := make(map[string]bool, len(desired))
	reconciled := make([]any, 0, len(rules)+len(desired))
	for _, r := range rules {
		ruleMap, ok := r.(map[string]any)
		if !ok {
			reconciled = append(reconciled, r)
			continue
		}
		action, _ := ruleMap["action"].(string)
		outbound, _ := ruleMap["outbound"].(string)
		if (action != "" && action != "route") || !isSUIOutboundTag(outbound) {
			reconciled = append(reconciled, r)
			continue
		}
		users := toSUITagSlice(ruleMap["auth_user"])
		if len(users) == 0 {
			users = toSUITagSlice(ruleMap["user"])
		}
		if len(users) == 0 {
			reconciled = append(reconciled, r)
			continue
		}
		var keptUsers []string
		modified := false
		for _, u := range users {
			if wantOb, managed := desired[u]; managed {
				if outbound == wantOb && !satisfied[u] {
					satisfied[u] = true
					keptUsers = append(keptUsers, u)
				} else {
					modified = true
				}
			} else {
				keptUsers = append(keptUsers, u)
			}
		}
		if modified {
			if len(keptUsers) == 0 {
				continue
			}
			cloned := make(map[string]any, len(ruleMap))
			for k, v := range ruleMap {
				cloned[k] = v
			}
			delete(cloned, "user")
			cloned["action"] = "route"
			cloned["auth_user"] = keptUsers
			reconciled = append(reconciled, cloned)
		} else {
			reconciled = append(reconciled, r)
		}
	}

	var missingUsers []string
	for u := range desired {
		if !satisfied[u] {
			missingUsers = append(missingUsers, u)
		}
	}
	sort.Strings(missingUsers)
	for _, u := range missingUsers {
		reconciled = append(reconciled, map[string]any{
			"action":    "route",
			"auth_user": []string{u},
			"outbound":  desired[u],
		})
	}
	return reconciled
}

func (s *SUI) collectExistingSplitUsers() map[string]bool {
	if s == nil || s.client == nil || s.Port <= 0 {
		return nil
	}
	clients, err := s.apiClients(0)
	if err != nil {
		return make(map[string]bool)
	}
	res := make(map[string]bool)
	for _, c := range clients {
		name, _ := c["name"].(string)
		if !isSplitUser(name) {
			continue
		}
		if en, hasEnable := c["enable"].(bool); hasEnable && !en {
			continue
		}
		res[name] = true
	}
	return res
}

// ensureDirectPrivateRules 兼容包装：默认按原生 sing-box 路由规则格式补齐路由守卫与本地私网直连规则。
func ensureDirectPrivateRules(rules []any) []any {
	return ensureSingBoxRouteRules(rules, nil, nil)
}

func (s *SUI) syncOutbounds(tunnels []*Tunnel) error {
	outboundsObj, err := s.callAPI(http.MethodGet, "outbounds", nil)
	if err != nil {
		return err
	}

	type outboundItem struct {
		ID   int    `json:"id"`
		Tag  string `json:"tag"`
		Type string `json:"type"`
	}

	var list []outboundItem
	var rawWrap struct {
		Outbounds []outboundItem `json:"outbounds"`
	}
	if err := json.Unmarshal(outboundsObj, &rawWrap); err == nil && len(rawWrap.Outbounds) > 0 {
		list = rawWrap.Outbounds
	} else {
		_ = json.Unmarshal(outboundsObj, &list)
	}

	existingFanoutTags := make(map[string]int)
	for _, ob := range list {
		if isSUIOutboundTag(ob.Tag) {
			existingFanoutTags[ob.Tag] = ob.ID
		}
	}

	activeTags := make(map[string]bool)
	for _, t := range tunnels {
		if t.Status != "up" {
			continue
		}
		socksTag := fmt.Sprintf("soutsocks%d", t.Slot)
		activeTags[socksTag] = true
		hostTag := suiTagPrefix + sanitizeTag(t.Node.HostName)
		activeTags[hostTag] = true

		cred := t.credential()
		for _, tag := range []string{socksTag, hostTag} {
			outboundPayload := map[string]any{
				"type":        "socks",
				"tag":         tag,
				"server":      "127.0.0.1",
				"server_port": t.Port,
				"version":     "5",
			}
			if cred.User != "" {
				outboundPayload["username"] = cred.User
				outboundPayload["password"] = cred.Pass
			}

			action := "new"
			if id, exists := existingFanoutTags[tag]; exists {
				action = "edit"
				outboundPayload["id"] = id
			}

			payloadBytes, _ := json.Marshal(outboundPayload)
			form := url.Values{
				"object": {"outbounds"},
				"action": {action},
				"data":   {string(payloadBytes)},
			}
			_, _ = s.callAPI(http.MethodPost, "save", form)
		}
	}

	for tag := range existingFanoutTags {
		if !activeTags[tag] {
			tagBytes, _ := json.Marshal(tag)
			form := url.Values{
				"object": {"outbounds"},
				"action": {"del"},
				"data":   {string(tagBytes)},
			}
			_, _ = s.callAPI(http.MethodPost, "save", form)
		}
	}

	if s.dbPath != "" {
		_, _ = runSQLite(s.dbPath, "UPDATE outbounds SET options = CAST(options AS BLOB) WHERE typeof(options) != 'blob';")
	}

	// 全局前置链式出站自适应 (route.final)：
	// 与原生 sing-box 行为 100% 对齐：若存在已激活且运行中的全局前置链隧道 (例如 WARP)，
	// 基础直连默认路由 (route.final) 自动重定向至该前置链 SOCKS5 出站 (vps→warp→目标网站)；
	// 若未开启前置链或已取消，恢复默认 "direct" 直连原生出站。
	var chainTunnel *Tunnel
	for _, t := range tunnels {
		if t.IsChainUpstream && t.Status == "up" {
			chainTunnel = t
			break
		}
	}

	targetFinal := "direct"
	if chainTunnel != nil {
		targetFinal = suiTagPrefix + sanitizeTag(chainTunnel.Node.HostName)
	}

	if configObj, err := s.callAPI(http.MethodGet, "config", nil); err == nil {
		var cfg map[string]any
		if err := json.Unmarshal(configObj, &cfg); err == nil {
			rawConfig, _ := cfg["config"].(map[string]any)
			if rawConfig == nil {
				rawConfig = cfg
			}
			if rawConfig != nil {
				route, _ := rawConfig["route"].(map[string]any)
				if route == nil {
					route = make(map[string]any)
				}
				rules, _ := route["rules"].([]any)
				reconciledRules := reconcileSUIBranchRoutes(rules, loadBranchBindings(s.workDir), tunnels, s.collectExistingSplitUsers())
				ensuredRules := ensureSUIRouteRules(reconciledRules, s.collectEndpointTags(rawConfig), s.collectInboundTags(rawConfig))
				rulesChanged := !jsonRulesEqual(ensuredRules, rules)
				curFinal, _ := route["final"].(string)
				finalChanged := curFinal != targetFinal

				if rulesChanged || finalChanged {
					route["final"] = targetFinal
					route["rules"] = ensuredRules
					rawConfig["route"] = route
					configBytes, _ := json.Marshal(rawConfig)
					form := url.Values{
						"object": {"config"},
						"action": {"edit"},
						"data":   {string(configBytes)},
					}
					if _, err := s.callAPI(http.MethodPost, "save", form); err == nil {
						s.restartSingBox()
					}
				}
			}
		}
	}

	return nil
}

// countryNameCN 把国家代码和英文名转换为中文国家名称
func countryNameCN(code, name string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "JP":
		return "日本"
	case "US":
		return "美国"
	case "KR":
		return "韩国"
	case "HK":
		return "香港"
	case "TW":
		return "台湾"
	case "SG":
		return "新加坡"
	case "DE":
		return "德国"
	case "GB", "UK":
		return "英国"
	case "CA":
		return "加拿大"
	case "AU":
		return "澳大利亚"
	case "FR":
		return "法国"
	case "RU":
		return "俄罗斯"
	case "TH":
		return "泰国"
	case "VN":
		return "越南"
	case "MY":
		return "马来西亚"
	case "PH":
		return "菲律宾"
	case "IN":
		return "印度"
	case "BR":
		return "巴西"
	case "NL":
		return "荷兰"
	case "IT":
		return "意大利"
	case "ES":
		return "西班牙"
	case "SE":
		return "瑞典"
	case "CH":
		return "瑞士"
	case "UA":
		return "乌克兰"
	case "ID":
		return "印尼"
	case "TR":
		return "土耳其"
	default:
		if name != "" {
			return name
		}
		if code != "" {
			return code
		}
		return "海外"
	}
}

// cleanSubRegion 从 region 或 SRC 字符串中提取纯净的人类可读国家/地区名称
func cleanSubRegion(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "ALL" || raw == "CUSTOM" {
		return ""
	}
	if strings.HasPrefix(raw, "SRC:") {
		parts := strings.Split(raw, ":")
		if len(parts) >= 3 {
			raw = parts[2]
		} else {
			return ""
		}
	}
	if raw == "ALL" || raw == "" {
		return ""
	}
	cn := countryNameCN(raw, "")
	if cn != "" && cn != "海外" && !strings.HasPrefix(cn, "SRC:") {
		return cn
	}
	if !strings.HasPrefix(raw, "SRC:") {
		return raw
	}
	return ""
}

// cleanRemarkTitle 清洗节点名称，剔除类似 (SRC:proton:日本) 等内部变量，规范化括号层级与品牌名
func cleanRemarkTitle(rem string) string {
	rem = strings.TrimSpace(rem)
	if rem == "" {
		return ""
	}

	// 1. 若已经是形如 "base (exit...)" 的分流节点形态，拆分母节点与出口名称分别清洗
	if firstParen := strings.Index(rem, " ("); firstParen != -1 && strings.HasSuffix(rem, ")") {
		basePart := strings.TrimSpace(rem[:firstParen])
		exitPart := strings.TrimSpace(rem[firstParen+2 : len(rem)-1])

		// 若 basePart 不含左括号，说明是纯净的母节点 tag
		if !strings.Contains(basePart, "(") {
			cleanExit := cleanExitName(exitPart)
			if cleanExit == "" {
				return basePart
			}
			return fmt.Sprintf("%s (%s)", basePart, cleanExit)
		}
	}

	return cleanExitName(rem)
}

// cleanExitName 专门清洗出口名称（如 WARP、Proton-日本、Windscribe-西雅图、家宽-日本）
func cleanExitName(rem string) string {
	rem = strings.TrimSpace(rem)
	if rem == "" {
		return ""
	}

	// 1. 清洗内部变量 SRC:xxx:yyy
	for strings.Contains(rem, "SRC:") {
		idx := strings.Index(rem, "SRC:")
		endIdx := strings.IndexAny(rem[idx:], ") ]}")
		var fullSRC string
		if endIdx != -1 {
			fullSRC = rem[idx : idx+endIdx]
		} else {
			fullSRC = rem[idx:]
		}
		parts := strings.Split(fullSRC, ":")
		sub := ""
		if len(parts) >= 3 && parts[2] != "ALL" && parts[2] != "" {
			sub = cleanSubRegion(parts[2])
		}
		rem = strings.Replace(rem, "("+fullSRC+")", sub, 1)
		rem = strings.Replace(rem, fullSRC, sub, 1)
	}

	// 2. 清洗 VPN Gate 历史残留 -> 统一规范为「家宽」或「家宽-国家」
	if strings.Contains(rem, "Vpngate") || strings.Contains(rem, "vpngate") {
		country := ""
		for _, c := range []string{"日本", "美国", "韩国", "香港", "台湾", "新加坡", "英国", "德国", "加拿大", "澳大利亚", "法国", "俄罗斯", "泰国", "越南", "马来西亚", "荷兰", "印度"} {
			if strings.Contains(rem, c) {
				country = c
				break
			}
		}
		if country != "" {
			return fmt.Sprintf("家宽-%s", country)
		}
		return "家宽"
	}

	// 3. WARP 官方/原生出站统一规范化为 "WARP" 或 "WARP-地区"
	lower := strings.ToLower(rem)
	if strings.Contains(lower, "warp") || strings.Contains(lower, "cloudflareclient") {
		country := ""
		for _, c := range []string{"香港", "日本", "新加坡", "美国", "英国", "德国", "台湾", "韩国"} {
			if strings.Contains(rem, c) {
				country = c
				break
			}
		}
		if country != "" {
			return fmt.Sprintf("WARP-%s", country)
		}
		return "WARP"
	}

	// 4. 清洗主流品牌（Proton, Windscribe, Opera 等）为统一短横线命名：品牌名-地区
	if strings.Contains(rem, "Proton") {
		region := ""
		for _, c := range []string{"日本", "新加坡", "美国", "香港", "英国", "德国", "荷兰", "加拿大", "澳大利亚"} {
			if strings.Contains(rem, c) {
				region = c
				break
			}
		}
		if region != "" {
			return fmt.Sprintf("Proton-%s", region)
		}
		return "Proton"
	}

	if strings.Contains(rem, "Windscribe") {
		city := ""
		for _, c := range []string{"洛杉矶", "西雅图", "纽约", "芝加哥", "温哥华", "多伦多", "蒙特利尔", "伦敦", "法兰克福", "巴黎", "阿姆斯特丹", "苏黎世", "香港", "日本"} {
			if strings.Contains(rem, c) {
				city = c
				break
			}
		}
		if city != "" {
			return fmt.Sprintf("Windscribe-%s", city)
		}
		return "Windscribe"
	}

	if strings.Contains(rem, "Opera") {
		sub := cleanSubRegion(rem)
		if sub != "" {
			return fmt.Sprintf("Opera-%s", sub)
		}
		return "Opera"
	}

	// 5. 将旧式「xx家宽」或「xx机房」统一规范
	if strings.Contains(rem, "出口机房") {
		rem = strings.ReplaceAll(rem, "出口机房", "出口分流")
	}
	if strings.Contains(rem, "出口家宽") {
		rem = strings.ReplaceAll(rem, "出口家宽", "家宽")
	}
	if strings.HasSuffix(rem, "家宽") && len(rem) > len("家宽") {
		prefix := strings.TrimSuffix(rem, "家宽")
		prefix = strings.TrimSpace(prefix)
		if prefix != "" && prefix != "出口" {
			rem = fmt.Sprintf("家宽-%s", prefix)
		}
	}
	if !strings.Contains(rem, "家宽") && strings.HasSuffix(rem, "机房") {
		rem = strings.TrimSuffix(rem, "机房")
		rem = strings.TrimSpace(rem)
	}

	// 6. 若形如「订阅名 地区」(中间为空格而非连字符)，规范化替换为「订阅名-地区」
	if strings.Contains(rem, " ") && !strings.Contains(rem, "-") {
		parts := strings.Fields(rem)
		if len(parts) == 2 {
			rem = parts[0] + "-" + parts[1]
		}
	}

	// 7. 清理多余的双重/残留括号与空括号
	for strings.Contains(rem, "((") && strings.Contains(rem, "))") {
		rem = strings.ReplaceAll(rem, "((", "(")
		rem = strings.ReplaceAll(rem, "))", ")")
	}
	rem = strings.ReplaceAll(rem, "()", "")
	rem = strings.ReplaceAll(rem, "( )", "")
	rem = strings.TrimPrefix(rem, "(")
	rem = strings.TrimSuffix(rem, ")")

	return strings.TrimSpace(strings.Join(strings.Fields(rem), " "))
}

// formatTunnelExitRemark 根据具体的 Tunnel 生成人类友好的标准出口名称
// 1. 家宽出口（VPN Gate 或 residential）：
//    格式为「家宽-国家」，如「家宽-日本」、「家宽-美国」；无法识别国家时显示「家宽」；
// 2. 其它出口订阅（自定义订阅源 / WARP / Windscribe / Proton / Opera 等）：
//    格式为「订阅名称-国家/地区」，如「WARP-香港」、「Windscribe-洛杉矶」、「Proton-日本」、「我的机场-香港」；
//    无法识别国家/地区时显示「订阅名称」；
// 3. 杜绝出现 (vpngate)、(Vpngate) 等内部变量与英文名称
func formatTunnelExitRemark(t *Tunnel) string {
	if t == nil {
		return "出口分流"
	}

	isVpngate := t.Kind == "vpngate" || strings.Contains(strings.ToLower(t.TargetSourceID), "vpngate") || strings.Contains(strings.ToLower(t.TargetRegion), "vpngate") || (t.IPType == "residential" && t.Kind != "custom")

	// 1. VPN Gate / 家宽出口 -> 规范为「家宽-国家」
	if isVpngate {
		sub := cleanSubRegion(t.TargetRegion)
		if sub == "" {
			sub = countryNameCN(t.Node.CountryCode, t.Node.Country)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("家宽-%s", sub)
		}
		return "家宽"
	}

	// 2. 其它出口订阅 (自定义订阅 / 预设出站) -> 规范为「订阅名称-国家/地区」
	srcName := "自定义订阅"
	srcID := t.TargetSourceID
	if srcID == "" {
		srcID = t.Node.SourceID
	}
	srcLower := strings.ToLower(srcID)
	hostLower := strings.ToLower(t.Node.HostName)

	if strings.Contains(srcLower, "warp") || strings.Contains(hostLower, "warp") || strings.Contains(hostLower, "cloudflareclient") {
		srcName = "WARP"
	} else if strings.Contains(srcLower, "windscribe") || strings.Contains(hostLower, "windscribe") || strings.Contains(hostLower, "totallyacdn") {
		srcName = "Windscribe"
	} else if strings.Contains(srcLower, "proton") || strings.Contains(hostLower, "proton") {
		srcName = "Proton"
	} else if strings.Contains(srcLower, "opera") || strings.Contains(hostLower, "opera") {
		srcName = "Opera"
	} else if globalCustomStore != nil {
		globalCustomStore.mu.RLock()
		if s, ok := globalCustomStore.Sources[srcID]; ok && s.Name != "" {
			srcName = s.Name
		} else if s, ok := globalCustomStore.Sources["preset-"+srcID]; ok && s.Name != "" {
			srcName = s.Name
		} else if idx := strings.Index(srcID, ":"); idx > 0 {
			pfx := srcID[:idx]
			if s, ok := globalCustomStore.Sources["preset-"+pfx]; ok && s.Name != "" {
				srcName = s.Name
			} else if s, ok := globalCustomStore.Sources[pfx]; ok && s.Name != "" {
				srcName = s.Name
			}
		}
		globalCustomStore.mu.RUnlock()
	}

	// 提取国家/地区或城市
	sub := cleanSubRegion(t.TargetRegion)
	if sub == "" && srcName == "Windscribe" {
		for _, c := range []string{"洛杉矶", "西雅图", "纽约", "芝加哥", "温哥华", "多伦多", "蒙特利尔", "伦敦", "法兰克福", "巴黎", "阿姆斯特丹", "苏黎世", "香港", "日本"} {
			if strings.Contains(t.TargetRegion, c) || strings.Contains(t.Node.HostName, c) || strings.Contains(t.Node.Remark, c) {
				sub = c
				break
			}
		}
		if sub == "" {
			if strings.Contains(hostLower, "us-west-084") || strings.Contains(hostLower, "seattle") {
				sub = "西雅图"
			} else if strings.Contains(hostLower, "us-west") {
				sub = "洛杉矶"
			} else if strings.Contains(hostLower, "us-east") {
				sub = "纽约"
			}
		}
	}
	if sub == "" {
		cName := countryNameCN(t.Node.CountryCode, t.Node.Country)
		if cName != "" && cName != "海外" && cName != "ALL" {
			sub = cName
		}
	}
	if sub == "" && t.Node.Remark != "" && !strings.Contains(t.Node.Remark, "://") && !strings.Contains(t.Node.Remark, "@") && t.Node.Remark != t.Node.IP {
		sub = cleanExitName(t.Node.Remark)
		if sub == srcName {
			sub = ""
		}
	}

	if strings.HasPrefix(sub, srcName) {
		sub = strings.TrimPrefix(sub, srcName)
		sub = strings.TrimLeft(sub, "- _/:\t")
		sub = strings.TrimSpace(sub)
	}

	if sub != "" && sub != "海外" && sub != "ALL" {
		return fmt.Sprintf("%s-%s", srcName, sub)
	}
	return srcName
}

// formatExitRemark 将 region, poolType, host 转换为人类友好的出口描述
func formatExitRemark(region, poolType, host string) string {
	lowerReg := strings.ToLower(region)
	lowerHost := strings.ToLower(host)

	// 0. VPN Gate / 家宽出站 -> 统一规范为「家宽-国家」(如「家宽-日本」)
	if strings.Contains(lowerReg, "vpngate") || strings.Contains(lowerHost, "vpngate") || strings.HasPrefix(lowerHost, "vpn") || poolType == "residential" || strings.HasPrefix(region, "SRC:vpngate") {
		sub := cleanSubRegion(region)
		if sub == "" && host != "" {
			sub = findCountryNameForHost(host)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("家宽-%s", sub)
		}
		return "家宽"
	}

	// 1. WARP 官方/原生出站 -> 规范为「WARP」或「WARP-地区」
	if strings.Contains(lowerReg, "warp") || strings.Contains(lowerHost, "warp") || strings.Contains(lowerHost, "cloudflare") {
		sub := cleanSubRegion(region)
		if sub == "" && host != "" {
			sub = findCountryNameForHost(host)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("WARP-%s", sub)
		}
		return "WARP"
	}

	// 2. Windscribe 出口 -> 规范为「Windscribe-城市/地区」
	if strings.Contains(lowerReg, "windscribe") || strings.Contains(lowerHost, "windscribe") || strings.Contains(lowerHost, "totallyacdn.com") {
		city := ""
		for _, c := range []string{"洛杉矶", "西雅图", "纽约", "芝加哥", "温哥华", "多伦多", "蒙特利尔", "伦敦", "法兰克福", "巴黎", "阿姆斯特丹", "苏黎世", "香港", "日本"} {
			if strings.Contains(region, c) || strings.Contains(host, c) {
				city = c
				break
			}
		}
		if city == "" {
			if strings.Contains(lowerHost, "us-west-084") || strings.Contains(lowerReg, "seattle") || strings.Contains(lowerHost, "seattle") {
				city = "西雅图"
			} else if strings.Contains(lowerHost, "us-west") {
				city = "洛杉矶"
			} else if strings.Contains(lowerHost, "us-east") {
				city = "纽约"
			}
		}
		if city == "" && host != "" {
			city = findCountryNameForHost(host)
		}
		if city != "" && city != "海外" && city != "ALL" {
			return fmt.Sprintf("Windscribe-%s", city)
		}
		return "Windscribe"
	}

	// 3. Proton 出口 -> 规范为「Proton-国家」
	if strings.Contains(lowerReg, "proton") || strings.Contains(lowerHost, "proton") {
		sub := cleanSubRegion(region)
		if sub == "" {
			for _, c := range []string{"日本", "新加坡", "美国", "香港", "英国", "德国", "荷兰"} {
				if strings.Contains(region, c) || strings.Contains(host, c) {
					sub = c
					break
				}
			}
			if sub == "" {
				if strings.Contains(lowerHost, "jp") {
					sub = "日本"
				} else if strings.Contains(lowerHost, "sg") {
					sub = "新加坡"
				} else if strings.Contains(lowerHost, "us") {
					sub = "美国"
				}
			}
		}
		if sub == "" && host != "" {
			sub = findCountryNameForHost(host)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("Proton-%s", sub)
		}
		return "Proton"
	}

	// 4. Opera 出口 -> 规范为「Opera-地区」
	if strings.Contains(lowerReg, "opera") || strings.Contains(lowerHost, "opera") {
		sub := cleanSubRegion(region)
		if sub == "" && host != "" {
			sub = findCountryNameForHost(host)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("Opera-%s", sub)
		}
		return "Opera"
	}

	// 5. 自定义订阅源 SRC:<sourceID>:<subRegion> -> 规范为「订阅名称-国家/地区」
	if strings.HasPrefix(region, "SRC:") {
		parts := strings.Split(region, ":")
		srcName := "自定义"
		if len(parts) >= 2 {
			srcID := parts[1]
			if srcID == "vpngate" {
				sub := cleanSubRegion(region)
				if sub == "" && host != "" {
					sub = findCountryNameForHost(host)
				}
				if sub != "" && sub != "海外" && sub != "ALL" {
					return fmt.Sprintf("家宽-%s", sub)
				}
				return "家宽"
			}
			if globalCustomStore != nil {
				globalCustomStore.mu.RLock()
				if s, ok := globalCustomStore.Sources[srcID]; ok && s.Name != "" {
					srcName = s.Name
				} else if s, ok := globalCustomStore.Sources["preset-"+srcID]; ok && s.Name != "" {
					srcName = s.Name
				}
				globalCustomStore.mu.RUnlock()
			}
			if srcName == "自定义" && len(srcID) > 0 {
				srcName = strings.ToUpper(srcID[:1]) + srcID[1:]
			}
		}
		sub := cleanSubRegion(region)
		if sub == "" && host != "" {
			sub = findCountryNameForHost(host)
		}
		if strings.HasPrefix(sub, srcName) {
			sub = strings.TrimPrefix(sub, srcName)
			sub = strings.TrimLeft(sub, "- _/:\t")
			sub = strings.TrimSpace(sub)
		}
		if sub != "" && sub != "海外" && sub != "ALL" {
			return fmt.Sprintf("%s-%s", srcName, sub)
		}
		return srcName
	}

	// 6. 标准国家/地区出口
	if region != "" && !strings.HasPrefix(region, "SRC:") && region != "CUSTOM" && region != "ALL" {
		cName := countryNameCN(region, "")
		if poolType == "residential" {
			return fmt.Sprintf("家宽-%s", cName)
		}
		return cName
	}

	if poolType == "residential" {
		if host != "" {
			if cName := findCountryNameForHost(host); cName != "" && cName != "海外" {
				return fmt.Sprintf("家宽-%s", cName)
			}
		}
		return "家宽"
	}
	return "出口分流"
}

type branchBinding struct {
	TemplateID int    `json:"template_id"`
	Slot       int    `json:"slot,omitempty"`
	Host       string `json:"host,omitempty"`
	Region     string `json:"region,omitempty"`
	PoolType   string `json:"pool_type,omitempty"`
	Remark     string `json:"remark,omitempty"`
}

func branchBindingsPath(workDir string) string {
	workDir = resolveWorkDir(workDir)
	return filepath.Join(workDir, "sui_branch_bindings.json")
}

func loadBranchBindings(workDir string) []branchBinding {
	suiBranchBindingMu.Lock()
	defer suiBranchBindingMu.Unlock()
	return loadBranchBindingsUnlocked(workDir)
}

func loadBranchBindingsUnlocked(workDir string) []branchBinding {
	workDir = resolveWorkDir(workDir)
	p := branchBindingsPath(workDir)
	blob, err := os.ReadFile(p)
	if err != nil {
		// 首次运行如果 sui 专属文件不存在，尝试从旧的通用 branch_bindings.json 迁移
		legacyPath := filepath.Join(workDir, "branch_bindings.json")
		if legacyBlob, err2 := os.ReadFile(legacyPath); err2 == nil {
			var legacyList []branchBinding
			if err3 := json.Unmarshal(legacyBlob, &legacyList); err3 == nil {
				_ = atomicWriteFile(p, legacyBlob, 0600)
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

func saveBranchBinding(workDir string, binding branchBinding) {
	suiBranchBindingMu.Lock()
	defer suiBranchBindingMu.Unlock()
	list := loadBranchBindingsUnlocked(workDir)
	var updated []branchBinding
	exists := false
	for _, b := range list {
		if b.TemplateID == binding.TemplateID && (b.Host == binding.Host || (b.Slot > 0 && b.Slot == binding.Slot)) {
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
		_ = atomicWriteFile(branchBindingsPath(workDir), data, 0600)
	}
}

func saveAllBranchBindings(workDir string, list []branchBinding) {
	suiBranchBindingMu.Lock()
	defer suiBranchBindingMu.Unlock()
	data, err := json.MarshalIndent(list, "", "  ")
	if err == nil {
		_ = atomicWriteFile(branchBindingsPath(workDir), data, 0600)
	}
}

func removeBranchBinding(workDir string, templateID int, host string, slot int) {
	suiBranchBindingMu.Lock()
	defer suiBranchBindingMu.Unlock()
	list := loadBranchBindingsUnlocked(workDir)
	var updated []branchBinding
	for _, b := range list {
		match := false
		if templateID <= 0 || b.TemplateID == templateID {
			if slot > 0 && b.Slot == slot {
				match = true
			}
			if host != "" {
				hClean := strings.TrimSpace(host)
				if b.Host == hClean || sanitizeTag(b.Host) == sanitizeTag(hClean) ||
					hClean == fmt.Sprintf("_s%d", b.Slot) || hClean == fmt.Sprintf("s%d", b.Slot) ||
					(isSplitUser(hClean) && parseSlotFromClientName(hClean) == b.Slot) {
					match = true
				}
			}
			if slot <= 0 && host == "" {
				match = true
			}
		}
		if !match {
			updated = append(updated, b)
		}
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err == nil {
		_ = atomicWriteFile(branchBindingsPath(workDir), data, 0600)
	}
}

func ensureSUIClientProtocolConfig(clientCfgObj map[string]map[string]any, tplType string, clientName, uuidStr, passStr, flowStr string) {
	if tplType == "" {
		tplType = "vless"
	}
	if clientCfgObj[tplType] == nil {
		clientCfgObj[tplType] = make(map[string]any)
	}
	targetCfg := clientCfgObj[tplType]
	switch tplType {
	case "vless":
		if _, ok := targetCfg["name"]; !ok {
			targetCfg["name"] = clientName
		}
		if _, ok := targetCfg["uuid"]; !ok {
			targetCfg["uuid"] = uuidStr
		}
		if flowStr != "" {
			targetCfg["flow"] = flowStr
		}
	case "vmess":
		if _, ok := targetCfg["name"]; !ok {
			targetCfg["name"] = clientName
		}
		if _, ok := targetCfg["uuid"]; !ok {
			targetCfg["uuid"] = uuidStr
		}
		if _, ok := targetCfg["alterId"]; !ok {
			targetCfg["alterId"] = 0
		}
	case "tuic":
		if _, ok := targetCfg["name"]; !ok {
			targetCfg["name"] = clientName
		}
		if _, ok := targetCfg["uuid"]; !ok {
			targetCfg["uuid"] = uuidStr
		}
		if _, ok := targetCfg["password"]; !ok {
			targetCfg["password"] = passStr
		}
	case "trojan", "hysteria2", "hy2":
		if _, ok := targetCfg["name"]; !ok {
			targetCfg["name"] = clientName
		}
		if _, ok := targetCfg["password"]; !ok {
			targetCfg["password"] = passStr
		}
	case "shadowsocks", "ss":
		if _, ok := targetCfg["name"]; !ok {
			targetCfg["name"] = clientName
		}
		if _, ok := targetCfg["password"]; !ok {
			targetCfg["password"] = passStr
		}
		if _, ok := targetCfg["method"]; !ok {
			targetCfg["method"] = "2022-blake3-aes-128-gcm"
		}
	case "socks", "socks5", "http", "mixed":
		if _, ok := targetCfg["username"]; !ok {
			targetCfg["username"] = clientName
		}
		if _, ok := targetCfg["password"]; !ok {
			targetCfg["password"] = passStr
		}
	}
	clientCfgObj[tplType] = targetCfg
}

// CloneToTunnels 采用单端口多用户 (Client) 架构：在同一个母入站下创建分流 Client，并配置 sing-box 用户路由
func (s *SUI) CloneToTunnels(templateID int, hosts []string, tunnels []*Tunnel) ([]int, error) {
	inboundsObj, err := s.callAPI(http.MethodGet, fmt.Sprintf("inbounds?id=%d", templateID), nil)
	if err != nil {
		return nil, err
	}
	var inboundsList []map[string]any
	var rawWrap struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(inboundsObj, &rawWrap); err == nil && len(rawWrap.Inbounds) > 0 {
		inboundsList = rawWrap.Inbounds
	} else {
		_ = json.Unmarshal(inboundsObj, &inboundsList)
	}
	if len(inboundsList) == 0 {
		return nil, fmt.Errorf("未找到模板入站 %d", templateID)
	}
	tpl := inboundsList[0]
	tplType, _ := tpl["type"].(string)
	tplType = strings.ToLower(strings.TrimSpace(tplType))
	if tplType == "" {
		tplType = "vless"
	}
	origTag, _ := tpl["tag"].(string)
	if origTag == "" {
		origTag = fmt.Sprintf("inbound-%d", templateID)
	}
	listenPort := 0
	if pVal, ok := tpl["listen_port"].(float64); ok {
		listenPort = int(pVal)
	}

	baseFlow := ""
	allClients, _ := s.apiClients(0)
	var templateClient map[string]any
	for _, c := range allClients {
		name, _ := c["name"].(string)
		if !isSplitUser(name) {
			if inbList, ok := c["inbounds"].([]any); ok {
				for _, item := range inbList {
					if num, ok := item.(float64); ok && int(num) == templateID {
						templateClient = c
						break
					}
				}
			}
			if templateClient == nil {
				templateClient = c
			}
		}
	}

	if templateClient != nil {
		if rawCfg, ok := templateClient["config"]; ok {
			b, _ := json.Marshal(rawCfg)
			var baseCfg map[string]map[string]any
			if err := json.Unmarshal(b, &baseCfg); err == nil {
				if vlessMap, ok := baseCfg["vless"]; ok {
					if f, ok := vlessMap["flow"].(string); ok {
						baseFlow = f
					}
				}
			}
		}
	}

	var createdPorts []int
	for _, host := range hosts {
		var targetTunnel *Tunnel
		for _, t := range tunnels {
			if t.Node.HostName == host {
				targetTunnel = t
				break
			}
		}

		slot := 0
		region := ""
		poolType := ""
		clientRemark := "出口分流"
		if targetTunnel != nil {
			slot = targetTunnel.Slot
			region = targetTunnel.TargetRegion
			poolType = targetTunnel.TargetPoolType
			clientRemark = formatTunnelExitRemark(targetTunnel)
		}

		// 持久化保存分流绑定意图，确保重启或节点轮换后自动恢复
		saveBranchBinding(s.workDir, branchBinding{
			TemplateID: templateID,
			Slot:       slot,
			Host:       host,
			Region:     region,
			PoolType:   poolType,
			Remark:     clientRemark,
		})

		clientName := fmt.Sprintf("soutu%d_s%d", templateID, slot)
		if slot <= 0 {
			clientName = fmt.Sprintf("soutu%d%s", templateID, sanitizeTag(host))
		}

		existing, existingOK, err := s.apiClientByName(clientName)
		if err != nil {
			return createdPorts, fmt.Errorf("查询分流客户端失败: %w", err)
		}
		clientID := 0
		var existingFull map[string]any
		if existingOK {
			if idVal, ok := existing["id"].(float64); ok {
				clientID = int(idVal)
			}
			full, ferr := s.apiClients(clientID)
			if ferr == nil && len(full) > 0 {
				existingFull = full[0]
			}
		}
		// 固化凭据注入：通过 GetOrCreateSlotCredentials 获取 slot 专属永久凭据
		newUUID, newPass := GetOrCreateSlotCredentials(slot, clientRemark)

		// 精准深拷贝原生主客户端模版的 config，仅替换实际存在的协议字段
		clientCfgObj := make(map[string]map[string]any)
		if existingFull != nil {
			if rawCfg, ok := existingFull["config"]; ok {
				rawBytes, _ := json.Marshal(rawCfg)
				_ = json.Unmarshal(rawBytes, &clientCfgObj)
			}
		}
		if len(clientCfgObj) == 0 && templateClient != nil {
			if rawCfg, ok := templateClient["config"]; ok {
				rawBytes, _ := json.Marshal(rawCfg)
				_ = json.Unmarshal(rawBytes, &clientCfgObj)
			}
		}
		if len(clientCfgObj) == 0 {
			clientCfgObj = map[string]map[string]any{
				"vless": {
					"name": clientName,
					"uuid": newUUID,
					"flow": baseFlow,
				},
			}
		} else {
			// 仅遍历模板中真实存在的协议并替换凭据，绝不塞入未使用的冗余协议
			for proto, vals := range clientCfgObj {
				if vals == nil {
					vals = make(map[string]any)
				}
				if _, hasName := vals["name"]; hasName {
					vals["name"] = clientName
				}
				if _, hasUser := vals["username"]; hasUser {
					vals["username"] = clientName
				}
				if _, hasUUID := vals["uuid"]; hasUUID {
					vals["uuid"] = newUUID
				}
				if _, hasPass := vals["password"]; hasPass {
					vals["password"] = newPass
				}
				if _, hasAuth := vals["auth_str"]; hasAuth {
					vals["auth_str"] = newPass
				}
				if proto == "vless" {
					vals["flow"] = baseFlow
				}
				clientCfgObj[proto] = vals
			}
		}

		ensureSUIClientProtocolConfig(clientCfgObj, tplType, clientName, newUUID, newPass, baseFlow)

		// 通过 s-ui 自身 API 保存/更新分流客户端，由 s-ui 自动生成订阅链接（含 ed/fp 等参数）
		act := "new"
		clientPayload := map[string]any{
			"id":         0,
			"enable":     true,
			"name":       clientName,
			"remark":     clientRemark,
			"config":     clientCfgObj,
			"inbounds":   []int{templateID},
			"links":      []any{},
			"volume":     0,
			"expiry":     0,
			"down":       0,
			"up":         0,
			"desc":       "",
			"group":      "",
			"delayStart": false,
			"autoReset":  false,
			"resetDays":  0,
			"nextReset":  0,
			"totalUp":    0,
			"totalDown":  0,
			"createdAt":  0,
			"onlineAt":   0,
		}
		if existingOK {
			clientPayload["id"] = clientID
			act = "edit"
		}
		if err := s.apiSaveClient(act, clientPayload); err != nil {
			return createdPorts, fmt.Errorf("保存分流客户端 (%s) 失败: %w", clientName, err)
		}

		if err := s.BindUserRoute(clientName, host, tunnels); err != nil {
			return createdPorts, fmt.Errorf("绑定分流路由 (%s) 失败: %w", clientName, err)
		}

		createdPorts = append(createdPorts, listenPort)
	}

	s.restartSingBox()
	s.syncSUIDatabaseLinks(hostPublicIP())
	return createdPorts, nil
}

// syncSUIDatabaseLinks 通过 s-ui API 重新保存分流客户端，让 s-ui 自己生成权威订阅链接，并自动净化默认用户的冗余前缀
func (s *SUI) syncSUIDatabaseLinks(publicHost string) {
	// s-ui 自身会在 /apiv2/save object=clients 时自动生成 clients.links（含 ed/fp 等参数）。
	// 这里对旧的/直连 SQLite 插入过的分流客户端做一次 API 重保存迁移，让 s-ui 重新生成权威链接；
	// 同时对主用户的「默认用户-」前缀进行自动净化，避免原生 s-ui 订阅名称被污染。
	allClients, err := s.apiClients(0)
	if err != nil {
		return
	}
	for _, raw := range allClients {
		name, _ := raw["name"].(string)
		idVal, _ := raw["id"].(float64)
		id := int(idVal)
		if id <= 0 {
			continue
		}
		full, err := s.apiClients(id)
		if err != nil || len(full) == 0 {
			continue
		}
		client := full[0]

		if !isSplitUser(name) {
			// 原生/主客户端净化：若 remark 为"默认用户"，自动清空；并清洗 links 中的「默认用户-」
			rmk, _ := client["remark"].(string)
			needSave := false
			if rmk == "默认用户" {
				client["remark"] = ""
				needSave = true
			}
			if links, ok := client["links"].([]any); ok {
				var preserved []any
				for _, item := range links {
					if m, ok := item.(map[string]any); ok {
						uri, _ := m["uri"].(string)
						rem, _ := m["remark"].(string)
						// 净化清除旧的 vmess-argo 链接以及缺失 TLS 的残缺 vless-argo 链接
						if strings.HasPrefix(uri, "vmess://") && (strings.Contains(rem, "argo") || strings.Contains(uri, "argo")) {
							needSave = true
							continue
						}
						if strings.HasPrefix(uri, "vless://") && (strings.Contains(rem, "argo") || strings.Contains(uri, "argo")) && (!strings.Contains(uri, "security=tls") || !strings.Contains(uri, "sni=") || !strings.Contains(uri, "host=")) {
							needSave = true
							continue
						}
						if u, ok := m["uri"].(string); ok {
							if strings.HasPrefix(u, "vless://") {
								if pu, err := url.Parse(u); err == nil {
									q := pu.Query()
									if q.Get("encryption") == "" {
										q.Set("encryption", "none")
										pu.RawQuery = q.Encode()
										u = pu.String()
										m["uri"] = u
										needSave = true
									}
								}
							}
							cleaned := cleanDefaultUserPrefix(u)
							if cleaned != u {
								m["uri"] = cleaned
								needSave = true
							}
						}
						if r, ok := m["remark"].(string); ok && strings.HasPrefix(r, "默认用户-") {
							m["remark"] = strings.TrimPrefix(r, "默认用户-")
							needSave = true
						}
						preserved = append(preserved, item)
					} else {
						preserved = append(preserved, item)
					}
				}
				client["links"] = preserved
			}
			if needSave {
				if err := s.apiSaveClient("edit", client); err != nil {
					log.Printf("去除主用户 %s 的默认用户前缀失败: %v", name, err)
				} else {
					log.Printf("已自动净化主用户 %s 的节点链接（移除「默认用户-」前缀）", name)
				}
			}
			continue
		}

		// 保留非 local 链接（外部/订阅链接），local 部分交给 s-ui 重新生成
		if links, ok := client["links"].([]any); ok {
			var preserved []any
			for _, item := range links {
				if m, ok := item.(map[string]any); ok {
					if typ, _ := m["type"].(string); typ != "local" {
						preserved = append(preserved, item)
					}
				}
			}
			client["links"] = preserved
		} else {
			client["links"] = []any{}
		}
		if err := s.apiSaveClient("edit", client); err != nil {
			log.Printf("重新生成分流客户端 %s 的 s-ui 链接失败: %v", name, err)
		}
	}
}

func (s *SUI) Rebind(oldHost string, target *Tunnel, tunnels []*Tunnel) error {
	boundMap, err := s.getBoundUserRoutes()
	if err != nil {
		return err
	}
	oldHostTag := sanitizeTag(oldHost)

	newRemark := formatTunnelExitRemark(target)

	reboundUsers := make(map[string]bool)
	for userName, host := range boundMap {
		matched := (host == oldHost || host == oldHostTag)
		if !matched && target.Slot > 0 && parseSlotFromClientName(userName) == target.Slot {
			matched = true
		}
		if matched {
			if err := s.BindUserRoute(userName, target.Node.HostName, tunnels); err != nil {
				return err
			}
			reboundUsers[userName] = true
			// 通过 s-ui 原生 API 更新客户端 remark
			if client, ok, _ := s.apiClientByName(userName); ok {
				client["remark"] = newRemark
				_ = s.apiSaveClient("edit", client)
			}
		}
	}

	// 同步更新持久化分流绑定，并对缺失路由规则的分流客户端自动补齐路由
	bindings := loadBranchBindings(s.workDir)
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
			bindings[i].Remark = newRemark
			if bindings[i].TemplateID > 0 && target.Slot > 0 {
				clientName := fmt.Sprintf("soutu%d_s%d", bindings[i].TemplateID, target.Slot)
				if !reboundUsers[clientName] {
					if client, ok, _ := s.apiClientByName(clientName); ok {
						if err := s.BindUserRoute(clientName, target.Node.HostName, tunnels); err == nil {
							reboundUsers[clientName] = true
						}
						client["remark"] = newRemark
						_ = s.apiSaveClient("edit", client)
					}
				}
			}
		}
	}
	saveAllBranchBindings(s.workDir, bindings)

	s.syncSUIDatabaseLinks(hostPublicIP())
	invalidateInbounds()
	return nil
}

// DeleteBranchesByHost 当出口隧道被删除/停止时，级联删除绑定到该出口上的所有分流分支客户端及路由规则
func (s *SUI) DeleteBranchesByHost(host string, tunnels []*Tunnel) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil
	}
	boundMap, err := s.getBoundUserRoutes()
	if err != nil {
		return err
	}
	oldHostTag := sanitizeTag(host)

	targetTags := map[string]bool{
		host:       true,
		oldHostTag: true,
	}
	for _, part := range strings.Split(host, "-") {
		part = strings.TrimSpace(part)
		if net.ParseIP(part) != nil {
			targetTags[part] = true
			targetTags[sanitizeTag(part)] = true
		}
	}

	deleteByName := func(userName string) {
		if client, ok, err := s.apiClientByName(userName); err != nil {
			log.Printf("查询待删除分流客户端 %s 失败: %v", userName, err)
			return
		} else if ok {
			if idVal, ok := client["id"].(float64); ok {
				_ = s.apiDeleteClient(int(idVal))
			}
		}
		_ = s.BindUserRoute(userName, "", tunnels)
	}

	removeBranchBinding(s.workDir, 0, host, 0)
	removeBranchBinding(s.workDir, 0, oldHostTag, 0)
	for userName, boundHost := range boundMap {
		if targetTags[boundHost] || targetTags[sanitizeTag(boundHost)] {
			deleteByName(userName)
		}
	}

	// 双重保障：通过 s-ui API 清理以该 hostTag 结尾或包含的分流 client
	clients, err := s.apiClients(0)
	if err == nil {
		for _, c := range clients {
			name, _ := c["name"].(string)
			if isSplitUser(name) {
				match := false
				for tag := range targetTags {
					if tag != "" && (strings.HasSuffix(name, tag) || strings.Contains(name, tag)) {
						match = true
						break
					}
				}
				if match {
					if idVal, ok := c["id"].(float64); ok {
						_ = s.apiDeleteClient(int(idVal))
					}
				}
			}
		}
	}
	invalidateInbounds()
	return nil
}

// DeleteBranchesBySlot 当出口槽位被删除/停止时，级联删除绑定到该槽位上的所有 s-ui 分流 Client 及路由规则
func (s *SUI) DeleteBranchesBySlot(slot int, tunnels []*Tunnel) error {
	if slot <= 0 {
		return nil
	}
	clients, err := s.apiClients(0)
	if err == nil {
		for _, c := range clients {
			name, _ := c["name"].(string)
			if isSplitUser(name) && parseSlotFromClientName(name) == slot {
				if idVal, ok := c["id"].(float64); ok {
					_ = s.apiDeleteClient(int(idVal))
				}
				_ = s.BindUserRoute(name, "", tunnels)
			}
		}
	}
	removeBranchBinding(s.workDir, 0, "", slot)
	invalidateInbounds()
	return nil
}

func (s *SUI) ResyncOutbound(t *Tunnel, tunnels []*Tunnel) error {
	return s.syncOutbounds(tunnels)
}

// DeleteInbounds 删除分流分支。若传入 Client ID，删除该 Client 并移除路由规则；若删光分流，恢复纯净直连。
func (s *SUI) DeleteInbounds(ids []int, tunnels []*Tunnel) error {
	for _, id := range ids {
		clients, _ := s.apiClients(id)
		if len(clients) > 0 {
			c := clients[0]
			cName, _ := c["name"].(string)
			if isSplitUser(cName) {
				slot := parseSlotFromClientName(cName)
				tplID := parseTemplateIDFromClientName(cName)
				_ = s.apiDeleteClient(id)
				_ = s.BindUserRoute(cName, "", tunnels)
				removeBranchBinding(s.workDir, tplID, cName, slot)
				continue
			}
		}

		inbs, _ := s.apiInbounds(id)
		if len(inbs) > 0 {
			inb := inbs[0]
			inbTag, _ := inb["tag"].(string)
			if isResidentialBranch(inbTag) {
				_ = s.apiDeleteInbound(id)
				_ = s.BindUserRoute(inbTag, "", tunnels)
				removeBranchBinding(s.workDir, 0, inbTag, 0)
			}
		}
	}

	s.syncSUIDatabaseLinks(hostPublicIP())
	invalidateInbounds()
	return nil
}

// getRealityTLSIDMap 查询 s-ui 中的 Reality TLS 模板 ID 集合，用于准确区分 Reality 与 CDN-TLS
func (s *SUI) getRealityTLSIDMap() map[any]bool {
	res := make(map[any]bool)
	if s == nil || s.client == nil || s.Port <= 0 {
		return res
	}
	tlsObj, err := s.callAPI(http.MethodGet, "tls", nil)
	if err != nil || len(tlsObj) == 0 {
		return res
	}
	var wrap struct {
		TLS []map[string]any `json:"tls"`
	}
	if err := json.Unmarshal(tlsObj, &wrap); err != nil {
		return res
	}
	for _, m := range wrap.TLS {
		isReality := false
		if name, _ := m["name"].(string); strings.Contains(strings.ToLower(name), "reality") {
			isReality = true
		}
		if srv, ok := m["server"].(map[string]any); ok && srv != nil {
			if rMap, ok := srv["reality"].(map[string]any); ok && rMap != nil {
				if rEn, exists := rMap["enabled"].(bool); !exists || rEn {
					isReality = true
				}
			}
		}
		if isReality && m["id"] != nil {
			res[m["id"]] = true
			if tid := int(getFloat(m["id"])); tid > 0 {
				res[tid] = true
			}
		}
	}
	return res
}

// removeUserRoutes 批量从 s-ui sing-box 路由规则中移除指定分流用户的路由，不触碰共享隧道池与其他节点
func (s *SUI) removeUserRoutes(userNames map[string]bool) error {
	if len(userNames) == 0 {
		return nil
	}
	configObj, err := s.callAPI(http.MethodGet, "config", nil)
	if err != nil {
		return err
	}
	var cfg map[string]any
	if err := json.Unmarshal(configObj, &cfg); err != nil {
		return err
	}
	rawConfig, _ := cfg["config"].(map[string]any)
	if rawConfig == nil {
		rawConfig = cfg
	}
	route, _ := rawConfig["route"].(map[string]any)
	if route == nil {
		return nil
	}
	rules, _ := route["rules"].([]any)
	newRules := make([]any, 0, len(rules))
	changed := false

	for _, r := range rules {
		ruleMap, ok := r.(map[string]any)
		if !ok {
			newRules = append(newRules, r)
			continue
		}
		users := toSUITagSlice(ruleMap["auth_user"])
		usedLegacyKey := false
		if len(users) == 0 {
			users = toSUITagSlice(ruleMap["user"])
			usedLegacyKey = len(users) > 0
		}
		if len(users) == 0 {
			newRules = append(newRules, r)
			continue
		}
		var kept []string
		removedAny := false
		for _, u := range users {
			if userNames[u] {
				removedAny = true
			} else {
				kept = append(kept, u)
			}
		}
		if !removedAny {
			newRules = append(newRules, r)
			continue
		}
		changed = true
		if len(kept) == 0 {
			continue
		}
		if usedLegacyKey {
			delete(ruleMap, "user")
		}
		ruleMap["auth_user"] = kept
		newRules = append(newRules, ruleMap)
	}

	if !changed {
		return nil
	}
	route["rules"] = ensureSUIRouteRules(newRules, s.collectEndpointTags(rawConfig), s.collectInboundTags(rawConfig))
	rawConfig["route"] = route
	configBytes, _ := json.Marshal(rawConfig)
	form := url.Values{
		"object": {"config"},
		"action": {"edit"},
		"data":   {string(configBytes)},
	}
	_, err = s.callAPI(http.MethodPost, "save", form)
	return err
}

// DeleteCdnTLSInbound 严格校验并删除 s-ui 中的单个 vless-cdn-tls 母入站及其关联分流客户端、路由规则与状态，然后重载生效
func (s *SUI) DeleteCdnTLSInbound(id int, tunnels []*Tunnel) (*DeleteCdnTLSNodeResult, int, error) {
	if id <= 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("无效的节点 ID: %d", id)
	}

	inbs, err := s.apiInbounds(id)
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("查询 s-ui 入站失败: %w", err)
	}
	var targetInb map[string]any
	for _, item := range inbs {
		if int(getFloat(item["id"])) == id {
			targetInb = item
			break
		}
	}
	if targetInb == nil {
		return nil, http.StatusNotFound, fmt.Errorf("节点不存在 (ID: %d)", id)
	}

	tag, _ := targetInb["tag"].(string)
	port := int(getFloat(targetInb["listen_port"]))
	realityTIDMap := s.getRealityTLSIDMap()
	if !isSUICdnTLSInboundMap(targetInb, realityTIDMap) {
		return nil, http.StatusForbidden, fmt.Errorf("仅允许删除 vless-cdn-tls 类型的节点，禁止删除基础节点 (%s)", tag)
	}

	removedSplitUsers := make(map[string]bool)
	removedBranches := 0

	// 1. 清理关联客户端：删除该入站专属的分流客户端，解绑主客户端中的该入站引用（严禁删除主客户端）
	clients, err := s.apiClients(0)
	if err == nil {
		for _, c := range clients {
			cid := int(getFloat(c["id"]))
			cName, _ := c["name"].(string)
			rawInbs, _ := c["inbounds"].([]any)

			hasTarget := false
			var remainingIDs []int
			for _, v := range rawInbs {
				inbID := int(getFloat(v))
				if inbID == id {
					hasTarget = true
				} else if inbID > 0 {
					remainingIDs = append(remainingIDs, inbID)
				}
			}

			if isSplitUser(cName) {
				if hasTarget || parseTemplateIDFromClientName(cName) == id {
					removedSplitUsers[cName] = true
					if len(remainingIDs) == 0 {
						if cid > 0 {
							_ = s.apiDeleteClient(cid)
						}
						removedBranches++
					} else {
						targetCli := c
						if cid > 0 {
							if full, ferr := s.apiClients(cid); ferr == nil && len(full) > 0 {
								targetCli = full[0]
							}
						}
						targetCli["inbounds"] = remainingIDs
						_ = s.apiSaveClient("edit", targetCli)
						removedBranches++
					}
				}
				continue
			}

			// 主客户端/普通客户端：仅从其 inbounds 列表移除被删入站 ID，并清理对应残留链接
			if hasTarget {
				targetCli := c
				if cid > 0 {
					if full, ferr := s.apiClients(cid); ferr == nil && len(full) > 0 {
						targetCli = full[0]
					}
				}
				if remainingIDs == nil {
					remainingIDs = []int{}
				}
				targetCli["inbounds"] = remainingIDs
				if links, ok := targetCli["links"].([]any); ok && tag != "" {
					baseTag := getBaseTag(tag)
					var keptLinks []any
					for _, item := range links {
						if m, ok := item.(map[string]any); ok {
							rem, _ := m["remark"].(string)
							if rem == tag || rem == baseTag || getBaseTag(rem) == baseTag {
								continue
							}
						}
						keptLinks = append(keptLinks, item)
					}
					targetCli["links"] = keptLinks
				}
				_ = s.apiSaveClient("edit", targetCli)
			}
		}
	}

	// 2. 清理关联分流用户的路由规则（不触碰共享隧道池出站与其他节点路由）
	if err := s.removeUserRoutes(removedSplitUsers); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("清理分流路由规则失败: %w", err)
	}

	// 3. 删除 s-ui 入站本体
	if err := s.apiDeleteInbound(id); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("删除 s-ui 入站失败: %w", err)
	}

	// 4. 清理持久化分流绑定与节点/分支开关状态
	removeBranchBinding(s.workDir, id, "", 0)
	clearBranchTogglesByBaseTag(tag, port)

	// 5. 触发 sing-box 重载生效并刷新订阅链接与缓存
	s.restartSingBox()
	s.syncSUIDatabaseLinks(hostPublicIP())
	invalidateInbounds()

	return &DeleteCdnTLSNodeResult{
		ID:              id,
		Tag:             tag,
		Port:            port,
		RemovedBranches: removedBranches,
	}, http.StatusOK, nil
}

func (s *SUI) inboundClients(inboundID int) []string {
	clients, err := s.apiClients(0)
	if err != nil {
		return nil
	}
	var names []string
	for _, c := range clients {
		if inbList, ok := c["inbounds"].([]any); ok {
			for _, item := range inbList {
				if num, ok := item.(float64); ok && int(num) == inboundID {
					if n, ok := c["name"].(string); ok && n != "" {
						names = append(names, n)
					}
					break
				}
			}
		}
	}
	return names
}

func (s *SUI) InboundDetail(id int, publicHost string) (*InboundDetail, error) {
	inbounds, err := s.Inbounds(nil)
	if err != nil {
		return nil, err
	}
	for _, inb := range inbounds {
		if inb.ID == id {
			detail := &InboundDetail{
				Inbound: Inbound{
					ID:       inb.ID,
					Port:     inb.Port,
					Protocol: inb.Protocol,
					Remark:   inb.Remark,
					Enable:   inb.Enable,
					Tag:      inb.Tag,
					BoundTo:  inb.BoundTo,
					BoundUp:  inb.BoundUp,
				},
				Listen: "0.0.0.0",
			}
			links, _ := s.InboundLinks([]int{id}, publicHost)
			detail.Links = links

			clients := s.inboundClients(id)
			for _, c := range clients {
				detail.Clients = append(detail.Clients, ClientInfo{
					Email:  c,
					ID:     c,
					Enable: true,
				})
			}
			return detail, nil
		}
	}
	return nil, fmt.Errorf("入站 %d 不存在", id)
}

func (s *SUI) buildLinksFromInbound(outJsonBytes, addrsBytes, clientConfigBytes []byte, publicHost string, tag string) []string {
	if len(outJsonBytes) == 0 {
		return nil
	}
	var out struct {
		Type       string `json:"type"`
		Server     string `json:"server"`
		ServerPort int    `json:"server_port"`
		ListenPort int    `json:"listen_port"`
		Tag        string `json:"tag"`
		TLS        struct {
			Enabled    bool     `json:"enabled"`
			ServerName string   `json:"server_name"`
			ALPN       []string `json:"alpn"`
			Reality    struct {
				Enabled   bool   `json:"enabled"`
				PublicKey string `json:"public_key"`
				ShortID   string `json:"short_id"`
			} `json:"reality"`
			UTLS struct {
				Enabled     bool   `json:"enabled"`
				Fingerprint string `json:"fingerprint"`
			} `json:"utls"`
			Insecure bool `json:"insecure"`
		} `json:"tls"`
		Transport struct {
			Type                string            `json:"type"`
			Path                string            `json:"path"`
			Host                string            `json:"host"`
			Headers             map[string]string `json:"headers"`
			ServiceName         string            `json:"service_name"`
			EarlyDataHeaderName string            `json:"early_data_header_name"`
			MaxEarlyData        int               `json:"max_early_data"`
		} `json:"transport"`
		Users []struct {
			Name string `json:"name"`
			UUID string `json:"uuid"`
			Flow string `json:"flow"`
		} `json:"users"`
		CongestionControl string `json:"congestion_control"`
		ZeroRTTHandshake  bool   `json:"zero_rtt_handshake"`
	}
	if err := json.Unmarshal(outJsonBytes, &out); err != nil {
		return nil
	}

	if out.Type == "" {
		out.Type = "vless"
	}
	serverTLSEnabled := out.TLS.Enabled
	tagLower := strings.ToLower(tag)
	outTagLower := strings.ToLower(out.Tag)
	isCdnTLS := !out.TLS.Reality.Enabled && strings.ToLower(out.Type) == "vless" &&
		(strings.Contains(tagLower, "cdn") || strings.Contains(outTagLower, "cdn") || (out.Transport.Type == "ws" && serverTLSEnabled))

	if !out.TLS.Enabled && (out.ServerPort == 443 || strings.Contains(tagLower, "tls") || strings.Contains(tagLower, "cdn")) {
		out.TLS.Enabled = true
		if out.TLS.ServerName == "" {
			out.TLS.ServerName = publicHost
		}
	}

	type AddrItem struct {
		Server     string `json:"server"`
		ServerPort int    `json:"server_port"`
		Remark     string `json:"remark"`
		TLS        struct {
			Enabled    bool     `json:"enabled"`
			ServerName string   `json:"server_name"`
			ALPN       []string `json:"alpn"`
			Insecure   bool     `json:"insecure"`
			DisableSNI bool     `json:"disable_sni"`
			UTLS       struct {
				Enabled     bool   `json:"enabled"`
				Fingerprint string `json:"fingerprint"`
			} `json:"utls"`
		} `json:"tls"`
	}
	var addrs []AddrItem
	if len(addrsBytes) > 0 {
		_ = json.Unmarshal(addrsBytes, &addrs)
	}

	isArgo := !serverTLSEnabled && !isCdnTLS &&
		((strings.Contains(outTagLower, "argo") || strings.Contains(tagLower, "argo")) ||
			(out.Transport.Type == "ws" && (out.ServerPort == 0 || out.ListenPort > 0)))
	tunnelHost := ""
	if out.Transport.Headers != nil && out.Transport.Headers["Host"] != "" {
		tunnelHost = out.Transport.Headers["Host"]
	} else if out.Transport.Headers != nil && out.Transport.Headers["host"] != "" {
		tunnelHost = out.Transport.Headers["host"]
	} else if out.Transport.Host != "" {
		tunnelHost = out.Transport.Host
	} else if out.TLS.ServerName != "" && net.ParseIP(out.TLS.ServerName) == nil {
		tunnelHost = out.TLS.ServerName
	}
	var gatewayWsPath string
	if s != nil && s.workDir != "" {
		metaPath := filepath.Join(s.workDir, "gateway_meta.json")
		if b, err := os.ReadFile(metaPath); err == nil {
			var meta struct {
				Domain string `json:"domain"`
				WsPath string `json:"ws_path"`
			}
			if json.Unmarshal(b, &meta) == nil {
				if meta.Domain != "" && tunnelHost == "" {
					tunnelHost = strings.TrimSpace(meta.Domain)
				}
				gatewayWsPath = strings.TrimSpace(meta.WsPath)
			}
		}
		if tunnelHost == "" {
			domPath := filepath.Join(s.workDir, "tunnel_domain")
			if b, err := os.ReadFile(domPath); err == nil {
				d := strings.TrimSpace(string(b))
				if d != "" && net.ParseIP(d) == nil {
					tunnelHost = d
				}
			}
		}
	}
	if isArgo {
		out.TLS.Enabled = true
		if out.TLS.ServerName == "" && tunnelHost != "" {
			out.TLS.ServerName = tunnelHost
		}
	}

	if len(addrs) == 0 {
		serverHost := publicHost
		if (isArgo || isCdnTLS) && tunnelHost != "" {
			serverHost = tunnelHost
		}
		if serverHost == "127.0.0.1" || serverHost == "localhost" || serverHost == "" {
			if publicHost != "" {
				serverHost = publicHost
			} else {
				serverHost = s.Host
			}
		}
		port := out.ServerPort
		if port <= 0 {
			port = out.ListenPort
		}
		if isArgo {
			port = 443
		}
		// 隧道/Argo 或 CDN-TLS 场景回显域名；直连场景回显本机公网地址（IPv4/IPv6 有几个回显几个）
		if (isArgo || isCdnTLS) && serverHost != "" && net.ParseIP(serverHost) == nil {
			addrs = append(addrs, AddrItem{
				Server:     serverHost,
				ServerPort: port,
				Remark:     "",
			})
		} else {
			v4 := hostPublicIP()
			v6 := hostPublicIPv6()
			if v4 == "" && v6 == "" {
				v4 = serverHost
			}
			if v4 != "" {
				addrs = append(addrs, AddrItem{Server: v4, ServerPort: port, Remark: ""})
			}
			if v6 != "" {
				addrs = append(addrs, AddrItem{Server: v6, ServerPort: port, Remark: ""})
			}
		}
	}

	var clientCfg map[string]map[string]any
	if err := json.Unmarshal(clientConfigBytes, &clientCfg); err != nil {
		var str string
		if err2 := json.Unmarshal(clientConfigBytes, &str); err2 == nil {
			_ = json.Unmarshal([]byte(str), &clientCfg)
		}
	}

	baseRemark := tag
	if baseRemark == "" {
		baseRemark = out.Tag
	}

	var links []string
	defaultAddrPort := out.ServerPort
	if defaultAddrPort <= 0 {
		defaultAddrPort = out.ListenPort
	}
	if isArgo {
		defaultAddrPort = 443
	}
	for _, rawAddr := range addrs {
		cleaned := sanitizeNodeAddrItem(NodeAddrItem{Server: rawAddr.Server, ServerPort: rawAddr.ServerPort, Remark: rawAddr.Remark}, defaultAddrPort)
		host := cleaned.Server
		if host == "" {
			host = publicHost
		}
		if host == "127.0.0.1" || host == "localhost" || host == "" {
			if publicHost != "" {
				host = publicHost
			} else {
				host = s.Host
			}
		}
		port := cleaned.ServerPort
		if port <= 0 {
			if isArgo {
				port = 443
			} else {
				port = out.ServerPort
				if port <= 0 {
					port = out.ListenPort
				}
			}
		}

		remark := baseRemark
		if cleaned.Remark != "" && cleaned.Remark != baseRemark {
			remark = fmt.Sprintf("%s - %s", baseRemark, cleaned.Remark)
		}

		switch strings.ToLower(out.Type) {
		case "vless":
			u := clientCfg["vless"]["uuid"]
			uuidStr, _ := u.(string)
			if uuidStr == "" && len(out.Users) > 0 && out.Users[0].UUID != "" {
				uuidStr = out.Users[0].UUID
			}
			if uuidStr == "" {
				uuidStr = "auto"
			}
			v := url.Values{}
			v.Set("encryption", "none")
			tp := out.Transport.Type
			if tp == "" {
				tp = "tcp"
			}
			v.Set("type", tp)
			path := out.Transport.Path
			if isArgo && (path == "" || path == "/") && gatewayWsPath != "" {
				path = "/" + strings.TrimPrefix(gatewayWsPath, "/")
			}
			if path != "" {
				maxEd := out.Transport.MaxEarlyData
				if maxEd <= 0 && isArgo {
					maxEd = 2560
				}
				edHdr := out.Transport.EarlyDataHeaderName
				if edHdr == "" && isArgo {
					edHdr = "Sec-WebSocket-Protocol"
				}
				if maxEd > 0 && (edHdr == "Sec-WebSocket-Protocol" || edHdr == "") {
					sep := "?"
					if strings.Contains(path, "?") {
						sep = "&"
					}
					path = fmt.Sprintf("%s%sed=%d", path, sep, maxEd)
				}
				v.Set("path", path)
			}
			hostToUse := ""
			if out.Transport.Headers != nil && out.Transport.Headers["Host"] != "" {
				hostToUse = out.Transport.Headers["Host"]
			} else if out.Transport.Headers != nil && out.Transport.Headers["host"] != "" {
				hostToUse = out.Transport.Headers["host"]
			} else if out.Transport.Host != "" {
				hostToUse = out.Transport.Host
			} else if isArgo && tunnelHost != "" {
				hostToUse = tunnelHost
			}
			if hostToUse != "" {
				v.Set("host", hostToUse)
			}
			if out.Transport.ServiceName != "" {
				v.Set("serviceName", out.Transport.ServiceName)
			}
			tlsEnabled := out.TLS.Enabled || rawAddr.TLS.Enabled || port == 443 || (isArgo && port != 80) || isCdnTLS
			if tlsEnabled {
				sniToUse := rawAddr.TLS.ServerName
				if sniToUse == "" {
					sniToUse = out.TLS.ServerName
				}
				if (isArgo || isCdnTLS) && tunnelHost != "" {
					if sniToUse == "" || net.ParseIP(sniToUse) != nil {
						sniToUse = tunnelHost
					}
				}
				if sniToUse == "" {
					sniToUse = publicHost
				}

				if out.TLS.Reality.Enabled {
					v.Set("security", "reality")
					v.Set("pbk", out.TLS.Reality.PublicKey)
					v.Set("sid", out.TLS.Reality.ShortID)
				} else {
					v.Set("security", "tls")
					if !isCdnTLS && (out.TLS.Insecure || rawAddr.TLS.Insecure) {
						v.Set("allowInsecure", "1")
					} else if isCdnTLS && rawAddr.TLS.Insecure {
						v.Set("allowInsecure", "1")
					}
				}
				if sniToUse != "" && !rawAddr.TLS.DisableSNI {
					v.Set("sni", sniToUse)
				}
				alpnList := rawAddr.TLS.ALPN
				if len(alpnList) == 0 {
					alpnList = out.TLS.ALPN
				}
				if len(alpnList) == 0 && isCdnTLS {
					alpnList = []string{"http/1.1"}
				}
				if len(alpnList) > 0 {
					v.Set("alpn", strings.Join(alpnList, ","))
				}
				fp := out.TLS.UTLS.Fingerprint
				if fp == "" {
					fp = rawAddr.TLS.UTLS.Fingerprint
				}
				if fp == "" {
					fp = "chrome"
				}
				v.Set("fp", fp)
				if flow, ok := clientCfg["vless"]["flow"].(string); ok && flow != "" && tp == "tcp" {
					v.Set("flow", flow)
				}
				if tp == "ws" {
					h := v.Get("host")
					if h == "" {
						if tunnelHost != "" {
							h = tunnelHost
						} else if sniToUse != "" && net.ParseIP(sniToUse) == nil {
							h = sniToUse
						}
					}
					if h != "" {
						v.Set("host", h)
					}
				}
			} else {
				v.Set("security", "none")
			}
			actualHost := host
			if out.TLS.Reality.Enabled {
				if actualHost == "" || actualHost == "127.0.0.1" || actualHost == "0.0.0.0" || (tunnelHost != "" && actualHost == tunnelHost) {
					if connIP := hostConnectIP(); connIP != "" {
						actualHost = connIP
					}
				}
			}
			links = append(links, fmt.Sprintf("vless://%s@%s:%d?%s#%s", uuidStr, formatURLHost(actualHost), port, v.Encode(), url.PathEscape(remark)))

		case "tuic":
			uuidStr, _ := clientCfg["tuic"]["uuid"].(string)
			passStr, _ := clientCfg["tuic"]["password"].(string)
			v := url.Values{}
			targetHost := host
			targetSNI := out.TLS.ServerName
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
			if out.TLS.Enabled || targetSNI != "" {
				v.Set("security", "tls")
				if targetSNI != "" {
					v.Set("sni", targetSNI)
				}
			}
			if out.CongestionControl != "" {
				v.Set("congestion_control", out.CongestionControl)
			}
			if out.ZeroRTTHandshake {
				v.Set("reduce_rtt", "1")
			}
			links = append(links, fmt.Sprintf("tuic://%s:%s@%s:%d?%s#%s", uuidStr, passStr, formatURLHost(targetHost), port, v.Encode(), url.PathEscape(remark)))

		case "trojan":
			passStr, _ := clientCfg["trojan"]["password"].(string)
			v := url.Values{}
			if out.TLS.Enabled {
				v.Set("security", "tls")
				if out.TLS.ServerName != "" {
					v.Set("sni", out.TLS.ServerName)
				}
			}
			links = append(links, fmt.Sprintf("trojan://%s@%s:%d?%s#%s", passStr, formatURLHost(host), port, v.Encode(), url.PathEscape(remark)))

		case "socks", "socks5":
			user, _ := clientCfg["socks"]["username"].(string)
			pass, _ := clientCfg["socks"]["password"].(string)
			if user != "" || pass != "" {
				links = append(links, fmt.Sprintf("socks5://%s:%s@%s:%d#%s", url.QueryEscape(user), url.QueryEscape(pass), formatURLHost(host), port, url.PathEscape(remark)))
			} else {
				links = append(links, fmt.Sprintf("socks5://%s:%d#%s", formatURLHost(host), port, url.PathEscape(remark)))
			}

		case "http", "mixed":
			user, _ := clientCfg["http"]["username"].(string)
			pass, _ := clientCfg["http"]["password"].(string)
			if user == "" && pass == "" {
				user, _ = clientCfg["mixed"]["username"].(string)
				pass, _ = clientCfg["mixed"]["password"].(string)
			}
			if user != "" || pass != "" {
				links = append(links, fmt.Sprintf("http://%s:%s@%s:%d#%s", url.QueryEscape(user), url.QueryEscape(pass), formatURLHost(host), port, url.PathEscape(remark)))
			} else {
				links = append(links, fmt.Sprintf("http://%s:%d#%s", formatURLHost(host), port, url.PathEscape(remark)))
			}

		case "shadowsocks", "ss":
			passStr, _ := clientCfg["shadowsocks"]["password"].(string)
			methodStr, _ := clientCfg["shadowsocks"]["method"].(string)
			if methodStr == "" {
				methodStr = "2022-blake3-aes-128-gcm"
			}
			auth := base64.URLEncoding.EncodeToString([]byte(methodStr + ":" + passStr))
			links = append(links, fmt.Sprintf("ss://%s@%s:%d#%s", auth, formatURLHost(host), port, url.PathEscape(remark)))

		case "hysteria2", "hy2":
			passStr, _ := clientCfg["hysteria2"]["password"].(string)
			v := url.Values{}
			targetHost := host
			targetSNI := out.TLS.ServerName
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
			if targetSNI != "" {
				v.Set("sni", targetSNI)
			}
			if out.TLS.Insecure {
				v.Set("insecure", "1")
			}
			links = append(links, fmt.Sprintf("hysteria2://%s@%s:%d?%s#%s", passStr, formatURLHost(targetHost), port, v.Encode(), url.PathEscape(remark)))

		case "vmess":
			uuidStr, _ := clientCfg["vmess"]["uuid"].(string)
			alterId, _ := clientCfg["vmess"]["alterId"].(float64)
			tlsStr := ""
			if out.TLS.Enabled {
				tlsStr = "tls"
			}
			tp := out.Transport.Type
			if tp == "" {
				tp = "tcp"
			}
			vmessObj := map[string]any{
				"v":    "2",
				"ps":   remark,
				"add":  host,
				"port": port,
				"id":   uuidStr,
				"aid":  int(alterId),
				"net":  tp,
				"type": "none",
				"host": out.Transport.Host,
				"path": out.Transport.Path,
				"tls":  tlsStr,
				"sni":  out.TLS.ServerName,
			}
			b, _ := json.Marshal(vmessObj)
			links = append(links, "vmess://"+base64.StdEncoding.EncodeToString(b))
		}
	}

	return links
}

func getCfgVal(cfg map[string]map[string]any, section, key string) string {
	if cfg == nil {
		return ""
	}
	if sec, ok := cfg[section]; ok {
		if v, ok := sec[key].(string); ok {
			return v
		}
	}
	for _, sec := range cfg {
		if v, ok := sec[key].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func replaceLinkCredential(uri string, proto string, oldClientCfg, newClientCfg map[string]map[string]any) string {
	proto = strings.ToLower(proto)
	if strings.HasPrefix(uri, "vmess://") || proto == "vmess" {
		newUUID := getCfgVal(newClientCfg, "vmess", "uuid")
		if newUUID == "" {
			newUUID = getCfgVal(newClientCfg, "vless", "uuid")
		}
		if newUUID != "" {
			b64Part := strings.TrimPrefix(uri, "vmess://")
			if idx := strings.Index(b64Part, "#"); idx != -1 {
				b64Part = b64Part[:idx]
			}
			var jsonBytes []byte
			for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
				b, err := enc.DecodeString(b64Part)
				if err == nil && len(b) > 0 {
					jsonBytes = b
					break
				}
			}
			if len(jsonBytes) > 0 {
				var vmessMap map[string]any
				if err := json.Unmarshal(jsonBytes, &vmessMap); err == nil {
					vmessMap["id"] = newUUID
					if alterId, ok := newClientCfg["vmess"]["alterId"].(float64); ok {
						vmessMap["aid"] = int(alterId)
					}
					newJSON, _ := json.Marshal(vmessMap)
					return "vmess://" + base64.StdEncoding.EncodeToString(newJSON)
				}
			}
		}
		return uri
	}

	switch proto {
	case "vless":
		oldUUID := getCfgVal(oldClientCfg, proto, "uuid")
		newUUID := getCfgVal(newClientCfg, proto, "uuid")
		if oldUUID != "" && newUUID != "" && strings.Contains(uri, oldUUID) {
			return strings.ReplaceAll(uri, oldUUID, newUUID)
		}
		if newUUID != "" && strings.HasPrefix(uri, "vless://") {
			atIdx := strings.Index(uri, "@")
			if atIdx != -1 {
				return "vless://" + newUUID + uri[atIdx:]
			}
		}
	case "tuic":
		oldUUID := getCfgVal(oldClientCfg, "tuic", "uuid")
		newUUID := getCfgVal(newClientCfg, "tuic", "uuid")
		oldPass := getCfgVal(oldClientCfg, "tuic", "password")
		newPass := getCfgVal(newClientCfg, "tuic", "password")
		res := uri
		if oldUUID != "" && newUUID != "" && strings.Contains(res, oldUUID) {
			res = strings.ReplaceAll(res, oldUUID, newUUID)
		}
		if oldPass != "" && newPass != "" && strings.Contains(res, oldPass) {
			res = strings.ReplaceAll(res, oldPass, newPass)
		}
		return res
	case "trojan", "hysteria2", "hy2":
		oldPass := getCfgVal(oldClientCfg, proto, "password")
		newPass := getCfgVal(newClientCfg, proto, "password")
		if oldPass != "" && newPass != "" && strings.Contains(uri, oldPass) {
			return strings.ReplaceAll(uri, oldPass, newPass)
		}
	case "hysteria", "hy":
		oldAuth := getCfgVal(oldClientCfg, "hysteria", "auth_str")
		newAuth := getCfgVal(newClientCfg, "hysteria", "auth_str")
		if oldAuth != "" && newAuth != "" && strings.Contains(uri, oldAuth) {
			return strings.ReplaceAll(uri, oldAuth, newAuth)
		}
	case "socks", "socks5", "http", "mixed":
		oldUser := getCfgVal(oldClientCfg, proto, "username")
		oldPass := getCfgVal(oldClientCfg, proto, "password")
		newUser := getCfgVal(newClientCfg, proto, "username")
		newPass := getCfgVal(newClientCfg, proto, "password")
		if oldUser != "" && newUser != "" {
			oldAuth := fmt.Sprintf("%s:%s@", oldUser, oldPass)
			newAuth := fmt.Sprintf("%s:%s@", newUser, newPass)
			if strings.Contains(uri, oldAuth) {
				return strings.ReplaceAll(uri, oldAuth, newAuth)
			}
		}
	case "shadowsocks", "ss":
		oldPass := getCfgVal(oldClientCfg, "shadowsocks", "password")
		oldMethod := getCfgVal(oldClientCfg, "shadowsocks", "method")
		newPass := getCfgVal(newClientCfg, "shadowsocks", "password")
		newMethod := getCfgVal(newClientCfg, "shadowsocks", "method")
		if newMethod == "" {
			newMethod = oldMethod
		}
		if newMethod == "" {
			newMethod = "2022-blake3-aes-128-gcm"
		}
		if oldPass != "" && newPass != "" {
			oldAuth := base64.URLEncoding.EncodeToString([]byte(oldMethod + ":" + oldPass))
			newAuth := base64.URLEncoding.EncodeToString([]byte(newMethod + ":" + newPass))
			if strings.Contains(uri, oldAuth) {
				return strings.ReplaceAll(uri, oldAuth, newAuth)
			}
		}
	}
	return uri
}

// cleanDefaultUserPrefix 净化 URI 中的「默认用户-」前缀
func cleanDefaultUserPrefix(uri string) string {
	if strings.HasPrefix(uri, "vmess://") {
		b64Part := strings.TrimPrefix(uri, "vmess://")
		if idx := strings.Index(b64Part, "#"); idx != -1 {
			b64Part = b64Part[:idx]
		}
		var jsonBytes []byte
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
			b, err := enc.DecodeString(b64Part)
			if err == nil && len(b) > 0 {
				jsonBytes = b
				break
			}
		}
		if len(jsonBytes) > 0 {
			var vmessMap map[string]any
			if err := json.Unmarshal(jsonBytes, &vmessMap); err == nil {
				if ps, ok := vmessMap["ps"].(string); ok && strings.HasPrefix(ps, "默认用户-") {
					vmessMap["ps"] = strings.TrimPrefix(ps, "默认用户-")
					newJSON, _ := json.Marshal(vmessMap)
					return "vmess://" + base64.StdEncoding.EncodeToString(newJSON)
				}
			}
		}
		return uri
	}

	if idx := strings.Index(uri, "#"); idx != -1 {
		basePart := uri[:idx]
		frag := uri[idx+1:]
		decoded, err := url.PathUnescape(frag)
		if err != nil {
			decoded = frag
		}
		if strings.HasPrefix(decoded, "默认用户-") {
			cleanFrag := strings.TrimPrefix(decoded, "默认用户-")
			return fmt.Sprintf("%s#%s", basePart, url.PathEscape(cleanFrag))
		}
	}
	return uri
}

func formatNodeURI(uri string, tagToUse string) string {
	uri = cleanDefaultUserPrefix(uri)
	if strings.HasPrefix(uri, "vless://") {
		if u, err := url.Parse(uri); err == nil {
			q := u.Query()
			if q.Get("encryption") == "" {
				q.Set("encryption", "none")
				u.RawQuery = q.Encode()
				uri = u.String()
			}
		}
	}
	if strings.HasPrefix(uri, "tuic://") || strings.HasPrefix(uri, "hysteria2://") || strings.HasPrefix(uri, "hy2://") {
		if u, err := url.Parse(uri); err == nil && u.Host != "" {
			hostOnly := u.Hostname()
			portStr := u.Port()
			if net.ParseIP(hostOnly) == nil {
				if pubIP := hostPublicIP(); pubIP != "" {
					q := u.Query()
					if q.Get("sni") == "" {
						q.Set("sni", hostOnly)
					}
					if portStr != "" {
						u.Host = net.JoinHostPort(pubIP, portStr)
					} else {
						u.Host = pubIP
					}
					u.RawQuery = q.Encode()
					uri = u.String()
				}
			}
		}
	}

	if strings.HasPrefix(uri, "vmess://") {
		b64Part := strings.TrimPrefix(uri, "vmess://")
		if idx := strings.Index(b64Part, "#"); idx != -1 {
			b64Part = b64Part[:idx]
		}
		var jsonBytes []byte
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
			b, err := enc.DecodeString(b64Part)
			if err == nil && len(b) > 0 {
				jsonBytes = b
				break
			}
		}
		if len(jsonBytes) > 0 {
			var vmessMap map[string]any
			if err := json.Unmarshal(jsonBytes, &vmessMap); err == nil {
				if tagToUse != "" {
					vmessMap["ps"] = tagToUse
				}
				newJSON, _ := json.Marshal(vmessMap)
				return "vmess://" + base64.StdEncoding.EncodeToString(newJSON)
			}
		}
		return "vmess://" + b64Part
	}

	basePart := uri
	if idx := strings.Index(uri, "#"); idx != -1 {
		basePart = uri[:idx]
	}
	if tagToUse == "" {
		return basePart
	}
	return fmt.Sprintf("%s#%s", basePart, url.PathEscape(tagToUse))
}

type SUIClientLink struct {
	Remark string `json:"remark"`
	Type   string `json:"type"`
	URI    string `json:"uri"`
}

func parseSUIClientLinks(linksRaw json.RawMessage) []SUIClientLink {
	var links []SUIClientLink
	if len(linksRaw) == 0 {
		return links
	}
	var str string
	if err := json.Unmarshal(linksRaw, &str); err == nil {
		_ = json.Unmarshal([]byte(str), &links)
		return links
	}
	_ = json.Unmarshal(linksRaw, &links)
	return links
}

func parseSUIClientConfig(configRaw json.RawMessage) map[string]map[string]any {
	var cfg map[string]map[string]any
	if len(configRaw) == 0 {
		return cfg
	}
	var str string
	if err := json.Unmarshal(configRaw, &str); err == nil {
		_ = json.Unmarshal([]byte(str), &cfg)
		return cfg
	}
	_ = json.Unmarshal(configRaw, &cfg)
	return cfg
}


func (s *SUI) InboundBranchLinks(inboundID int, clientID int, branchTag string, publicHost string) []string {
	inbounds, err := s.apiInbounds(inboundID)
	if err != nil || len(inbounds) == 0 {
		return nil
	}
	inb := inbounds[0]
	inbTag, _ := inb["tag"].(string)
	inbType, _ := inb["type"].(string)
	inbType = strings.ToLower(inbType)
	baseInbTag := getBaseTag(inbTag)

	var matchedURIs []string

	// 1. 查询指定 client 或关联 client (必须通过单 client API 获取包含 links 的完整数据)
	var client map[string]any
	if clientID > 0 {
		clients, _ := s.apiClients(clientID)
		if len(clients) > 0 {
			client = clients[0]
		}
	} else {
		allClients, _ := s.apiClients(0)
		for _, c := range allClients {
			if en, ok := c["enable"].(bool); ok && en {
				if inbList, ok := c["inbounds"].([]any); ok {
					for _, item := range inbList {
						if num, ok := item.(float64); ok && int(num) == inboundID {
							if idVal, ok := c["id"].(float64); ok && idVal > 0 {
								if full, _ := s.apiClients(int(idVal)); len(full) > 0 {
									client = full[0]
									break
								}
							}
							client = c
							break
						}
					}
				}
			}
			if client != nil {
				break
			}
		}
	}

	// 2. 如果客户端自身已由 s-ui 生成有效 links，直接取用
	if client != nil {
		if linksRaw, ok := client["links"]; ok {
			b, _ := json.Marshal(linksRaw)
			linksArr := parseSUIClientLinks(b)
			for _, item := range linksArr {
				if item.Remark == inbTag || item.Remark == baseInbTag || getBaseTag(item.Remark) == baseInbTag {
					if item.URI != "" {
						if inbType != "" && !strings.HasPrefix(item.URI, inbType+"://") {
							continue
						}
						// 若为 argo 或 cdn-tls 节点且链接缺少必要 TLS 字段（或 cdn-tls 被注入 pcs= 自签证书 Pinning），视为残缺链接丢弃，由 buildLinksFromInbound 动态构建
						inbTagLower := strings.ToLower(inbTag)
						baseTagLower := strings.ToLower(baseInbTag)
						if (strings.Contains(inbTagLower, "argo") || strings.Contains(baseTagLower, "argo")) && strings.HasPrefix(item.URI, "vless://") {
							if !strings.Contains(item.URI, "security=tls") || !strings.Contains(item.URI, "sni=") || !strings.Contains(item.URI, "host=") {
								continue
							}
						}
						if (strings.Contains(inbTagLower, "cdn") || strings.Contains(baseTagLower, "cdn")) && strings.HasPrefix(item.URI, "vless://") {
							if strings.Contains(item.URI, "pcs=") || !strings.Contains(item.URI, "security=tls") || !strings.Contains(item.URI, "sni=") || !strings.Contains(item.URI, "host=") {
								continue
							}
						}
						matchedURIs = append(matchedURIs, item.URI)
					}
				}
			}
		}
	}

	// 3. 如果当前 client 尚未生成 links，寻找主原生 client 作为模版派生
	if len(matchedURIs) == 0 && client != nil {
		allClients, _ := s.apiClients(0)
		var tmpl map[string]any
		for _, c := range allClients {
			name, _ := c["name"].(string)
			if !isSplitUser(name) {
				if idVal, ok := c["id"].(float64); ok && idVal > 0 {
					if full, _ := s.apiClients(int(idVal)); len(full) > 0 {
						if lRaw, ok := full[0]["links"].([]any); ok && len(lRaw) > 0 {
							tmpl = full[0]
							break
						}
					}
				}
			}
		}

		if tmpl != nil {
			tmplLinksBytes, _ := json.Marshal(tmpl["links"])
			tmplCfgBytes, _ := json.Marshal(tmpl["config"])
			clientCfgBytes, _ := json.Marshal(client["config"])

			tmplLinks := parseSUIClientLinks(tmplLinksBytes)
			tmplCfg := parseSUIClientConfig(tmplCfgBytes)
			clientCfg := parseSUIClientConfig(clientCfgBytes)

			for _, item := range tmplLinks {
				if item.Remark == inbTag || item.Remark == baseInbTag || getBaseTag(item.Remark) == baseInbTag {
					if item.URI != "" {
						if inbType != "" && !strings.HasPrefix(item.URI, inbType+"://") {
							continue
						}
						inbTagLower := strings.ToLower(inbTag)
						baseTagLower := strings.ToLower(baseInbTag)
						if (strings.Contains(inbTagLower, "argo") || strings.Contains(baseTagLower, "argo")) && strings.HasPrefix(item.URI, "vless://") {
							if !strings.Contains(item.URI, "security=tls") || !strings.Contains(item.URI, "sni=") || !strings.Contains(item.URI, "host=") {
								continue
							}
						}
						if (strings.Contains(inbTagLower, "cdn") || strings.Contains(baseTagLower, "cdn")) && strings.HasPrefix(item.URI, "vless://") {
							if strings.Contains(item.URI, "pcs=") || !strings.Contains(item.URI, "security=tls") || !strings.Contains(item.URI, "sni=") || !strings.Contains(item.URI, "host=") {
								continue
							}
						}
						derivedURI := replaceLinkCredential(item.URI, inbType, tmplCfg, clientCfg)
						matchedURIs = append(matchedURIs, derivedURI)
					}
				}
			}
		}
	}

	// 4. 格式化链接与备注（保持节点导出名称纯净，规范化括号与备注）
	if len(matchedURIs) > 0 {
		var finalLinks []string
		tagToUse := cleanRemarkTitle(branchTag)
		if tagToUse == "" {
			tagToUse = inbTag
		}
		for _, uri := range matchedURIs {
			finalLinks = append(finalLinks, formatNodeURI(uri, tagToUse))
		}
		return finalLinks
	}

	// 5. 兜底方案：从 inbound API 数据构建
	outJSONBytes, _ := json.Marshal(inb["out_json"])
	if len(outJSONBytes) == 0 || string(outJSONBytes) == "null" {
		outJSONBytes, _ = json.Marshal(inb["options"])
	}
	addrsJSONBytes, _ := json.Marshal(inb["addrs"])
	var clientCfgBytes []byte
	if client != nil {
		clientCfgBytes, _ = json.Marshal(client["config"])
	}
	return s.buildLinksFromInbound(outJSONBytes, addrsJSONBytes, clientCfgBytes, publicHost, branchTag)
}

func (s *SUI) InboundLinks(ids []int, publicHost string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var allLinks []string
	for _, id := range ids {
		links := s.InboundBranchLinks(id, 0, "", publicHost)
		allLinks = append(allLinks, links...)
	}
	return allLinks, nil
}

func (s *SUI) CreateInbound(spec NewInboundSpec, tunnels []*Tunnel) (*CreatedInbound, error) {
	return nil, fmt.Errorf("s-ui 模式下请在 s-ui 面板中创建模板入站，或使用新建出口向导")
}

func (s *SUI) UpdateInbound(id int, patch InboundPatch, tunnels []*Tunnel) error {
	inboundsObj, err := s.callAPI(http.MethodGet, fmt.Sprintf("inbounds?id=%d", id), nil)
	if err != nil {
		return err
	}
	var rawWrap struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err := json.Unmarshal(inboundsObj, &rawWrap); err != nil || len(rawWrap.Inbounds) == 0 {
		return fmt.Errorf("未找到入站 %d", id)
	}
	inb := rawWrap.Inbounds[0]

	if patch.Port != nil {
		inb["listen_port"] = *patch.Port
	}
	if patch.Remark != nil {
		inb["tag"] = *patch.Remark
	}

	dataBytes, _ := json.Marshal(inb)
	form := url.Values{
		"object": {"inbounds"},
		"action": {"edit"},
		"data":   {string(dataBytes)},
	}
	if _, err := s.callAPI(http.MethodPost, "save", form); err != nil {
		return err
	}

	return nil
}


func (s *SUI) NodeDetail(id int) (*NodeDetailInfo, error) {
	inboundsObj, err := s.callAPI(http.MethodGet, fmt.Sprintf("inbounds?id=%d", id), nil)
	var rawWrap struct {
		Inbounds []map[string]any `json:"inbounds"`
	}
	if err == nil {
		_ = json.Unmarshal(inboundsObj, &rawWrap)
	}

	if len(rawWrap.Inbounds) == 0 {
		// 从 sqlite 兜底
		rowJSON, qErr := s.sqliteJSONQuery(fmt.Sprintf("SELECT id, type, tag, options, addrs FROM inbounds WHERE id=%d LIMIT 1;", id))
		if qErr != nil || len(rowJSON) == 0 {
			return nil, fmt.Errorf("未找到节点 %d", id)
		}
		var rows []struct {
			ID      int             `json:"id"`
			Type    string          `json:"type"`
			Tag     string          `json:"tag"`
			Options json.RawMessage `json:"options"`
			Addrs   json.RawMessage `json:"addrs"`
		}
		if err := json.Unmarshal(rowJSON, &rows); err != nil || len(rows) == 0 {
			return nil, fmt.Errorf("未找到节点 %d", id)
		}
		row := rows[0]
		if row.Type == "cloudflared" || row.Tag == "cf-tunnel-in" || strings.HasPrefix(row.Tag, "cf-tunnel") {
			return nil, fmt.Errorf("该入站为底层隧道流量入口，非普通业务节点")
		}
		listen := "::"
		listenPort := 0
		if len(row.Options) > 0 {
			var opt map[string]any
			if json.Unmarshal(row.Options, &opt) == nil {
				if l, ok := opt["listen"].(string); ok && l != "" {
					listen = l
				}
				if p, ok := opt["listen_port"].(float64); ok {
					listenPort = int(p)
				}
			}
		}
		var addrs []NodeAddrItem
		if len(row.Addrs) > 0 {
			_ = json.Unmarshal(row.Addrs, &addrs)
		}
		rowTagLower := strings.ToLower(row.Tag)
		rowTypeLower := strings.ToLower(row.Type)
		rowIsReality := strings.Contains(rowTagLower, "reality")
		rowIsCdnTLS := !rowIsReality && rowTypeLower == "vless" && strings.Contains(rowTagLower, "cdn")
		return &NodeDetailInfo{
			ID:         row.ID,
			Name:       row.Tag,
			Protocol:   strings.ToUpper(row.Type),
			Listen:     listen,
			ListenPort: listenPort,
			IsReality:  rowIsReality,
			IsCdnTLS:   rowIsCdnTLS,
			Addrs:      addrs,
		}, nil
	}

	inb := rawWrap.Inbounds[0]
	tag, _ := inb["tag"].(string)
	typ, _ := inb["type"].(string)
	if typ == "cloudflared" || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
		return nil, fmt.Errorf("该入站为底层隧道流量入口，非普通业务节点")
	}
	listen := "::"
	listenPort := 0
	if l, ok := inb["listen"].(string); ok && l != "" {
		listen = l
	}
	if p, ok := inb["listen_port"].(float64); ok {
		listenPort = int(p)
	}

	// 检查 options 里的 listen / listen_port
	if optMap, ok := inb["options"].(map[string]any); ok {
		if l, ok := optMap["listen"].(string); ok && l != "" {
			listen = l
		}
		if p, ok := optMap["listen_port"].(float64); ok {
			listenPort = int(p)
		}
	}

	var addrs []NodeAddrItem
	var rawAddrsList []map[string]any
	if addrsRaw, ok := inb["addrs"]; ok {
		b, _ := json.Marshal(addrsRaw)
		_ = json.Unmarshal(b, &rawAddrsList)
		_ = json.Unmarshal(b, &addrs)
	}

	var tlsID int
	if tRaw, ok := inb["tls_id"]; ok {
		if tFloat, ok := tRaw.(float64); ok {
			tlsID = int(tFloat)
		}
	}

	var tlsEnabled bool
	var sni string

	var outJSON map[string]any
	if outRaw, ok := inb["out_json"]; ok {
		b, _ := json.Marshal(outRaw)
		_ = json.Unmarshal(b, &outJSON)
	}

	if tlsID > 0 {
		// 服务端已自带 TLS 证书 (如 TUIC/Hysteria/Trojan 直连节点):
		// 客户端默认继承服务端证书，仅当多域名 addrs 显式单独开启了客户端 TLS 覆写时才判定为开启
		for _, rawItem := range rawAddrsList {
			if tlsMap, ok := rawItem["tls"].(map[string]any); ok {
				if en, ok := tlsMap["enabled"].(bool); ok && en {
					tlsEnabled = true
					if s, ok := tlsMap["server_name"].(string); ok {
						sni = s
					}
					break
				}
			}
		}
	} else {
		// 服务端无证书 (如 CDN / Argo / 隧道代理节点):
		// 从 out_json 或 addrs 中读取客户端 TLS 配置
		if outJSON != nil {
			if tlsMap, ok := outJSON["tls"].(map[string]any); ok {
				if en, ok := tlsMap["enabled"].(bool); ok {
					tlsEnabled = en
				}
				if s, ok := tlsMap["server_name"].(string); ok {
					sni = s
				}
			}
			if sni == "" {
				if tr, ok := outJSON["transport"].(map[string]any); ok {
					if hdrs, ok := tr["headers"].(map[string]any); ok {
						if h, ok := hdrs["Host"].(string); ok {
							sni = h
						}
					}
				}
			}
		}
		if !tlsEnabled && len(rawAddrsList) > 0 {
			for _, rawItem := range rawAddrsList {
				if tlsMap, ok := rawItem["tls"].(map[string]any); ok {
					if en, ok := tlsMap["enabled"].(bool); ok && en {
						tlsEnabled = true
						if sni == "" {
							if s, ok := tlsMap["server_name"].(string); ok {
								sni = s
							}
						}
						break
					}
				}
			}
		}
	}

	var allAddrs []NodeAddrItem
	if len(addrs) > 0 {
		allAddrs = addrs
	} else if outJSON != nil {
		if srv, ok := outJSON["server"].(string); ok && srv != "" {
			p := 0
			if pFloat, ok := outJSON["server_port"].(float64); ok {
				p = int(pFloat)
			}
			rem := ""
			if r, ok := outJSON["remark"].(string); ok {
				rem = r
			}
			allAddrs = append(allAddrs, NodeAddrItem{
				Server:     srv,
				ServerPort: p,
				Remark:     rem,
			})
		}
	}

	certDom := ""
	certFile := ""
	keyFile := ""
	certType := ""
	isTuicHy2 := false
	isReality := false
	isWS := false
	typLower := strings.ToLower(typ)
	tagLower := strings.ToLower(tag)
	if typLower == "tuic" || typLower == "hysteria2" || typLower == "hy2" ||
		strings.Contains(tagLower, "tuic") || strings.Contains(tagLower, "hy2") || strings.Contains(tagLower, "hysteria") {
		isTuicHy2 = true
	}
	if strings.Contains(tagLower, "reality") {
		isReality = true
	}
	if tr, ok := inb["transport"].(map[string]any); ok && tr != nil {
		if tp, _ := tr["type"].(string); strings.ToLower(tp) == "ws" {
			isWS = true
		}
		if hdrs, ok := tr["headers"].(map[string]any); ok && hdrs != nil {
			if h, ok := hdrs["Host"].(string); ok && h != "" && sni == "" {
				sni = h
			}
		}
	}
	if !isWS && outJSON != nil {
		if tr, ok := outJSON["transport"].(map[string]any); ok && tr != nil {
			if tp, _ := tr["type"].(string); strings.ToLower(tp) == "ws" {
				isWS = true
			}
		}
	}

	if tlsID > 0 {
		tlsResp, _ := suiAPICall(s.APIRoot(), s.APIToken(), "GET", "tls", nil)
		if tlsResp != nil {
			if obj, ok := tlsResp["obj"].(map[string]any); ok {
				if list, ok := obj["tls"].([]any); ok {
					for _, item := range list {
						if m, ok := item.(map[string]any); ok {
							if tId, _ := m["id"].(float64); int(tId) == tlsID {
								tplName, _ := m["name"].(string)
								certDom = strings.TrimPrefix(tplName, "cdn-tls-")
								if strings.Contains(strings.ToLower(tplName), "reality") {
									isReality = true
								}
								if srv, ok := m["server"].(map[string]any); ok {
									if rMap, ok := srv["reality"].(map[string]any); ok && rMap != nil {
										if rEn, _ := rMap["enabled"].(bool); rEn {
											isReality = true
										}
									}
									if cp, ok := srv["certificate_path"].(string); ok && cp != "" {
										certFile = cp
										if isSelfSignedCertPath(cp) {
											certType = "self_signed"
										} else if isACMECertPath(cp) {
											certType = "acme"
										} else {
											certType = "custom"
										}
									}
									if kp, ok := srv["key_path"].(string); ok && kp != "" {
										keyFile = kp
									}
									if sn, ok := srv["server_name"].(string); ok && sn != "" {
										certDom = sn
									}
								}
								break
							}
						}
					}
				}
			}
		}
	}
	if certDom == "" && sni != "" {
		certDom = sni
	}
	isCdnTLS := !isReality && typLower == "vless" && (strings.Contains(tagLower, "cdn") || (isWS && tlsID > 0))
	if isCdnTLS {
		tlsEnabled = true
		if sni == "" && certDom != "" {
			sni = certDom
		}
		if len(allAddrs) == 0 && sni != "" && listenPort > 0 {
			allAddrs = append(allAddrs, NodeAddrItem{Server: sni, ServerPort: listenPort})
		}
	} else if listenPort > 0 && listen != "127.0.0.1" && typ != "cloudflared" && tag != "cf-tunnel-in" {
		// s-ui 直连公网节点网络模式自适应与双栈自动补全（排除 vless-cdn-tls）
		mode := detectNetworkMode()
		v4 := hostPublicIP()
		v6 := hostPublicIPv6()

		if len(allAddrs) == 0 {
			if mode == "ipv6_only" {
				if v6 != "" {
					allAddrs = append(allAddrs, NodeAddrItem{Server: v6, ServerPort: listenPort})
				}
			} else if mode == "dual_stack" {
				if v4 != "" {
					allAddrs = append(allAddrs, NodeAddrItem{Server: v4, ServerPort: listenPort})
				}
				if v6 != "" {
					allAddrs = append(allAddrs, NodeAddrItem{Server: v6, ServerPort: listenPort})
				}
			} else {
				if v4 != "" {
					allAddrs = append(allAddrs, NodeAddrItem{Server: v4, ServerPort: listenPort})
				}
			}
		}
	}

	return &NodeDetailInfo{
		ID:             id,
		Name:           tag,
		Protocol:       strings.ToUpper(typ),
		Listen:         listen,
		ListenPort:     listenPort,
		TLSEnabled:     tlsEnabled,
		SNI:            sni,
		ServerHasTLS:   tlsID > 0,
		IsTuicHy2:      isTuicHy2,
		IsReality:      isReality,
		IsCdnTLS:       isCdnTLS,
		CertDomain:     certDom,
		CertFile:       certFile,
		KeyFile:        keyFile,
		CertType:       certType,
		AvailableCerts: GetAllCerts(),
		Addrs:          allAddrs,
	}, nil
}

func (s *SUI) UpdateNodeConfig(id int, listen string, listenPort int, addrs []NodeAddrItem, tlsEnabled bool, sni string, tunnels []*Tunnel) error {
	inbounds, err := s.apiInbounds(id)
	if err != nil || len(inbounds) == 0 {
		return fmt.Errorf("获取入站 (ID: %d) 失败: %w", id, err)
	}
	inbound := inbounds[0]

	// 1. 读取原有 tls_id 及判断是否 vless-cdn-tls 节点
	var tlsID int
	if tidVal, ok := inbound["tls_id"].(float64); ok {
		tlsID = int(tidVal)
	}
	inbTag, _ := inbound["tag"].(string)
	inbType, _ := inbound["type"].(string)
	inbTagLower := strings.ToLower(inbTag)
	inbTypeLower := strings.ToLower(inbType)
	inbIsWS := false
	if tr, ok := inbound["transport"].(map[string]any); ok && tr != nil {
		if tp, _ := tr["type"].(string); strings.ToLower(tp) == "ws" {
			inbIsWS = true
		}
	}
	isCdnTLS := !strings.Contains(inbTagLower, "reality") && inbTypeLower == "vless" &&
		(strings.Contains(inbTagLower, "cdn") || (inbIsWS && tlsID > 0))
	isQuicNode := inbTypeLower == "tuic" || inbTypeLower == "hysteria2" || inbTypeLower == "hy2"

	var existingQuicTLS map[string]any
	if isQuicNode && tlsID > 0 {
		if rawAddrs, ok := inbound["addrs"].([]any); ok {
			for _, aRaw := range rawAddrs {
				if aMap, ok := aRaw.(map[string]any); ok {
					if tObj, ok := aMap["tls"].(map[string]any); ok && len(tObj) > 0 {
						existingQuicTLS = make(map[string]any, len(tObj))
						for k, v := range tObj {
							existingQuicTLS[k] = v
						}
						break
					}
				}
			}
		}
	}

	serverName := strings.TrimSpace(sni)
	var tlsMap map[string]any
	if isCdnTLS {
		tlsMap = map[string]any{
			"enabled":     true,
			"insecure":    false,
			"pinSHA256":   "",
			"server_name": serverName,
			"alpn":        []string{"http/1.1"},
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": "chrome",
			},
		}
	} else if tlsID == 0 {
		if tlsEnabled {
			tlsMap = map[string]any{
				"enabled":     true,
				"server_name": serverName,
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			}
		}
	}

	// 2. 组装符合 s-ui 标准的 addrs 列表
	addrsList := make([]map[string]any, 0, len(addrs))
	for _, a := range addrs {
		srv := strings.TrimSpace(a.Server)
		if srv == "" {
			continue
		}
		item := map[string]any{
			"server":      srv,
			"server_port": a.ServerPort,
		}
		if a.Remark != "" {
			item["remark"] = a.Remark
		}
		if isCdnTLS {
			targetSNI := serverName
			if targetSNI == "" && net.ParseIP(srv) == nil && !strings.Contains(srv, ":") {
				targetSNI = srv
			}
			item["tls"] = map[string]any{
				"enabled":     true,
				"insecure":    false,
				"pinSHA256":   "",
				"server_name": targetSNI,
				"alpn":        []string{"http/1.1"},
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			}
		} else if isQuicNode && tlsID > 0 && existingQuicTLS != nil {
			qTLS := make(map[string]any, len(existingQuicTLS))
			for k, v := range existingQuicTLS {
				qTLS[k] = v
			}
			if serverName != "" {
				qTLS["server_name"] = serverName
			}
			item["tls"] = qTLS
		} else if tlsID == 0 && tlsEnabled && tlsMap != nil {
			item["tls"] = tlsMap
		}
		addrsList = append(addrsList, item)
	}
	inbound["addrs"] = addrsList

	// 3. 更新 listen 与 listen_port（若有指定）
	if listen != "" {
		inbound["listen"] = listen
	}
	if listenPort > 0 {
		inbound["listen_port"] = listenPort
	}

	// 4. 如果包含 WebSocket 等 transport 且指定了 SNI，同步 headers.Host
	if serverName != "" && (tlsEnabled || isCdnTLS) {
		if tr, ok := inbound["transport"].(map[string]any); ok {
			if hdrs, ok := tr["headers"].(map[string]any); ok {
				hdrs["Host"] = serverName
			}
		}
	}

	// 5. 严格调用 s-ui 原生 API POST /apiv2/save (object=inbounds, action=edit) 提交保存
	if err := s.apiSaveInbound("edit", inbound); err != nil {
		return fmt.Errorf("通过 s-ui 原生 API 保存入站配置失败: %w", err)
	}

	return nil
}

func (s *SUI) AddClient(id int, email string, tunnels []*Tunnel) error {
	return nil
}

func (s *SUI) DeleteClient(id int, email string, tunnels []*Tunnel) error {
	return nil
}

func (s *SUI) ResetClient(id int, email string, tunnels []*Tunnel) error {
	return nil
}

func (s *SUI) OnTunnelsChanged(tunnels []*Tunnel) error {
	return s.syncOutbounds(tunnels)
}

func isSplitUser(u string) bool {
	return strings.HasPrefix(u, "soutu") || strings.HasPrefix(u, "sout-u-") || strings.HasPrefix(u, "fanoutu") || strings.HasPrefix(u, "fanout-u-")
}

// cleanStaleRoutesAndClients 自动清理不存在于活跃隧道及持久化配置中的残余路由规则与分流用户
func (s *SUI) cleanStaleRoutesAndClients(tunnels []*Tunnel) error {
	activeTags := make(map[string]bool)
	configuredHosts := make(map[string]bool)
	for _, t := range tunnels {
		if t.Node.HostName != "" {
			configuredHosts[sanitizeTag(t.Node.HostName)] = true
			if t.Status == "up" {
				activeTags[suiTagPrefix+sanitizeTag(t.Node.HostName)] = true
			}
		}
	}

	// 保护持久化分流配置中的 Host
	bindings := loadBranchBindings(s.workDir)
	for _, b := range bindings {
		if b.Host != "" {
			configuredHosts[sanitizeTag(b.Host)] = true
		}
	}

	// 1. 通过 s-ui API 清理失效分流客户端（仅清理已彻底被删除的无主客户端）
	clients, err := s.apiClients(0)
	if err == nil {
		for _, c := range clients {
			name, _ := c["name"].(string)
			if !isSplitUser(name) {
				continue
			}
			slot := parseSlotFromClientName(name)
			if slot > 0 {
				slotActive := false
				for _, t := range tunnels {
					if t.Slot == slot {
						slotActive = true
						break
					}
				}
				if !slotActive {
					for _, b := range bindings {
						if b.Slot == slot {
							slotActive = true
							break
						}
					}
				}
				if slotActive {
					continue // 活跃槽位分流客户端，严禁删除！
				}
			}

			matched := false
			for hostTag := range configuredHosts {
				if strings.HasSuffix(name, hostTag) {
					matched = true
					break
				}
			}
			if !matched {
				if idVal, ok := c["id"].(float64); ok {
					_ = s.apiDeleteClient(int(idVal))
				}
			}
		}
	}

	// 2. 清理 sing-box 路由规则中失效的 sout/fanout 分流项
	configObj, err := s.callAPI(http.MethodGet, "config", nil)
	if err == nil {
		var cfg map[string]any
		if err := json.Unmarshal(configObj, &cfg); err == nil {
			rawConfig, _ := cfg["config"].(map[string]any)
			if rawConfig == nil {
				rawConfig = cfg
			}
			route, _ := rawConfig["route"].(map[string]any)
			if route != nil {
				rules, _ := route["rules"].([]any)
				var cleanRules []any
				changed := false
				for _, r := range rules {
					ruleMap, ok := r.(map[string]any)
					if !ok {
						cleanRules = append(cleanRules, r)
						continue
					}
					outbound, _ := ruleMap["outbound"].(string)
					// 如果该规则指向 sout 出站但当前已无该配置的隧道，清理
					if isSUIOutboundTag(outbound) && !configuredHosts[strings.TrimPrefix(outbound, suiTagPrefix)] {
						changed = true
						continue
					}
					// 检查 auth_user 中是否包含失效的分流用户
					users := toSUITagSlice(ruleMap["auth_user"])
					if len(users) > 0 {
						var validUsers []string
						for _, u := range users {
							if isSplitUser(u) {
								userMatched := false
								if slot := parseSlotFromClientName(u); slot > 0 {
									for _, t := range tunnels {
										if t.Slot == slot {
											userMatched = true
											break
										}
									}
									if !userMatched {
										for _, b := range bindings {
											if b.Slot == slot {
												userMatched = true
												break
											}
										}
									}
								}
								if !userMatched {
									for hostTag := range configuredHosts {
										if strings.HasSuffix(u, hostTag) {
											userMatched = true
											break
										}
									}
								}
								if userMatched {
									validUsers = append(validUsers, u)
								}
							} else {
								validUsers = append(validUsers, u)
							}
						}
						if len(validUsers) != len(users) {
							changed = true
							if len(validUsers) == 0 {
								continue
							}
							ruleMap["auth_user"] = validUsers
						}
					}
					cleanRules = append(cleanRules, ruleMap)
				}
				reconciledRules := reconcileSUIBranchRoutes(cleanRules, bindings, tunnels, s.collectExistingSplitUsers())
				ensuredRules := ensureSUIRouteRules(reconciledRules, s.collectEndpointTags(rawConfig), s.collectInboundTags(rawConfig))
				if changed || !jsonRulesEqual(ensuredRules, rules) {
					route["rules"] = ensuredRules
					rawConfig["route"] = route
					configBytes, _ := json.Marshal(rawConfig)
					form := url.Values{
						"object": {"config"},
						"action": {"edit"},
						"data":   {string(configBytes)},
					}
					if _, err := s.callAPI(http.MethodPost, "save", form); err == nil {
						s.restartSingBox()
					}
				}
			}
		}
	}
	return nil
}

func (s *SUI) Close() {}

func toSUITagSlice(v any) []string {
	if s, ok := v.(string); ok {
		return []string{s}
	}
	if arrStr, ok := v.([]string); ok {
		res := make([]string, 0, len(arrStr))
		for _, s := range arrStr {
			if s != "" {
				res = append(res, s)
			}
		}
		return res
	}
	if arr, ok := v.([]any); ok {
		var res []string
		for _, item := range arr {
			if s, ok := item.(string); ok {
				res = append(res, s)
			}
		}
		return res
	}
	return nil
}

// SUITunnelOverview 描述通过 s-ui API 聚合得到的 Cloudflare 隧道配置与 4 路运行实况
type SUITunnelOverview struct {
	HasInbound    bool             `json:"has_inbound"`
	InboundID     int              `json:"inbound_id"`
	Protocol      string           `json:"protocol"`
	EdgeIPVersion int              `json:"edge_ip_version"`
	HasIPv4       bool             `json:"has_ipv4"`
	HasIPv6       bool             `json:"has_ipv6"`
	HostKnown     bool             `json:"host_known"`
	Slots         []TunnelSlotInfo `json:"slots"`
}

var (
	reSUICFConnecting = regexp.MustCompile(`(?i)inbound/cloudflared\[[^\]]+\]\s*connecting to edge via (QUIC|HTTP/2|HTTP2)\s*\(connection\s+(\d+)\)`)
	reSUICFConnected  = regexp.MustCompile(`(?i)inbound/cloudflared\[[^\]]+\]\s*connected to ([A-Za-z0-9_-]+)\s*\(connection\s+([0-9a-fA-F-]+)\)`)
	reSUICFFailed     = regexp.MustCompile(`(?i)inbound/cloudflared\[[^\]]+\].*(?:connection\s+(\d+)).*(?:error|failed|closed|retrying|timeout|eof)`)
)

// NewLightSUI 以只读方式构造本机 s-ui API 客户端，不执行清理、同步或服务重启，适合高频状态查询。
func NewLightSUI(workDir string) (*SUI, error) {
	dbPath := suiDBPathDefault
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		altPath := "/etc/s-ui/s-ui.db"
		if _, err := os.Stat(altPath); err == nil {
			dbPath = altPath
		} else {
			return nil, fmt.Errorf("未检测到 s-ui 数据库文件")
		}
	}

	port := 2095
	basePath := "/app/"
	scheme := "http"

	rowsJSON, qErr := runSQLiteJSON(dbPath, "SELECT key, value FROM settings WHERE key IN ('webPort','webPath','webCertFile','webKeyFile');")
	if qErr == nil && len(rowsJSON) > 0 {
		var rows []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if json.Unmarshal(rowsJSON, &rows) == nil {
			var certFile, keyFile string
			for _, r := range rows {
				switch r.Key {
				case "webPort":
					if p, err := strconv.Atoi(strings.TrimSpace(r.Value)); err == nil && p > 0 {
						port = p
					}
				case "webPath":
					if bp := strings.TrimSpace(r.Value); bp != "" {
						basePath = bp
					}
				case "webCertFile":
					certFile = strings.TrimSpace(r.Value)
				case "webKeyFile":
					keyFile = strings.TrimSpace(r.Value)
				}
			}
			if certFile != "" && keyFile != "" {
				scheme = "https"
			}
		}
	}
	if !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	if !strings.HasSuffix(basePath, "/") {
		basePath += "/"
	}

	var token string
	cachedSUITokenMu.Lock()
	token = cachedSUIToken
	cachedSUITokenMu.Unlock()
	if token == "" && workDir != "" {
		token = readSavedTokenFile(workDir, suiTokenFile)
	}
	if token == "" {
		tokenRowsJSON, err := runSQLiteJSON(dbPath, "SELECT token FROM tokens WHERE (desc='sout' OR desc='fanout') AND (expiry=0 OR expiry > "+strconv.FormatInt(time.Now().Unix(), 10)+") ORDER BY id DESC LIMIT 1;")
		if err == nil && len(tokenRowsJSON) > 0 {
			var list []struct {
				Token string `json:"token"`
			}
			if json.Unmarshal(tokenRowsJSON, &list) == nil && len(list) > 0 {
				token = strings.TrimSpace(list[0].Token)
			}
		}
	}
	if token == "" {
		return nil, fmt.Errorf("未找到有效的 s-ui API Token")
	}

	return &SUI{
		Host:     "127.0.0.1",
		Port:     port,
		BasePath: basePath,
		Scheme:   scheme,
		token:    token,
		dbPath:   dbPath,
		client:   lightSUIClient(),
		workDir:  workDir,
	}, nil
}

func (s *SUI) findCloudflaredInboundID() (int, error) {
	list, err := s.apiInbounds(0)
	if err != nil {
		return 0, err
	}
	for _, item := range list {
		tag, _ := item["tag"].(string)
		typ, _ := item["type"].(string)
		if typ == "cloudflared" || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
			if idFloat, ok := item["id"].(float64); ok && idFloat > 0 {
				return int(idFloat), nil
			}
		}
	}
	return 0, nil
}

// GetTunnelOverview 通过 s-ui API 聚合读取 cf-tunnel-in 入站配置、宿主机 IP 栈与运行日志中的 4 路连接状态
func (s *SUI) GetTunnelOverview(cfRunning bool) (*SUITunnelOverview, error) {
	id, err := s.findCloudflaredInboundID()
	if err != nil {
		return nil, err
	}
	if id <= 0 {
		return &SUITunnelOverview{HasInbound: false}, nil
	}

	items, err := s.apiInbounds(id)
	if err != nil || len(items) == 0 {
		if err == nil {
			err = fmt.Errorf("s-ui 未返回入站 #%d 详情", id)
		}
		return nil, err
	}
	inb := items[0]

	proto := normalizeTunnelProto(stringField(inb, "protocol"), "quic")
	edgeIPVer := 0
	if v, ok := inb["edge_ip_version"].(float64); ok {
		iv := int(v)
		if iv == 4 || iv == 6 {
			edgeIPVer = iv
		}
	}

	overview := &SUITunnelOverview{
		HasInbound:    true,
		InboundID:     id,
		Protocol:      proto,
		EdgeIPVersion: edgeIPVer,
	}

	if sysObj, sysErr := s.callAPI(http.MethodGet, "status?r=sys", nil); sysErr == nil {
		var sysWrap struct {
			Sys struct {
				IPv4 []string `json:"ipv4"`
				IPv6 []string `json:"ipv6"`
			} `json:"sys"`
		}
		if json.Unmarshal(sysObj, &sysWrap) == nil {
			overview.HostKnown = true
			overview.HasIPv4 = len(sysWrap.Sys.IPv4) > 0
			overview.HasIPv6 = len(sysWrap.Sys.IPv6) > 0
		}
	}

	var logLines []string
	if logObj, logErr := s.callAPI(http.MethodGet, "logs?c=250&l=info", nil); logErr == nil && len(logObj) > 0 {
		_ = json.Unmarshal(logObj, &logLines)
	}

	overview.Slots = buildSUISlotsFromOverview(overview, logLines, cfRunning)
	return overview, nil
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func effectiveSUISlotIPVersion(edgeIPVer int, hostKnown, hasIPv4, hasIPv6 bool) int {
	if edgeIPVer == 4 || edgeIPVer == 6 {
		return edgeIPVer
	}
	if hostKnown {
		if hasIPv6 && !hasIPv4 {
			return 6
		}
		if hasIPv4 && !hasIPv6 {
			return 4
		}
	}
	return 0
}

func buildSUISlotsFromOverview(ov *SUITunnelOverview, logLines []string, cfRunning bool) []TunnelSlotInfo {
	runIP := effectiveSUISlotIPVersion(ov.EdgeIPVersion, ov.HostKnown, ov.HasIPv4, ov.HasIPv6)
	slots := make([]TunnelSlotInfo, 4)
	for i := 0; i < 4; i++ {
		slots[i] = TunnelSlotInfo{
			Index:        i,
			Connected:    false,
			Protocol:     ov.Protocol,
			CfgProtocol:  ov.Protocol,
			IPVersion:    runIP,
			CfgIPVersion: ov.EdgeIPVersion,
			IsPrimary:    false,
		}
	}

	parsedAny := parseSUICloudflaredLogs(logLines, slots)
	if !parsedAny && cfRunning {
		for i := range slots {
			slots[i].Connected = true
		}
	}
	return slots
}

// parseSUICloudflaredLogs 按时间正序重放 s-ui 日志，解析 4 条 cloudflared 连接的机房 PoP、协议与重连次数。
func parseSUICloudflaredLogs(logLines []string, slots []TunnelSlotInfo) bool {
	if len(logLines) == 0 || len(slots) != 4 {
		return false
	}
	// s-ui /apiv2/logs 返回倒序（最新在前），先反转为从早到晚重放，并在最后一次启动点重新归零
	ordered := make([]string, len(logLines))
	for i := range logLines {
		ordered[i] = logLines[len(logLines)-1-i]
	}

	startIdx := 0
	for i := len(ordered) - 1; i >= 0; i-- {
		if strings.Contains(ordered[i], "starting Cloudflare Tunnel") {
			startIdx = i
			break
		}
	}

	var pending []int
	seenConnectedBefore := make([]bool, 4)
	parsedAny := false

	for _, line := range ordered[startIdx:] {
		if !strings.Contains(line, "cloudflared") {
			continue
		}
		if m := reSUICFConnecting.FindStringSubmatch(line); len(m) == 3 {
			idx, err := strconv.Atoi(m[2])
			if err == nil && idx >= 0 && idx < 4 {
				parsedAny = true
				slots[idx].Protocol = normalizeTunnelProto(m[1], slots[idx].Protocol)
				if seenConnectedBefore[idx] {
					slots[idx].Retries++
				}
				pending = append(pending, idx)
			}
			continue
		}
		if m := reSUICFConnected.FindStringSubmatch(line); len(m) == 3 {
			pop := m[1]
			connID := m[2]
			shortID := connID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			targetIdx := -1
			if len(pending) > 0 {
				targetIdx = pending[0]
				pending = pending[1:]
			} else {
				for i := 0; i < 4; i++ {
					if !slots[i].Connected {
						targetIdx = i
						break
					}
				}
			}
			if targetIdx >= 0 && targetIdx < 4 {
				parsedAny = true
				slots[targetIdx].Connected = true
				slots[targetIdx].EdgeAddr = pop + " · " + shortID
				seenConnectedBefore[targetIdx] = true
			}
			continue
		}
		if m := reSUICFFailed.FindStringSubmatch(line); len(m) == 2 {
			idx, err := strconv.Atoi(m[1])
			if err == nil && idx >= 0 && idx < 4 {
				parsedAny = true
				slots[idx].Connected = false
				slots[idx].Retries++
			}
		}
	}
	return parsedAny
}

// UpdateCloudflaredInbound 通过 s-ui 原生 API 更新 cf-tunnel-in 的全局协议与 IP 版本，并触发热重载。
func (s *SUI) UpdateCloudflaredInbound(protocol string, edgeIPVersion int) error {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto != "quic" && proto != "http2" {
		return fmt.Errorf("协议仅支持 quic 或 http2")
	}
	if edgeIPVersion != 0 && edgeIPVersion != 4 && edgeIPVersion != 6 {
		return fmt.Errorf("IP 版本仅支持 0(自动)、4 或 6")
	}

	id, err := s.findCloudflaredInboundID()
	if err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("s-ui 中未找到 Cloudflare 隧道入站 (cf-tunnel-in)")
	}

	items, err := s.apiInbounds(id)
	if err != nil || len(items) == 0 {
		if err == nil {
			err = fmt.Errorf("s-ui 未返回入站 #%d 详情", id)
		}
		return err
	}
	inbound := items[0]
	inbound["protocol"] = proto
	inbound["edge_ip_version"] = edgeIPVerValue(edgeIPVersion)

	// s-ui 卸载旧 QUIC 入站最多可能需要等待 ~30s grace period，临时切换至 60s 长超时客户端
	origClient := s.client
	if s.client == nil || s.client.Timeout < 60*time.Second {
		s.client = localSUIClient()
		defer func() { s.client = origClient }()
	}

	if err := s.apiSaveInbound("edit", inbound); err != nil {
		return fmt.Errorf("通过 s-ui API 更新隧道入站失败: %w", err)
	}
	return nil
}

func edgeIPVerValue(v int) int {
	if v == 4 || v == 6 {
		return v
	}
	return 0
}
