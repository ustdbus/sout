//go:build with_cloudflared

package main

import (
	"context"
	"fmt"
	stdlog "log"
	"strings"
	"sync"
	"time"

	sbinbound "github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/protocol/cloudflare"
	cloudflared "github.com/sagernet/sing-cloudflared"
	"github.com/sagernet/sing/common/logger"
	N "github.com/sagernet/sing/common/network"
)

func registerCloudflaredInbound(registry *sbinbound.Registry) {
	cloudflare.RegisterInbound(registry)
}

func syncCloudflaredSlotDefaults(slots []TunnelSlotMeta, primarySlot int) {
	cfSlots := make([]cloudflared.TunnelSlotConfig, len(slots))
	for i, s := range slots {
		cfSlots[i] = cloudflared.TunnelSlotConfig{
			Protocol:  s.Protocol,
			IPVersion: s.IPVersion,
		}
	}
	cloudflared.SetDefaultTunnelSlots(cfSlots, primarySlot)
}

func getCloudflaredSlotsSnapshot() ([]TunnelSlotInfo, bool) {
	snaps, ok := cloudflared.GetTunnelSlotsSnapshot()
	if !ok {
		return nil, false
	}
	out := make([]TunnelSlotInfo, len(snaps))
	for i, s := range snaps {
		out[i] = TunnelSlotInfo{
			Index:        s.Index,
			Connected:    s.Connected,
			Protocol:     s.Protocol,
			CfgProtocol:  s.CfgProtocol,
			IPVersion:    s.IPVersion,
			CfgIPVersion: s.CfgIPVer,
			EdgeAddr:     s.EdgeAddr,
			Retries:      s.Retries,
			Streams:      s.Streams,
			LastActive:   s.LastActive,
			IsPrimary:    s.IsPrimary,
		}
	}
	return out, true
}

func updateCloudflaredSlotConfig(index int, protocol string, ipVersion int, setPrimary bool) {
	cloudflared.UpdateTunnelSlotConfig(index, protocol, ipVersion, setPrimary)
}

// embeddedQuickTunnel 使用内嵌 sing-cloudflared 驱动快速临时隧道（*.trycloudflare.com），
// 直接回源到本地网关动态端口，无需外部 cloudflared 二进制文件。
type embeddedQuickTunnel struct {
	mu        sync.RWMutex
	originURL string
	hostname  string
	running   bool
	cancel    context.CancelFunc
	svc       *cloudflared.Service
}

func startEmbeddedQuickTunnel(originURL, protocol string, edgeIPVersion int, onHostname func(string)) (*embeddedQuickTunnel, error) {
	ctx, cancel := context.WithCancel(context.Background())
	qt := &embeddedQuickTunnel{
		originURL: originURL,
		cancel:    cancel,
	}

	proto := normalizeTunnelProto(protocol, "quic")
	userAgent := "sout-server/" + version

	go func() {
		backoff := 2 * time.Second
		for {
			if ctx.Err() != nil {
				return
			}
			reqCtx, reqCancel := context.WithTimeout(ctx, 20*time.Second)
			info, err := cloudflared.RequestQuickTunnel(reqCtx, N.SystemDialer, userAgent)
			reqCancel()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				stdlog.Printf("[QuickTunnel] 申请临时隧道失败 (%v)，%v 后重试...", err, backoff)
				select {
				case <-time.After(backoff):
				case <-ctx.Done():
					return
				}
				if backoff < 30*time.Second {
					backoff *= 2
				}
				continue
			}

			creds := info.Credentials()
			hostname := strings.TrimSpace(info.Hostname)
			svc, err := cloudflared.NewService(cloudflared.ServiceOptions{
				Logger:           logger.NOP(),
				ConnectionDialer: N.SystemDialer,
				ControlDialer:    N.SystemDialer,
				TunnelDialer:     N.SystemDialer,
				LocallyManaged: &cloudflared.LocallyManagedOptions{
					Credentials: &creds,
					Service:     originURL,
					Renew: func(rctx context.Context) (cloudflared.Credentials, error) {
						nextInfo, rerr := cloudflared.RequestQuickTunnel(rctx, N.SystemDialer, userAgent)
						if rerr != nil {
							return cloudflared.Credentials{}, rerr
						}
						nextHost := strings.TrimSpace(nextInfo.Hostname)
						if nextHost != "" {
							qt.mu.Lock()
							qt.hostname = nextHost
							qt.mu.Unlock()
							if onHostname != nil {
								onHostname(nextHost)
							}
						}
						return nextInfo.Credentials(), nil
					},
				},
				HAConnections: 1,
				Protocol:      proto,
				EdgeIPVersion: edgeIPVersion,
				ClientVersion: version,
			})
			if err != nil {
				stdlog.Printf("[QuickTunnel] 初始化内嵌隧道服务失败: %v", err)
				select {
				case <-time.After(5 * time.Second):
				case <-ctx.Done():
					return
				}
				continue
			}

			if err := svc.Start(); err != nil {
				_ = svc.Close()
				stdlog.Printf("[QuickTunnel] 启动内嵌隧道失败: %v", err)
				select {
				case <-time.After(5 * time.Second):
				case <-ctx.Done():
					return
				}
				continue
			}

			qt.mu.Lock()
			if ctx.Err() != nil {
				qt.mu.Unlock()
				_ = svc.Close()
				return
			}
			qt.svc = svc
			qt.hostname = hostname
			qt.running = true
			qt.mu.Unlock()

			stdlog.Printf("[QuickTunnel] 内嵌 Cloudflare 临时隧道已启动: https://%s -> %s", hostname, originURL)
			if onHostname != nil && hostname != "" {
				onHostname(hostname)
			}
			return
		}
	}()

	return qt, nil
}

func (q *embeddedQuickTunnel) Hostname() string {
	if q == nil {
		return ""
	}
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.hostname
}

func (q *embeddedQuickTunnel) OriginURL() string {
	if q == nil {
		return ""
	}
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.originURL
}

func (q *embeddedQuickTunnel) Running() bool {
	if q == nil {
		return false
	}
	q.mu.RLock()
	defer q.mu.RUnlock()
	return q.running
}

func (q *embeddedQuickTunnel) Close() error {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	cancel := q.cancel
	svc := q.svc
	q.svc = nil
	q.running = false
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if svc != nil {
		return svc.Close()
	}
	return nil
}

func buildEmbeddedCloudflaredInboundConfig(token, protocol string) map[string]any {
	cfg := map[string]any{
		"type":  "cloudflared",
		"tag":   "cf-tunnel-in",
		"token": strings.TrimSpace(token),
	}
	if p := normalizeTunnelProto(protocol, ""); p != "" {
		cfg["protocol"] = p
	}
	return cfg
}

var _ = fmt.Sprintf
