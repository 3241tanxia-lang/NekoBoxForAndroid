package policygroup

import (
	"context"
	"io"
	"math/rand"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/urltest"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
)

const (
	TypeURLTest     = "nb-urltest"
	TypeFallback    = "nb-fallback"
	TypeLoadBalance = "nb-loadbalance"
	TypeRandom      = "nb-random"
	TypeStable      = "nb-stable"

	defaultTestURL  = "https://www.gstatic.com/generate_204"
	defaultInterval = time.Minute
	checkTimeout    = 5 * time.Second
	checkWorkers    = 8
	historyLimit    = 6
)

type Options struct {
	Outbounds []string `json:"outbounds"`
	URL       string   `json:"url,omitempty"`
	Interval  string   `json:"interval,omitempty"`
	Tolerance uint16   `json:"tolerance,omitempty"`
}

func RegisterURLTest(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeURLTest, newFactory(TypeURLTest))
}

func RegisterFallback(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeFallback, newFactory(TypeFallback))
}

func RegisterLoadBalance(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeLoadBalance, newFactory(TypeLoadBalance))
}

func RegisterRandom(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeRandom, newFactory(TypeRandom))
}

func RegisterStable(registry *outbound.Registry) {
	outbound.Register[Options](registry, TypeStable, newFactory(TypeStable))
}

func newFactory(mode string) func(context.Context, adapter.Router, log.ContextLogger, string, Options) (adapter.Outbound, error) {
	return func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
		return newGroup(ctx, logger, tag, mode, options)
	}
}

type sample struct {
	ok    bool
	delay uint16
}

type nodeState struct {
	checked bool
	ok      bool
	delay   uint16
	history []sample
}

type Group struct {
	outbound.Adapter
	ctx       context.Context
	logger    log.ContextLogger
	tags      []string
	mode      string
	url       string
	interval  time.Duration
	tolerance uint16
	outbound  adapter.OutboundManager

	mu       sync.Mutex
	members  []adapter.Outbound
	states   map[string]*nodeState
	selected string
	counter  atomic.Uint64
	rng      *rand.Rand

	startOnce sync.Once
	closeOnce sync.Once
	closed    chan struct{}
}

func newGroup(ctx context.Context, logger log.ContextLogger, tag string, mode string, options Options) (adapter.Outbound, error) {
	if len(options.Outbounds) == 0 {
		return nil, errString("policy group requires at least one outbound")
	}
	interval := defaultInterval
	if options.Interval != "" {
		parsed, err := time.ParseDuration(options.Interval)
		if err != nil || parsed < 15*time.Second {
			return nil, errString("policy group interval must be at least 15s")
		}
		interval = parsed
	}
	testURL := options.URL
	if testURL == "" {
		testURL = defaultTestURL
	}
	tolerance := options.Tolerance
	if tolerance == 0 {
		tolerance = 30
	}
	return &Group{
		Adapter:   outbound.NewAdapter(mode, tag, []string{N.NetworkTCP, N.NetworkUDP}, options.Outbounds),
		ctx:       ctx,
		logger:    logger,
		tags:      append([]string(nil), options.Outbounds...),
		mode:      mode,
		url:       testURL,
		interval:  interval,
		tolerance: tolerance,
		outbound:  service.FromContext[adapter.OutboundManager](ctx),
		states:    make(map[string]*nodeState, len(options.Outbounds)),
		selected:  options.Outbounds[0],
		rng:       rand.New(rand.NewSource(time.Now().UnixNano())),
		closed:    make(chan struct{}),
	}, nil
}

type errString string

func (e errString) Error() string { return string(e) }

func (g *Group) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	switch stage {
	case adapter.StartStateStart:
		return g.resolve()
	case adapter.StartStateStarted:
		g.startOnce.Do(func() {
			go g.loop()
		})
		if scope != nil {
			scope.Add(g.Close)
		}
	}
	return nil
}

func (g *Group) Close() error {
	g.closeOnce.Do(func() {
		close(g.closed)
	})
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

func (g *Group) loop() {
	g.checkAll()
	ticker := time.NewTicker(g.interval)
	defer ticker.Stop()
	for {
		select {
		case <-g.closed:
			return
		case <-g.ctx.Done():
			return
		case <-ticker.C:
			g.checkAll()
		}
	}
}

func (g *Group) checkAll() {
	members := g.snapshot()
	if len(members) == 0 {
		return
	}
	sem := make(chan struct{}, checkWorkers)
	var wg sync.WaitGroup
	for _, member := range members {
		wg.Add(1)
		go func(member adapter.Outbound) {
			defer wg.Done()
			select {
			case <-g.closed:
				return
			case <-g.ctx.Done():
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(g.ctx, checkTimeout)
			defer cancel()
			delay, err := urltest.URLTest(ctx, g.url, member)
			g.record(member.Tag(), delay, err == nil)
		}(member)
	}
	wg.Wait()
	g.reselect()
}

func (g *Group) record(tag string, delay uint16, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state := g.states[tag]
	if state == nil {
		state = &nodeState{}
		g.states[tag] = state
	}
	state.checked = true
	state.ok = ok
	if ok {
		state.delay = delay
	}
	state.history = append(state.history, sample{ok: ok, delay: delay})
	if len(state.history) > historyLimit {
		state.history = append([]sample(nil), state.history[len(state.history)-historyLimit:]...)
	}
}

func (g *Group) reselect() {
	g.mu.Lock()
	defer g.mu.Unlock()
	next := pickLocked(g.mode, g.tags, g.states, g.selected, g.tolerance, g.rng)
	if next != "" {
		g.selected = next
	}
}

func (g *Group) snapshot() []adapter.Outbound {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.members) == 0 {
		_ = g.resolve()
	}
	return append([]adapter.Outbound(nil), g.members...)
}

func (g *Group) memberByTag(tag string) adapter.Outbound {
	for _, member := range g.snapshot() {
		if member.Tag() == tag {
			return member
		}
	}
	return nil
}

func (g *Group) All() []string {
	return append([]string(nil), g.tags...)
}

func (g *Group) Selected(network string) adapter.Outbound {
	g.mu.Lock()
	tag := g.selected
	g.mu.Unlock()
	if member := g.memberByTag(tag); member != nil {
		return member
	}
	members := g.snapshot()
	if len(members) == 0 {
		return nil
	}
	return members[0]
}

func (g *Group) AttachConnection(closer io.Closer) func() {
	return func() {}
}

func (g *Group) dialOrder() []adapter.Outbound {
	members := g.snapshot()
	g.mu.Lock()
	selected := g.selected
	states := cloneStates(g.states)
	mode := g.mode
	g.mu.Unlock()

	byTag := make(map[string]adapter.Outbound, len(members))
	for _, member := range members {
		byTag[member.Tag()] = member
	}

	ordered := make([]adapter.Outbound, 0, len(members))
	seen := make(map[string]struct{}, len(members))
	add := func(tag string) {
		if tag == "" {
			return
		}
		if _, exists := seen[tag]; exists {
			return
		}
		member := byTag[tag]
		if member == nil {
			return
		}
		seen[tag] = struct{}{}
		ordered = append(ordered, member)
	}

	switch mode {
	case TypeLoadBalance:
		healthy := healthyTags(g.tags, states)
		if len(healthy) == 0 {
			healthy = g.tags
		}
		start := int(g.counter.Add(1)-1) % len(healthy)
		for i := 0; i < len(healthy); i++ {
			add(healthy[(start+i)%len(healthy)])
		}
	case TypeFallback:
		for _, tag := range g.tags {
			state := states[tag]
			if state == nil || !state.checked || state.ok {
				add(tag)
			}
		}
		for _, tag := range g.tags {
			add(tag)
		}
	default:
		add(selected)
		for _, tag := range healthyTags(g.tags, states) {
			add(tag)
		}
		for _, tag := range g.tags {
			add(tag)
		}
	}
	return ordered
}

func (g *Group) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	var lastErr error
	for _, member := range g.dialOrder() {
		conn, err := member.DialContext(ctx, network, destination)
		if err == nil {
			g.mu.Lock()
			if g.mode == TypeLoadBalance {
				g.selected = member.Tag()
			}
			g.mu.Unlock()
			return conn, nil
		}
		lastErr = err
		g.record(member.Tag(), 0, false)
		if g.logger != nil {
			g.logger.Debug("policy group ", g.Tag(), " member ", member.Tag(), " failed: ", err)
		}
	}
	g.reselect()
	if lastErr == nil {
		lastErr = errString("policy group has no usable outbound")
	}
	return nil, lastErr
}

func (g *Group) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	var lastErr error
	for _, member := range g.dialOrder() {
		conn, err := member.ListenPacket(ctx, destination)
		if err == nil {
			g.mu.Lock()
			if g.mode == TypeLoadBalance {
				g.selected = member.Tag()
			}
			g.mu.Unlock()
			return conn, nil
		}
		lastErr = err
		g.record(member.Tag(), 0, false)
	}
	g.reselect()
	if lastErr == nil {
		lastErr = errString("policy group has no usable outbound")
	}
	return nil, lastErr
}

func cloneStates(states map[string]*nodeState) map[string]*nodeState {
	cloned := make(map[string]*nodeState, len(states))
	for tag, state := range states {
		if state == nil {
			continue
		}
		copyState := *state
		copyState.history = append([]sample(nil), state.history...)
		cloned[tag] = &copyState
	}
	return cloned
}

func healthyTags(tags []string, states map[string]*nodeState) []string {
	healthy := make([]string, 0, len(tags))
	for _, tag := range tags {
		state := states[tag]
		if state != nil && state.checked && state.ok {
			healthy = append(healthy, tag)
		}
	}
	return healthy
}
