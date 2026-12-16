package manage

import (
	"encoding/binary"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// Count IP lengths on one external interface. The socket receives only frames
// to/from the selected peer, with a small header buffer. No packets are saved.
type trafficFilter struct {
	peer                      net.IP
	mtu, control, batch, port int
	gre                       bool
}

type packetTrafficCounter struct {
	trafficFilter
	fd           int
	rx, tx       atomic.Int64
	invalid      atomic.Bool
	done, closed chan struct{}
}

// Resolve the local address the kernel chose for this peer without sending data.
func trafficDevice(peer net.IP) (*net.Interface, error) {
	conn, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: peer, Port: 1})
	if err != nil {
		return nil, err
	}
	local := conn.LocalAddr().(*net.UDPAddr).IP
	conn.Close()
	devices, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, dev := range devices {
		if len(dev.HardwareAddr) != 6 || dev.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := dev.Addrs()
		for _, a := range addrs {
			if ip, _, e := net.ParseCIDR(a.String()); e == nil && ip.Equal(local) {
				return &dev, nil
			}
		}
	}
	return nil, errors.New("no Ethernet interface for this peer")
}

func trafficBPF(peer net.IP) ([]bpf.Instruction, error) {
	src, typ := 26, uint32(unix.ETH_P_IP)
	if ip := peer.To4(); ip != nil {
		peer = ip
	} else {
		peer = peer.To16()
		src, typ = 22, unix.ETH_P_IPV6
	}
	if peer == nil {
		return nil, errors.New("invalid peer IP")
	}
	// A failed source comparison jumps to the destination comparison.
	n := len(peer) / 4
	ins := []bpf.Instruction{bpf.LoadAbsolute{Off: 12, Size: 2}, bpf.JumpIf{Cond: bpf.JumpEqual, Val: typ, SkipFalse: uint8(4*n + 2)}}
	for side := 0; side < 2; side++ {
		for i := 0; i < n; i++ {
			skip := 2*(n-i-1) + 1
			ins = append(ins, bpf.LoadAbsolute{Off: uint32(src + side*len(peer) + i*4), Size: 4}, bpf.JumpIf{Cond: bpf.JumpEqual, Val: binary.BigEndian.Uint32(peer[i*4:]), SkipFalse: uint8(skip)})
		}
		ins = append(ins, bpf.RetConstant{Val: 65535})
	}
	return append(ins, bpf.RetConstant{Val: 0}), nil
}

func openTrafficCounter(addr string, coord, batch int, t *connTestCase) (trafficCounter, error) {
	peer := net.ParseIP(addr)
	filter, err := trafficBPF(peer)
	if err != nil {
		return nil, err
	}
	dev, err := trafficDevice(peer)
	if err != nil {
		return nil, err
	}
	return startTrafficCounter(dev, peer, filter, coord, batch, t)
}

func startTrafficCounter(dev *net.Interface, peer net.IP, filter []bpf.Instruction, coord, batch int, t *connTestCase) (trafficCounter, error) {
	raw, err := bpf.Assemble(filter)
	if err != nil {
		return nil, err
	}
	rules := make([]unix.SockFilter, len(raw))
	for i, r := range raw {
		rules[i] = unix.SockFilter{Code: r.Op, Jt: r.Jt, Jf: r.Jf, K: r.K}
	}
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (trafficCounter, error) { unix.Close(fd); return nil, e }
	if err = unix.SetsockoptInt(fd, unix.SOL_PACKET, unix.PACKET_VNET_HDR, 1); err != nil {
		return fail(err)
	}
	if err = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, 4<<20); err != nil {
		_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	}
	if err = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 30000}); err != nil {
		return fail(err)
	}
	if err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(rules)), Filter: &rules[0]}); err != nil {
		return fail(err)
	}
	var protocol [2]byte
	binary.BigEndian.PutUint16(protocol[:], unix.ETH_P_ALL)
	if err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: binary.NativeEndian.Uint16(protocol[:]), Ifindex: dev.Index}); err != nil {
		return fail(err)
	}
	f := trafficFilter{peer: peer, mtu: dev.MTU, control: coord, batch: batch}
	// Restrict port-based cases to the temporary listener where known. Raw
	// carriers and helpers can negotiate multiple flows, so also check idle
	// traffic before every trial. Never count either coordinator or SSH.
	port := t.link.Port
	if t.kind == "direct" {
		if _, p, e := net.SplitHostPort(t.l3.Addr); e == nil {
			port = p
		}
	}
	if t.extra && t.traffic != nil {
		port = t.traffic.extraPort
	}
	f.port, _ = strconv.Atoi(port)
	f.gre = t.tr == "gre" || t.tr == "gretap" || strings.TrimPrefix(t.tr, ctOmniPrefix) == "gre"
	m := &packetTrafficCounter{trafficFilter: f, fd: fd, done: make(chan struct{}), closed: make(chan struct{})}
	go m.capture()
	return m, nil
}

func (m *packetTrafficCounter) capture() {
	defer close(m.closed)
	var data [192]byte
	for {
		select {
		case <-m.done:
			return
		default:
		}
		n, _, err := unix.Recvfrom(m.fd, data[:], 0)
		if err == unix.EAGAIN || err == unix.EINTR {
			continue
		}
		if err != nil {
			m.invalid.Store(true)
			return
		}
		rx, tx, ok := m.count(data[:n])
		if !ok {
			m.invalid.Store(true)
		}
		if rx != 0 {
			m.rx.Add(rx)
		}
		if tx != 0 {
			m.tx.Add(tx)
		}
	}
}

func (m *packetTrafficCounter) close() {
	close(m.done)
	<-m.closed
	unix.Close(m.fd)
}

func (m *packetTrafficCounter) read() (int64, int64, error) {
	stats, e := unix.GetsockoptTpacketStats(m.fd, unix.SOL_PACKET, unix.PACKET_STATISTICS)
	if e != nil {
		return 0, 0, e
	}
	if stats.Drops != 0 {
		return 0, 0, errors.New("packet capture dropped frames, retry when idle")
	}
	if m.invalid.Load() {
		return 0, 0, errors.New("unknown packet or segmentation size")
	}
	return m.rx.Swap(0), m.tx.Swap(0), nil
}

func (f trafficFilter) count(b []byte) (int64, int64, bool) {
	// virtio_net_hdr + Ethernet + IP. Offloaded frames have one visible
	// header and a GSO payload size. Add the replicated headers on the wire.
	if len(b) < 44 {
		return 0, 0, false
	}
	ip := b[24:]
	var src, dst net.IP
	var h, size int
	var proto byte
	switch ip[0] >> 4 {
	case 4:
		src, dst = ip[12:16], ip[16:20]
		h, size, proto = int(ip[0]&15)*4, int(binary.BigEndian.Uint16(ip[2:])), ip[9]
		if binary.BigEndian.Uint16(ip[6:])&0x1fff != 0 {
			proto = 0
		}
	case 6:
		if len(ip) < 40 {
			return 0, 0, false
		}
		src, dst = ip[8:24], ip[24:40]
		h, size, proto = 40, 40+int(binary.BigEndian.Uint16(ip[4:])), ip[6]
	default:
		return 0, 0, false
	}
	if h < 20 || size < h || len(ip) < h {
		return 0, 0, false
	}
	if !src.Equal(f.peer) && !dst.Equal(f.peer) {
		return 0, 0, true
	}
	if f.gre && proto != 47 && proto != 0 {
		return 0, 0, true
	}
	if proto == 6 || proto == 17 {
		if len(ip) < h+4 || size < h+4 {
			return 0, 0, false
		}
		a, b := int(binary.BigEndian.Uint16(ip[h:])), int(binary.BigEndian.Uint16(ip[h+2:]))
		for _, p := range []int{22, f.control, f.batch} {
			if p > 0 && (a == p || b == p) {
				return 0, 0, true
			}
		}
		if f.port > 0 && a != f.port && b != f.port {
			return 0, 0, true
		}
	}
	if size > f.mtu {
		g := int(binary.NativeEndian.Uint16(b[4:]))
		header := int(binary.NativeEndian.Uint16(b[2:])) - 14
		if proto == 6 && len(ip) > h+12 {
			tcp := int(ip[h+12]>>4) * 4
			if tcp < 20 {
				return 0, 0, false
			}
			header = h + tcp
		} else if proto == 17 {
			header = h + 8
		}
		if g <= 0 || header < h || header >= size || header+g > f.mtu {
			return 0, 0, false
		}
		size += ((size - header - 1) / g) * header
	}
	if src.Equal(f.peer) {
		return int64(size), 0, true
	}
	return 0, int64(size), true
}
