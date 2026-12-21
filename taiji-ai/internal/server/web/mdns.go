package web

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
)

const (
	mdnsMulticastAddr = "224.0.0.251:5353"
	mdnsServiceType   = "_taiji._tcp.local."
	mdnsServicesMeta  = "_services._dns-sd._udp.local."
)

// MDNSConfig configures LAN DNS-SD advertisement for Android NsdManager discovery.
type MDNSConfig struct {
	InstanceName string
	HostName     string
	Port         int
	IP           net.IP
	ServerID     string
	ServerName   string
}

func (c MDNSConfig) instanceFQDN() string {
	inst := sanitizeMDNSLabel(c.InstanceName)
	if inst == "" {
		inst = "Taiji"
	}
	return inst + "." + mdnsServiceType
}

func (c MDNSConfig) hostFQDN() string {
	host := sanitizeMDNSLabel(c.HostName)
	if host == "" {
		host = "taiji-host"
	}
	return host + ".local."
}

// MDNSAdvertiser responds to mDNS queries for _taiji._tcp.local. on the LAN.
type MDNSAdvertiser struct {
	cfg      MDNSConfig
	conn     *net.UDPConn
	mcastDst *net.UDPAddr
	stopOnce sync.Once
	done     chan struct{}
}

// StartMDNS starts a lightweight zero-dependency mDNS responder for LAN discovery.
func StartMDNS(cfg MDNSConfig) (*MDNSAdvertiser, error) {
	ip4 := cfg.IP.To4()
	if ip4 == nil || cfg.Port <= 0 {
		return nil, fmt.Errorf("mdns requires valid IPv4 and port")
	}
	cfg.IP = ip4

	dst, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, dst)
	if err != nil {
		return nil, err
	}

	adv := &MDNSAdvertiser{
		cfg:      cfg,
		conn:     conn,
		mcastDst: dst,
		done:     make(chan struct{}),
	}

	// Send initial unsolicited announcement so waiting phones discover immediately.
	announce := buildMDNSResponse(cfg, 0, 120)
	_, _ = conn.WriteToUDP(announce, dst)

	go adv.serve()
	return adv, nil
}

// Close sends a goodbye packet (TTL=0) and stops the mDNS responder.
func (a *MDNSAdvertiser) Close() {
	if a == nil {
		return
	}
	a.stopOnce.Do(func() {
		goodbye := buildMDNSResponse(a.cfg, 0, 0)
		_, _ = a.conn.WriteToUDP(goodbye, a.mcastDst)
		_ = a.conn.Close()
		<-a.done
	})
}

func (a *MDNSAdvertiser) serve() {
	defer close(a.done)
	buf := make([]byte, 2048)
	instFQDN := a.cfg.instanceFQDN()
	hostFQDN := a.cfg.hostFQDN()
	for {
		n, _, err := a.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < 12 {
			continue
		}
		if isTaijiMDNSQuery(buf[:n], instFQDN, hostFQDN) {
			resp := buildMDNSResponse(a.cfg, 0, 120)
			_, _ = a.conn.WriteToUDP(resp, a.mcastDst)
		}
	}
}

func buildMDNSResponse(cfg MDNSConfig, queryID uint16, ttl uint32) []byte {
	var buf bytes.Buffer
	// Header: ID, Flags=0x8400 (QR=1, AA=1), QDCOUNT=0, ANCOUNT=4, NS=0, AR=0
	_ = binary.Write(&buf, binary.BigEndian, queryID)
	_ = binary.Write(&buf, binary.BigEndian, uint16(0x8400))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	_ = binary.Write(&buf, binary.BigEndian, uint16(4))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))

	instFQDN := cfg.instanceFQDN()
	hostFQDN := cfg.hostFQDN()

	// 1. PTR: _taiji._tcp.local. -> <inst>._taiji._tcp.local.
	var ptrData bytes.Buffer
	writeDNSName(&ptrData, instFQDN)
	writeDNSRecord(&buf, mdnsServiceType, 12, 0x0001, ttl, ptrData.Bytes())

	// 2. SRV: <inst>._taiji._tcp.local. -> 0 0 <port> <host>.local.
	var srvData bytes.Buffer
	_ = binary.Write(&srvData, binary.BigEndian, uint16(0))
	_ = binary.Write(&srvData, binary.BigEndian, uint16(0))
	_ = binary.Write(&srvData, binary.BigEndian, uint16(cfg.Port))
	writeDNSName(&srvData, hostFQDN)
	writeDNSRecord(&buf, instFQDN, 33, 0x8001, ttl, srvData.Bytes())

	// 3. TXT: v=1, server_id=..., name=...
	var txtData bytes.Buffer
	writeDNSTXTString(&txtData, "v=1")
	if strings.TrimSpace(cfg.ServerID) != "" {
		writeDNSTXTString(&txtData, "server_id="+cfg.ServerID)
	}
	if strings.TrimSpace(cfg.ServerName) != "" {
		writeDNSTXTString(&txtData, "name="+cfg.ServerName)
	}
	writeDNSRecord(&buf, instFQDN, 16, 0x8001, ttl, txtData.Bytes())

	// 4. A: <host>.local. -> IPv4
	ip4 := cfg.IP.To4()
	if ip4 == nil {
		ip4 = net.IPv4(127, 0, 0, 1).To4()
	}
	writeDNSRecord(&buf, hostFQDN, 1, 0x8001, ttl, ip4)

	return buf.Bytes()
}

func isTaijiMDNSQuery(pkt []byte, instanceFQDN, hostFQDN string) bool {
	if len(pkt) < 12 {
		return false
	}
	flags := binary.BigEndian.Uint16(pkt[2:4])
	if flags&0x8000 != 0 {
		// Response packet, not a query.
		return false
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	offset := 12
	for i := 0; i < qdCount && offset < len(pkt); i++ {
		name, next, ok := readDNSName(pkt, offset)
		if !ok || next+4 > len(pkt) {
			return false
		}
		offset = next + 4 // skip QTYPE + QCLASS
		lower := strings.ToLower(name)
		if lower == mdnsServiceType ||
			lower == mdnsServicesMeta ||
			lower == strings.ToLower(instanceFQDN) ||
			lower == strings.ToLower(hostFQDN) {
			return true
		}
	}
	return false
}

func writeDNSRecord(buf *bytes.Buffer, name string, rrType, class uint16, ttl uint32, rdata []byte) {
	writeDNSName(buf, name)
	_ = binary.Write(buf, binary.BigEndian, rrType)
	_ = binary.Write(buf, binary.BigEndian, class)
	_ = binary.Write(buf, binary.BigEndian, ttl)
	_ = binary.Write(buf, binary.BigEndian, uint16(len(rdata)))
	buf.Write(rdata)
}

func writeDNSName(buf *bytes.Buffer, fqdn string) {
	trimmed := strings.TrimSuffix(fqdn, ".")
	for _, label := range strings.Split(trimmed, ".") {
		if len(label) == 0 {
			continue
		}
		if len(label) > 63 {
			label = label[:63]
		}
		buf.WriteByte(byte(len(label)))
		buf.WriteString(label)
	}
	buf.WriteByte(0)
}

func writeDNSTXTString(buf *bytes.Buffer, s string) {
	if len(s) > 255 {
		s = s[:255]
	}
	buf.WriteByte(byte(len(s)))
	buf.WriteString(s)
}

func readDNSName(pkt []byte, offset int) (string, int, bool) {
	var labels []string
	jumped := false
	endOffset := offset
	for steps := 0; steps < 64 && offset < len(pkt); steps++ {
		b := pkt[offset]
		if b == 0 {
			if !jumped {
				endOffset = offset + 1
			}
			return strings.Join(labels, ".") + ".", endOffset, true
		}
		if b&0xc0 == 0xc0 {
			if offset+1 >= len(pkt) {
				return "", 0, false
			}
			ptr := int(b&0x3f)<<8 | int(pkt[offset+1])
			if ptr >= len(pkt) {
				return "", 0, false
			}
			if !jumped {
				endOffset = offset + 2
				jumped = true
			}
			offset = ptr
			continue
		}
		l := int(b)
		offset++
		if offset+l > len(pkt) {
			return "", 0, false
		}
		labels = append(labels, string(pkt[offset:offset+l]))
		offset += l
	}
	return "", 0, false
}

func sanitizeMDNSLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}
