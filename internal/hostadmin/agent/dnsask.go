package agent

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"strings"
	"time"
)

// DNS question types and the answer codes the panel tells apart.
const (
	typeA    = 1
	typeAAAA = 28

	dnsOK       = 0
	dnsNotFound = 3 // NXDOMAIN
)

// dnsAnswer is what a server said: its code and the addresses.
type dnsAnswer struct {
	Code  int
	Addrs []netip.Addr
}

var errDNSAnswer = errors.New("the DNS answer cannot be read")

// askDNS asks one server for one name over UDP. The system's resolver is no use here: it reads
// /etc/hosts first and hides which server answered.
func askDNS(ctx context.Context, server netip.Addr, name string, kind uint16) (dnsAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "udp", netip.AddrPortFrom(server, 53).String())
	if err != nil {
		return dnsAnswer{}, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	id := uint16(rand.Uint32())
	if _, err := conn.Write(dnsQuestion(id, name, kind)); err != nil {
		return dnsAnswer{}, err
	}
	buf := make([]byte, 1500)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return dnsAnswer{}, err
		}
		if n >= 12 && binary.BigEndian.Uint16(buf) == id {
			return readDNSAnswer(buf[:n])
		}
	}
}

func dnsQuestion(id uint16, name string, kind uint16) []byte {
	const recursionDesired, internet = 0x0100, 1
	msg := binary.BigEndian.AppendUint16(nil, id)
	for _, v := range []uint16{recursionDesired, 1, 0, 0, 0} {
		msg = binary.BigEndian.AppendUint16(msg, v)
	}
	for _, label := range strings.Split(name, ".") {
		msg = append(append(msg, byte(len(label))), label...)
	}
	msg = binary.BigEndian.AppendUint16(append(msg, 0), kind)
	return binary.BigEndian.AppendUint16(msg, internet)
}

func readDNSAnswer(msg []byte) (dnsAnswer, error) {
	answer := dnsAnswer{Code: int(msg[3] & 0x0f)}
	questions, answers := int(binary.BigEndian.Uint16(msg[4:])), int(binary.BigEndian.Uint16(msg[6:]))
	at := 12
	for range questions {
		if at = skipDNSName(msg, at) + 4; at > len(msg) {
			return dnsAnswer{}, errDNSAnswer
		}
	}
	for range answers {
		at = skipDNSName(msg, at)
		if at+10 > len(msg) {
			return dnsAnswer{}, errDNSAnswer
		}
		kind, size := binary.BigEndian.Uint16(msg[at:]), int(binary.BigEndian.Uint16(msg[at+8:]))
		at += 10
		if at+size > len(msg) {
			return dnsAnswer{}, errDNSAnswer
		}
		if kind == typeA || kind == typeAAAA {
			if a, ok := netip.AddrFromSlice(msg[at : at+size]); ok {
				answer.Addrs = append(answer.Addrs, a)
			}
		}
		at += size
	}
	return answer, nil
}

// skipDNSName returns where the name at that place ends; beyond the message when it is broken.
func skipDNSName(msg []byte, at int) int {
	for at < len(msg) {
		switch n := int(msg[at]); {
		case n == 0:
			return at + 1
		case n >= 0xc0: // the rest of the name stands elsewhere in the message
			return at + 2
		default:
			at += n + 1
		}
	}
	return len(msg) + 1
}
