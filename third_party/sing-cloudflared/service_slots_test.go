package cloudflared

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/sagernet/sing-cloudflared/internal/control"
	"github.com/sagernet/sing-cloudflared/internal/discovery"
	"github.com/sagernet/sing-cloudflared/internal/transport"
	"github.com/sagernet/sing/common/logger"
	N "github.com/sagernet/sing/common/network"

	"github.com/google/uuid"
)

func TestPickEdgeAddrIndex_RespectsIPVersionPreference(t *testing.T) {
	addrs := []*discovery.EdgeAddr{
		{TCP: &net.TCPAddr{IP: net.IPv4(198, 41, 192, 1), Port: 7844}, IPVersion: 4},
		{TCP: &net.TCPAddr{IP: net.ParseIP("2606:4700::1"), Port: 7844}, IPVersion: 6},
		{TCP: &net.TCPAddr{IP: net.IPv4(198, 41, 192, 2), Port: 7844}, IPVersion: 4},
	}

	if got := pickEdgeAddrIndex(addrs, 0, 6); got != 1 {
		t.Fatalf("expected IPv6 index 1, got %d", got)
	}
	if got := pickEdgeAddrIndex(addrs, 1, 4); got != 2 {
		t.Fatalf("expected IPv4 index 2, got %d", got)
	}
	if got := pickEdgeAddrIndex(addrs, 1, 0); got != 1 {
		t.Fatalf("expected unchanged index 1 for auto, got %d", got)
	}
}

func TestServiceSlotsSnapshotAndUpdate(t *testing.T) {
	originalDiscoverEdge := discoverEdge
	originalNewQUICConnection := newQUICConnection
	originalServeQUICConnection := serveQUICConnection
	originalNewHTTP2Connection := newHTTP2Connection
	originalServeHTTP2Connection := serveHTTP2Connection
	defer func() {
		discoverEdge = originalDiscoverEdge
		newQUICConnection = originalNewQUICConnection
		serveQUICConnection = originalServeQUICConnection
		newHTTP2Connection = originalNewHTTP2Connection
		serveHTTP2Connection = originalServeHTTP2Connection
		SetDefaultTunnelSlots(nil, -1)
	}()

	SetDefaultTunnelSlots([]TunnelSlotConfig{
		{Protocol: transport.ProtocolQUIC, IPVersion: 4},
		{Protocol: transport.ProtocolHTTP2, IPVersion: 6},
	}, 0)

	discoverEdge = func(ctx context.Context, region string, controlDialer N.Dialer, controlResolver Resolver, tunnelResolver Resolver) ([][]*EdgeAddr, error) {
		return [][]*EdgeAddr{{
			{TCP: &net.TCPAddr{IP: net.IPv4(198, 41, 192, 10), Port: 7844}, UDP: &net.UDPAddr{IP: net.IPv4(198, 41, 192, 10), Port: 7844}, IPVersion: 4},
			{TCP: &net.TCPAddr{IP: net.ParseIP("2606:4700::10"), Port: 7844}, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700::10"), Port: 7844}, IPVersion: 6},
			{TCP: &net.TCPAddr{IP: net.IPv4(198, 41, 192, 11), Port: 7844}, UDP: &net.UDPAddr{IP: net.IPv4(198, 41, 192, 11), Port: 7844}, IPVersion: 4},
			{TCP: &net.TCPAddr{IP: net.ParseIP("2606:4700::11"), Port: 7844}, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700::11"), Port: 7844}, IPVersion: 6},
		}}, nil
	}

	newQUICConnection = func(
		ctx context.Context,
		edgeAddr *EdgeAddr,
		connIndex uint8,
		credentials Credentials,
		connectorID uuid.UUID,
		datagramVersion string,
		features []string,
		numPreviousAttempts uint8,
		gracePeriod time.Duration,
		tunnelDialer N.Dialer,
		onConnected func(),
		log logger.ContextLogger,
	) (*QUICConnection, error) {
		if onConnected != nil {
			onConnected()
		}
		return &QUICConnection{}, nil
	}
	serveQUICConnection = func(connection *QUICConnection, ctx context.Context, handler StreamHandler) error {
		<-ctx.Done()
		return ctx.Err()
	}
	newHTTP2Connection = func(
		ctx context.Context,
		edgeAddr *EdgeAddr,
		connIndex uint8,
		credentials Credentials,
		connectorID uuid.UUID,
		features []string,
		numPreviousAttempts uint8,
		gracePeriod time.Duration,
		tunnelDialer N.Dialer,
		handler transport.HTTP2Handler,
		log logger.ContextLogger,
	) (*HTTP2Connection, error) {
		if handler != nil {
			handler.NotifyConnected(connIndex, transport.ProtocolHTTP2)
		}
		return &HTTP2Connection{}, nil
	}
	serveHTTP2Connection = func(connection *HTTP2Connection, ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}

	svc := newTestService(t, testToken(t), protocolQUIC, 4)
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Wait briefly for goroutines to register initial connection state
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snaps, ok := GetTunnelSlotsSnapshot()
		if ok && len(snaps) == 4 && snaps[0].Connected && snaps[1].Connected {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	snaps, ok := GetTunnelSlotsSnapshot()
	if !ok || len(snaps) != 4 {
		t.Fatalf("expected 4 slot snapshots, got ok=%v len=%d", ok, len(snaps))
	}
	if !snaps[0].IsPrimary || snaps[0].Protocol != transport.ProtocolQUIC || snaps[0].IPVersion != 4 {
		t.Fatalf("unexpected slot 0 snapshot: %+v", snaps[0])
	}
	if snaps[1].Protocol != transport.ProtocolHTTP2 || snaps[1].IPVersion != 6 {
		t.Fatalf("unexpected slot 1 snapshot: %+v", snaps[1])
	}

	// Reconfigure slot 2 to HTTP2 + IPv6 + Primary
	UpdateTunnelSlotConfig(2, transport.ProtocolHTTP2, 6, true)

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snaps, _ = GetTunnelSlotsSnapshot()
		if snaps[2].IsPrimary && snaps[2].Protocol == transport.ProtocolHTTP2 && snaps[2].IPVersion == 6 && snaps[2].Connected {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	snaps, _ = GetTunnelSlotsSnapshot()
	if !snaps[2].IsPrimary || snaps[2].Protocol != transport.ProtocolHTTP2 || snaps[2].IPVersion != 6 {
		t.Fatalf("expected slot 2 reconfigured as HTTP2 IPv6 primary, got %+v", snaps[2])
	}
}

func TestEdgeAddrPoolBalancesRegionsAndRespectsSlotIPOverride(t *testing.T) {
	t.Parallel()

	r1v6a := &discovery.EdgeAddr{IPVersion: 6, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700:a0::1"), Port: 7844}}
	r1v6b := &discovery.EdgeAddr{IPVersion: 6, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700:a0::2"), Port: 7844}}
	r1v4a := &discovery.EdgeAddr{IPVersion: 4, UDP: &net.UDPAddr{IP: net.IPv4(198, 41, 192, 1), Port: 7844}}
	r2v6a := &discovery.EdgeAddr{IPVersion: 6, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700:a8::1"), Port: 7844}}
	r2v6b := &discovery.EdgeAddr{IPVersion: 6, UDP: &net.UDPAddr{IP: net.ParseIP("2606:4700:a8::2"), Port: 7844}}
	r2v4a := &discovery.EdgeAddr{IPVersion: 4, UDP: &net.UDPAddr{IP: net.IPv4(198, 41, 200, 1), Port: 7844}}

	pool := newEdgeAddrPool([][]*discovery.EdgeAddr{
		{r1v6a, r1v4a, r1v6b},
		{r2v6a, r2v4a, r2v6b},
	}, 0)

	// 4 auto slots should balance across both regions with exclusive addresses.
	a0 := pool.nextForSlot(0, 0, false)
	a1 := pool.nextForSlot(1, 0, false)
	a2 := pool.nextForSlot(2, 0, false)
	a3 := pool.nextForSlot(3, 0, false)
	seen := map[*discovery.EdgeAddr]bool{a0: true, a1: true, a2: true, a3: true}
	if len(seen) != 4 {
		t.Fatalf("expected 4 unique exclusive edge addrs, got %d", len(seen))
	}
	if a0 != r1v6a || a1 != r2v6a {
		t.Fatalf("expected initial slots balanced across regions, got a0=%v a1=%v", a0, a1)
	}

	// Reconfiguring slot 0 to IPv4 (failed=false) must NOT mark region 0's IPv6 primary inactive.
	a0v4 := pool.nextForSlot(0, 4, false)
	if a0v4 == nil || a0v4.IPVersion != 4 {
		t.Fatalf("expected IPv4 addr after slot IP override, got %v", a0v4)
	}
	if !pool.regions[0].primaryActive {
		t.Fatal("expected non-failure slot reconfiguration to preserve region primaryActive")
	}

	// Failure on IPv6 primary in region 1 should switch region 1 to secondary IPv4.
	nextAfterFail := pool.nextForSlot(1, 0, true)
	if nextAfterFail == nil {
		t.Fatal("expected fallback addr after failure")
	}
	if pool.regions[1].primaryActive {
		t.Fatal("expected IPv6 failure in region 1 to switch region 1 to secondary IPv4")
	}
}

func TestServiceStartFailsFastOnPermanentRejection(t *testing.T) {
	restoreConnectionHooks(t)
	originalDiscoverEdge := discoverEdge
	defer func() {
		discoverEdge = originalDiscoverEdge
		SetDefaultTunnelSlots(nil, -1)
	}()

	discoverEdge = func(ctx context.Context, region string, controlDialer N.Dialer, controlResolver Resolver, tunnelResolver Resolver) ([][]*EdgeAddr, error) {
		return [][]*EdgeAddr{{
			{TCP: &net.TCPAddr{IP: net.IPv4(198, 41, 192, 10), Port: 7844}, UDP: &net.UDPAddr{IP: net.IPv4(198, 41, 192, 10), Port: 7844}, IPVersion: 4},
		}}, nil
	}
	newQUICConnection = func(context.Context, *EdgeAddr, uint8, Credentials, uuid.UUID, string, []string, uint8, time.Duration, N.Dialer, func(), logger.ContextLogger) (*QUICConnection, error) {
		return &QUICConnection{}, nil
	}
	permanentErr := &permanentRegistrationError{Err: errors.New("Unauthorized: Invalid tunnel secret")}
	serveQUICConnection = func(*QUICConnection, context.Context, StreamHandler) error {
		return permanentErr
	}

	svc := newTestService(t, testToken(t), protocolQUIC, 1)
	err := svc.Start()
	if !errors.Is(err, permanentErr) {
		t.Fatalf("expected Start() to fail fast with permanent error, got %v", err)
	}
	if _, ok := GetTunnelSlotsSnapshot(); ok {
		t.Fatal("expected failed Start() to unregister activeService")
	}
}

func TestControlIsDuplicateConnectionErrorRecognizesUpstreamMessage(t *testing.T) {
	t.Parallel()

	if !control.IsDuplicateConnectionError(errors.New("already connected to this edge server")) {
		t.Fatal("expected upstream EDUPCONN translated message to be recognized as duplicate connection")
	}
	if !control.IsDuplicateConnectionError(errors.New("register connection: EDUPCONN")) {
		t.Fatal("expected raw EDUPCONN message to be recognized as duplicate connection")
	}
	if control.IsDuplicateConnectionError(errors.New("Unauthorized: bad token")) {
		t.Fatal("unexpected match for unrelated error")
	}
}
