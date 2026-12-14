package proxy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ListenerStatus describes the live state of the hot-reloadable 302 reverse proxy server.
type ListenerStatus struct {
	Running   bool   `json:"running"`
	Port      int    `json:"port"`
	LastError string `json:"last_error"`
}

type listenerManager struct {
	mu        sync.Mutex
	srv       *http.Server
	port      int
	running   bool
	lastError string
}

// ParsePortFromAddr extracts a numeric port from strings like ":8095" or "0.0.0.0:18096".
func ParsePortFromAddr(addr string, fallback int) int {
	addr = strings.TrimSpace(addr)
	if idx := strings.LastIndex(addr, ":"); idx >= 0 {
		if p, err := strconv.Atoi(strings.TrimSpace(addr[idx+1:])); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	if p, err := strconv.Atoi(addr); err == nil && p > 0 && p <= 65535 {
		return p
	}
	return fallback
}

// ApplyListenerConfig starts, stops, or hot-rebinds the 302 proxy HTTP listener according to DB config.
// When allowWhenDisabled is true (used at initial boot if user hasn't explicitly turned off), it still binds
// only when pcfg.Enabled is true (or when forceStart is requested).
func (s *Service) ApplyListenerConfig(fallbackPort int) error {
	pcfg, err := s.store.GetProxyConfig()
	if err != nil {
		return err
	}
	port := pcfg.ListenPort
	if port <= 0 || port > 65535 {
		port = fallbackPort
	}
	if port <= 0 || port > 65535 {
		port = 8095
	}

	if !pcfg.Enabled {
		s.StopListener()
		return nil
	}
	return s.StartListenerOnPort(port)
}

// StartListenerOnPort binds the 302 reverse proxy to the given TCP port, seamlessly replacing any prior port.
func (s *Service) StartListenerOnPort(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("无效监听端口: %d（范围 1~65535）", port)
	}

	s.lm.mu.Lock()
	if s.lm.running && s.lm.port == port {
		s.lm.lastError = ""
		s.lm.mu.Unlock()
		return nil
	}
	oldSrv := s.lm.srv
	oldPort := s.lm.port
	s.lm.mu.Unlock()

	// Shut down previous server first if rebinding
	if oldSrv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = oldSrv.Shutdown(shutCtx)
		cancel()
		s.log.Info("proxy", "302 反代旧端口 :%d 已关闭，准备切换至 :%d", oldPort, port)
	}

	addr := fmt.Sprintf(":%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.lm.mu.Lock()
		s.lm.srv = nil
		s.lm.running = false
		s.lm.port = port
		s.lm.lastError = fmt.Sprintf("端口 %d 监听失败: %v", port, err)
		s.lm.mu.Unlock()
		s.log.Error("proxy", "302 直链反代端口 %s 启动失败: %v", addr, err)
		return fmt.Errorf("端口 %d 启动失败（可能已被其他程序占用）: %w", port, err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           s,
		ReadHeaderTimeout: 15 * time.Second,
	}

	s.lm.mu.Lock()
	s.lm.srv = srv
	s.lm.port = port
	s.lm.running = true
	s.lm.lastError = ""
	s.lm.mu.Unlock()

	s.log.Info("proxy", "Emby/Jellyfin 302 直链反代已监听: http://0.0.0.0%s", addr)
	go func(server *http.Server, p int) {
		if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
			s.lm.mu.Lock()
			if s.lm.srv == server {
				s.lm.running = false
				s.lm.lastError = err.Error()
			}
			s.lm.mu.Unlock()
			s.log.Error("proxy", "302 反代服务 (:%d) 异常退出: %v", p, err)
		}
	}(srv, port)

	return nil
}

// StopListener gracefully shuts down the active 302 proxy HTTP listener.
func (s *Service) StopListener() {
	s.lm.mu.Lock()
	srv := s.lm.srv
	port := s.lm.port
	s.lm.srv = nil
	s.lm.running = false
	s.lm.lastError = ""
	s.lm.mu.Unlock()

	if srv != nil {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(shutCtx)
		cancel()
		s.log.Info("proxy", "302 直链反代服务 (:%d) 已停止", port)
	}
}

// ListenerStatus returns the live running state and active port of the 302 reverse proxy.
func (s *Service) ListenerStatus() ListenerStatus {
	s.lm.mu.Lock()
	defer s.lm.mu.Unlock()
	return ListenerStatus{
		Running:   s.lm.running,
		Port:      s.lm.port,
		LastError: s.lm.lastError,
	}
}

// DetectLANIP returns the host's best non-loopback LAN IPv4 address (preferring 192.168.x.x on physical NICs)
// so browsers opened via 127.0.0.1 can display a LAN-reachable 302 playback / invite address.
func DetectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var best192, bestPriv, bestAny string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		lowerName := strings.ToLower(iface.Name)
		isVirtual := strings.Contains(lowerName, "vethernet") ||
			strings.Contains(lowerName, "wsl") ||
			strings.Contains(lowerName, "vmware") ||
			strings.Contains(lowerName, "virtualbox") ||
			strings.Contains(lowerName, "docker") ||
			strings.Contains(lowerName, "br-") ||
			strings.Contains(lowerName, "veth") ||
			strings.Contains(lowerName, "hyper-v") ||
			strings.Contains(lowerName, "tailscale") ||
			strings.Contains(lowerName, "zerotier") ||
			strings.Contains(lowerName, "hamachi") ||
			strings.Contains(lowerName, "meta") ||
			strings.Contains(lowerName, "clash") ||
			strings.Contains(lowerName, "utun") ||
			strings.Contains(lowerName, "tun")

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			v4 := ip.To4()
			if v4 == nil {
				continue
			}
			s := v4.String()
			if !isVirtual && v4[0] == 192 && v4[1] == 168 && best192 == "" {
				best192 = s
			} else if !isVirtual && (v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31)) && bestPriv == "" {
				bestPriv = s
			} else if bestAny == "" && (v4[0] == 192 && v4[1] == 168 || v4[0] == 10 || (v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31)) {
				bestAny = s
			}
		}
	}
	if best192 != "" {
		return best192
	}
	if bestPriv != "" {
		return bestPriv
	}
	return bestAny
}
