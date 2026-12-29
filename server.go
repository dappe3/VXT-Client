package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const serverHost = "play.vxtcete.xyz"
const serverName = "VXT SMP"
const protocol = 774

var be = binary.BigEndian
var badList = errors.New("servers.dat okunamadı. Mevcut liste korunuyor.")

// Server lists use big-endian uncompressed NBT. Leave unknown tags, custom
// names, icons and other servers byte-for-byte intact. Bound all reads.
type nbt struct {
	b   []byte
	pos int
	err bool
}

func (n *nbt) take(k int) []byte {
	if n.err || k < 0 || k > len(n.b)-n.pos {
		n.err = true
		return nil
	}
	a := n.b[n.pos : n.pos+k]
	n.pos += k
	return a
}
func (n *nbt) num(k int) int {
	a := n.take(k)
	if n.err {
		return 0
	}
	switch k {
	case 1:
		return int(a[0])
	case 2:
		return int(be.Uint16(a))
	default:
		return int(be.Uint32(a))
	}
}
func (n *nbt) str() string { return string(n.take(n.num(2))) }
func (n *nbt) skip(t, depth int) {
	if depth > 48 || n.err {
		n.err = true
		return
	}
	switch t {
	case 1, 2, 3, 4, 5, 6:
		n.take([]int{0, 1, 2, 4, 8, 4, 8}[t])
	case 7, 11, 12:
		width := 1
		if t == 11 {
			width = 4
		}
		if t == 12 {
			width = 8
		}
		n.take(n.num(4) * width)
	case 8:
		n.take(n.num(2))
	case 9:
		tag, count := n.num(1), n.num(4)
		if count > 1000000 {
			n.err = true
			return
		}
		for i := 0; i < count && !n.err; i++ {
			n.skip(tag, depth+1)
		}
	case 10:
		for !n.err {
			tag := n.num(1)
			if tag == 0 {
				break
			}
			n.str()
			n.skip(tag, depth+1)
		}
	default:
		n.err = true
	}
}
func nbtText(b *bytes.Buffer, s string) { binary.Write(b, be, uint16(len(s))); b.WriteString(s) }
func serverRecord() []byte {
	var b bytes.Buffer
	for _, p := range [][2]string{{"name", serverName}, {"ip", serverHost}} {
		b.WriteByte(8)
		nbtText(&b, p[0])
		nbtText(&b, p[1])
	}
	b.WriteByte(1)
	nbtText(&b, "hidden")
	b.WriteByte(0)
	b.WriteByte(0)
	return b.Bytes()
}
func withServer(data []byte) ([]byte, error) {
	n := nbt{b: data}
	if n.num(1) != 10 {
		return nil, badList
	}
	n.str()
	start, count, match, hidden := -1, 0, false, -1
	for !n.err {
		t := n.num(1)
		if t == 0 {
			break
		}
		key := n.str()
		if key != "servers" {
			n.skip(t, 0)
			continue
		}
		if t != 9 || start >= 0 {
			return nil, badList
		}
		kind := n.num(1)
		count = n.num(4)
		start = n.pos
		if (kind != 10 && !(kind == 0 && count == 0)) || count > 100000 {
			return nil, badList
		}
		for i := 0; i < count && !n.err; i++ {
			addr := ""
			h := -1
			for !n.err {
				v := n.num(1)
				if v == 0 {
					break
				}
				field := n.str()
				if v == 8 && field == "ip" {
					addr = strings.ToLower(strings.TrimSpace(n.str()))
					continue
				}
				if v == 1 && field == "hidden" {
					h = n.pos
				}
				n.skip(v, 0)
			}
			if (addr == serverHost || addr == serverHost+":25565") && !match {
				match = true
				hidden = h
			}
		}
	}
	if n.err || n.pos != len(data) || start < 0 {
		return nil, badList
	}
	if match {
		if hidden >= 0 && data[hidden] != 0 {
			out := bytes.Clone(data)
			out[hidden] = 0
			return out, nil
		}
		return data, nil
	}
	out := bytes.Clone(data[:start])
	out[start-5] = 10
	be.PutUint32(out[start-4:], uint32(count+1))
	out = append(out, serverRecord()...)
	return append(out, data[start:]...), nil
}
func ensureServer(dir string) error {
	path := filepath.Join(dir, "servers.dat")
	st, err := os.Stat(path)
	if err == nil && st.Size() > 16<<20 {
		return badList
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var old []byte
	if st == nil {
		old = []byte("\x0a\x00\x00\x09\x00\x07servers\x0a\x00\x00\x00\x00\x00")
	} else {
		old, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	}
	out, err := withServer(old)
	if err != nil {
		return err
	}
	if bytes.Equal(old, out) {
		return nil
	}
	if st != nil {
		if err = atomicWrite(path+".vxt.bak", old); err != nil {
			return err
		}
	}
	return atomicWrite(path, out)
}

type ServerStatus struct {
	Online   bool
	Checking bool
	Known    bool
	Players  int
	Capacity int
	Ping     int64
	Version  string
}

func putVar(b *bytes.Buffer, x int) {
	for x >= 128 {
		b.WriteByte(byte(x&127) | 128)
		x >>= 7
	}
	b.WriteByte(byte(x))
}
func getVar(r io.ByteReader) (int, error) {
	v := 0
	for s := 0; s < 35; s += 7 {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v |= int(b&127) << s
		if b < 128 {
			return v, nil
		}
	}
	return 0, errors.New("geçersiz paket")
}
func statusHandshake(c net.Conn, port int) (ServerStatus, error) {
	var payload, packet bytes.Buffer
	payload.WriteByte(0)
	putVar(&payload, protocol)
	putVar(&payload, len(serverHost))
	payload.WriteString(serverHost)
	binary.Write(&payload, be, uint16(port))
	payload.WriteByte(1)
	putVar(&packet, payload.Len())
	packet.Write(payload.Bytes())
	packet.Write([]byte{1, 0})
	start := time.Now()
	if _, err := c.Write(packet.Bytes()); err != nil {
		return ServerStatus{}, err
	}
	r := bufio.NewReader(c)
	size, err := getVar(r)
	if err != nil || size < 3 || size > 2<<20 {
		return ServerStatus{}, errors.New("yanıt yok")
	}
	buf := make([]byte, size)
	if _, err = io.ReadFull(r, buf); err != nil {
		return ServerStatus{}, err
	}
	p := bytes.NewReader(buf)
	id, err := getVar(p)
	if err != nil || id != 0 {
		return ServerStatus{}, errors.New("paket türü")
	}
	l, err := getVar(p)
	if err != nil || l != p.Len() {
		return ServerStatus{}, errors.New("paket uzunluğu")
	}
	var s struct {
		Players *struct{ Online, Max int }
		Version struct{ Name string }
	}
	if err = json.Unmarshal(buf[size-l:], &s); err != nil {
		return ServerStatus{}, err
	}
	ms := time.Since(start).Milliseconds()
	// Minecraft's ping and pong are sent after the server status packet.
	ping := []byte{9, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	be.PutUint64(ping[2:], uint64(time.Now().UnixMilli()))
	c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	start = time.Now()
	if _, err = c.Write(ping); err == nil {
		pong := make([]byte, len(ping))
		if _, err = io.ReadFull(r, pong); err == nil && bytes.Equal(pong, ping) {
			ms = time.Since(start).Milliseconds()
		}
	}
	out := ServerStatus{Online: true, Ping: max(1, ms), Version: strings.Join(strings.Fields(s.Version.Name), " ")}
	if len(out.Version) > 80 {
		out.Version = ""
	}
	if s.Players != nil {
		out.Known = true
		out.Players = s.Players.Online
		out.Capacity = s.Players.Max
	}
	return out, nil
}
func queryServer() (ServerStatus, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	target, port := serverHost, 25565
	resolver, done := context.WithTimeout(ctx, 2*time.Second)
	_, records, err := net.DefaultResolver.LookupSRV(resolver, "minecraft", "tcp", serverHost)
	done()
	if err == nil && len(records) > 0 && records[0].Port > 0 {
		target = strings.TrimSuffix(records[0].Target, ".")
		port = int(records[0].Port)
	}
	dialer := net.Dialer{}
	c, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(target, strconv.Itoa(port)))
	if err != nil {
		return ServerStatus{}, fmt.Errorf("sunucuya ulaşılamadı: %w", err)
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	return statusHandshake(c, port)
}
