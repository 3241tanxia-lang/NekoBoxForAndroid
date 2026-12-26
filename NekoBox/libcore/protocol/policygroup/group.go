package policygroup

import (
	"context"
	"net"
	"sync"
	"sync/atomic"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
)

const (
	TypeFallback    = "nb-fallback"
	TypeLoadBalance = "nb-loadbalance"
)

type Options struct {
	Outbounds []string `json:"outbounds"`
}

func RegisterFallback(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeFallback, NewFallback)
}

func RegisterLoadBalance(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeLoadBalance, NewLoadBalance)
}

func NewFallback(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	return newGroup(ctx, router, logger, tag, TypeFallback, options)
}

func NewLoadBalance(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	return newGroup(ctx, router, logger, tag, TypeLoadBalance, options)
}

type Group struct {
	outbound.Adapter
	ctx      context.Context
	logger   log.ContextLogger
	tags     []string
	mode     string
	outbound adapter.OutboundManager
	counter  atomic.Uint64
	mu       sync.Mutex
	members  []adapter.Outbound
}

func newGroup(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, mode string, options Options) (adapter.Outbound, error) {
	if len(options.Outbounds) == 0 {
		return nil, loggerError(logger, "policy group requires at least one outbound")
	}
	return &Group{
		Adapter:  outbound.NewAdapter(mode, tag, []string{N.NetworkTCP, N.NetworkUDP}, options.Outbounds),
		ctx:      ctx,
		logger:   logger,
		tags:     append([]string(nil), options.Outbounds...),
		mode:     mode,
		outbound: service.FromContext[adapter.OutboundManager](ctx),
	}, nil
}

func loggerError(logger log.ContextLogger, message string) error {
	if logger != nil {
		logger.Error(message)
	}
	return errString(message)
}

type errString string

func (e errString) Error() string { return string(e) }

func (g *Group) Start(stage adapter.StartStage, _ *adapter.Scope) error {
	if stage != adapter.StartStateStart {
		return nil
	}
	return g.resolve()
}

func (g *Group) Close() error {
	return nil
}

func (g *Group) resolve() error {
	manager := g.outbound
	if manager == nil {
		manager = service.FromContext[adapter.OutboundManager](g.ctx)
	}
	if manager == nil {
		return errString("outbound manager is unavailable")
	}
	members := make([]adapter.Outbound, 0, len(g.tags))
	for _, tag := range g.tags {
		member, loaded := manager.Outbound(tag)
		if !loaded {
			return errString("missing policy group member: " + tag)
		}
		members = append(members, member)
	}
	g.mu.Lock()
	g.members = members
	g.mu.Unlock()
	return nil
}

func (g *Group) snapshot() []adapter.Outbound {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.members) == 0 {
		_ = g.resolve()
	}
	return append([]adapter.Outbound(nil), g.members...)
}

func (g *Group) ordered() []adapter.Outbound {
	members := g.snapshot()
	if g.mode != TypeLoadBalance || len(members) <= 1 {
		return members
	}
	start := int(g.counter.Add(1)-1) % len(members)
	ordered := make([]adapter.Outbound, 0, len(members))
	ordered = append(ordered, members[start:]...)
	ordered = append(ordered, members[:start]...)
	return ordered
}

func (g *Group) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	var lastErr error
	for _, member := range g.ordered() {
		conn, err := member.DialContext(ctx, network, destination)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if g.logger != nil {
			g.logger.Debug("policy group ", g.Tag(), " member ", member.Tag(), " failed: ", err)
		}
	}
	if lastErr == nil {
		lastErr = errString("policy group has no usable outbound")
	}
	return nil, lastErr
}

func (g *Group) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	var lastErr error
	for _, member := range g.ordered() {
		conn, err := member.ListenPacket(ctx, destination)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errString("policy group has no usable outbound")
	}
	return nil, lastErr
}
