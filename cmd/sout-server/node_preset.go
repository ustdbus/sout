package main

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// genX25519Keys 生成 Reality 所需的 X25519 私钥与公钥 (base64 raw url 编码)
func genX25519Keys() (string, string) {
	priv, err := ecdh.X25519().GenerateKey(crand.Reader)
	if err != nil {
		return "", ""
	}
	privStr := base64.RawURLEncoding.EncodeToString(priv.Bytes())
	pubStr := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	return privStr, pubStr
}

// scanLocalACMECerts 扫描本地 ACME 证书目录（Linux root 为 /home/acme，非 root/FreeBSD 为 <workDir>/certs/acme）
func scanLocalACMECerts() []map[string]string {
	var list []map[string]string
	acmeDir := acmeCertRootDir(getWorkDir())
	entries, err := os.ReadDir(acmeDir)
	if err != nil {
		return list
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		domName := entry.Name()
		dirPath := filepath.Join(acmeDir, domName)

		var certPath, keyPath string
		certCandidates := []string{
			filepath.Join(dirPath, "fullchain.pem"),
			filepath.Join(dirPath, "cert.crt"),
			filepath.Join(dirPath, domName+".cer"),
		}
		for _, c := range certCandidates {
			if fi, err := os.Stat(c); err == nil && fi.Size() > 0 {
				certPath = c
				break
			}
		}

		keyCandidates := []string{
			filepath.Join(dirPath, "privkey.pem"),
			filepath.Join(dirPath, "private.key"),
			filepath.Join(dirPath, domName+".key"),
		}
		for _, k := range keyCandidates {
			if fi, err := os.Stat(k); err == nil && fi.Size() > 0 {
				keyPath = k
				break
			}
		}

		if certPath != "" && keyPath != "" {
			list = append(list, map[string]string{
				"domain": domName,
				"cert":   certPath,
				"key":    keyPath,
			})
		}
	}
	return list
}

// createSelfSignedCert 生成 10 年期自签 ECC 证书
func createSelfSignedCert(domain string) (string, string, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		domain = "apple.com"
	}
	if !isValidCertDomain(domain) {
		return "", "", fmt.Errorf("无效的证书域名: %q", domain)
	}
	outDir := filepath.Join(sscCertRootDir(getWorkDir()), filepath.Base(domain))
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", "", fmt.Errorf("创建证书目录失败: %w", err)
	}
	certPath := filepath.Join(outDir, "fullchain.pem")
	keyPath := filepath.Join(outDir, "privkey.pem")

	// 如果已有有效证书，直接复用
	if f1, err := os.Stat(certPath); err == nil && f1.Size() > 0 {
		if f2, err2 := os.Stat(keyPath); err2 == nil && f2.Size() > 0 {
			return certPath, keyPath, nil
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("生成 ECC 私钥失败: %w", err)
	}

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := crand.Int(crand.Reader, serialNumberLimit)
	if err != nil {
		serialNumber = big.NewInt(time.Now().UnixNano())
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName:   domain,
			Organization: []string{"Cloudflare Managed AutoCert"},
		},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{domain, "*." + domain},
	}

	certDER, err := x509.CreateCertificate(crand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("生成自签证书失败: %w", err)
	}

	certOut, err := os.OpenFile(certPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return "", "", err
	}
	_ = pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	_ = certOut.Close()

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	keyOut, err := os.OpenFile(keyPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", "", err
	}
	_ = pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
	_ = keyOut.Close()

	return certPath, keyPath, nil
}

// findFreePort 寻找一个可用端口
func findFreePort(preferred int) int {
	return findFreePortExcluding(preferred, nil)
}

// findFreePortExcluding 寻找一个未被系统监听且不在 used 集合中的可用端口。
// 若固定端口绑定受限，则回退通过 127.0.0.1:0 获取内核分配端口。
func findFreePortExcluding(preferred int, used map[int]bool) int {
	if preferred > 0 && preferred <= 65535 && !used[preferred] {
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", preferred)); err == nil {
			_ = l.Close()
			return preferred
		} else if isBindPermissionError(err) {
			if l2, err2 := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", preferred)); err2 == nil {
				_ = l2.Close()
				return preferred
			}
		}
	}
	for i := 0; i < 64; i++ {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			l, err = net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				break
			}
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if p > 0 && !used[p] {
			return p
		}
	}
	for i := 0; i < 128; i++ {
		r, _ := crand.Int(crand.Reader, big.NewInt(40000))
		p := int(r.Int64()) + 20000
		if !used[p] {
			return p
		}
	}
	r, _ := crand.Int(crand.Reader, big.NewInt(40000))
	return int(r.Int64()) + 20000
}

// findFreeCdnPort 按 Cloudflare HTTPS 端口优先序探测首个空闲端口，兜底 findFreePort(2053)
func findFreeCdnPort() int {
	return findFreeCdnPortExcluding(nil)
}

// findFreeCdnPortExcluding 按 Cloudflare HTTPS 端口优先序探测首个未被占用且不在 used 中的端口
func findFreeCdnPortExcluding(used map[int]bool) int {
	candidates := []int{2053, 2087, 8443, 2096, 2083, 443}
	for _, p := range candidates {
		if used[p] {
			continue
		}
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", p)); err == nil {
			_ = l.Close()
			return p
		}
	}
	return findFreePortExcluding(0, used)
}

// genUniqueCdnTLSTag 生成与现有入站不冲突的 vless-cdn-tls-<4位随机> tag
func genUniqueCdnTLSTag(existingTags map[string]bool) string {
	for i := 0; i < 32; i++ {
		tag := fmt.Sprintf("vless-cdn-tls-%s", genRandSuffix())
		if !existingTags[tag] {
			return tag
		}
	}
	return fmt.Sprintf("vless-cdn-tls-%s", genRandHex(4))
}

// isSingBoxCdnTLSInboundMap 统一严格判定 sing-box 入站是否为 vless-cdn-tls 节点
func isSingBoxCdnTLSInboundMap(ibMap map[string]any) bool {
	if ibMap == nil {
		return false
	}
	tag, _ := ibMap["tag"].(string)
	tagLower := strings.ToLower(strings.TrimSpace(tag))
	typeStr, _ := ibMap["type"].(string)
	typeLower := strings.ToLower(strings.TrimSpace(typeStr))

	if typeLower == "cloudflared" || tagLower == "cf-tunnel-in" || strings.HasPrefix(tagLower, "cf-tunnel") {
		return false
	}
	if typeLower != "vless" {
		return false
	}
	if strings.Contains(tagLower, "reality") {
		return false
	}

	isWS := false
	if tr, ok := ibMap["transport"].(map[string]any); ok && tr != nil {
		if tType, _ := tr["type"].(string); strings.EqualFold(tType, "ws") {
			isWS = true
		}
	}
	serverHasTLS := false
	isReality := false
	if tls, ok := ibMap["tls"].(map[string]any); ok && tls != nil {
		if en, _ := tls["enabled"].(bool); en {
			serverHasTLS = true
		}
		if realObj, ok := tls["reality"].(map[string]any); ok && realObj != nil {
			if rEn, exists := realObj["enabled"].(bool); !exists || rEn {
				isReality = true
			}
		}
	}
	if isReality {
		return false
	}
	return strings.Contains(tagLower, "cdn") || (isWS && serverHasTLS)
}

// isSUICdnTLSInboundMap 统一严格判定 s-ui 入站是否为 vless-cdn-tls 节点
func isSUICdnTLSInboundMap(item map[string]any, realityTIDMap map[any]bool) bool {
	if item == nil {
		return false
	}
	tag, _ := item["tag"].(string)
	tagLower := strings.ToLower(strings.TrimSpace(tag))
	typeStr, _ := item["type"].(string)
	typeLower := strings.ToLower(strings.TrimSpace(typeStr))

	if typeLower == "cloudflared" || tagLower == "cf-tunnel-in" || strings.HasPrefix(tagLower, "cf-tunnel") {
		return false
	}
	if typeLower != "vless" {
		return false
	}
	if strings.Contains(tagLower, "reality") {
		return false
	}

	tlsID := item["tls_id"]
	tlsIDInt := int(getFloat(tlsID))
	hasTLSID := tlsIDInt > 0
	isRealityTLS := false
	if tlsID != nil && realityTIDMap != nil {
		if realityTIDMap[tlsID] || realityTIDMap[tlsIDInt] || realityTIDMap[float64(tlsIDInt)] {
			isRealityTLS = true
		}
	}
	if isRealityTLS {
		return false
	}

	isWS := false
	if tr, ok := item["transport"].(map[string]any); ok && tr != nil {
		if tType, _ := tr["type"].(string); strings.EqualFold(tType, "ws") {
			isWS = true
		}
	}
	return strings.Contains(tagLower, "cdn") || (isWS && hasTLSID)
}

// extractCdnDomainFromInboundMap 从入站配置中提取 CDN 域名（用于预设列表展示）
func extractCdnDomainFromInboundMap(ibMap map[string]any) string {
	if ibMap == nil {
		return ""
	}
	if tls, ok := ibMap["tls"].(map[string]any); ok && tls != nil {
		if sn, _ := tls["server_name"].(string); strings.TrimSpace(sn) != "" {
			return strings.TrimSpace(sn)
		}
	}
	if tr, ok := ibMap["transport"].(map[string]any); ok && tr != nil {
		if hdrs, ok := tr["headers"].(map[string]any); ok && hdrs != nil {
			if h, _ := hdrs["Host"].(string); strings.TrimSpace(h) != "" {
				return strings.TrimSpace(h)
			}
			if h, _ := hdrs["host"].(string); strings.TrimSpace(h) != "" {
				return strings.TrimSpace(h)
			}
		}
	}
	return ""
}

// collectUsedInboundPorts 收集当前系统中所有已配置入站占用的监听端口
func collectUsedInboundPorts(workDir string) map[int]bool {
	used := make(map[int]bool)
	mode := getActivePanelMode(workDir)
	if mode == "s-ui" {
		if sui, err := DetectSUI(workDir); err == nil {
			inbResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "inbounds", nil)
			if inbResp != nil {
				if obj, ok := inbResp["obj"].(map[string]any); ok {
					if list, ok := obj["inbounds"].([]any); ok {
						for _, r := range list {
							if m, ok := r.(map[string]any); ok {
								if p := int(getFloat(m["listen_port"])); p > 0 {
									used[p] = true
								}
							}
						}
					}
				}
			}
		}
	} else {
		if sb, err := DetectSingBox(workDir); err == nil {
			if cfg, err := sb.loadConfig(); err == nil {
				inboundsRaw, _ := cfg["inbounds"].([]any)
				for _, ibRaw := range inboundsRaw {
					if ibMap, ok := ibRaw.(map[string]any); ok {
						if p := int(getFloat(ibMap["listen_port"])); p > 0 {
							used[p] = true
						}
					}
				}
			}
		}
	}
	return used
}

// cleanPresetDomain 规范化域名：去首尾空格、协议前缀和尾斜杠/路径
func cleanPresetDomain(raw string) string {
	d := strings.TrimSpace(raw)
	lower := strings.ToLower(d)
	if strings.HasPrefix(lower, "https://") {
		d = d[len("https://"):]
	} else if strings.HasPrefix(lower, "http://") {
		d = d[len("http://"):]
	}
	if idx := strings.Index(d, "/"); idx != -1 {
		d = d[:idx]
	}
	d = strings.TrimRight(strings.TrimSpace(d), "/")
	return d
}

// validateCdnDomain 校验 CDN 子域名，显式拦截空值、通配符 * 及空白字符
func validateCdnDomain(dom string) error {
	if dom == "" {
		return fmt.Errorf("请填写有效的 CDN 域名（Host / SNI）！")
	}
	if strings.Contains(dom, "*") || strings.ContainsAny(dom, " \t\r\n") {
		return fmt.Errorf("请填写具体 CDN 子域名（如 cdn.example.com），不能包含通配符 * 或空白字符")
	}
	return nil
}

// normalizeCdnWSPath 规范化 vless-cdn-tls 的 WebSocket 路径，留空自动生成 "/ws" + 8位随机十六进制
func normalizeCdnWSPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "/ws" + genRandHex(4)
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// findLocalACMECertForDomain 在本地 ACME 证书目录及 scanLocalACMECerts() 中查找本地 ACME 证书
func findLocalACMECertForDomain(domain string) (string, string) {
	domain = cleanPresetDomain(domain)
	if domain == "" {
		return "", ""
	}
	dirPath := filepath.Join(acmeCertRootDir(getWorkDir()), filepath.Base(domain))
	certCandidates := []string{
		filepath.Join(dirPath, "fullchain.pem"),
		filepath.Join(dirPath, "cert.crt"),
		filepath.Join(dirPath, domain+".cer"),
	}
	keyCandidates := []string{
		filepath.Join(dirPath, "privkey.pem"),
		filepath.Join(dirPath, "private.key"),
		filepath.Join(dirPath, domain+".key"),
	}
	var certPath, keyPath string
	for _, c := range certCandidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() && fi.Size() > 0 {
			certPath = c
			break
		}
	}
	for _, k := range keyCandidates {
		if fi, err := os.Stat(k); err == nil && !fi.IsDir() && fi.Size() > 0 {
			keyPath = k
			break
		}
	}
	if certPath != "" && keyPath != "" {
		return certPath, keyPath
	}

	// 兜底匹配 scanLocalACMECerts（兼容泛域名如 *.example.com 或父域证书）
	domLower := strings.ToLower(domain)
	for _, item := range scanLocalACMECerts() {
		itemDom := strings.ToLower(strings.TrimSpace(item["domain"]))
		if itemDom == domLower {
			return item["cert"], item["key"]
		}
		if strings.HasPrefix(itemDom, "*.") {
			suffix := strings.TrimPrefix(itemDom, "*")
			if strings.HasSuffix(domLower, suffix) && len(domLower) > len(suffix) {
				return item["cert"], item["key"]
			}
		} else if strings.HasSuffix(domLower, "."+itemDom) {
			return item["cert"], item["key"]
		}
	}
	return "", ""
}

// getActivePanelMode 获取当前真实运行的 panel 模式 ("sing-box" 或 "s-ui")
func getActivePanelMode(workDir string) string {
	mode := "sing-box"
	pmPath := filepath.Join(workDir, "panel_mode")
	if data, err := os.ReadFile(pmPath); err == nil {
		m := strings.TrimSpace(string(data))
		if m == "s-ui" || m == "sing-box" {
			return m
		}
	}
	if fileExists("/usr/local/s-ui/db/s-ui.db") {
		return "s-ui"
	}
	return mode
}

// ExistingPresetItem 已存在的单个预设节点摘要
type ExistingPresetItem struct {
	ID     int    `json:"id,omitempty"`
	Tag    string `json:"tag"`
	Port   int    `json:"port"`
	Domain string `json:"domain,omitempty"`
}

// ExistingPresetInfo 预设节点存在状态详情
type ExistingPresetInfo struct {
	Exists        bool                 `json:"exists"`
	Count         int                  `json:"count"`
	AllowMultiple bool                 `json:"allow_multiple,omitempty"`
	Tag           string               `json:"tag,omitempty"`
	Port          int                  `json:"port,omitempty"`
	Detail        string               `json:"detail,omitempty"`
	Nodes         []ExistingPresetItem `json:"nodes,omitempty"`
}

// detectExistingPresets 复合检测当前系统中是否已经存在对应类型的预设节点
func detectExistingPresets(workDir string) map[string]ExistingPresetInfo {
	res := map[string]ExistingPresetInfo{
		"vless_argo":    {Exists: false},
		"vless_reality": {Exists: false},
		"tuic":          {Exists: false},
		"hysteria2":     {Exists: false},
		"vless_cdn_tls": {Exists: false, AllowMultiple: true},
	}

	seenCdnTags := make(map[string]bool)
	addCdnNode := func(id int, tag string, port int, domain string) {
		tag = strings.TrimSpace(tag)
		if tag == "" || seenCdnTags[tag] {
			return
		}
		seenCdnTags[tag] = true
		info := res["vless_cdn_tls"]
		info.Exists = true
		info.AllowMultiple = true
		info.Nodes = append(info.Nodes, ExistingPresetItem{
			ID:     id,
			Tag:    tag,
			Port:   port,
			Domain: domain,
		})
		info.Count = len(info.Nodes)
		if info.Count == 1 {
			info.Tag = tag
			info.Port = port
			info.Detail = fmt.Sprintf("Tag: %s (端口: %d)", tag, port)
		} else {
			parts := make([]string, 0, len(info.Nodes))
			for _, n := range info.Nodes {
				parts = append(parts, fmt.Sprintf("%s:%d", n.Tag, n.Port))
			}
			info.Detail = fmt.Sprintf("共 %d 个节点 (%s)", info.Count, strings.Join(parts, ", "))
		}
		res["vless_cdn_tls"] = info
	}

	mode := getActivePanelMode(workDir)
	if mode == "s-ui" {
		if sui, err := DetectSUI(workDir); err == nil {
			inbResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "inbounds", nil)
			var inboundsList []map[string]any
			if inbResp != nil {
				if obj, ok := inbResp["obj"].(map[string]any); ok {
					if list, ok := obj["inbounds"].([]any); ok {
						for _, r := range list {
							if m, ok := r.(map[string]any); ok {
								inboundsList = append(inboundsList, m)
							}
						}
					}
				}
			}

			// 获取 reality TLS id 映射
			realityTIDMap := make(map[any]bool)
			tlsResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
			if tlsResp != nil {
				if obj, ok := tlsResp["obj"].(map[string]any); ok {
					if list, ok := obj["tls"].([]any); ok {
						for _, t := range list {
							if m, ok := t.(map[string]any); ok {
								name, _ := m["name"].(string)
								if strings.Contains(strings.ToLower(name), "reality") {
									realityTIDMap[m["id"]] = true
									if tid := int(getFloat(m["id"])); tid > 0 {
										realityTIDMap[tid] = true
									}
								}
							}
						}
					}
				}
			}

			for _, item := range inboundsList {
				tag, _ := item["tag"].(string)
				tagLower := strings.ToLower(tag)
				typeStr, _ := item["type"].(string)
				typeLower := strings.ToLower(typeStr)
				port := int(getFloat(item["listen_port"]))
				inbID := int(getFloat(item["id"]))
				tlsID := item["tls_id"]
				hasTLSID := int(getFloat(tlsID)) > 0
				isRealityTLS := tlsID != nil && (realityTIDMap[tlsID] || realityTIDMap[int(getFloat(tlsID))])

				if typeLower == "cloudflared" || tagLower == "cf-tunnel-in" || strings.HasPrefix(tagLower, "cf-tunnel") {
					continue
				}

				isWS := false
				if tr, ok := item["transport"].(map[string]any); ok {
					if tType, _ := tr["type"].(string); strings.ToLower(tType) == "ws" {
						isWS = true
					}
				}
				isCdnTLS := isSUICdnTLSInboundMap(item, realityTIDMap)

				// 1. VLESS-CDN-TLS 判定（支持统计多个节点）
				if isCdnTLS {
					addCdnNode(inbID, tag, port, extractCdnDomainFromInboundMap(item))
				}

				// 2. VLESS-Argo 判定 (Tag含 argo 或 VLESS+WS且无服务端TLS，绝不误判 vless-cdn-tls)
				if !res["vless_argo"].Exists && !isCdnTLS {
					if strings.Contains(tagLower, "argo") || (typeLower == "vless" && isWS && !hasTLSID) {
						res["vless_argo"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    tag,
							Port:   port,
							Detail: fmt.Sprintf("Tag: %s (回源端口: %d)", tag, port),
						}
					}
				}

				// 3. VLESS-Reality 判定 (Tag含 reality 或 VLESS+关联Reality TLS)
				if !res["vless_reality"].Exists && !isCdnTLS {
					if strings.Contains(tagLower, "reality") || (typeLower == "vless" && isRealityTLS) {
						res["vless_reality"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    tag,
							Port:   port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
						}
					}
				}

				// 4. TUIC 独立判定 (协议为 tuic 或 Tag 含 tuic)
				if !res["tuic"].Exists {
					if typeLower == "tuic" || strings.Contains(tagLower, "tuic") {
						res["tuic"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    tag,
							Port:   port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
						}
					}
				}

				// 5. Hysteria2 独立判定 (协议为 hy2/hysteria2 或 Tag 含 hy2/hysteria)
				if !res["hysteria2"].Exists {
					if typeLower == "hy2" || typeLower == "hysteria2" ||
						strings.Contains(tagLower, "hy2") || strings.Contains(tagLower, "hysteria") {
						res["hysteria2"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    tag,
							Port:   port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
						}
					}
				}
			}
		}
	} else {
		// sing-box 独立轻量模式
		if sb, err := DetectSingBox(workDir); err == nil {
			if cfg, err := sb.loadConfig(); err == nil {
				inboundsRaw, _ := cfg["inbounds"].([]any)
				for idx, ibRaw := range inboundsRaw {
					ibMap, ok := ibRaw.(map[string]any)
					if !ok {
						continue
					}
					tag, _ := ibMap["tag"].(string)
					tagLower := strings.ToLower(tag)
					typeStr, _ := ibMap["type"].(string)
					typeLower := strings.ToLower(typeStr)
					port := int(getFloat(ibMap["listen_port"]))
					baseID := (idx + 1) * 1000

					if typeLower == "cloudflared" || tagLower == "cf-tunnel-in" || strings.HasPrefix(tagLower, "cf-tunnel") {
						continue
					}

					isWS := false
					if tr, ok := ibMap["transport"].(map[string]any); ok {
						if tType, _ := tr["type"].(string); strings.ToLower(tType) == "ws" {
							isWS = true
						}
					}
					serverHasTLS := false
					isReality := false
					if tls, ok := ibMap["tls"].(map[string]any); ok && tls != nil {
						if en, _ := tls["enabled"].(bool); en {
							serverHasTLS = true
						}
						if realObj, ok := tls["reality"].(map[string]any); ok && realObj != nil {
							if rEn, exists := realObj["enabled"].(bool); !exists || rEn {
								isReality = true
							}
						}
					}
					isCdnTLS := isSingBoxCdnTLSInboundMap(ibMap)

					// 1. VLESS-CDN-TLS 判定（支持统计多个节点）
					if isCdnTLS {
						addCdnNode(baseID, tag, port, extractCdnDomainFromInboundMap(ibMap))
					}

					// 2. VLESS-Argo 判定 (Tag含 argo 或 VLESS+WS且无服务端TLS，绝不误判 vless-cdn-tls)
					if !res["vless_argo"].Exists && !isCdnTLS {
						if strings.Contains(tagLower, "argo") || (typeLower == "vless" && isWS && !serverHasTLS) {
							res["vless_argo"] = ExistingPresetInfo{
								Exists: true,
								Count:  1,
								Tag:    tag,
								Port:   port,
								Detail: fmt.Sprintf("Tag: %s (回源端口: %d)", tag, port),
							}
						}
					}

					// 3. VLESS-Reality 判定 (Tag含 reality 或 VLESS+reality配置)
					if !res["vless_reality"].Exists && !isCdnTLS {
						if strings.Contains(tagLower, "reality") || (typeLower == "vless" && isReality) {
							res["vless_reality"] = ExistingPresetInfo{
								Exists: true,
								Count:  1,
								Tag:    tag,
								Port:   port,
								Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
							}
						}
					}

					// 4. TUIC 独立判定
					if !res["tuic"].Exists {
						if typeLower == "tuic" || strings.Contains(tagLower, "tuic") {
							res["tuic"] = ExistingPresetInfo{
								Exists: true,
								Count:  1,
								Tag:    tag,
								Port:   port,
								Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
							}
						}
					}

					// 5. Hysteria2 独立判定
					if !res["hysteria2"].Exists {
						if typeLower == "hy2" || typeLower == "hysteria2" ||
							strings.Contains(tagLower, "hy2") || strings.Contains(tagLower, "hysteria") {
							res["hysteria2"] = ExistingPresetInfo{
								Exists: true,
								Count:  1,
								Tag:    tag,
								Port:   port,
								Detail: fmt.Sprintf("Tag: %s (端口: %d)", tag, port),
							}
						}
					}
				}
			}
		}
	}

	// 统一通用接口兜底匹配 (防止上述任何细微遗漏)
	if p, err := openPanel(); err == nil {
		if inbs, err := p.Inbounds(nil); err == nil {
			for _, ib := range inbs {
				if !ib.IsBase {
					continue
				}
				tagLower := strings.ToLower(ib.Tag)
				protoLower := strings.ToLower(ib.Protocol)
				remLower := strings.ToLower(ib.Remark)

				isCdnFallback := ib.IsCdnTLS || (!strings.Contains(tagLower, "reality") && protoLower == "vless" && (strings.Contains(tagLower, "cdn") || strings.Contains(remLower, "cdn")))
				if isCdnFallback {
					addCdnNode(ib.ID, ib.Tag, ib.Port, "")
				}
				if !res["vless_argo"].Exists && !isCdnFallback {
					if strings.Contains(tagLower, "argo") || strings.Contains(remLower, "argo") {
						res["vless_argo"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    ib.Tag,
							Port:   ib.Port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", ib.Tag, ib.Port),
						}
					}
				}
				if !res["vless_reality"].Exists && !isCdnFallback {
					if strings.Contains(tagLower, "reality") || strings.Contains(remLower, "reality") {
						res["vless_reality"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    ib.Tag,
							Port:   ib.Port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", ib.Tag, ib.Port),
						}
					}
				}
				if !res["tuic"].Exists {
					if protoLower == "tuic" || strings.Contains(tagLower, "tuic") || strings.Contains(remLower, "tuic") {
						res["tuic"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    ib.Tag,
							Port:   ib.Port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", ib.Tag, ib.Port),
						}
					}
				}
				if !res["hysteria2"].Exists {
					if protoLower == "hy2" || protoLower == "hysteria2" ||
						strings.Contains(tagLower, "hy2") || strings.Contains(tagLower, "hysteria") ||
						strings.Contains(remLower, "hy2") || strings.Contains(remLower, "hysteria") {
						res["hysteria2"] = ExistingPresetInfo{
							Exists: true,
							Count:  1,
							Tag:    ib.Tag,
							Port:   ib.Port,
							Detail: fmt.Sprintf("Tag: %s (端口: %d)", ib.Tag, ib.Port),
						}
					}
				}
			}
		}
	}

	return res
}

// apiNodePresetInfoHandler 返回当前节点预设信息与可用证书
func apiNodePresetInfoHandler(w http.ResponseWriter, r *http.Request) {
	workDir := currentBasePathDir()
	mode := getActivePanelMode(workDir)

	gwStatus := GetGatewayStatus(workDir)
	domain := ""
	nodePort := 2082
	wsPath := "/wsargo"
	hasTunnel := false

	if gwStatus != nil {
		if d, ok := gwStatus["domain"].(string); ok && d != "" {
			domain = d
			hasTunnel = true
		}
		if p, ok := gwStatus["node_port"].(float64); ok && p > 0 {
			nodePort = int(p)
		} else if p2, ok := gwStatus["node_port"].(int); ok && p2 > 0 {
			nodePort = p2
		}
		if wp, ok := gwStatus["ws_path"].(string); ok && wp != "" {
			wsPath = "/" + strings.Trim(wp, "/")
		}
	}

	pubIP := hostPublicIP()
	pubIPv6 := hostPublicIPv6()
	certs := scanLocalACMECerts()
	existing := detectExistingPresets(workDir)
	usedPorts := collectUsedInboundPorts(workDir)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"panel_mode":       mode,
		"has_tunnel":       hasTunnel,
		"domain":           domain,
		"node_port":        nodePort,
		"ws_path":          wsPath,
		"cdn_default_port": findFreeCdnPortExcluding(usedPorts),
		"public_ip":        pubIP,
		"public_ipv6":      pubIPv6,
		"acme_certs":       certs,
		"existing_nodes":   existing,
	})
}

// NodeCreatePresetReq 节点预设创建请求
type NodeCreatePresetReq struct {
	Preset   string `json:"preset"` // "vless_argo", "vless_reality", "tuic", "hysteria2", "vless_cdn_tls"
	Domain   string `json:"domain,omitempty"`
	Port     int    `json:"port,omitempty"`
	WSPath   string `json:"ws_path,omitempty"`
	SNI      string `json:"sni,omitempty"`
	CertType string `json:"cert_type,omitempty"` // "self_signed", "local_acme", "custom"
	CertFile string `json:"cert_file,omitempty"`
	KeyFile  string `json:"key_file,omitempty"`
	Insecure bool   `json:"insecure,omitempty"`
}

// apiNodeCreatePresetHandler 处理预设节点创建
func apiNodeCreatePresetHandler(mgr *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST 请求"})
			return
		}

		var req NodeCreatePresetReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "解析请求参数失败: " + err.Error()})
			return
		}

		workDir := currentBasePathDir()
		panelMode := getActivePanelMode(workDir)
		gwStatus := GetGatewayStatus(workDir)

		if req.Preset == "hy2" {
			req.Preset = "hysteria2"
		}

		// 严格防重拦截：仅对基础预设（vless_argo / vless_reality / tuic / hysteria2）保留单节点防重；
		// vless_cdn_tls 允许无限制创建多个节点。
		if req.Preset != "vless_cdn_tls" {
			existing := detectExistingPresets(workDir)
			if info, ok := existing[req.Preset]; ok && info.Exists {
				presetTitle := "该预设"
				switch req.Preset {
				case "vless_argo":
					presetTitle = "VLESS-Argo"
				case "vless_reality":
					presetTitle = "VLESS-Reality"
				case "tuic":
					presetTitle = "TUIC"
				case "hysteria2":
					presetTitle = "Hysteria2"
				}
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": fmt.Sprintf("已存在 %s 节点 (%s)，如需重新创建请先删除现有节点。", presetTitle, info.Detail),
				})
				return
			}
		}

		switch req.Preset {
		case "vless_argo":
			domain := strings.TrimSpace(req.Domain)
			if domain == "" && gwStatus != nil {
				if d, ok := gwStatus["domain"].(string); ok {
					domain = d
				}
			}
			if domain == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": "未检测到隧道域名，请先在上方配置 Cloudflare 隧道或手动输入域名！",
				})
				return
			}

			nodePort := req.Port
			if nodePort <= 0 && gwStatus != nil {
				if p, ok := gwStatus["node_port"].(float64); ok && p > 0 {
					nodePort = int(p)
				} else if p2, ok := gwStatus["node_port"].(int); ok && p2 > 0 {
					nodePort = p2
				}
			}
			if nodePort <= 0 {
				if isRestrictedPortEnv() {
					// 非 root / FreeBSD 动态端口环境：使用 127.0.0.1:0 内核动态分配，网关按 ws_path 自动回源
					nodePort = 0
				} else {
					nodePort = 2082
				}
			} else if isRestrictedPortEnv() && req.Port <= 0 {
				if ok, err := portAvailableWithErr("127.0.0.1", nodePort); !ok && isBindPermissionError(err) {
					nodePort = 0
				}
			}

			wsPath := "/wsargo"
			if gwStatus != nil {
				if wp, ok := gwStatus["ws_path"].(string); ok && wp != "" {
					wsPath = "/" + strings.Trim(wp, "/")
				}
			}

			if panelMode == "s-ui" {
				err := createSUIArgoNode(workDir, domain, nodePort, wsPath)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "s-ui 模式下创建 VLESS-Argo 失败: " + err.Error()})
					return
				}
			} else {
				err := createSingBoxArgoNode(workDir, domain, nodePort, wsPath)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "sing-box 独立模式下创建 VLESS-Argo 失败: " + err.Error()})
					return
				}
			}

			invalidateInbounds()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": fmt.Sprintf("VLESS-Argo 节点已成功创建 (回源 127.0.0.1:%d, 路径 %s, 域名 %s)", nodePort, wsPath, domain),
			})

		case "vless_reality":
			sni := strings.TrimSpace(req.SNI)
			if sni == "" {
				sni = "apple.com"
			}
			realityPort := req.Port
			if realityPort <= 0 {
				realityPort = findFreePort(2083)
			}

			if panelMode == "s-ui" {
				err := createSUIRealityNode(workDir, realityPort, sni)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "s-ui 模式下创建 VLESS-Reality 失败: " + err.Error()})
					return
				}
			} else {
				err := createSingBoxRealityNode(workDir, realityPort, sni)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "sing-box 独立模式下创建 VLESS-Reality 失败: " + err.Error()})
					return
				}
			}

			invalidateInbounds()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": fmt.Sprintf("VLESS-Reality 节点已成功创建 (公网直连端口 %d, 伪装 %s, 免证书)", realityPort, sni),
			})

		case "tuic", "hysteria2":
			proto := req.Preset
			protoLabel := "TUIC"
			if proto == "hysteria2" {
				protoLabel = "Hysteria2"
			}

			usedPorts := collectUsedInboundPorts(workDir)
			nodePort := req.Port
			if nodePort == 0 {
				nodePort = findFreePortExcluding(0, usedPorts)
			} else if nodePort < 1 || nodePort > 65535 {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": "监听端口必须在 1-65535 之间",
				})
				return
			} else if usedPorts[nodePort] {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": fmt.Sprintf("监听端口 %d 已被现有节点占用，请更换其他端口", nodePort),
				})
				return
			}

			certDomain := strings.TrimSpace(req.Domain)
			if certDomain == "" {
				certDomain = "apple.com"
			}
			certFile := strings.TrimSpace(req.CertFile)
			keyFile := strings.TrimSpace(req.KeyFile)
			isInsecure := req.Insecure

			if req.CertType == "self_signed" || (certFile == "" || keyFile == "") {
				cf, kf, err := createSelfSignedCert(certDomain)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "自动生成自签证书失败: " + err.Error()})
					return
				}
				certFile = cf
				keyFile = kf
				isInsecure = true
			}

			if panelMode == "s-ui" {
				err := createSUISingleQuicNode(workDir, proto, nodePort, certDomain, certFile, keyFile, isInsecure)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("s-ui 模式下创建 %s 失败: %v", protoLabel, err)})
					return
				}
			} else {
				err := createSingBoxSingleQuicNode(workDir, proto, nodePort, certDomain, certFile, keyFile, isInsecure)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("sing-box 独立模式下创建 %s 失败: %v", protoLabel, err)})
					return
				}
			}

			invalidateInbounds()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": fmt.Sprintf("%s 节点已成功创建并上线 (端口 %d, 域名 %s, 自签/免证书: %v)", protoLabel, nodePort, certDomain, isInsecure),
			})

		case "vless_cdn_tls":
			cdnDomain := cleanPresetDomain(req.Domain)
			if err := validateCdnDomain(cdnDomain); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": err.Error(),
				})
				return
			}
			usedPorts := collectUsedInboundPorts(workDir)
			cdnPort := req.Port
			if cdnPort == 0 {
				cdnPort = findFreeCdnPortExcluding(usedPorts)
			} else if cdnPort < 1 || cdnPort > 65535 {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": "监听端口必须在 1-65535 之间",
				})
				return
			} else if usedPorts[cdnPort] {
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": fmt.Sprintf("监听端口 %d 已被现有节点占用，请更换其他端口", cdnPort),
				})
				return
			}
			wsPath := normalizeCdnWSPath(req.WSPath)

			certType := strings.TrimSpace(req.CertType)
			certFile := strings.TrimSpace(req.CertFile)
			keyFile := strings.TrimSpace(req.KeyFile)
			if certType == "" {
				if certFile != "" && keyFile != "" {
					certType = "custom"
				} else {
					certType = "self_signed"
				}
			}

			switch certType {
			case "local_acme":
				if certFile == "" || keyFile == "" {
					cf, kf := findLocalACMECertForDomain(cdnDomain)
					certFile = cf
					keyFile = kf
				}
				if certFile == "" || keyFile == "" {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": fmt.Sprintf("未在本地找到 %s 对应的 ACME 证书，请先在证书管理申请证书，或选择自签/自定义证书。", cdnDomain),
					})
					return
				}
				if fi, err := os.Stat(certFile); err != nil || fi.IsDir() || fi.Size() == 0 {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": fmt.Sprintf("本地 ACME 证书文件无效或不存在: %s", certFile),
					})
					return
				}
				if fi, err := os.Stat(keyFile); err != nil || fi.IsDir() || fi.Size() == 0 {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": fmt.Sprintf("本地 ACME 私钥文件无效或不存在: %s", keyFile),
					})
					return
				}
			case "self_signed":
				cf, kf, err := createSelfSignedCert(cdnDomain)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{
						"error": "自动生成自签证书失败: " + err.Error(),
					})
					return
				}
				certFile = cf
				keyFile = kf
			case "custom":
				if certFile == "" || keyFile == "" {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": "自定义证书模式下必须填写证书文件与私钥文件路径",
					})
					return
				}
				if fi, err := os.Stat(certFile); err != nil || fi.IsDir() || fi.Size() == 0 {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": fmt.Sprintf("自定义证书文件不存在或为空: %s", certFile),
					})
					return
				}
				if fi, err := os.Stat(keyFile); err != nil || fi.IsDir() || fi.Size() == 0 {
					writeJSON(w, http.StatusBadRequest, map[string]string{
						"error": fmt.Sprintf("自定义私钥文件不存在或为空: %s", keyFile),
					})
					return
				}
			default:
				writeJSON(w, http.StatusBadRequest, map[string]string{
					"error": "不支持的证书模式: " + certType,
				})
				return
			}

			if panelMode == "s-ui" {
				err := createSUICdnTLSNode(workDir, cdnDomain, cdnPort, wsPath, certFile, keyFile)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "s-ui 模式下创建 VLESS-CDN-TLS 失败: " + err.Error()})
					return
				}
			} else {
				err := createSingBoxCdnTLSNode(workDir, cdnDomain, cdnPort, wsPath, certFile, keyFile)
				if err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "sing-box 独立模式下创建 VLESS-CDN-TLS 失败: " + err.Error()})
					return
				}
			}

			invalidateInbounds()
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": fmt.Sprintf("VLESS-CDN-TLS 节点已成功创建 (端口 %d, 域名 %s, 路径 %s)", cdnPort, cdnDomain, wsPath),
			})

		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未知节点类型: " + req.Preset})
		}
	}
}

// apiNodeDeleteHandler 处理删除节点卡片请求（严格仅允许删除 vless-cdn-tls 类型节点）
func apiNodeDeleteHandler(mgr *Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST 请求"})
			return
		}

		var req struct {
			ID int `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID <= 0 {
			if idStr := strings.TrimSpace(r.URL.Query().Get("id")); idStr != "" {
				if parsed, pErr := strconv.Atoi(idStr); pErr == nil {
					req.ID = parsed
				}
			}
		}
		if req.ID <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少或无效的节点 id"})
			return
		}

		p, err := openPanel()
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}

		var tunnels []*Tunnel
		if mgr != nil {
			tunnels = mgr.Tunnels()
		}

		res, statusCode, err := p.DeleteCdnTLSInbound(req.ID, tunnels)
		if err != nil {
			if statusCode <= 0 {
				statusCode = http.StatusInternalServerError
			}
			writeJSON(w, statusCode, map[string]string{"error": err.Error()})
			return
		}

		invalidateInbounds()
		msg := fmt.Sprintf("已删除 vless-cdn-tls 节点 (%s)", res.Tag)
		if res.RemovedBranches > 0 {
			msg = fmt.Sprintf("已删除 vless-cdn-tls 节点 (%s) 及其 %d 个关联分流分支", res.Tag, res.RemovedBranches)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"id":               res.ID,
			"tag":              res.Tag,
			"removed_branches": res.RemovedBranches,
			"message":          msg,
		})
	}
}

// -----------------------------------------------------------------------------
// s-ui 外挂模式具体实现
// -----------------------------------------------------------------------------

func createSUIArgoNode(workDir, domain string, nodePort int, wsPath string) error {
	sui, err := DetectSUI(workDir)
	if err != nil {
		return err
	}

	cleanWS := "/" + strings.Trim(wsPath, "/")
	argoTag := fmt.Sprintf("vless-argo-%s", genRandSuffix())

	argoPayload := map[string]any{
		"id":          0,
		"type":        "vless",
		"tag":         argoTag,
		"tls_id":      0,
		"listen":      "127.0.0.1",
		"listen_port": nodePort,
		"transport": map[string]any{
			"type":                   "ws",
			"path":                   cleanWS,
			"headers":                map[string]any{"Host": domain},
			"early_data_header_name": "Sec-WebSocket-Protocol",
			"max_early_data":         2560,
		},
		"addrs": []any{
			map[string]any{
				"server":      domain,
				"server_port": 443,
				"tls": map[string]any{
					"enabled":     true,
					"insecure":    false,
					"server_name": domain,
					"utls": map[string]any{
						"enabled":     true,
						"fingerprint": "chrome",
					},
				},
			},
		},
	}
	payBytes, _ := json.Marshal(argoPayload)
	_, err = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"inbounds"},
		"action": {"new"},
		"data":   {string(payBytes)},
	})
	if err != nil {
		return err
	}

	bindSUIDefaultClient(sui)
	return nil
}

func createSUIRealityNode(workDir string, realityPort int, sni string) error {
	sui, err := DetectSUI(workDir)
	if err != nil {
		return err
	}

	// 1. 查询现有 reality TLS
	tlsResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
	var realityTID any = 0
	if tlsResp != nil {
		if obj, ok := tlsResp["obj"].(map[string]any); ok {
			if list, ok := obj["tls"].([]any); ok {
				for _, t := range list {
					if m, ok := t.(map[string]any); ok {
						if m["name"] == "reality" {
							realityTID = m["id"]
							break
						}
					}
				}
			}
		}
	}

	privStr, pubStr := genX25519Keys()
	sid := genRandHex(8)

	if realityTID == nil || realityTID == 0 {
		realityTLSPayload := map[string]any{
			"id":   0,
			"name": "reality",
			"server": map[string]any{
				"enabled":     true,
				"server_name": sni,
				"reality": map[string]any{
					"enabled": true,
					"handshake": map[string]any{
						"server_port": 443,
						"server":      sni,
					},
					"short_id":    []string{sid},
					"private_key": privStr,
				},
			},
			"client": map[string]any{
				"reality": map[string]any{
					"public_key": pubStr,
					"short_id":   sid,
				},
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			},
		}
		payT, _ := json.Marshal(realityTLSPayload)
		respT, err := suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
			"object": {"tls"},
			"action": {"new"},
			"data":   {string(payT)},
		})
		if err == nil && respT != nil {
			if obj, ok := respT["obj"].(map[string]any); ok {
				realityTID = obj["id"]
			}
		}
		time.Sleep(150 * time.Millisecond)
	}

	var realityAddrs []any
	pubIP := hostPublicIP()
	if pubIP != "" && pubIP != "127.0.0.1" {
		realityAddrs = append(realityAddrs, map[string]any{
			"server":      pubIP,
			"server_port": realityPort,
		})
	}
	pubV6 := hostPublicIPv6()
	if pubV6 != "" && pubV6 != "127.0.0.1" {
		realityAddrs = append(realityAddrs, map[string]any{
			"server":      pubV6,
			"server_port": realityPort,
		})
	}
	if len(realityAddrs) == 0 {
		realityAddrs = append(realityAddrs, map[string]any{
			"server":      "127.0.0.1",
			"server_port": realityPort,
		})
	}

	realityTag := fmt.Sprintf("vless-reality-%s", genRandSuffix())
	realityPayload := map[string]any{
		"id":          0,
		"type":        "vless",
		"tag":         realityTag,
		"tls_id":      realityTID,
		"listen":      "::",
		"listen_port": realityPort,
		"addrs":       realityAddrs,
	}
	payBytes, _ := json.Marshal(realityPayload)
	_, err = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"inbounds"},
		"action": {"new"},
		"data":   {string(payBytes)},
	})
	if err != nil {
		return err
	}

	bindSUIDefaultClient(sui)
	return nil
}

var quicToolEnvMu sync.Mutex

func createSUISingleQuicNode(workDir, proto string, port int, certDomain, certFile, keyFile string, isInsecure bool) error {
	sui, err := DetectSUI(workDir)
	if err != nil {
		return err
	}

	if port <= 0 {
		port = findFreePort(0)
	}

	insecStr := "false"
	if isInsecure {
		insecStr = "true"
	}

	quicToolEnvMu.Lock()
	defer quicToolEnvMu.Unlock()
	defer func() {
		_ = os.Unsetenv("TARGET_PROTO")
		_ = os.Unsetenv("ACTION_MODE")
		_ = os.Unsetenv("TUIC_PORT")
		_ = os.Unsetenv("HY2_PORT")
	}()

	// 仅针对指定协议（tuic 或 hysteria2）独立创建，绝不附带创建另一协议
	os.Setenv("SUI_API", sui.APIRoot())
	os.Setenv("SUI_TOKEN", sui.APIToken())
	os.Setenv("CERT_DOMAIN", certDomain)
	os.Setenv("CERT_FILE", certFile)
	os.Setenv("KEY_FILE", keyFile)
	os.Setenv("IS_INSECURE", insecStr)
	os.Setenv("ACTION_MODE", "create_only")
	os.Setenv("TARGET_PROTO", proto)
	if proto == "tuic" {
		os.Setenv("TUIC_PORT", strconv.Itoa(port))
		os.Setenv("HY2_PORT", "0")
	} else {
		os.Setenv("TUIC_PORT", "0")
		os.Setenv("HY2_PORT", strconv.Itoa(port))
	}
	os.Setenv("PUBLIC_IP", hostPublicIP())
	os.Setenv("CONGESTION_CONTROL", "bbr")

	toolSUIApplyTuicHy2(nil)
	return nil
}

// ensureSUIH3TLSTemplate 在 s-ui 中创建或复用用于 TUIC/Hysteria2 的 h3 TLS 模板（name = domain，alpn = ["h3"]）
func ensureSUIH3TLSTemplate(sui *SUI, certDomain, certFile, keyFile string) (any, error) {
	var existingID any
	tlsResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
	if tlsResp != nil {
		if obj, ok := tlsResp["obj"].(map[string]any); ok {
			if list, ok := obj["tls"].([]any); ok {
				for _, t := range list {
					if m, ok := t.(map[string]any); ok {
						if m["name"] == certDomain {
							existingID = m["id"]
							break
						}
						if srv, ok := m["server"].(map[string]any); ok && srv["server_name"] == certDomain {
							if name, _ := m["name"].(string); !strings.HasPrefix(name, "cdn-tls-") && !strings.Contains(strings.ToLower(name), "reality") {
								existingID = m["id"]
								break
							}
						}
					}
				}
			}
		}
	}

	tlsPayload := map[string]any{
		"name": certDomain,
		"server": map[string]any{
			"enabled":          true,
			"server_name":      certDomain,
			"alpn":             []string{"h3"},
			"certificate_path": certFile,
			"key_path":         keyFile,
		},
	}
	if existingID != nil {
		tlsPayload["id"] = existingID
		payBytes, _ := json.Marshal(tlsPayload)
		_, _ = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
			"object": {"tls"},
			"action": {"edit"},
			"data":   {string(payBytes)},
		})
		return existingID, nil
	}

	tlsPayload["id"] = 0
	payBytes, _ := json.Marshal(tlsPayload)
	_, _ = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"tls"},
		"action": {"new"},
		"data":   {string(payBytes)},
	})
	time.Sleep(300 * time.Millisecond)

	tlsResp2, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
	if tlsResp2 != nil {
		if obj, ok := tlsResp2["obj"].(map[string]any); ok {
			if list, ok := obj["tls"].([]any); ok {
				for _, t := range list {
					if m, ok := t.(map[string]any); ok && m["name"] == certDomain {
						return m["id"], nil
					}
				}
			}
		}
	}
	return nil, fmt.Errorf("未能在 s-ui 中获取新建 TLS 模板 ID (%s)", certDomain)
}

// ensureSUICdnTLSTemplate 在 s-ui 中创建或复用独立的 CDN TLS 模板（name = "cdn-tls-" + domain，alpn = ["http/1.1"]）
// 绝不复用 TUIC/Hy2 的 alpn=["h3"] 模板。
func ensureSUICdnTLSTemplate(sui *SUI, domain, certFile, keyFile string) (any, error) {
	tlsName := "cdn-tls-" + domain
	var existingID any = 0

	tlsResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
	if tlsResp != nil {
		if obj, ok := tlsResp["obj"].(map[string]any); ok {
			if list, ok := obj["tls"].([]any); ok {
				for _, t := range list {
					if m, ok := t.(map[string]any); ok {
						if name, _ := m["name"].(string); name == tlsName {
							existingID = m["id"]
							break
						}
					}
				}
			}
		}
	}

	action := "new"
	if int(getFloat(existingID)) > 0 {
		action = "edit"
	}

	tlsPayload := map[string]any{
		"id":   existingID,
		"name": tlsName,
		"server": map[string]any{
			"enabled":          true,
			"server_name":      domain,
			"alpn":             []string{"http/1.1"},
			"certificate_path": certFile,
			"key_path":         keyFile,
		},
		"client": map[string]any{
			"enabled":     true,
			"insecure":    false,
			"server_name": domain,
			"alpn":        []string{"http/1.1"},
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": "chrome",
			},
		},
	}

	payBytes, _ := json.Marshal(tlsPayload)
	resp, err := suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"tls"},
		"action": {action},
		"data":   {string(payBytes)},
	})
	if err != nil {
		return nil, fmt.Errorf("保存 s-ui CDN TLS 模板失败: %w", err)
	}

	tlsID := existingID
	if resp != nil {
		if obj, ok := resp["obj"].(map[string]any); ok {
			if idVal, ok := obj["id"]; ok && int(getFloat(idVal)) > 0 {
				tlsID = idVal
			}
		}
	}

	if int(getFloat(tlsID)) <= 0 {
		time.Sleep(150 * time.Millisecond)
		tlsResp2, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "tls", nil)
		if tlsResp2 != nil {
			if obj, ok := tlsResp2["obj"].(map[string]any); ok {
				if list, ok := obj["tls"].([]any); ok {
					for _, t := range list {
						if m, ok := t.(map[string]any); ok {
							if name, _ := m["name"].(string); name == tlsName {
								tlsID = m["id"]
								break
							}
						}
					}
				}
			}
		}
	}

	if int(getFloat(tlsID)) <= 0 {
		return nil, fmt.Errorf("创建 s-ui CDN TLS 模板成功但未获取到有效 tls_id")
	}
	return tlsID, nil
}

func createSUICdnTLSNode(workDir, domain string, port int, wsPath, certFile, keyFile string) error {
	sui, err := DetectSUI(workDir)
	if err != nil {
		return err
	}
	_, err = createSUICdnTLSNodeWithClient(sui, domain, port, wsPath, certFile, keyFile)
	return err
}

func createSUICdnTLSNodeWithClient(sui *SUI, domain string, port int, wsPath, certFile, keyFile string) (string, error) {
	if sui == nil {
		return "", fmt.Errorf("s-ui 客户端未初始化")
	}

	// 检查端口冲突并收集现有 tag，确保多节点端口与 tag 均不冲突
	existingTags := make(map[string]bool)
	if inbResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "inbounds", nil); inbResp != nil {
		if obj, ok := inbResp["obj"].(map[string]any); ok {
			if list, ok := obj["inbounds"].([]any); ok {
				for _, r := range list {
					if m, ok := r.(map[string]any); ok {
						if t, _ := m["tag"].(string); t != "" {
							existingTags[t] = true
						}
						if p := int(getFloat(m["listen_port"])); p > 0 && p == port {
							return "", fmt.Errorf("监听端口 %d 已被现有节点占用，请更换其他端口", port)
						}
					}
				}
			}
		}
	}

	tlsID, err := ensureSUICdnTLSTemplate(sui, domain, certFile, keyFile)
	if err != nil {
		return "", err
	}

	cleanWS := normalizeCdnWSPath(wsPath)
	cdnTag := genUniqueCdnTLSTag(existingTags)

	cdnPayload := map[string]any{
		"id":          0,
		"type":        "vless",
		"tag":         cdnTag,
		"tls_id":      tlsID,
		"listen":      "::",
		"listen_port": port,
		"transport": map[string]any{
			"type":                   "ws",
			"path":                   cleanWS,
			"headers":                map[string]any{"Host": domain},
			"max_early_data":         2560,
			"early_data_header_name": "Sec-WebSocket-Protocol",
		},
		"addrs": []any{
			map[string]any{
				"server":      domain,
				"server_port": port,
				"tls": map[string]any{
					"enabled":     true,
					"insecure":    false,
					"pinSHA256":   "",
					"server_name": domain,
					"alpn":        []string{"http/1.1"},
					"utls": map[string]any{
						"enabled":     true,
						"fingerprint": "chrome",
					},
				},
			},
		},
	}

	payBytes, _ := json.Marshal(cdnPayload)
	_, err = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"inbounds"},
		"action": {"new"},
		"data":   {string(payBytes)},
	})
	if err != nil {
		return "", err
	}

	bindSUIDefaultClient(sui)
	return cdnTag, nil
}

func bindSUIDefaultClient(sui *SUI) {
	// 关联新入站至管理员主 Client（严禁误选分流 Client）
	inbRespLatest, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "inbounds", nil)
	var allInbIDs []any
	if inbRespLatest != nil {
		if obj, ok := inbRespLatest["obj"].(map[string]any); ok {
			if list, ok := obj["inbounds"].([]any); ok {
				for _, r := range list {
					if m, ok := r.(map[string]any); ok {
						typ, _ := m["type"].(string)
						tag, _ := m["tag"].(string)
						if strings.EqualFold(typ, "cloudflared") || tag == "cf-tunnel-in" || strings.HasPrefix(tag, "cf-tunnel") {
							continue
						}
						if idVal, ok := m["id"]; ok && idVal != nil {
							allInbIDs = append(allInbIDs, idVal)
						}
					}
				}
			}
		}
	}

	cliResp, _ := suiAPICall(sui.APIRoot(), sui.APIToken(), "GET", "clients", nil)
	var clients []map[string]any
	if cliResp != nil {
		if obj, ok := cliResp["obj"].(map[string]any); ok {
			if list, ok := obj["clients"].([]any); ok {
				for _, r := range list {
					if m, ok := r.(map[string]any); ok {
						clients = append(clients, m)
					}
				}
			}
		}
	}

	var targetClient map[string]any
	for _, c := range clients {
		name, _ := c["name"].(string)
		if !isSplitUser(name) {
			targetClient = c
			break
		}
	}

	userName := "admin"
	var userID any = 0
	isNewUser := true
	if targetClient != nil {
		if n, ok := targetClient["name"].(string); ok && n != "" {
			userName = n
		}
		userID = targetClient["id"]
		isNewUser = false
	}

	clientCfg := make(map[string]any)
	if targetClient != nil {
		if m, ok := targetClient["config"].(map[string]any); ok {
			clientCfg = m
		}
	}
	cUUID := genUUID()
	cPass := genRandHex(8)
	if _, ok := clientCfg["vless"]; !ok {
		clientCfg["vless"] = map[string]any{"name": userName, "uuid": cUUID, "flow": "xtls-rprx-vision"}
	}
	if _, ok := clientCfg["vmess"]; !ok {
		clientCfg["vmess"] = map[string]any{"name": userName, "uuid": cUUID}
	}
	if _, ok := clientCfg["tuic"]; !ok {
		clientCfg["tuic"] = map[string]any{"name": userName, "uuid": genUUID(), "password": cPass}
	}
	if _, ok := clientCfg["hysteria2"]; !ok {
		clientCfg["hysteria2"] = map[string]any{"name": userName, "password": cPass}
	}

	clientPayload := map[string]any{
		"id":       userID,
		"enable":   true,
		"name":     userName,
		"remark":   "默认用户",
		"config":   clientCfg,
		"inbounds": allInbIDs,
	}
	cliBytes, _ := json.Marshal(clientPayload)
	cliAct := "edit"
	if isNewUser {
		cliAct = "new"
	}
	_, _ = suiAPICall(sui.APIRoot(), sui.APIToken(), "POST", "save", url.Values{
		"object": {"clients"},
		"action": {cliAct},
		"data":   {string(cliBytes)},
	})
}

// -----------------------------------------------------------------------------
// sing-box 独立轻量模式具体实现
// -----------------------------------------------------------------------------

func getSingboxConfigFile(workDir string) string {
	return primarySingboxConfigPath(workDir)
}

func createSingBoxArgoNode(workDir, domain string, nodePort int, wsPath string) error {
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	cleanWS := "/" + strings.Trim(wsPath, "/")
	argoTag := fmt.Sprintf("vless-argo-%s", genRandSuffix())
	cUUID := genUUID()

	inbounds, _ := cfg["inbounds"].([]any)
	newIb := map[string]any{
		"type":        "vless",
		"tag":         argoTag,
		"listen":      "127.0.0.1",
		"listen_port": nodePort,
		"users": []any{
			map[string]any{"name": "admin", "uuid": cUUID},
		},
		"transport": map[string]any{
			"type":                   "ws",
			"path":                   cleanWS,
			"headers":                map[string]any{"Host": domain},
			"early_data_header_name": "Sec-WebSocket-Protocol",
			"max_early_data":         2560,
		},
	}
	cfg["inbounds"] = append(inbounds, newIb)

	if err := sb.saveConfig(cfg); err != nil {
		return err
	}

	// 记录连接地址
	addrsMap := sb.loadRawInboundAddrs()
	addrsMap[argoTag] = []map[string]any{
		{
			"server":      domain,
			"server_port": 443,
			"tls": map[string]any{
				"enabled":     true,
				"insecure":    false,
				"server_name": domain,
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			},
		},
	}
	sb.saveRawInboundAddrs(addrsMap)

	_ = sb.syncToEmbedded(cfg)
	return nil
}

func createSingBoxRealityNode(workDir string, realityPort int, sni string) error {
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	privStr, pubStr := genX25519Keys()
	sid := genRandHex(8)
	realityTag := fmt.Sprintf("vless-reality-%s", genRandSuffix())
	cUUID := genUUID()

	inbounds, _ := cfg["inbounds"].([]any)
	newIb := map[string]any{
		"type":        "vless",
		"tag":         realityTag,
		"listen":      "::",
		"listen_port": realityPort,
		"users": []any{
			map[string]any{"name": "admin", "uuid": cUUID, "flow": "xtls-rprx-vision"},
		},
		"tls": map[string]any{
			"enabled":     true,
			"server_name": sni,
			"reality": map[string]any{
				"enabled":   true,
				"handshake": map[string]any{"server": sni, "server_port": 443},
				"private_key": privStr,
				"short_id":    []string{sid},
			},
		},
	}
	cfg["inbounds"] = append(inbounds, newIb)

	if err := sb.saveConfig(cfg); err != nil {
		return err
	}

	// 记录连接地址
	pubIP := hostPublicIP()
	if pubIP == "" {
		pubIP = "127.0.0.1"
	}
	pubV6 := hostPublicIPv6()

	var addrsList []map[string]any
	addrsList = append(addrsList, map[string]any{
		"server":      pubIP,
		"server_port": realityPort,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": sni,
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": "chrome",
			},
			"reality": map[string]any{
				"public_key": pubStr,
				"short_id":   sid,
			},
		},
	})
	if pubV6 != "" && pubV6 != "127.0.0.1" && pubV6 != pubIP {
		addrsList = append(addrsList, map[string]any{
			"server":      pubV6,
			"server_port": realityPort,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": sni,
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
				"reality": map[string]any{
					"public_key": pubStr,
					"short_id":   sid,
				},
			},
		})
	}

	addrsMap := sb.loadRawInboundAddrs()
	addrsMap[realityTag] = addrsList
	sb.saveRawInboundAddrs(addrsMap)

	_ = sb.syncToEmbedded(cfg)
	return nil
}

func createSingBoxSingleQuicNode(workDir, proto string, port int, certDomain, certFile, keyFile string, isInsecure bool) error {
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}

	sbConf := getSingboxConfigFile(workDir)
	if port <= 0 {
		port = findFreePortExcluding(0, collectUsedInboundPorts(workDir))
	}

	insecStr := "false"
	if isInsecure {
		insecStr = "true"
	}

	pubIP := hostPublicIP()
	if pubIP == "" {
		pubIP = certDomain
	}

	quicToolEnvMu.Lock()
	defer quicToolEnvMu.Unlock()
	defer func() {
		_ = os.Unsetenv("TARGET_PROTO")
		_ = os.Unsetenv("TUIC_PORT")
		_ = os.Unsetenv("HY2_PORT")
		_ = os.Unsetenv("TUIC_UUID")
		_ = os.Unsetenv("TUIC_PASS")
		_ = os.Unsetenv("HY2_PASS")
	}()

	os.Setenv("WORK_DIR", workDir)
	os.Setenv("SB_CONF", sbConf)
	os.Setenv("TARGET_PROTO", proto)
	os.Setenv("CERT_DOM", certDomain)
	os.Setenv("CERT_FILE", certFile)
	os.Setenv("KEY_FILE", keyFile)
	if proto == "tuic" {
		os.Setenv("TUIC_PORT", strconv.Itoa(port))
		os.Setenv("HY2_PORT", "0")
		os.Setenv("TUIC_UUID", genUUID())
		os.Setenv("TUIC_PASS", genRandHex(8))
	} else {
		os.Setenv("TUIC_PORT", "0")
		os.Setenv("HY2_PORT", strconv.Itoa(port))
		os.Setenv("HY2_PASS", genRandHex(8))
	}
	os.Setenv("NODE_SERVER", pubIP)
	os.Setenv("IS_INSECURE", insecStr)
	os.Setenv("CONGESTION_CTRL", "bbr")

	toolSingboxApplyTuicHy2(nil)

	if cfg, err := sb.loadConfig(); err == nil {
		_ = sb.syncToEmbedded(cfg)
	}
	return nil
}

func createSingBoxCdnTLSNode(workDir, domain string, port int, wsPath, certFile, keyFile string) error {
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}

	cleanWS := normalizeCdnWSPath(wsPath)

	// 检查端口冲突、收集已有 tag，并优先复用现有入站的默认/admin 用户 UUID
	cUUID := ""
	existingTags := make(map[string]bool)
	inbounds, _ := cfg["inbounds"].([]any)
	for _, raw := range inbounds {
		if ibMap, ok := raw.(map[string]any); ok {
			if t, _ := ibMap["tag"].(string); t != "" {
				existingTags[t] = true
			}
			if p := int(getFloat(ibMap["listen_port"])); p > 0 && p == port {
				return fmt.Errorf("监听端口 %d 已被现有节点占用，请更换其他端口", port)
			}
			if cUUID == "" {
				if users, ok := ibMap["users"].([]any); ok {
					for _, uRaw := range users {
						if uMap, ok := uRaw.(map[string]any); ok {
							uName, _ := uMap["name"].(string)
							uid, _ := uMap["uuid"].(string)
							if (uName == "admin" || uName == "default") && uid != "" {
								cUUID = uid
								break
							}
						}
					}
				}
			}
		}
	}
	if cUUID == "" {
		cUUID = genUUID()
	}
	cdnTag := genUniqueCdnTLSTag(existingTags)

	newIb := map[string]any{
		"type":        "vless",
		"tag":         cdnTag,
		"listen":      "::",
		"listen_port": port,
		"users": []any{
			map[string]any{"name": "admin", "uuid": cUUID},
		},
		"tls": map[string]any{
			"enabled":          true,
			"server_name":      domain,
			"alpn":             []string{"http/1.1"},
			"certificate_path": certFile,
			"key_path":         keyFile,
		},
		"transport": map[string]any{
			"type":                   "ws",
			"path":                   cleanWS,
			"headers":                map[string]any{"Host": domain},
			"max_early_data":         2560,
			"early_data_header_name": "Sec-WebSocket-Protocol",
		},
	}
	cfg["inbounds"] = append(inbounds, newIb)

	if err := sb.saveConfig(cfg); err != nil {
		return err
	}

	addrsMap := sb.loadRawInboundAddrs()
	addrsMap[cdnTag] = []map[string]any{
		{
			"server":      domain,
			"server_port": port,
			"tls": map[string]any{
				"enabled":     true,
				"insecure":    false,
				"server_name": domain,
				"alpn":        []string{"http/1.1"},
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": "chrome",
				},
			},
		},
	}
	sb.saveRawInboundAddrs(addrsMap)
	return nil
}

// updateCdnTLSCert 单独更新指定 vless-cdn-tls 节点的证书配置，严禁触碰 TUIC/Hysteria2 节点，
// 并始终保留 alpn: ["http/1.1"] 与 s-ui pinSHA256: "" 规避自签证书 Pinning 陷阱。
func updateCdnTLSCert(workDir string, inboundID int, certDomain, certFile, keyFile string) error {
	certDomain = cleanPresetDomain(certDomain)
	if err := validateCdnDomain(certDomain); err != nil {
		return err
	}

	panelMode := getActivePanelMode(workDir)
	if panelMode == "s-ui" {
		sui, err := DetectSUI(workDir)
		if err != nil {
			return err
		}
		tlsID, err := ensureSUICdnTLSTemplate(sui, certDomain, certFile, keyFile)
		if err != nil {
			return err
		}
		inbounds, err := sui.apiInbounds(inboundID)
		if err != nil || len(inbounds) == 0 {
			return fmt.Errorf("获取 s-ui 入站 (ID: %d) 失败: %w", inboundID, err)
		}
		inbound := inbounds[0]
		inbound["tls_id"] = tlsID
		if tr, ok := inbound["transport"].(map[string]any); ok && tr != nil {
			if hdrs, ok := tr["headers"].(map[string]any); ok && hdrs != nil {
				hdrs["Host"] = certDomain
			}
		}
		if rawAddrs, ok := inbound["addrs"].([]any); ok {
			for _, aRaw := range rawAddrs {
				if aMap, ok := aRaw.(map[string]any); ok {
					aMap["tls"] = map[string]any{
						"enabled":     true,
						"insecure":    false,
						"pinSHA256":   "",
						"server_name": certDomain,
						"alpn":        []string{"http/1.1"},
						"utls": map[string]any{
							"enabled":     true,
							"fingerprint": "chrome",
						},
					}
				}
			}
		}
		return sui.apiSaveInbound("edit", inbound)
	}

	// sing-box 独立模式
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}
	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (inboundID / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return fmt.Errorf("节点不存在")
	}
	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return fmt.Errorf("节点配置格式无效")
	}
	ibMap["tls"] = map[string]any{
		"enabled":          true,
		"server_name":      certDomain,
		"alpn":             []string{"http/1.1"},
		"certificate_path": certFile,
		"key_path":         keyFile,
	}
	if tr, ok := ibMap["transport"].(map[string]any); ok && tr != nil {
		if hdrs, ok := tr["headers"].(map[string]any); ok && hdrs != nil {
			hdrs["Host"] = certDomain
		}
	}
	return sb.saveConfig(cfg)
}

// updateSingleQuicCert 仅独立更新指定 TUIC 或 Hysteria2 节点的 TLS 证书，绝不联动修改另一协议节点
func updateSingleQuicCert(workDir string, inboundID int, certDomain, certFile, keyFile string, isInsecure bool) error {
	panelMode := getActivePanelMode(workDir)
	if panelMode == "s-ui" {
		sui, err := DetectSUI(workDir)
		if err != nil {
			return err
		}
		tlsID, err := ensureSUIH3TLSTemplate(sui, certDomain, certFile, keyFile)
		if err != nil {
			return err
		}
		inbounds, err := sui.apiInbounds(inboundID)
		if err != nil || len(inbounds) == 0 {
			return fmt.Errorf("获取 s-ui 入站 (ID: %d) 失败: %w", inboundID, err)
		}
		inbound := inbounds[0]
		inbound["tls_id"] = tlsID
		if rawAddrs, ok := inbound["addrs"].([]any); ok {
			for _, aRaw := range rawAddrs {
				if aMap, ok := aRaw.(map[string]any); ok {
					aMap["tls"] = map[string]any{
						"enabled":     true,
						"insecure":    isInsecure,
						"server_name": certDomain,
					}
				}
			}
		}
		return sui.apiSaveInbound("edit", inbound)
	}

	// sing-box 独立轻量模式：仅定位并更新目标 inboundID 对应的单个入站
	sb, err := DetectSingBox(workDir)
	if err != nil {
		return err
	}
	sb.mu.Lock()
	defer sb.mu.Unlock()

	cfg, err := sb.loadConfig()
	if err != nil {
		return err
	}
	inboundsRaw, _ := cfg["inbounds"].([]any)
	idx := (inboundID / 1000) - 1
	if idx < 0 || idx >= len(inboundsRaw) {
		return fmt.Errorf("节点不存在")
	}
	ibMap, ok := inboundsRaw[idx].(map[string]any)
	if !ok {
		return fmt.Errorf("节点配置格式无效")
	}

	ibMap["tls"] = map[string]any{
		"enabled":          true,
		"server_name":      certDomain,
		"alpn":             []string{"h3"},
		"certificate_path": certFile,
		"key_path":         keyFile,
	}
	if err := sb.saveConfig(cfg); err != nil {
		return err
	}

	tag, _ := ibMap["tag"].(string)
	if tag != "" {
		addrsMap := sb.loadRawInboundAddrs()
		if list, ok := addrsMap[tag]; ok && len(list) > 0 {
			for _, item := range list {
				item["tls"] = map[string]any{
					"enabled":     true,
					"insecure":    isInsecure,
					"server_name": certDomain,
				}
			}
			addrsMap[tag] = list
			sb.saveRawInboundAddrs(addrsMap)
		}
	}
	return nil
}
