package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIgnoredLogLine(t *testing.T) {
	eofLine := "2026/10/16 06:05:53 ERROR [1037599052 14s] inbound/mixed[mixed-in]: mux connection closed: read frame header: EOF"
	if !isIgnoredLogLine(eofLine) {
		t.Fatalf("expected eofLine to be ignored, got false")
	}

	rootProbePlain := "+0000 2026-12-22 07:15:33 ERROR [2289859844 80ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:53750: bad path: /"
	if !isIgnoredLogLine(rootProbePlain) {
		t.Fatalf("expected rootProbePlain to be ignored, got false")
	}

	rootProbeANSI := "+0000 2026-12-22 07:15:33 \x1b[31mERROR\x1b[0m [\x1b[38;5;227m2289859844\x1b[0m 80ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:53750: bad path: /\x1b[0m\n"
	if !isIgnoredLogLine(rootProbeANSI) {
		t.Fatalf("expected rootProbeANSI to be ignored, got false")
	}

	wrongCustomPath := "+0000 2026-12-22 07:15:33 ERROR [2289859844 80ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:53750: bad path: /ws-wrong"
	if isIgnoredLogLine(wrongCustomPath) {
		t.Fatalf("expected non-root bad path to NOT be ignored, got true")
	}

	normalLine := "2026/10/16 06:05:54 INFO inbound/mixed[mixed-in]: inbound connection from 127.0.0.1:54321"
	if isIgnoredLogLine(normalLine) {
		t.Fatalf("expected normalLine to NOT be ignored, got true")
	}
}

func TestFilteredLogWriterLineByLine(t *testing.T) {
	var dst bytes.Buffer
	w := newFilteredLogWriter(&dst)

	// 同一批 Write 混合噪音行与有效错误行，不应连带误吞有效日志
	chunk := strings.Join([]string{
		"+0000 2026-12-22 07:15:33 ERROR [1 50ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:1234: bad path: /",
		"+0000 2026-12-22 07:15:34 ERROR inbound/cloudflared[cf-tunnel-in]: connection 0 failed: timeout: no recent network activity",
		"+0000 2026-12-22 07:15:35 ERROR [2 50ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:1235: bad path: /typo",
		"",
	}, "\n")
	if _, err := w.Write([]byte(chunk)); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	// 跨 Write 边界分片写入噪音行与有效行
	if _, err := w.Write([]byte("+0000 2026-12-22 07:15:36 ERROR [3 10ms] inbound/vless[vless-cdn-tls-w99e]: process connection from 198.51.100.10:1236: ")); err != nil {
		t.Fatalf("Write part1 failed: %v", err)
	}
	if _, err := w.Write([]byte("bad path: /\nkept-after-split\n")); err != nil {
		t.Fatalf("Write part2 failed: %v", err)
	}
	if _, err := w.Write([]byte("trailing-no-newline")); err != nil {
		t.Fatalf("Write trailing failed: %v", err)
	}
	if err := w.Flush(); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	got := dst.String()
	if strings.Contains(got, "bad path: /\n") || strings.HasSuffix(strings.TrimSpace(got), "bad path: /") {
		t.Fatalf("root bad path noise leaked into output: %q", got)
	}
	for _, want := range []string{
		"timeout: no recent network activity",
		"bad path: /typo",
		"kept-after-split",
		"trailing-no-newline",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q to be preserved in output, got: %q", want, got)
		}
	}
}

func TestFilterLogNoise(t *testing.T) {
	raw := "line1\n2026/10/16 ERROR mux connection closed: read frame header: EOF\nline2\n"
	filtered := filterLogNoise(raw)
	if strings.Contains(filtered, "read frame header: EOF") {
		t.Fatalf("filterLogNoise failed to strip EOF log line: %s", filtered)
	}
	if !strings.Contains(filtered, "line1") || !strings.Contains(filtered, "line2") {
		t.Fatalf("filterLogNoise incorrectly stripped valid lines: %s", filtered)
	}
}

func TestRingLogBuffer(t *testing.T) {
	buf := &RingLogBuffer{
		maxLines: 3,
		lines:    make([]string, 0, 3),
	}

	_, _ = buf.Write([]byte("1\n2\n3\n"))
	if len(buf.lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(buf.lines))
	}

	// 写入被忽略的噪音行，应该被自动丢弃
	_, _ = buf.Write([]byte("mux connection closed: read frame header: EOF\n"))
	if len(buf.lines) != 3 {
		t.Fatalf("expected still 3 lines after noise line, got %d", len(buf.lines))
	}

	// 写入第 4 行，应该将第 1 行挤出
	_, _ = buf.Write([]byte("4\n"))
	if len(buf.lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(buf.lines))
	}
	res := buf.Get(3)
	if res != "2\n3\n4" {
		t.Fatalf("expected '2\\n3\\n4', got %q", res)
	}
}
