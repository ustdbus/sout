package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

const linuxDefaultWorkDir = "/var/lib/sout"

var (
	runtimeCfgMu         sync.RWMutex
	runtimeNonRoot       bool
	runtimeWorkDir       string
	runtimePanelWorkDir  string
	runtimeActualWebPort int
	runtimeGOOSOverride  string // 仅供单元测试模拟不同 OS
)

func currentGOOS() string {
	runtimeCfgMu.RLock()
	override := runtimeGOOSOverride
	runtimeCfgMu.RUnlock()
	if override != "" {
		return override
	}
	return runtime.GOOS
}

func isTruthyEnv(key string) bool {
	val := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	return val == "1" || val == "true" || val == "yes" || val == "on"
}

// setRuntimeOptions 记录主程序启动参数（同时供单元测试注入）
func setRuntimeOptions(workDir string, nonRoot bool) {
	runtimeCfgMu.Lock()
	defer runtimeCfgMu.Unlock()
	runtimeWorkDir = strings.TrimSpace(workDir)
	runtimeNonRoot = nonRoot
}

// isNonRootMode 判断是否启用非 root 模式（FreeBSD 自动启用，或通过 -non-root / SOUT_NON_ROOT=1 启用）
func isNonRootMode() bool {
	if currentGOOS() == "freebsd" {
		return true
	}
	runtimeCfgMu.RLock()
	nr := runtimeNonRoot
	runtimeCfgMu.RUnlock()
	if nr {
		return true
	}
	return isTruthyEnv("SOUT_NON_ROOT")
}

func parseBoolFlag(val string) (bool, bool) {
	switch strings.TrimSpace(strings.ToLower(val)) {
	case "1", "true", "yes", "on", "y":
		return true, true
	case "0", "false", "no", "off", "n":
		return false, true
	default:
		return false, false
	}
}

// isRestrictedPortEnv 判断是否启用动态回环端口与权限拒绝自动回退
// 优先级：1) workDir/dynamic_loopback 持久化开关（安装引导或 Web 设置保存）；2) 环境变量 SOUT_RESTRICTED_PORTS；3) FreeBSD/非 root 默认启用
func isRestrictedPortEnv() bool {
	if wd := getWorkDir(); wd != "" {
		if data, err := os.ReadFile(filepath.Join(wd, "dynamic_loopback")); err == nil {
			if b, valid := parseBoolFlag(string(data)); valid {
				return b
			}
		}
	}
	if raw, ok := os.LookupEnv("SOUT_RESTRICTED_PORTS"); ok && strings.TrimSpace(raw) != "" {
		if b, valid := parseBoolFlag(raw); valid {
			return b
		}
	}
	if currentGOOS() == "freebsd" {
		return true
	}
	if isNonRootMode() {
		return true
	}
	return false
}

// setDynamicLoopbackFlag 持久化全局动态回环端口开关，并同步刷新当前进程环境变量
func setDynamicLoopbackFlag(workDir string, enabled bool) error {
	workDir = resolveWorkDir(workDir)
	if err := os.MkdirAll(workDir, 0700); err != nil {
		return err
	}
	val := "0"
	if enabled {
		val = "1"
	}
	if err := atomicWriteFile(filepath.Join(workDir, "dynamic_loopback"), []byte(val+"\n"), 0600); err != nil {
		return err
	}
	_ = os.Setenv("SOUT_RESTRICTED_PORTS", val)
	return nil
}

// defaultWorkDirFor 根据平台、非 root 标志、环境变量与用户家目录计算默认工作目录
func defaultWorkDirFor(goos string, nonRoot bool, envDir, homeDir string) string {
	if d := strings.TrimSpace(envDir); d != "" {
		return d
	}
	if goos == "freebsd" || nonRoot {
		if h := strings.TrimSpace(homeDir); h != "" {
			return filepath.Join(h, "sout")
		}
		return "./sout"
	}
	return linuxDefaultWorkDir
}

func defaultWorkDir() string {
	homeDir, _ := os.UserHomeDir()
	envDir := strings.TrimSpace(os.Getenv("SOUT_DIR"))
	if envDir == "" {
		envDir = strings.TrimSpace(os.Getenv("WORK_DIR"))
	}
	return defaultWorkDirFor(currentGOOS(), isNonRootMode(), envDir, homeDir)
}

func setPanelWorkDir(workDir string) {
	runtimeCfgMu.Lock()
	runtimePanelWorkDir = strings.TrimSpace(workDir)
	runtimeCfgMu.Unlock()
}

// getWorkDir 返回当前生效的工作目录，替代硬编码 /var/lib/sout
func getWorkDir() string {
	runtimeCfgMu.RLock()
	wd := runtimeWorkDir
	pwd := runtimePanelWorkDir
	runtimeCfgMu.RUnlock()
	if wd != "" {
		return wd
	}
	if bp := currentBasePathDir(); bp != "" {
		return bp
	}
	if pwd != "" {
		return pwd
	}
	return defaultWorkDir()
}

// resolveWorkDir 规范化传入的 workDir，空值时自动回退到 getWorkDir()
func resolveWorkDir(dir string) string {
	if d := strings.TrimSpace(dir); d != "" {
		return d
	}
	return getWorkDir()
}

// usesWorkDirSubpaths 判断证书、日志、sing-box 配置等路径是否应全部收口到 workDir 下。
// Linux root 默认使用 /var/lib/sout 时返回 false，100% 保留原有路径兼容性。
func usesWorkDirSubpaths(workDir string) bool {
	if currentGOOS() == "freebsd" || isNonRootMode() {
		return true
	}
	wd := strings.TrimSpace(workDir)
	if wd == "" {
		wd = getWorkDir()
	}
	return wd != "" && filepath.Clean(wd) != filepath.Clean(linuxDefaultWorkDir)
}

func acmeCertRootDir(workDir string) string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return filepath.Join(wd, "certs", "acme")
	}
	return "/home/acme"
}

func sscCertRootDir(workDir string) string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return filepath.Join(wd, "certs", "ssc")
	}
	return "/home/ssc"
}

func isSelfSignedCertPath(certFile string) bool {
	p := filepath.ToSlash(strings.TrimSpace(certFile))
	return strings.Contains(p, "/home/ssc/") || strings.Contains(p, "/certs/ssc/")
}

func isACMECertPath(certFile string) bool {
	p := filepath.ToSlash(strings.TrimSpace(certFile))
	return strings.Contains(p, "/home/acme/") || strings.Contains(p, "/certs/acme/")
}

func logRootDir(workDir string) string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return filepath.Join(wd, "logs")
	}
	return "/var/log"
}

func updateLogFilePath(workDir string) string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return filepath.Join(wd, "logs", "sout-update.log")
	}
	return "/var/log/sout-update.log"
}

func singboxConfigCandidates(workDir string) []string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return []string{
			filepath.Join(wd, "singbox_config.json"),
			filepath.Join(wd, "sing-box", "config.json"),
		}
	}
	return []string{
		filepath.Join(wd, "singbox_config.json"),
		singboxConfigDefault,
		"/usr/local/etc/sing-box/config.json",
		filepath.Join(wd, "sing-box", "config.json"),
		"/etc/sing-box/config.json",
	}
}

func primarySingboxConfigPath(workDir string) string {
	wd := resolveWorkDir(workDir)
	if usesWorkDirSubpaths(wd) {
		return filepath.Join(wd, "singbox_config.json")
	}
	for _, p := range []string{
		singboxConfigDefault,
		filepath.Join(wd, "singbox_config.json"),
		"/usr/local/etc/sing-box/config.json",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(wd, "singbox_config.json")
}

// writePortFile 将实际监听端口原子写入 <workDir>/<name>（如 web.port / gateway.port）
func writePortFile(workDir, name string, port int) error {
	if port <= 0 {
		return nil
	}
	wd := resolveWorkDir(workDir)
	if wd == "" {
		return nil
	}
	return atomicWriteFile(filepath.Join(wd, name), []byte(strconv.Itoa(port)+"\n"), 0600)
}

func removePortFile(workDir, name string) {
	wd := resolveWorkDir(workDir)
	if wd == "" {
		return
	}
	_ = os.Remove(filepath.Join(wd, name))
}

func readPortFile(workDir, name string) int {
	wd := resolveWorkDir(workDir)
	if wd == "" {
		return 0
	}
	data, err := os.ReadFile(filepath.Join(wd, name))
	if err != nil {
		return 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || p <= 0 || p > 65535 {
		return 0
	}
	return p
}

// isBindPermissionError 判断端口绑定失败是否源于系统/内核权限拒绝（EPERM/EACCES）
func isBindPermissionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, os.ErrPermission) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "operation not permitted") ||
		strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "access is denied")
}

func setActualWebPort(port int) {
	runtimeCfgMu.Lock()
	runtimeActualWebPort = port
	runtimeCfgMu.Unlock()
}

func getActualWebPort() int {
	runtimeCfgMu.RLock()
	p := runtimeActualWebPort
	runtimeCfgMu.RUnlock()
	return p
}

func writePIDFile(workDir string) {
	wd := resolveWorkDir(workDir)
	if wd == "" {
		return
	}
	_ = atomicWriteFile(filepath.Join(wd, "sout.pid"), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0600)
}

func removePIDFile(workDir string) {
	wd := resolveWorkDir(workDir)
	if wd == "" {
		return
	}
	_ = os.Remove(filepath.Join(wd, "sout.pid"))
}
