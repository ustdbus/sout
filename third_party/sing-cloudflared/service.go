package cloudflared

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"math/rand"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-cloudflared/internal/config"
	"github.com/sagernet/sing-cloudflared/internal/control"
	"github.com/sagernet/sing-cloudflared/internal/datagram"
	"github.com/sagernet/sing-cloudflared/internal/discovery"
	"github.com/sagernet/sing-cloudflared/internal/protocol"
	"github.com/sagernet/sing-cloudflared/internal/transport"
	E "github.com/sagernet/sing/common/exceptions"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/common/logger"
	N "github.com/sagernet/sing/common/network"

	"github.com/google/uuid"
)

var (
	discoverEdge        = discovery.DiscoverEdge
	newQUICConnection   = transport.NewQUICConnection
	newHTTP2Connection  = transport.NewHTTP2Connection
	serveQUICConnection = func(connection *transport.QUICConnection, ctx context.Context, handler transport.StreamHandler) error {
		return connection.Serve(ctx, handler)
	}
	serveHTTP2Connection = func(connection *transport.HTTP2Connection, ctx context.Context) error {
		return connection.Serve(ctx)
	}
	probeQUICEdge             = transport.ProbeQUIC
	quicRecoveryProbeInterval = 3 * time.Minute
	edupconnFirstRetryDelay   = 5 * time.Second
	edupconnRetryDelay        = 15 * time.Second
	errSwitchBackToQUIC       = errors.New("switch back to QUIC")
	errSlotReconfigured       = errors.New("slot reconfigured")
)

type TunnelSlotConfig struct {
	Protocol  string `json:"protocol"`   // "" | "quic" | "http2"
	IPVersion int    `json:"ip_version"` // 0 | 4 | 6
}

type TunnelSlotSnapshot struct {
	Index       int    `json:"index"`
	Connected   bool   `json:"connected"`
	Protocol    string `json:"protocol"`
	CfgProtocol string `json:"cfg_protocol"`
	IPVersion   int    `json:"ip_version"`
	CfgIPVer    int    `json:"cfg_ip_version"`
	EdgeAddr    string `json:"edge_addr"`
	Retries     int    `json:"retries"`
	Streams     uint64 `json:"streams"`
	LastActive  int64  `json:"last_active"`
	IsPrimary   bool   `json:"is_primary"`
}

var (
	slotRegistryMu       sync.Mutex
	activeService        *Service
	slotOverrides        [4]TunnelSlotConfig
	preferredPrimarySlot = -1
)

func registerActiveService(s *Service) {
	slotRegistryMu.Lock()
	activeService = s
	slotRegistryMu.Unlock()
}

func unregisterActiveService(s *Service) {
	slotRegistryMu.Lock()
	if activeService == s {
		activeService = nil
	}
	slotRegistryMu.Unlock()
}

func getSlotOverride(connIndex uint8) TunnelSlotConfig {
	slotRegistryMu.Lock()
	defer slotRegistryMu.Unlock()
	if int(connIndex) < len(slotOverrides) {
		return slotOverrides[connIndex]
	}
	return TunnelSlotConfig{}
}

func SetDefaultTunnelSlots(configs []TunnelSlotConfig, primaryIndex int) {
	slotRegistryMu.Lock()
	for i := 0; i < len(slotOverrides); i++ {
		if i < len(configs) {
			slotOverrides[i] = configs[i]
		} else {
			slotOverrides[i] = TunnelSlotConfig{}
		}
	}
	if primaryIndex >= 0 && primaryIndex < len(slotOverrides) {
		preferredPrimarySlot = primaryIndex
	} else {
		preferredPrimarySlot = -1
	}
	slotRegistryMu.Unlock()
}

func UpdateTunnelSlotConfig(index int, protocol string, ipVersion int, setPrimary bool) {
	if index < 0 || index >= len(slotOverrides) {
		return
	}
	if protocol != "" && protocol != transport.ProtocolQUIC && protocol != transport.ProtocolHTTP2 {
		protocol = ""
	}
	if ipVersion != 0 && ipVersion != 4 && ipVersion != 6 {
		ipVersion = 0
	}
	slotRegistryMu.Lock()
	slotOverrides[index] = TunnelSlotConfig{
		Protocol:  protocol,
		IPVersion: ipVersion,
	}
	if setPrimary {
		preferredPrimarySlot = index
	}
	svc := activeService
	slotRegistryMu.Unlock()

	if svc != nil {
		svc.reconfigureSlot(uint8(index), protocol)
	}
}

func GetTunnelSlotsSnapshot() ([]TunnelSlotSnapshot, bool) {
	slotRegistryMu.Lock()
	svc := activeService
	overrides := slotOverrides
	prefPrimary := preferredPrimarySlot
	slotRegistryMu.Unlock()

	if svc == nil {
		return nil, false
	}
	return svc.snapshotSlots(overrides, prefPrimary), true
}

type Service struct {
	ctx              context.Context
	cancel           context.CancelFunc
	logger           logger.ContextLogger
	connectionDialer N.Dialer
	icmpHandler      ICMPHandler
	connContext      func(context.Context) context.Context
	clientVersion    string
	locallyManaged   *LocallyManagedOptions
	credentials      protocol.Credentials
	connectorID      uuid.UUID
	haConnections    int
	protocol         string
	postQuantum      bool
	protocolSelector transport.ProtocolSelector
	region           string
	edgeIPVersion    int
	datagramVersion  string
	featureSelector  *transport.FeatureSelector
	gracePeriod      time.Duration
	configManager    *config.ConfigManager
	flowLimiter      *datagram.FlowLimiter
	accessCache      *accessValidatorCache
	controlDialer    N.Dialer
	tunnelDialer     N.Dialer
	controlResolver  Resolver
	tunnelResolver   Resolver

	credentialsAccess sync.Mutex

	connectionAccess sync.Mutex
	connections      []io.Closer
	done             sync.WaitGroup

	datagramMuxerAccess sync.Mutex
	datagramV2Muxers    map[protocol.DatagramSender]*datagram.DatagramV2Muxer
	datagramV3Muxers    map[protocol.DatagramSender]*datagram.DatagramV3Muxer
	datagramV3Manager   *datagram.DatagramV3SessionManager

	connectedAccess  sync.Mutex
	connectedIndices map[uint8]struct{}
	connectedNotify  chan uint8

	stateAccess      sync.Mutex
	connectionStates []connectionState

	directTransportAccess sync.Mutex
	directTransports      map[string]*http.Transport
}

type connectionState struct {
	protocol           string
	activeProtocol     string
	retries            uint8
	replaceExisting    bool
	hasConnected       bool
	currentlyConnected bool
	edgeAddr           string
	ipVersion          int
	streams            uint64
	lastActive         int64
	cancelConn         context.CancelCauseFunc
}

func connectionRetryDecision(err error) (retry bool, cancelAll bool) {
	switch {
	case err == nil:
		return false, false
	case E.IsMulti(err, control.ErrNonRemoteManagedTunnelUnsupported):
		return false, true
	case control.IsDuplicateConnectionError(err):
		return true, false
	case control.IsPermanentRegistrationError(err):
		return false, false
	default:
		return true, false
	}
}

func NewService(options ServiceOptions) (*Service, error) {
	var (
		credentials   protocol.Credentials
		configManager *config.ConfigManager
		err           error
	)
	haConnections := options.HAConnections
	if options.LocallyManaged != nil {
		if options.Token != "" {
			return nil, E.New("token and locally managed tunnel are mutually exclusive")
		}
		if options.LocallyManaged.Credentials != nil {
			credentials = *options.LocallyManaged.Credentials
		} else if options.LocallyManaged.Renew == nil {
			return nil, E.New("missing credentials")
		}
		if haConnections <= 0 {
			haConnections = 1
		}
		configManager, err = config.NewLocalConfigManager(options.LocallyManaged.Service)
	} else {
		if options.Token == "" {
			return nil, E.New("missing token")
		}
		credentials, err = parseToken(options.Token)
		if err != nil {
			return nil, E.Cause(err, "parse token")
		}
		if haConnections <= 0 {
			haConnections = 4
		}
		configManager, err = config.NewConfigManager()
	}
	if err != nil {
		return nil, E.Cause(err, "build cloudflared runtime config")
	}

	serviceLogger := options.Logger
	if serviceLogger == nil {
		serviceLogger = logger.NOP()
	}

	normalizedProtocol, err := transport.NormalizeProtocol(options.Protocol)
	if err != nil {
		return nil, err
	}
	selector, err := transport.NewProtocolSelector(normalizedProtocol, options.PostQuantum)
	if err != nil {
		return nil, err
	}
	if options.Protocol == transport.ProtocolH2MUX {
		serviceLogger.Warn("h2mux is no longer supported, using HTTP/2 instead")
	}

	edgeIPVersion := options.EdgeIPVersion
	if edgeIPVersion != 0 && edgeIPVersion != 4 && edgeIPVersion != 6 {
		return nil, E.New("unsupported edge_ip_version: ", edgeIPVersion, ", expected 0, 4 or 6")
	}

	datagramVersion := options.DatagramVersion
	if datagramVersion != "" && datagramVersion != protocol.DefaultDatagramVersion && datagramVersion != protocol.DatagramVersionV3 {
		return nil, E.New("unsupported datagram_version: ", datagramVersion, ", expected v2 or v3")
	}

	gracePeriod := options.GracePeriod
	if gracePeriod <= 0 {
		gracePeriod = 30 * time.Second
	}

	controlDialer := options.ControlDialer
	if controlDialer == nil {
		controlDialer = N.SystemDialer
	}
	tunnelDialer := options.TunnelDialer
	if tunnelDialer == nil {
		tunnelDialer = N.SystemDialer
	}
	var featureResolver transport.TXTResolver = net.DefaultResolver
	if options.ControlResolver != nil {
		featureResolver = options.ControlResolver
	}

	region := options.Region
	if region != "" && credentials.Endpoint != "" {
		return nil, E.New("region cannot be specified when credentials already include an endpoint")
	}
	if region == "" {
		region = credentials.Endpoint
	}

	clientVersion := options.ClientVersion
	if clientVersion == "" {
		clientVersion = "sing-cloudflared"
	}

	serviceCtx, cancel := context.WithCancel(context.Background())

	return &Service{
		ctx:               serviceCtx,
		cancel:            cancel,
		logger:            serviceLogger,
		connectionDialer:  options.ConnectionDialer,
		icmpHandler:       options.ICMPHandler,
		connContext:       options.ConnContext,
		clientVersion:     clientVersion,
		locallyManaged:    options.LocallyManaged,
		credentials:       credentials,
		connectorID:       uuid.New(),
		haConnections:     haConnections,
		protocol:          normalizedProtocol,
		postQuantum:       options.PostQuantum,
		protocolSelector:  selector,
		region:            region,
		edgeIPVersion:     edgeIPVersion,
		datagramVersion:   datagramVersion,
		featureSelector:   transport.NewFeatureSelector(credentials.AccountTag, datagramVersion, featureResolver),
		gracePeriod:       gracePeriod,
		configManager:     configManager,
		flowLimiter:       &datagram.FlowLimiter{},
		accessCache:       &accessValidatorCache{values: make(map[string]accessValidator), dialer: controlDialer},
		controlDialer:     controlDialer,
		tunnelDialer:      tunnelDialer,
		controlResolver:   options.ControlResolver,
		tunnelResolver:    options.TunnelResolver,
		datagramV2Muxers:  make(map[protocol.DatagramSender]*datagram.DatagramV2Muxer),
		datagramV3Muxers:  make(map[protocol.DatagramSender]*datagram.DatagramV3Muxer),
		datagramV3Manager: datagram.NewDatagramV3SessionManager(),
		connectedIndices:  make(map[uint8]struct{}),
		connectedNotify:   make(chan uint8, haConnections),
		connectionStates:  make([]connectionState, haConnections),
		directTransports:  make(map[string]*http.Transport),
	}, nil
}

func (s *Service) Start() (err error) {
	defer func() {
		if err != nil {
			unregisterActiveService(s)
			s.cancel()
		}
	}()
	registerActiveService(s)
	s.logger.Info("starting Cloudflare Tunnel with ", s.haConnections, " HA connections")
	s.featureSelector.Start(s.ctx)

	if s.locallyManaged != nil && s.currentCredentials().TunnelID == uuid.Nil {
		err := s.renewCredentials(uuid.Nil)
		if err != nil {
			return err
		}
	}

	regions, err := discoverEdge(s.ctx, s.region, s.controlDialer, s.controlResolver, s.tunnelResolver)
	if err != nil {
		return E.Cause(err, "discover edge")
	}
	pool := newEdgeAddrPool(regions, s.edgeIPVersion)
	availableAddrs := pool.availableAddrs()
	if hasAnySlotIPVersionOverride(s.haConnections) {
		availableAddrs = pool.totalAddrs()
	}
	if availableAddrs == 0 {
		return E.New("no edge addresses available")
	}
	if cappedHAConnections := effectiveHAConnections(s.haConnections, availableAddrs); cappedHAConnections != s.haConnections {
		s.logger.Info("requested ", s.haConnections, " HA connections but only ", cappedHAConnections, " edge addresses are available")
		s.haConnections = cappedHAConnections
	}

	for connIndex := 0; connIndex < s.haConnections; connIndex++ {
		idx := uint8(connIndex)
		s.initializeConnectionState(idx)
		s.done.Add(1)
		stopped := make(chan error, 1)
		go func() {
			stopped <- s.superviseConnection(idx, pool)
		}()
		select {
		case readyConnIndex := <-s.connectedNotify:
			if readyConnIndex != idx {
				s.logger.Debug("received unexpected ready notification for connection ", readyConnIndex)
			}
		case <-time.After(firstConnectionReadyTimeout):
		case err := <-stopped:
			if err == nil {
				return s.ctx.Err()
			}
			s.connectedAccess.Lock()
			connected := len(s.connectedIndices) > 0
			s.connectedAccess.Unlock()
			if !connected || s.ctx.Err() != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) notifyConnected(connIndex uint8, connProtocol string) {
	slotCfg := getSlotOverride(connIndex)
	s.stateAccess.Lock()
	s.ensureConnectionStateLocked(connIndex)
	state := s.connectionStates[connIndex]
	state.retries = 0
	if slotCfg.Protocol == transport.ProtocolQUIC || slotCfg.Protocol == transport.ProtocolHTTP2 {
		state.protocol = slotCfg.Protocol
	} else {
		state.protocol = s.currentProtocol()
	}
	if connProtocol != "" {
		state.activeProtocol = connProtocol
	}
	state.hasConnected = true
	state.currentlyConnected = true
	state.replaceExisting = false
	s.connectionStates[connIndex] = state
	s.stateAccess.Unlock()

	if s.connectedNotify == nil {
		return
	}
	s.connectedAccess.Lock()
	if _, loaded := s.connectedIndices[connIndex]; loaded {
		s.connectedAccess.Unlock()
		return
	}
	s.connectedIndices[connIndex] = struct{}{}
	s.connectedAccess.Unlock()
	s.connectedNotify <- connIndex
}

func (s *Service) ApplyConfig(version int32, configData []byte) config.UpdateResult {
	result := s.configManager.Apply(version, configData)
	if result.Err != nil {
		s.logger.Error("update ingress configuration: ", result.Err)
		return result
	}
	s.resetDirectOriginTransports()
	s.logger.Info("updated ingress configuration (version ", result.LastAppliedVersion, ")")
	return result
}

func (s *Service) maxActiveFlows() uint64 {
	return s.configManager.Snapshot().WarpRouting.MaxActiveFlows
}

func (s *Service) Close() error {
	unregisterActiveService(s)
	s.cancel()
	s.done.Wait()
	s.connectionAccess.Lock()
	for _, connection := range s.connections {
		connection.Close()
	}
	s.connections = nil
	s.connectionAccess.Unlock()
	s.resetDirectOriginTransports()
	return nil
}

const (
	backoffBaseTime             = time.Second
	backoffMaxTime              = 2 * time.Minute
	firstConnectionReadyTimeout = 15 * time.Second
	edgePrimaryRetryTimeout     = 10 * time.Minute
)

func pickEdgeAddrIndex(edgeAddrs []*discovery.EdgeAddr, current int, preferredIPVer int) int {
	if len(edgeAddrs) == 0 {
		return 0
	}
	if current < 0 || current >= len(edgeAddrs) {
		current = 0
	}
	if preferredIPVer == 4 || preferredIPVer == 6 {
		for offset := 0; offset < len(edgeAddrs); offset++ {
			idx := (current + offset) % len(edgeAddrs)
			if edgeAddrs[idx].IPVersion == preferredIPVer {
				return idx
			}
		}
	}
	return current
}

func formatEdgeAddr(edgeAddr *discovery.EdgeAddr, connProtocol string) string {
	if edgeAddr == nil {
		return ""
	}
	if connProtocol == transport.ProtocolQUIC && edgeAddr.UDP != nil {
		return edgeAddr.UDP.String()
	}
	if edgeAddr.TCP != nil {
		return edgeAddr.TCP.String()
	}
	if edgeAddr.UDP != nil {
		return edgeAddr.UDP.String()
	}
	return ""
}

func (s *Service) setConnectionRunning(connIndex uint8, edgeAddrStr string, ipVer int, cancelConn context.CancelCauseFunc) {
	s.stateAccess.Lock()
	s.ensureConnectionStateLocked(connIndex)
	st := s.connectionStates[connIndex]
	st.edgeAddr = edgeAddrStr
	st.ipVersion = ipVer
	st.cancelConn = cancelConn
	s.connectionStates[connIndex] = st
	s.stateAccess.Unlock()
}

func (s *Service) clearConnectionRunning(connIndex uint8) {
	s.stateAccess.Lock()
	s.ensureConnectionStateLocked(connIndex)
	st := s.connectionStates[connIndex]
	st.currentlyConnected = false
	st.activeProtocol = ""
	st.cancelConn = nil
	s.connectionStates[connIndex] = st
	s.stateAccess.Unlock()
}

func (s *Service) recordConnectionActivity(connIndex uint8) {
	now := time.Now().UnixMilli()
	s.stateAccess.Lock()
	s.ensureConnectionStateLocked(connIndex)
	st := s.connectionStates[connIndex]
	st.streams++
	st.lastActive = now
	s.connectionStates[connIndex] = st
	s.stateAccess.Unlock()
}

func (s *Service) reconfigureSlot(connIndex uint8, protocol string) {
	effectiveProto := protocol
	if effectiveProto == "" {
		effectiveProto = s.currentProtocol()
	}
	s.stateAccess.Lock()
	s.ensureConnectionStateLocked(connIndex)
	st := s.connectionStates[connIndex]
	st.protocol = effectiveProto
	st.retries = 0
	cancel := st.cancelConn
	s.connectionStates[connIndex] = st
	s.stateAccess.Unlock()

	if cancel != nil {
		cancel(errSlotReconfigured)
	}
}

func (s *Service) snapshotSlots(overrides [4]TunnelSlotConfig, prefPrimary int) []TunnelSlotSnapshot {
	s.stateAccess.Lock()
	count := max(s.haConnections, len(s.connectionStates))
	if count <= 0 {
		count = 4
	}
	states := make([]connectionState, count)
	for i := 0; i < count; i++ {
		if i < len(s.connectionStates) {
			states[i] = s.connectionStates[i]
		}
	}
	s.stateAccess.Unlock()

	globalProto := s.currentProtocol()
	res := make([]TunnelSlotSnapshot, count)
	anyConnected := false
	for i := 0; i < count; i++ {
		st := states[i]
		proto := st.activeProtocol
		if proto == "" {
			proto = st.protocol
		}
		if proto == "" {
			proto = globalProto
		}
		var cfg TunnelSlotConfig
		if i < len(overrides) {
			cfg = overrides[i]
		}
		cfgProto := cfg.Protocol
		if cfgProto == "" {
			cfgProto = globalProto
		}
		if st.currentlyConnected {
			anyConnected = true
		}
		res[i] = TunnelSlotSnapshot{
			Index:       i,
			Connected:   st.currentlyConnected,
			Protocol:    proto,
			CfgProtocol: cfgProto,
			IPVersion:   st.ipVersion,
			CfgIPVer:    cfg.IPVersion,
			EdgeAddr:    st.edgeAddr,
			Retries:     int(st.retries),
			Streams:     st.streams,
			LastActive:  st.lastActive,
		}
	}

	primaryIdx := -1
	if prefPrimary >= 0 && prefPrimary < len(res) && (res[prefPrimary].Connected || !anyConnected) {
		primaryIdx = prefPrimary
	} else if anyConnected {
		bestActive := int64(-1)
		for i, sl := range res {
			if !sl.Connected {
				continue
			}
			if primaryIdx == -1 || sl.LastActive > bestActive {
				primaryIdx = i
				bestActive = sl.LastActive
			}
		}
	} else if len(res) > 0 {
		if prefPrimary >= 0 && prefPrimary < len(res) {
			primaryIdx = prefPrimary
		} else {
			primaryIdx = 0
		}
	}
	if primaryIdx >= 0 && primaryIdx < len(res) {
		res[primaryIdx].IsPrimary = true
	}
	return res
}

func (s *Service) superviseConnection(connIndex uint8, pool *edgeAddrPool) error {
	defer s.done.Done()
	defer pool.release(connIndex)

	slotCfg := getSlotOverride(connIndex)
	edgeAddr := pool.nextForSlot(connIndex, slotCfg.IPVersion, false)
	for {
		select {
		case <-s.ctx.Done():
			return nil
		default:
		}

		slotCfg = getSlotOverride(connIndex)
		if edgeAddr == nil || (slotCfg.IPVersion != 0 && edgeAddr.IPVersion != slotCfg.IPVersion && pool.hasIPVersion(slotCfg.IPVersion)) {
			edgeAddr = pool.nextForSlot(connIndex, slotCfg.IPVersion, false)
		}
		state := s.connectionState(connIndex)
		servingProtocol := state.protocol
		if slotCfg.Protocol == transport.ProtocolQUIC || slotCfg.Protocol == transport.ProtocolHTTP2 {
			servingProtocol = slotCfg.Protocol
			s.stateAccess.Lock()
			s.ensureConnectionStateLocked(connIndex)
			st := s.connectionStates[connIndex]
			st.protocol = servingProtocol
			s.connectionStates[connIndex] = st
			s.stateAccess.Unlock()
		}
		wasReplacing := state.replaceExisting || state.hasConnected
		tunnelID := s.currentCredentials().TunnelID

		connCtx, cancelConn := context.WithCancelCause(s.ctx)
		s.setConnectionRunning(connIndex, formatEdgeAddr(edgeAddr, servingProtocol), edgeAddr.IPVersion, cancelConn)

		var recoveredEdge atomic.Pointer[discovery.EdgeAddr]
		var waitProbe func()
		if servingProtocol == transport.ProtocolHTTP2 && s.currentProtocol() == transport.ProtocolQUIC && slotCfg.Protocol != transport.ProtocolHTTP2 {
			waitProbe = s.startQUICRecoveryProbe(connCtx, cancelConn, connIndex, pool, edgeAddr, slotCfg.IPVersion, &recoveredEdge)
		}

		err := s.safeServeConnectionContext(connCtx, connIndex, edgeAddr)
		s.clearConnectionRunning(connIndex)
		cancelConn(nil)
		if waitProbe != nil {
			waitProbe()
		}

		if s.ctx.Err() != nil {
			return nil
		}
		if errors.Is(context.Cause(connCtx), errSlotReconfigured) {
			slotCfg = getSlotOverride(connIndex)
			edgeAddr = pool.nextForSlot(connIndex, slotCfg.IPVersion, false)
			continue
		}
		if errors.Is(context.Cause(connCtx), errSwitchBackToQUIC) {
			s.resetConnectionToQUIC(connIndex)
			if target := recoveredEdge.Load(); target != nil {
				edgeAddr = pool.acquire(connIndex, target)
			}
			continue
		}
		if err == nil {
			return nil
		}
		if s.locallyManaged != nil && s.locallyManaged.Renew != nil && errors.Is(err, control.ErrUnauthorized) {
			s.logger.Warn("tunnel ", tunnelID, " rejected: ", err)
			err = s.renewCredentials(tunnelID)
			if err == nil {
				continue
			}
		}
		retry, cancelAll := connectionRetryDecision(err)
		if cancelAll {
			s.logger.Error("connection ", connIndex, " failed permanently: ", err)
			s.cancel()
			return err
		}
		if !retry {
			s.logger.Error("connection ", connIndex, " failed permanently: ", err)
			return err
		}

		isDuplicateErr := control.IsDuplicateConnectionError(err)
		retries, switchedProtocol, switched := s.recordConnectionFailure(connIndex, err)
		slotCfg = getSlotOverride(connIndex)
		edgeAddr = pool.nextForSlot(connIndex, slotCfg.IPVersion, true)
		backoff := backoffDuration(int(retries))
		if isDuplicateErr {
			if !wasReplacing {
				backoff = edupconnFirstRetryDelay
			} else if backoff < edupconnRetryDelay {
				backoff = edupconnRetryDelay
			}
		}
		retryableErr, isRetryable := E.Cast[*protocol.RetryableError](err)
		if isRetryable && retryableErr.Delay > 0 {
			backoff = retryableErr.Delay
		}
		if switched {
			s.logger.Warn("connection ", connIndex, " switching to fallback protocol ", switchedProtocol, ": ", err)
		}
		s.logger.Error("connection ", connIndex, " failed: ", err, ", retrying in ", backoff)

		select {
		case <-time.After(backoff):
		case <-s.ctx.Done():
			return nil
		}
	}
}

func (s *Service) startQUICRecoveryProbe(
	ctx context.Context,
	cancelConn context.CancelCauseFunc,
	connIndex uint8,
	pool *edgeAddrPool,
	currentEdge *discovery.EdgeAddr,
	preferredIPVer int,
	recoveredEdge *atomic.Pointer[discovery.EdgeAddr],
) func() {
	candidates := pool.probeCandidates(preferredIPVer, currentEdge)
	if len(candidates) == 0 {
		return func() {}
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		interval := quicRecoveryProbeInterval
		if interval <= 0 {
			interval = 3 * time.Minute
		}
		timer := time.NewTimer(interval)
		defer timer.Stop()

		probeStart := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}

			_, features := s.currentConnectionFeatures()
			for offset := 0; offset < len(candidates); offset++ {
				if ctx.Err() != nil {
					return
				}
				candidate := candidates[(probeStart+offset)%len(candidates)]
				if err := probeQUICEdge(ctx, candidate, features, s.tunnelDialer); err == nil {
					recoveredEdge.Store(candidate)
					s.logger.Info("connection ", connIndex, " QUIC reachability recovered on ", candidate.UDP, ", switching back to QUIC")
					cancelConn(errSwitchBackToQUIC)
					return
				}
			}
			probeStart = (probeStart + 1) % len(candidates)
			timer.Reset(interval)
		}
	}()
	return wg.Wait
}

func (s *Service) resetConnectionToQUIC(connIndex uint8) {
	s.stateAccess.Lock()
	defer s.stateAccess.Unlock()
	s.ensureConnectionStateLocked(connIndex)
	st := s.connectionStates[connIndex]
	st.protocol = s.currentProtocol()
	st.retries = 0
	st.replaceExisting = true
	s.connectionStates[connIndex] = st
}

func (s *Service) serveConnection(connIndex uint8, edgeAddr *discovery.EdgeAddr) error {
	return s.serveConnectionContext(s.ctx, connIndex, edgeAddr)
}

func (s *Service) serveConnectionContext(ctx context.Context, connIndex uint8, edgeAddr *discovery.EdgeAddr) error {
	state := s.connectionState(connIndex)
	connProtocol := state.protocol
	numPreviousAttempts := state.retries
	replaceExisting := state.replaceExisting || state.hasConnected
	datagramVersion, features := s.currentConnectionFeatures()

	switch connProtocol {
	case transport.ProtocolQUIC:
		return s.serveQUICContext(ctx, connIndex, edgeAddr, datagramVersion, features, numPreviousAttempts, replaceExisting)
	case transport.ProtocolHTTP2:
		return s.serveHTTP2Context(ctx, connIndex, edgeAddr, features, numPreviousAttempts, replaceExisting)
	default:
		return E.New("unsupported protocol: ", connProtocol)
	}
}

func (s *Service) safeServeConnection(connIndex uint8, edgeAddr *discovery.EdgeAddr) error {
	return s.safeServeConnectionContext(s.ctx, connIndex, edgeAddr)
}

func (s *Service) safeServeConnectionContext(ctx context.Context, connIndex uint8, edgeAddr *discovery.EdgeAddr) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = E.New("panic in serve connection: ", recovered, "\n", string(debug.Stack()))
		}
	}()
	return s.serveConnectionContext(ctx, connIndex, edgeAddr)
}

func (s *Service) serveQUICContext(ctx context.Context, connIndex uint8, edgeAddr *discovery.EdgeAddr, datagramVersion string, features []string, numPreviousAttempts uint8, replaceExisting bool) error {
	s.logger.Info("connecting to edge via QUIC (connection ", connIndex, ")")

	connection, err := newQUICConnection(
		ctx, edgeAddr, connIndex,
		s.currentCredentials(), s.connectorID, datagramVersion,
		features, numPreviousAttempts, s.gracePeriod, s.tunnelDialer, func() {
			s.notifyConnected(connIndex, transport.ProtocolQUIC)
		}, s.logger,
	)
	if err != nil {
		return E.Cause(err, "create QUIC connection")
	}
	connection.LocallyManaged = s.locallyManaged != nil
	connection.SetReplaceExisting(replaceExisting)

	s.trackConnection(connection)
	defer func() {
		s.untrackConnection(connection)
		s.removeDatagramMuxer(connection)
	}()

	return serveQUICConnection(connection, ctx, &streamHandlerAdapter{s})
}

func (s *Service) currentConnectionFeatures() (string, []string) {
	version, features := s.featureSelector.Snapshot()
	if s.postQuantum && !transport.HasFeature(features, transport.FeaturePostQuantum) {
		features = append(features, transport.FeaturePostQuantum)
	}
	return version, features
}

func (s *Service) serveHTTP2Context(ctx context.Context, connIndex uint8, edgeAddr *discovery.EdgeAddr, features []string, numPreviousAttempts uint8, replaceExisting bool) error {
	s.logger.Info("connecting to edge via HTTP/2 (connection ", connIndex, ")")

	connection, err := newHTTP2Connection(
		ctx, edgeAddr, connIndex,
		s.currentCredentials(), s.connectorID,
		features, numPreviousAttempts, s.gracePeriod, s.tunnelDialer,
		&http2HandlerAdapter{service: s, connIndex: connIndex}, s.logger,
	)
	if err != nil {
		return E.Cause(err, "create HTTP/2 connection")
	}
	connection.LocallyManaged = s.locallyManaged != nil
	connection.SetReplaceExisting(replaceExisting)

	s.trackConnection(connection)
	defer s.untrackConnection(connection)

	return serveHTTP2Connection(connection, ctx)
}

func (s *Service) initializeConnectionState(connIndex uint8) {
	slotCfg := getSlotOverride(connIndex)
	s.stateAccess.Lock()
	defer s.stateAccess.Unlock()
	s.ensureConnectionStateLocked(connIndex)
	if slotCfg.Protocol == transport.ProtocolQUIC || slotCfg.Protocol == transport.ProtocolHTTP2 {
		s.connectionStates[connIndex].protocol = slotCfg.Protocol
	} else if s.connectionStates[connIndex].protocol == "" {
		s.connectionStates[connIndex].protocol = s.currentProtocol()
	}
}

func (s *Service) connectionState(connIndex uint8) connectionState {
	s.stateAccess.Lock()
	defer s.stateAccess.Unlock()
	s.ensureConnectionStateLocked(connIndex)
	state := s.connectionStates[connIndex]
	if state.protocol == "" {
		state.protocol = s.currentProtocol()
		s.connectionStates[connIndex] = state
	}
	return state
}

func (s *Service) recordConnectionFailure(connIndex uint8, err error) (uint8, string, bool) {
	s.stateAccess.Lock()
	defer s.stateAccess.Unlock()
	s.ensureConnectionStateLocked(connIndex)
	state := s.connectionStates[connIndex]
	if state.protocol == "" {
		state.protocol = s.currentProtocol()
	}
	state.replaceExisting = true
	if state.retries < transport.DefaultProtocolRetry {
		state.retries++
	}
	backoffRetries := state.retries
	if !control.IsDuplicateConnectionError(err) && state.protocol == transport.ProtocolQUIC && (backoffRetries >= transport.DefaultProtocolRetry || transport.IsQUICBroken(err)) {
		if fallback, hasFallback := s.fallbackProtocol(); hasFallback && state.protocol != fallback {
			state.protocol = fallback
			state.retries = 0
			s.connectionStates[connIndex] = state
			return backoffRetries, fallback, true
		}
	}
	s.connectionStates[connIndex] = state
	return backoffRetries, "", false
}

func (s *Service) incrementConnectionRetries(connIndex uint8) uint8 {
	s.stateAccess.Lock()
	defer s.stateAccess.Unlock()
	s.ensureConnectionStateLocked(connIndex)
	state := s.connectionStates[connIndex]
	if state.retries < transport.DefaultProtocolRetry {
		state.retries++
	}
	s.connectionStates[connIndex] = state
	return state.retries
}

func (s *Service) ensureConnectionStateLocked(connIndex uint8) {
	requiredLen := int(connIndex) + 1
	if len(s.connectionStates) >= requiredLen {
		return
	}
	grown := make([]connectionState, requiredLen)
	copy(grown, s.connectionStates)
	s.connectionStates = grown
}

func (s *Service) selector() transport.ProtocolSelector {
	if s.protocolSelector != nil {
		return s.protocolSelector
	}
	selector, err := transport.NewProtocolSelector(s.protocol, s.postQuantum)
	if err != nil {
		return staticProtocolSelector{current: transport.ProtocolQUIC}
	}
	return selector
}

func (s *Service) currentProtocol() string {
	return s.selector().Current()
}

func (s *Service) fallbackProtocol() (string, bool) {
	return s.selector().Fallback()
}

func (s *Service) resetDirectOriginTransports() {
	s.directTransportAccess.Lock()
	transports := s.directTransports
	s.directTransports = make(map[string]*http.Transport)
	s.directTransportAccess.Unlock()

	for _, t := range transports {
		t.CloseIdleConnections()
	}
}

func (s *Service) trackConnection(connection io.Closer) {
	s.connectionAccess.Lock()
	defer s.connectionAccess.Unlock()
	s.connections = append(s.connections, connection)
}

func (s *Service) untrackConnection(connection io.Closer) {
	s.connectionAccess.Lock()
	defer s.connectionAccess.Unlock()
	for index, tracked := range s.connections {
		if tracked == connection {
			s.connections = append(s.connections[:index], s.connections[index+1:]...)
			break
		}
	}
}

func backoffDuration(retries int) time.Duration {
	backoff := backoffBaseTime * (1 << min(retries, 7))
	if backoff > backoffMaxTime {
		backoff = backoffMaxTime
	}
	jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
	return backoff/2 + jitter
}

func hasAnySlotIPVersionOverride(count int) bool {
	slotRegistryMu.Lock()
	defer slotRegistryMu.Unlock()
	limit := min(count, len(slotOverrides))
	for i := 0; i < limit; i++ {
		if slotOverrides[i].IPVersion == 4 || slotOverrides[i].IPVersion == 6 {
			return true
		}
	}
	return false
}

type edgeAddrPool struct {
	access       sync.Mutex
	regions      []edgeAddrRegion
	regionCursor int
	usedBy       map[*discovery.EdgeAddr]uint8
	slotAddr     map[uint8]*discovery.EdgeAddr
	addrUsers    map[*discovery.EdgeAddr]int
}

type edgeAddrRegion struct {
	primary        edgeAddrSet
	secondary      edgeAddrSet
	primaryActive  bool
	primaryTimeout time.Time
}

type edgeAddrSet struct {
	addrs  []*discovery.EdgeAddr
	cursor int
}

func newEdgeAddrPool(regions [][]*discovery.EdgeAddr, edgeIPVersion int) *edgeAddrPool {
	regions = discovery.FilterByIPVersion(regions, edgeIPVersion)
	poolRegions := make([]edgeAddrRegion, 0, len(regions))
	for _, region := range regions {
		if len(region) == 0 {
			continue
		}
		primaryVersion := region[0].IPVersion
		var primary, secondary []*discovery.EdgeAddr
		for _, addr := range region {
			if addr.IPVersion == primaryVersion {
				primary = append(primary, addr)
			} else {
				secondary = append(secondary, addr)
			}
		}
		poolRegions = append(poolRegions, edgeAddrRegion{
			primary:       edgeAddrSet{addrs: primary},
			secondary:     edgeAddrSet{addrs: secondary},
			primaryActive: true,
		})
	}
	return &edgeAddrPool{
		regions:   poolRegions,
		usedBy:    make(map[*discovery.EdgeAddr]uint8),
		slotAddr:  make(map[uint8]*discovery.EdgeAddr),
		addrUsers: make(map[*discovery.EdgeAddr]int),
	}
}

func (r *edgeAddrRegion) activeSet() *edgeAddrSet {
	if r.primaryActive {
		return &r.primary
	}
	return &r.secondary
}

func (r *edgeAddrRegion) inactiveSet() *edgeAddrSet {
	if r.primaryActive {
		return &r.secondary
	}
	return &r.primary
}

func (r *edgeAddrRegion) setForIPVersion(ipVersion int) *edgeAddrSet {
	if len(r.primary.addrs) > 0 && r.primary.addrs[0].IPVersion == ipVersion {
		return &r.primary
	}
	if len(r.secondary.addrs) > 0 && r.secondary.addrs[0].IPVersion == ipVersion {
		return &r.secondary
	}
	return nil
}

func (p *edgeAddrPool) isInUseLocked(addr *discovery.EdgeAddr) bool {
	return p.addrUsers[addr] > 0
}

func (p *edgeAddrPool) occupyLocked(connIndex uint8, addr *discovery.EdgeAddr) {
	if addr == nil {
		return
	}
	p.slotAddr[connIndex] = addr
	p.addrUsers[addr]++
	if _, exists := p.usedBy[addr]; !exists {
		p.usedBy[addr] = connIndex
	}
}

func (p *edgeAddrPool) releaseLocked(connIndex uint8) *discovery.EdgeAddr {
	previous, exists := p.slotAddr[connIndex]
	if !exists {
		return nil
	}
	delete(p.slotAddr, connIndex)
	if previous == nil {
		return nil
	}
	if p.addrUsers[previous] <= 1 {
		delete(p.addrUsers, previous)
		delete(p.usedBy, previous)
	} else {
		p.addrUsers[previous]--
		if owner, ok := p.usedBy[previous]; ok && owner == connIndex {
			delete(p.usedBy, previous)
			for slot, addr := range p.slotAddr {
				if addr == previous {
					p.usedBy[previous] = slot
					break
				}
			}
		}
	}
	return previous
}

func (p *edgeAddrPool) regionUsedLocked(region *edgeAddrRegion) int {
	var used int
	for _, addr := range region.primary.addrs {
		used += p.addrUsers[addr]
	}
	for _, addr := range region.secondary.addrs {
		used += p.addrUsers[addr]
	}
	return used
}

func (p *edgeAddrPool) availableAddrs() int {
	p.access.Lock()
	defer p.access.Unlock()
	var available int
	for index := range p.regions {
		for _, addr := range p.regions[index].activeSet().addrs {
			if !p.isInUseLocked(addr) {
				available++
			}
		}
	}
	return available
}

func (p *edgeAddrPool) totalAddrs() int {
	p.access.Lock()
	defer p.access.Unlock()
	var total int
	for index := range p.regions {
		total += len(p.regions[index].primary.addrs) + len(p.regions[index].secondary.addrs)
	}
	return total
}

func (p *edgeAddrPool) hasIPVersion(ipVersion int) bool {
	if ipVersion != 4 && ipVersion != 6 {
		return false
	}
	p.access.Lock()
	defer p.access.Unlock()
	for index := range p.regions {
		if set := p.regions[index].setForIPVersion(ipVersion); set != nil && len(set.addrs) > 0 {
			return true
		}
	}
	return false
}

func (p *edgeAddrPool) release(connIndex uint8) {
	p.access.Lock()
	defer p.access.Unlock()
	p.releaseLocked(connIndex)
}

func (p *edgeAddrPool) acquire(connIndex uint8, target *discovery.EdgeAddr) *discovery.EdgeAddr {
	p.access.Lock()
	defer p.access.Unlock()
	p.releaseLocked(connIndex)
	if target != nil {
		p.occupyLocked(connIndex, target)
	}
	return target
}

func (p *edgeAddrPool) probeCandidates(preferredIPVer int, current *discovery.EdgeAddr) []*discovery.EdgeAddr {
	p.access.Lock()
	defer p.access.Unlock()

	seen := make(map[*discovery.EdgeAddr]struct{})
	var all []*discovery.EdgeAddr
	addUnique := func(addr *discovery.EdgeAddr) {
		if addr == nil {
			return
		}
		if _, ok := seen[addr]; ok {
			return
		}
		seen[addr] = struct{}{}
		all = append(all, addr)
	}

	if preferredIPVer == 4 || preferredIPVer == 6 {
		for index := range p.regions {
			if set := p.regions[index].setForIPVersion(preferredIPVer); set != nil {
				for _, addr := range set.addrs {
					addUnique(addr)
				}
			}
		}
	}
	if len(all) == 0 {
		maxLen := 0
		for index := range p.regions {
			region := &p.regions[index]
			if l := max(len(region.primary.addrs), len(region.secondary.addrs)); l > maxLen {
				maxLen = l
			}
		}
		for idx := 0; idx < maxLen; idx++ {
			for index := range p.regions {
				region := &p.regions[index]
				if idx < len(region.primary.addrs) {
					addUnique(region.primary.addrs[idx])
				}
				if idx < len(region.secondary.addrs) {
					addUnique(region.secondary.addrs[idx])
				}
			}
		}
	}
	if current != nil {
		for i, addr := range all {
			if addr == current {
				if i > 0 {
					all = append(all[i:], all[:i]...)
				}
				break
			}
		}
	}
	return all
}

func (p *edgeAddrPool) next(connIndex uint8) *discovery.EdgeAddr {
	return p.nextForSlot(connIndex, 0, true)
}

func (p *edgeAddrPool) nextForSlot(connIndex uint8, preferredIPVer int, failed bool) *discovery.EdgeAddr {
	p.access.Lock()
	defer p.access.Unlock()
	now := time.Now()
	previous := p.releaseLocked(connIndex)
	failedRegion := -1
	if failed && previous != nil {
		for index := range p.regions {
			region := &p.regions[index]
			inPrimary := slices.Contains(region.primary.addrs, previous)
			inSecondary := !inPrimary && slices.Contains(region.secondary.addrs, previous)
			if !inPrimary && !inSecondary {
				continue
			}
			failedRegion = index
			if region.primaryActive {
				if inPrimary && previous.IPVersion == 6 && len(region.secondary.addrs) > 0 {
					region.primaryActive = false
					region.primaryTimeout = now.Add(edgePrimaryRetryTimeout)
				}
			} else if previous.IPVersion == 4 || !now.Before(region.primaryTimeout) {
				region.primaryActive = true
				region.primaryTimeout = time.Time{}
			}
			break
		}
	}
	for index := range p.regions {
		region := &p.regions[index]
		if !region.primaryActive && !region.primaryTimeout.IsZero() && !now.Before(region.primaryTimeout) {
			region.primaryActive = true
			region.primaryTimeout = time.Time{}
		}
	}

	var (
		selected       *discovery.EdgeAddr
		selectedSet    *edgeAddrSet
		selectedIndex  int
		selectedRegion int
		selectedUsed   int
		selectedFailed bool
	)

	selectFrom := func(getSet func(*edgeAddrRegion) *edgeAddrSet, excludePrevious bool, allowShared bool) {
		var selectedAddrUsers int
		for offset := range p.regions {
			regionIndex := (p.regionCursor + offset) % len(p.regions)
			region := &p.regions[regionIndex]
			set := getSet(region)
			if set == nil || len(set.addrs) == 0 {
				continue
			}
			used := p.regionUsedLocked(region)
			var (
				candidate      *discovery.EdgeAddr
				candidateIndex int
				candidateUsers int
			)
			for addrOffset := range set.addrs {
				index := (set.cursor + addrOffset) % len(set.addrs)
				addr := set.addrs[index]
				if excludePrevious && addr == previous {
					continue
				}
				users := p.addrUsers[addr]
				if !allowShared && users > 0 {
					continue
				}
				if candidate == nil || users < candidateUsers {
					candidate = addr
					candidateIndex = index
					candidateUsers = users
					if users == 0 {
						break
					}
				}
			}
			if candidate == nil {
				continue
			}
			fromFailedRegion := regionIndex == failedRegion
			better := selected == nil
			if !better {
				if allowShared && candidateUsers != selectedAddrUsers {
					better = candidateUsers < selectedAddrUsers
				} else {
					better = used < selectedUsed || (used == selectedUsed && selectedFailed && !fromFailedRegion)
				}
			}
			if better {
				selected = candidate
				selectedSet = set
				selectedIndex = candidateIndex
				selectedRegion = regionIndex
				selectedUsed = used
				selectedFailed = fromFailedRegion
				selectedAddrUsers = candidateUsers
			}
		}
	}

	if preferredIPVer == 4 || preferredIPVer == 6 {
		prefSet := func(r *edgeAddrRegion) *edgeAddrSet { return r.setForIPVersion(preferredIPVer) }
		selectFrom(prefSet, true, false)
		if selected == nil {
			selectFrom(prefSet, false, false)
		}
		if selected == nil {
			selectFrom(prefSet, true, true)
		}
		if selected == nil {
			selectFrom(prefSet, false, true)
		}
	}

	if selected == nil {
		activeSetFn := func(r *edgeAddrRegion) *edgeAddrSet { return r.activeSet() }
		selectFrom(activeSetFn, true, false)
		if selected == nil {
			selectFrom(activeSetFn, false, false)
		}
		if selected == nil {
			inactiveSetFn := func(r *edgeAddrRegion) *edgeAddrSet { return r.inactiveSet() }
			selectFrom(inactiveSetFn, true, false)
		}
		if selected == nil {
			inactiveSetFn := func(r *edgeAddrRegion) *edgeAddrSet { return r.inactiveSet() }
			selectFrom(inactiveSetFn, false, false)
		}
	}

	if selected == nil {
		selected = previous
	} else {
		selectedSet.cursor = (selectedIndex + 1) % len(selectedSet.addrs)
		p.regionCursor = (selectedRegion + 1) % len(p.regions)
	}
	if selected != nil {
		p.occupyLocked(connIndex, selected)
	}
	return selected
}

func effectiveHAConnections(requested, available int) int {
	if available <= 0 {
		return 0
	}
	return min(requested, available)
}

func parseToken(token string) (protocol.Credentials, error) {
	data, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return protocol.Credentials{}, E.Cause(err, "decode token")
	}
	var tunnelToken protocol.TunnelToken
	err = json.Unmarshal(data, &tunnelToken)
	if err != nil {
		return protocol.Credentials{}, E.Cause(err, "unmarshal token")
	}
	return tunnelToken.ToCredentials(), nil
}

type staticProtocolSelector struct {
	current string
}

func (s staticProtocolSelector) Current() string {
	return s.current
}

func (s staticProtocolSelector) Fallback() (string, bool) {
	return "", false
}

type streamHandlerAdapter struct {
	service *Service
}

func (a *streamHandlerAdapter) HandleDataStream(ctx context.Context, stream io.ReadWriteCloser, request *protocol.ConnectRequest, connIndex uint8) {
	a.service.handleDataStream(ctx, stream, request, connIndex)
}

func (a *streamHandlerAdapter) HandleRPCStream(ctx context.Context, stream io.ReadWriteCloser, connIndex uint8) {
	a.service.handleRPCStream(ctx, stream, connIndex)
}

func (a *streamHandlerAdapter) HandleRPCStreamWithSender(ctx context.Context, stream io.ReadWriteCloser, connIndex uint8, sender protocol.DatagramSender) {
	a.service.handleRPCStreamWithSender(ctx, stream, connIndex, sender)
}

func (a *streamHandlerAdapter) HandleDatagram(ctx context.Context, data []byte, sender protocol.DatagramSender) {
	a.service.handleDatagram(ctx, data, sender)
}

type http2HandlerAdapter struct {
	service   *Service
	connIndex uint8
}

func (a *http2HandlerAdapter) DispatchRequest(ctx context.Context, stream io.ReadWriteCloser, writer protocol.ConnectResponseWriter, request *protocol.ConnectRequest) {
	a.service.recordConnectionActivity(a.connIndex)
	a.service.dispatchRequest(ctx, stream, writer, request)
}

func (a *http2HandlerAdapter) ApplyConfig(version int32, configData []byte) config.UpdateResult {
	return a.service.ApplyConfig(version, configData)
}

func (a *http2HandlerAdapter) NotifyConnected(connIndex uint8, connProtocol string) {
	a.service.notifyConnected(connIndex, connProtocol)
}
