package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// RingLogBuffer 内存环形日志缓冲区，保存最近的日志行，确保无 systemd 环境也能查看日志
type RingLogBuffer struct {
	mu       sync.RWMutex
	lines    []string
	maxLines int
}

// stripANSI 去除日志行中的 ANSI 颜色转义序列（如 \x1b[31m），避免干扰精确匹配
func stripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && !((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// isRootPathProbeNoise 判断是否为 CDN 探活或扫描器访问根路径 "/" 触发的 WebSocket 良性噪声。
// 仅精准匹配行尾为 ": bad path: /" 的入站报错，保留非根路径（如 ": bad path: /wrong"）以便排错。
func isRootPathProbeNoise(line string) bool {
	if !strings.Contains(line, "bad path:") || !strings.Contains(line, "inbound/") {
		return false
	}
	trimmed := strings.TrimSpace(stripANSI(line))
	return strings.HasSuffix(trimmed, ": bad path: /")
}

// isIgnoredLogLine 过滤高频良性噪声（例如客户端断连导致的 EOF 伪报错、根路径 "/" 探活刷屏），避免内存膨胀与日志误导
func isIgnoredLogLine(line string) bool {
	if strings.Contains(line, "mux connection closed: read frame header: EOF") {
		return true
	}
	if strings.Contains(line, "inbound/cloudflared") && (strings.Contains(line, "EOF") || strings.Contains(line, "connection reset")) {
		return true
	}
	if isRootPathProbeNoise(line) {
		return true
	}
	return false
}

// filterLogNoise 过滤日志文本中的高频良性噪音行
func filterLogNoise(content string) string {
	if content == "" {
		return content
	}
	lines := strings.Split(content, "\n")
	filtered := make([]string, 0, len(lines))
	for _, l := range lines {
		if isIgnoredLogLine(l) {
			continue
		}
		filtered = append(filtered, l)
	}
	return strings.Join(filtered, "\n")
}

var globalLogBuffer = &RingLogBuffer{
	maxLines: 500,
	lines:    make([]string, 0, 500),
}

func (b *RingLogBuffer) Write(p []byte) (n int, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	text := string(p)
	rawLines := strings.Split(text, "\n")
	for _, l := range rawLines {
		l = strings.TrimRight(l, "\r")
		if l == "" || isIgnoredLogLine(l) {
			continue
		}
		if len(b.lines) >= b.maxLines {
			copy(b.lines, b.lines[1:])
			b.lines[len(b.lines)-1] = ""
			b.lines = b.lines[:len(b.lines)-1]
		}
		b.lines = append(b.lines, strings.Clone(l))
	}
	return len(p), nil
}

func (b *RingLogBuffer) Get(max int) string {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if len(b.lines) == 0 {
		return "暂无内存日志记录"
	}
	if max <= 0 || max > len(b.lines) {
		max = len(b.lines)
	}
	start := len(b.lines) - max
	if start < 0 {
		start = 0
	}
	return strings.Join(b.lines[start:], "\n")
}

// 单个日志文件上限 1MB，保留 1 份备份 => 单个文件最多占用约 2MB，防止容器磁盘 I/O 阻塞。
const logRotateMaxBytes = 1 * 1024 * 1024

// rotatingLogWriter 追加写入日志文件，超过阈值时把当前文件改名为 .1 后重新开始。
// 目的是避免无 systemd 环境下 stdout/stderr 被 OpenRC 重定向到文件后无限增长。
type rotatingLogWriter struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	file     *os.File
	size     int64
}

func newRotatingLogWriter(path string, maxBytes int64) (*rotatingLogWriter, error) {
	w := &rotatingLogWriter{path: path, maxBytes: maxBytes}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *rotatingLogWriter) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.file = f
	w.size = fi.Size()
	return nil
}

func (w *rotatingLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	if w.size+int64(len(p)) > w.maxBytes {
		_ = w.file.Close()
		w.file = nil
		_ = os.Rename(w.path, w.path+".1")
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// healDevStdStreams 修复旧版本曾将 /dev/stderr 或 /dev/stdout 误当作普通日志文件 Rename 为 .1 的问题。
// 仅在 Linux root 环境下执行，避免 FreeBSD 或非 root 环境触碰 /dev 节点。
func healDevStdStreams() {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return
	}
	for _, item := range []struct {
		path   string
		target string
	}{
		{"/dev/stdout", "/proc/self/fd/1"},
		{"/dev/stderr", "/proc/self/fd/2"},
	} {
		if fi, err := os.Lstat(item.path + ".1"); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(item.path + ".1")
		}
		if fi, err := os.Lstat(item.path); err == nil && fi.Mode().IsRegular() {
			_ = os.Remove(item.path)
			_ = os.Symlink(item.target, item.path)
		} else if os.IsNotExist(err) {
			if _, perr := os.Stat(item.target); perr == nil {
				_ = os.Symlink(item.target, item.path)
			}
		}
	}
}

// logFileWriter 为一个已被重定向的流创建轮转写入器；未被重定向到文件则返回 nil，
// 以免在这里凭空创建重复的日志文件。
func logFileWriter(stream *os.File) io.Writer {
	if stream == nil {
		return nil
	}
	fi, err := stream.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		// 终端、管道（如 systemd journal）或非普通文件，不需要内部轮转
		return nil
	}
	path := stream.Name()
	if path == "" || strings.HasPrefix(path, "/dev/") || strings.HasPrefix(path, "/proc/") {
		link, lerr := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(stream.Fd())))
		if lerr != nil {
			return nil
		}
		path = strings.TrimSuffix(link, " (deleted)")
	}
	if path == "" || !filepath.IsAbs(path) || strings.HasPrefix(path, "/dev/") || strings.HasPrefix(path, "/proc/") {
		return nil
	}
	w, err := newRotatingLogWriter(path, logRotateMaxBytes)
	if err != nil {
		return nil
	}
	return w
}

const maxFilteredLineBufferBytes = 64 * 1024

type filteredLogWriter struct {
	mu      sync.Mutex
	dst     io.Writer
	pending []byte
}

func newFilteredLogWriter(dst io.Writer) *filteredLogWriter {
	return &filteredLogWriter{dst: dst}
}

func (w *filteredLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(p) == 0 {
		return 0, nil
	}
	w.pending = append(w.pending, p...)

	var out []byte
	for {
		idx := bytes.IndexByte(w.pending, '\n')
		if idx < 0 {
			break
		}
		lineBytes := w.pending[:idx+1]
		if !isIgnoredLogLine(string(lineBytes)) {
			out = append(out, lineBytes...)
		}
		w.pending = w.pending[idx+1:]
	}

	if len(w.pending) > maxFilteredLineBufferBytes {
		if !isIgnoredLogLine(string(w.pending)) {
			out = append(out, w.pending...)
		}
		w.pending = nil
	} else if len(w.pending) == 0 {
		w.pending = nil
	} else if cap(w.pending) > 4096 && len(w.pending) < 1024 {
		// 回收因大块写入膨胀的底层切片容量
		rem := make([]byte, len(w.pending))
		copy(rem, w.pending)
		w.pending = rem
	}

	if len(out) > 0 {
		if _, err := w.dst.Write(out); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

func (w *filteredLogWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) == 0 {
		return nil
	}
	rem := w.pending
	w.pending = nil
	if isIgnoredLogLine(string(rem)) {
		return nil
	}
	_, err := w.dst.Write(rem)
	return err
}

// initLogCapture 同时接管 stdout / stderr 与内存环形缓冲。
// 无 systemd 时 OpenRC 会把这两个流重定向到文件，这里为其加上大小上限。
func initLogCapture() {
	healDevStdStreams()
	var outWriter io.Writer = os.Stderr
	if fw := logFileWriter(os.Stderr); fw != nil {
		// 已被重定向到文件：仅由轮转写入器与内存缓冲接管，避免同一份日志向同一文件写入两次
		outWriter = fw
	}
	fwFiltered := newFilteredLogWriter(outWriter)
	combined := io.MultiWriter(fwFiltered, globalLogBuffer)
	log.SetOutput(combined)

	// 按行拦截内嵌 sing-box 直接写往 os.Stderr 的高频良性噪音，避免刷爆日志与 systemd-journald 内存
	if pr, pw, err := os.Pipe(); err == nil {
		os.Stderr = pw
		go func() {
			reader := bufio.NewReaderSize(pr, 8192)
			for {
				line, rerr := reader.ReadBytes('\n')
				if len(line) > 0 {
					_, _ = combined.Write(line)
				}
				if rerr != nil {
					_ = fwFiltered.Flush()
					return
				}
			}
		}()
	}
}

func readLastLinesFromFile(filePath string, lines int) string {
	if fi, err := os.Stat(filePath); err != nil || fi.Size() == 0 {
		return ""
	}
	if hasCmd("tail") {
		out, err := exec.Command("tail", "-n", strconv.Itoa(lines), filePath).CombinedOutput()
		if err == nil && len(bytes.TrimSpace(out)) > 0 {
			return string(out)
		}
	}
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	size := fi.Size()
	readSize := int64(256 * 1024)
	offset := int64(0)
	if size > readSize {
		offset = size - readSize
	}
	buf := make([]byte, size-offset)
	_, err = f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return ""
	}
	allLines := strings.Split(string(buf), "\n")
	if len(allLines) > lines {
		allLines = allLines[len(allLines)-lines:]
	}
	return strings.Join(allLines, "\n")
}

func canUseJournalctl() bool {
	if currentGOOS() == "freebsd" || isNonRootMode() {
		return false
	}
	return hasCmd("journalctl")
}

func isValidJournalOutput(out []byte) bool {
	s := strings.TrimSpace(string(out))
	if s == "" {
		return false
	}
	if strings.Contains(s, "-- No entries --") || strings.Contains(s, "-- Journal begins") && len(strings.Split(s, "\n")) <= 2 {
		return false
	}
	return true
}

// fetchServiceLogs 通用取日志：先试 systemd journal，再回退到服务自己的日志文件。
// journal 不可用（FreeBSD / 非 root / OpenRC 等）时文件是唯一来源，所以这里对两类后端都带上候选文件。
func fetchServiceLogs(unit string, lines int, files ...string) string {
	if canUseJournalctl() {
		cmd := exec.Command("journalctl", "-u", unit, "-n", strconv.Itoa(lines), "--no-pager")
		if out, err := cmd.CombinedOutput(); err == nil && isValidJournalOutput(out) {
			return string(out)
		}
	}
	for _, f := range files {
		if s := readLastLinesFromFile(f, lines); s != "" {
			return s
		}
	}
	// 文件也拿不到时回退内存缓冲，保证面板不至于空白
	return globalLogBuffer.Get(lines)
}

// fetchLogs 获取最近日志（已过滤良性噪声），优先从 systemd journal 获取，回退到常见日志文件或内存日志缓冲区
func fetchLogs(source string, lines int) string {
	return filterLogNoise(fetchLogsRaw(source, lines))
}

func fetchLogsRaw(source string, lines int) string {
	if lines <= 0 {
		lines = 200
	}
	if lines > 1000 {
		lines = 1000
	}

	workDir := getWorkDir()
	logDir := logRootDir(workDir)

	switch source {
	case "tunnel", "cloudflared":
		isSingboxTunnel := false
		for _, cfgCand := range singboxConfigCandidates(workDir) {
			if b, err := os.ReadFile(cfgCand); err == nil && (strings.Contains(string(b), "\"cloudflared\"") || strings.Contains(string(b), "\"cf-tunnel-in\"")) {
				isSingboxTunnel = true
				break
			}
		}
		if !isSingboxTunnel {
			if b, err := os.ReadFile(filepath.Join(workDir, "gateway_meta.json")); err == nil && strings.Contains(string(b), "\"tunnel_engine\": \"sing-box\"") {
				isSingboxTunnel = true
			}
		}

		if isSingboxTunnel {
			var sbLogs string
			if canUseJournalctl() {
				for _, unit := range []string{"sing-box", "s-ui"} {
					cmd := exec.Command("journalctl", "-u", unit, "-n", strconv.Itoa(lines*2), "--no-pager")
					if out, err := cmd.CombinedOutput(); err == nil && isValidJournalOutput(out) {
						sbLogs = string(out)
						break
					}
				}
			}
			if sbLogs == "" {
				logCandidates := []string{
					filepath.Join(workDir, "sout.log"),
					filepath.Join(logDir, "sout.log"),
					filepath.Join(logDir, "sing-box.log"),
				}
				if !usesWorkDirSubpaths(workDir) {
					logCandidates = append(logCandidates, "/var/log/sing-box.log", "/var/log/sing-box/sing-box.log", "/var/log/sing-box.err", "/var/log/s-ui.log")
				}
				for _, f := range logCandidates {
					if s := readLastLinesFromFile(f, lines*2); s != "" {
						sbLogs = s
						break
					}
				}
			}
			if sbLogs == "" {
				sbLogs = globalLogBuffer.Get(lines * 2)
			}
			if sbLogs != "" {
				var tunnelLines []string
				for _, line := range strings.Split(sbLogs, "\n") {
					lower := strings.ToLower(line)
					if strings.Contains(lower, "cloudflared") || strings.Contains(lower, "cf-tunnel") || strings.Contains(lower, "quicktunnel") || strings.Contains(lower, "gateway") || strings.Contains(lower, "tunnel") || strings.Contains(lower, "quic") || strings.Contains(lower, "ingress") {
						tunnelLines = append(tunnelLines, line)
					}
				}
				if len(tunnelLines) > 0 {
					if len(tunnelLines) > lines {
						tunnelLines = tunnelLines[len(tunnelLines)-lines:]
					}
					return strings.Join(tunnelLines, "\n")
				}
				allLines := strings.Split(sbLogs, "\n")
				if len(allLines) > lines {
					allLines = allLines[len(allLines)-lines:]
				}
				return strings.Join(allLines, "\n")
			}
		}

		if canUseJournalctl() {
			cmd := exec.Command("journalctl", "-u", "cloudflared", "-n", strconv.Itoa(lines), "--no-pager")
			out, err := cmd.CombinedOutput()
			if err == nil && isValidJournalOutput(out) {
				return string(out)
			}
		}
		candidates := []string{
			filepath.Join(logDir, "cloudflared.err"),
			filepath.Join(logDir, "cloudflared.log"),
			filepath.Join(workDir, "cloudflared.log"),
		}
		if !usesWorkDirSubpaths(workDir) {
			candidates = append(candidates,
				"/var/log/cloudflared.err",
				"/var/log/cloudflared.log",
				"/var/log/cloudflared/cloudflared.log",
				"/var/log/cloudflared/cloudflared.err",
			)
		}
		for _, f := range candidates {
			if s := readLastLinesFromFile(f, lines); s != "" {
				return s
			}
		}
		return "暂无 Cloudflare 隧道日志（若未启用隧道或刚启动，请稍候查看）"

	case "sui", "s-ui":
		// s-ui 模式下内核由 s-ui 进程托管，连接日志都记在 s-ui 名下
		return fetchServiceLogs("s-ui", lines,
			filepath.Join(logDir, "s-ui.err"),
			filepath.Join(logDir, "s-ui.log"),
			"/var/log/s-ui.err",
			"/var/log/s-ui.log",
			"/usr/local/s-ui/logs/s-ui.log",
		)

	case "sing-box", "core":
		// 纯内核模式：可直接查 sing-box 服务，或读它自己落盘的日志 / 内存缓冲
		files := []string{
			filepath.Join(workDir, "sout.log"),
			filepath.Join(logDir, "sing-box.log"),
			filepath.Join(logDir, "sing-box.err"),
		}
		if !usesWorkDirSubpaths(workDir) {
			files = append(files,
				"/var/log/sing-box/sing-box.log",
				"/var/log/sing-box/sing-box.err",
				"/var/log/sing-box.err",
				"/var/log/sing-box.log",
			)
		}
		return fetchServiceLogs("sing-box", lines, files...)

	default: // "sout"
		files := []string{
			filepath.Join(workDir, "sout.log"),
			filepath.Join(logDir, "sout.err"),
			filepath.Join(logDir, "sout.log"),
		}
		if !usesWorkDirSubpaths(workDir) {
			files = append(files,
				"/var/log/sout.err",
				"/var/log/sout.log",
			)
		}
		return fetchServiceLogs("sout", lines, files...)
	}
}

func apiLogsHandler(w http.ResponseWriter, r *http.Request) {
	source := r.URL.Query().Get("source")
	if source == "" {
		source = "sout"
	}
	linesStr := r.URL.Query().Get("lines")
	lines := 200
	if n, err := strconv.Atoi(linesStr); err == nil && n > 0 {
		lines = n
	}

	content := fetchLogs(source, lines)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":     true,
		"source": source,
		"lines":  lines,
		"logs":   content,
	})
}
