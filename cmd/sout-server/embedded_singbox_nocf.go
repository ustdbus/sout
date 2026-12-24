//go:build !with_cloudflared

package main

import (
	"fmt"

	sbinbound "github.com/sagernet/sing-box/adapter/inbound"
)

func registerCloudflaredInbound(registry *sbinbound.Registry) {
}

func syncCloudflaredSlotDefaults(slots []TunnelSlotMeta, primarySlot int) {
}

func getCloudflaredSlotsSnapshot() ([]TunnelSlotInfo, bool) {
	return nil, false
}

func updateCloudflaredSlotConfig(index int, protocol string, ipVersion int, setPrimary bool) {
}

type embeddedQuickTunnel struct{}

func startEmbeddedQuickTunnel(originURL, protocol string, edgeIPVersion int, onHostname func(string)) (*embeddedQuickTunnel, error) {
	return nil, fmt.Errorf("当前构建未启用 with_cloudflared 标签，无法启动内嵌临时隧道")
}

func (q *embeddedQuickTunnel) Hostname() string  { return "" }
func (q *embeddedQuickTunnel) OriginURL() string { return "" }
func (q *embeddedQuickTunnel) Running() bool     { return false }
func (q *embeddedQuickTunnel) Close() error      { return nil }

func buildEmbeddedCloudflaredInboundConfig(token, protocol string) map[string]any {
	return nil
}
