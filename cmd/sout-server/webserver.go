package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type webServer struct {
	handler http.Handler
	workDir string

	mu         sync.Mutex
	ln         net.Listener
	srv        *http.Server
	addr       string
	actualPort int
	tls        bool
}

func newWebServer(h http.Handler) *webServer {
	return &webServer{handler: h, workDir: getWorkDir()}
}

func (s *webServer) getActualPort() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.actualPort
}

func newHTTPServerWithTimeouts(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func (s *webServer) serve() error {
	cfg := getWebSettings()
	if err := s.reload(cfg); err != nil {
		return err
	}
	select {}
}

func (s *webServer) reload(cfg WebSettings) error {
	addr := cfg.effectiveListenAddr()

	var tlsConfig *tls.Config
	if cfg.SSLEnabled {
		if err := validateSSL(cfg.SSLCert, cfg.SSLKey); err != nil {
			return err
		}
		cert, err := tls.LoadX509KeyPair(cfg.SSLCert, cfg.SSLKey)
		if err != nil {
			return fmt.Errorf("加载 SSL 证书失败: %w", err)
		}
		tlsConfig = &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
	}

	s.mu.Lock()
	oldSrv := s.srv
	oldLn := s.ln
	if oldLn != nil {
		_ = oldLn.Close()
	}
	if oldSrv != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = oldSrv.Shutdown(ctx)
		}()
	}

	var rawLn net.Listener
	var err error
	for attempt := 0; attempt < 10; attempt++ {
		rawLn, err = net.Listen("tcp", addr)
		if err == nil {
			break
		}
		if strings.Contains(err.Error(), "address already in use") {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		break
	}
	if err != nil && isBindPermissionError(err) && isRestrictedPortEnv() && cfg.Port != 0 {
		log.Printf("监听固定端口 %s 被系统权限策略拒绝 (%v)，自动回退至 127.0.0.1:0 动态端口", addr, err)
		rawLn, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	if err != nil {
		if oldLn != nil && s.addr != "" && s.addr != addr {
			if rln, rerr := net.Listen("tcp", s.addr); rerr == nil {
				s.ln = rln
				srv := newHTTPServerWithTimeouts(s.handler)
				s.srv = srv
				go srv.Serve(rln)
			}
		}
		s.mu.Unlock()
		return fmt.Errorf("无法监听 %s: %w", addr, err)
	}

	boundAddr := rawLn.Addr().String()
	actualPort := cfg.Port
	if tcpAddr, ok := rawLn.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		actualPort = tcpAddr.Port
	}

	var ln net.Listener = rawLn
	if tlsConfig != nil {
		ln = tls.NewListener(rawLn, tlsConfig)
	}

	srv := newHTTPServerWithTimeouts(s.handler)
	s.srv = srv
	s.ln = ln
	s.addr = boundAddr
	s.actualPort = actualPort
	s.tls = cfg.SSLEnabled
	workDir := s.workDir
	s.mu.Unlock()

	if actualPort > 0 {
		setActualWebPort(actualPort)
		if werr := writePortFile(workDir, "web.port", actualPort); werr != nil {
			log.Printf("写入 web.port 失败: %v", werr)
		}
		notifyGatewayWebPort(workDir, actualPort)
	}

	scheme := "http"
	if cfg.SSLEnabled {
		scheme = "https"
	}

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("%s 服务 %s 退出: %v", strings.ToUpper(scheme), boundAddr, err)
		}
	}()

	log.Printf("已切换监听地址至 %s://%s (实际端口: %d)", scheme, boundAddr, actualPort)
	return nil
}

func (s *webServer) applyWebSettings(next WebSettings) error {
	if err := validatePort(next.Port); err != nil {
		return err
	}
	norm, err := normalizeListenAddr(next.ListenAddr)
	if err != nil {
		return err
	}
	next.ListenAddr = norm

	if next.SSLEnabled {
		if err := validateSSL(next.SSLCert, next.SSLKey); err != nil {
			return err
		}
	}

	cur := getWebSettings()
	curNorm, _ := normalizeListenAddr(cur.ListenAddr)
	cur.ListenAddr = curNorm

	// 配置完全无变化时跳过 reload，避免误报端口占用
	if next.Port == cur.Port && next.ListenAddr == cur.ListenAddr &&
		next.SSLEnabled == cur.SSLEnabled && next.SSLCert == cur.SSLCert &&
		next.SSLKey == cur.SSLKey && next.SSLDomain == cur.SSLDomain {
		return nil
	}

	if err := s.reload(next); err != nil {
		return err
	}

	webSettingsMu.Lock()
	webSettingsCur = next
	webSettingsMu.Unlock()
	if err := saveWebSettings(); err != nil {
		log.Printf("保存 Web 设置失败: %v", err)
		return err
	}
	return nil
}
