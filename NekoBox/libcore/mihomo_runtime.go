package libcore

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/matsuridayo/libneko/speedtest"
	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

var mihomoRuntimeLock sync.Mutex

func NewMihomoInstance(config string, tunFd int32) (b *BoxInstance, err error) {
	EnsureAssetsReady()
	syncRootCACertsFromDisk()
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("NewMihomoInstance panic: %v", recovered)
		}
	}()

	home := filepath.Join(externalAssetsPath, "mihomo")
	if err := os.MkdirAll(home, 0o755); err != nil {
		return nil, err
	}
	constant.SetHomeDir(home)

	ctx, cancel := context.WithCancel(context.Background())
	b = &BoxInstance{
		ctx:           ctx,
		cancel:        cancel,
		state:         boxStateIdle,
		hasTunInbound: tunFd > 0,
		mihomo:        true,
		mihomoConfig:  config,
		mihomoTunFd:   tunFd,
	}
	return b, nil
}

func (b *BoxInstance) startMihomo() error {
	mihomoRuntimeLock.Lock()
	defer mihomoRuntimeLock.Unlock()

	installMihomoProtectHook()
	if err := hub.Parse([]byte(b.mihomoConfig)); err != nil {
		return fmt.Errorf("start mihomo: %w", err)
	}
	b.mihomoStarted = true
	return nil
}

func (b *BoxInstance) closeMihomo() error {
	mihomoRuntimeLock.Lock()
	defer mihomoRuntimeLock.Unlock()
	if b.mihomoStarted {
		executor.Shutdown()
		b.mihomoStarted = false
	}
	if b.mihomoTunFd > 0 {
		closeDetachedFd(b.mihomoTunFd)
		b.mihomoTunFd = 0
	}
	dialer.DefaultSocketHook = nil
	return nil
}

func installMihomoProtectHook() {
	dialer.DefaultSocketHook = func(network, address string, conn syscall.RawConn) error {
		if intfBox == nil {
			return nil
		}
		return conn.Control(func(fd uintptr) {
			_ = intfBox.AutoDetectInterfaceControl(int32(fd))
		})
	}
}

func (b *BoxInstance) selectMihomoOutbound(tag string) bool {
	proxy, loaded := tunnel.Proxies()["proxy"]
	if !loaded || proxy == nil {
		return false
	}
	selectable, ok := proxy.Adapter().(interface{ Set(string) error })
	if !ok {
		return false
	}
	return selectable.Set(tag) == nil
}

func (b *BoxInstance) selectedMihomoOutbound() string {
	proxy, loaded := tunnel.Proxies()["proxy"]
	if !loaded || proxy == nil {
		return ""
	}
	if named, ok := proxy.Adapter().(interface{ Now() string }); ok {
		return named.Now()
	}
	return proxy.Name()
}

func (b *BoxInstance) queryMihomoStats(direct string) int64 {
	manager := statistic.DefaultManager
	if manager == nil {
		return 0
	}
	up, down := manager.Total()
	b.access.Lock()
	defer b.access.Unlock()
	if direct == "uplink" {
		delta := up - b.mihomoLastUp
		b.mihomoLastUp = up
		if delta < 0 {
			return 0
		}
		return delta
	}
	delta := down - b.mihomoLastDown
	b.mihomoLastDown = down
	if delta < 0 {
		return 0
	}
	return delta
}

func urlTestMihomo(link string, timeout int32) (int32, error) {
	timeoutDur := time.Duration(timeout) * time.Millisecond
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			proxies := tunnel.Proxies()
			proxy, loaded := proxies["proxy"]
			if !loaded || proxy == nil {
				var d net.Dialer
				return d.DialContext(ctx, network, addr)
			}
			metadata := &constant.Metadata{NetWork: constant.TCP}
			if err := metadata.SetRemoteAddress(addr); err != nil {
				return nil, err
			}
			conn, dialErr := proxy.DialContext(ctx, metadata)
			if dialErr == nil {
				return conn, nil
			}
			for name, candidate := range proxies {
				if name == "proxy" || name == "DIRECT" || name == "REJECT" || candidate == nil {
					continue
				}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				memberMeta := &constant.Metadata{NetWork: constant.TCP}
				if err := memberMeta.SetRemoteAddress(addr); err != nil {
					continue
				}
				memberConn, memberErr := candidate.DialContext(ctx, memberMeta)
				if memberErr == nil {
					return memberConn, nil
				}
			}
			return nil, dialErr
		},
		TLSHandshakeTimeout:   timeoutDur,
		ResponseHeaderTimeout: timeoutDur,
		DisableKeepAlives:     true,
	}
	client := &http.Client{Transport: transport, Timeout: timeoutDur}
	defer client.CloseIdleConnections()
	return speedtest.UrlTest(client, link, timeout, speedtest.UrlTestStandard_RTT)
}
