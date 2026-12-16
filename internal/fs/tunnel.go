package fs

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"

	"golang.org/x/crypto/ssh"
)

// TunnelKind identifies the SSH port-forwarding mode.
type TunnelKind string

const (
	TunnelLocal   TunnelKind = "L" // -L localAddr -> remoteAddr
	TunnelRemote  TunnelKind = "R" // -R remoteAddr -> localAddr
	TunnelDynamic TunnelKind = "D" // -D localAddr (SOCKS5)
)

// TunnelInfo describes an active SSH tunnel managed by SFTPManager.
type TunnelInfo struct {
	ID          string
	Profile     string
	Kind        TunnelKind
	LocalAddr   string
	RemoteAddr  string
	ActiveConns int64
	BytesTx     int64
	BytesRx     int64
}

type tunnelEntry struct {
	info   TunnelInfo
	ln     net.Listener
	cancel context.CancelFunc
	conns  atomic.Int64
	tx     atomic.Int64
	rx     atomic.Int64
}

// StartTunnel opens a local (-L), remote (-R), or dynamic SOCKS5 (-D) SSH tunnel
// over an already-connected profile's SSH client.
func (m *SFTPManager) StartTunnel(profile string, kind TunnelKind, localAddr, remoteAddr string) (TunnelInfo, error) {
	m.mu.Lock()
	sc, ok := m.conns[profile]
	if !ok || sc == nil || sc.sshClient == nil {
		m.mu.Unlock()
		return TunnelInfo{}, fmt.Errorf("profil SFTP %q non connecté", profile)
	}
	client := sc.sshClient
	if m.tunnels == nil {
		m.tunnels = make(map[string]*tunnelEntry)
	}
	m.tunnelSeq++
	id := fmt.Sprintf("T%d", m.tunnelSeq)
	m.mu.Unlock()

	if localAddr == "" && (kind == TunnelLocal || kind == TunnelDynamic) {
		return TunnelInfo{}, fmt.Errorf("adresse locale requise")
	}
	if remoteAddr == "" && (kind == TunnelLocal || kind == TunnelRemote) {
		return TunnelInfo{}, fmt.Errorf("adresse distante requise")
	}
	if kind == TunnelRemote && localAddr == "" {
		return TunnelInfo{}, fmt.Errorf("adresse locale cible requise")
	}

	var ln net.Listener
	var err error
	switch kind {
	case TunnelLocal, TunnelDynamic:
		ln, err = net.Listen("tcp", localAddr)
	case TunnelRemote:
		ln, err = client.Listen("tcp", remoteAddr)
	default:
		return TunnelInfo{}, fmt.Errorf("type de tunnel inconnu: %s", kind)
	}
	if err != nil {
		return TunnelInfo{}, err
	}

	boundAddr := ln.Addr().String()
	dispLocal := localAddr
	dispRemote := remoteAddr
	if kind == TunnelLocal || kind == TunnelDynamic {
		dispLocal = boundAddr
	}
	if kind == TunnelRemote {
		dispRemote = boundAddr
	}
	if kind == TunnelDynamic {
		dispRemote = "SOCKS5"
	}

	ctx, cancel := context.WithCancel(context.Background())
	entry := &tunnelEntry{
		info: TunnelInfo{
			ID:         id,
			Profile:    profile,
			Kind:       kind,
			LocalAddr:  dispLocal,
			RemoteAddr: dispRemote,
		},
		ln:     ln,
		cancel: cancel,
	}

	m.mu.Lock()
	m.tunnels[id] = entry
	m.mu.Unlock()

	go m.serveTunnel(ctx, entry, client, localAddr, remoteAddr)
	return entry.info, nil
}

func (m *SFTPManager) serveTunnel(ctx context.Context, entry *tunnelEntry, client *ssh.Client, localAddr, remoteAddr string) {
	defer func() {
		_ = entry.ln.Close()
		m.mu.Lock()
		delete(m.tunnels, entry.info.ID)
		m.mu.Unlock()
	}()

	for {
		c, err := entry.ln.Accept()
		if err != nil {
			return
		}
		if ctx.Err() != nil {
			_ = c.Close()
			return
		}
		go func(src net.Conn) {
			entry.conns.Add(1)
			defer entry.conns.Add(-1)
			defer src.Close()

			var dst net.Conn
			var derr error
			switch entry.info.Kind {
			case TunnelLocal:
				dst, derr = client.Dial("tcp", remoteAddr)
			case TunnelRemote:
				dst, derr = net.Dial("tcp", localAddr)
			case TunnelDynamic:
				dst, derr = handleSOCKS5Handshake(src, client)
			}
			if derr != nil || dst == nil {
				return
			}
			defer dst.Close()

			pipeBidirectional(ctx, src, dst, &entry.tx, &entry.rx)
		}(c)
	}
}

func pipeBidirectional(ctx context.Context, a, b net.Conn, tx, rx *atomic.Int64) {
	var wg sync.WaitGroup
	wg.Add(2)
	copyCount := func(dst, src net.Conn, counter *atomic.Int64) {
		defer wg.Done()
		buf := make([]byte, 32*1024)
		for {
			if ctx.Err() != nil {
				return
			}
			n, err := src.Read(buf)
			if n > 0 {
				counter.Add(int64(n))
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}
	go copyCount(b, a, tx)
	go copyCount(a, b, rx)
	wg.Wait()
}

// handleSOCKS5Handshake implements RFC 1928 SOCKS5 CONNECT (no-auth) over an SSH client.
func handleSOCKS5Handshake(conn net.Conn, client *ssh.Client) (net.Conn, error) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return nil, err
	}
	if hdr[0] != 0x05 {
		return nil, fmt.Errorf("SOCKS version %d unsupported", hdr[0])
	}
	methods := make([]byte, int(hdr[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return nil, err
	}
	// Reply: version 5, no authentication required (0x00)
	if _, err := conn.Write([]byte{0x05, 0x00}); err != nil {
		return nil, err
	}

	req := make([]byte, 4)
	if _, err := io.ReadFull(conn, req); err != nil {
		return nil, err
	}
	if req[0] != 0x05 || req[1] != 0x01 {
		_, _ = conn.Write([]byte{0x05, 0x07, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return nil, fmt.Errorf("SOCKS command %d unsupported", req[1])
	}

	var host string
	switch req[3] {
	case 0x01: // IPv4
		addr := make([]byte, 4)
		if _, err := io.ReadFull(conn, addr); err != nil {
			return nil, err
		}
		host = net.IP(addr).String()
	case 0x03: // Domain name
		ln := make([]byte, 1)
		if _, err := io.ReadFull(conn, ln); err != nil {
			return nil, err
		}
		dom := make([]byte, int(ln[0]))
		if _, err := io.ReadFull(conn, dom); err != nil {
			return nil, err
		}
		host = string(dom)
	case 0x04: // IPv6
		addr := make([]byte, 16)
		if _, err := io.ReadFull(conn, addr); err != nil {
			return nil, err
		}
		host = net.IP(addr).String()
	default:
		_, _ = conn.Write([]byte{0x05, 0x08, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return nil, fmt.Errorf("SOCKS atyp %d unsupported", req[3])
	}

	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(conn, portBuf); err != nil {
		return nil, err
	}
	port := binary.BigEndian.Uint16(portBuf)
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))

	dst, err := client.Dial("tcp", target)
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return nil, err
	}
	if _, err := conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0}); err != nil {
		_ = dst.Close()
		return nil, err
	}
	return dst, nil
}

// StopTunnel closes and removes an active tunnel by ID.
func (m *SFTPManager) StopTunnel(id string) error {
	m.mu.Lock()
	e, ok := m.tunnels[id]
	if ok {
		delete(m.tunnels, id)
	}
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("tunnel %q introuvable", id)
	}
	e.cancel()
	return e.ln.Close()
}

// StopProfileTunnels closes all tunnels associated with a profile.
func (m *SFTPManager) StopProfileTunnels(profile string) {
	m.mu.Lock()
	var toStop []*tunnelEntry
	for id, e := range m.tunnels {
		if e.info.Profile == profile {
			toStop = append(toStop, e)
			delete(m.tunnels, id)
		}
	}
	m.mu.Unlock()
	for _, e := range toStop {
		e.cancel()
		_ = e.ln.Close()
	}
}

// ListTunnels returns a snapshot of all active tunnels.
func (m *SFTPManager) ListTunnels() []TunnelInfo {
	m.mu.Lock()
	out := make([]TunnelInfo, 0, len(m.tunnels))
	for _, e := range m.tunnels {
		info := e.info
		info.ActiveConns = e.conns.Load()
		info.BytesTx = e.tx.Load()
		info.BytesRx = e.rx.Load()
		out = append(out, info)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
