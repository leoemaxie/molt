/**
 * Copyright (c) Emmanuel Lafenwa.
 *
 * This source code is licensed under the MIT license found in the
 * LICENSE file in the root directory of this source tree.
 */

package peer

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strconv"
	"time"
)

// DiscoveryPort is the UDP port a sharing computer answers on.
const DiscoveryPort = 47653

const probe = "MOLT?1"

type announcement struct {
	Molt int    `json:"molt"`
	Name string `json:"name"`
	Port int    `json:"port"`
}

// announce answers probes from other computers on the network until ctx
// ends. It says only the computer's name and the transfer port; the pairing
// code is never sent, so finding a computer proves nothing and grants nothing.
func announce(ctx context.Context, udpPort int, name string, tcpPort int) error {
	pc, err := net.ListenPacket("udp4", ":"+strconv.Itoa(udpPort))
	if err != nil {
		return err
	}

	go func() { <-ctx.Done(); _ = pc.Close() }()

	reply, _ := json.Marshal(announcement{Molt: 1, Name: name, Port: tcpPort})

	buf := make([]byte, 64)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil //nolint:nilerr // the listener was closed on purpose
			}

			return err
		}

		if string(buf[:n]) == probe {
			_, _ = pc.WriteTo(reply, from)
		}
	}
}

// Found is a computer that is sharing.
type Found struct {
	Name string `json:"name"`
	Addr string `json:"address"` // host:port, ready for Dial
}

// DiscoverOptions control a search. The zero value searches this network.
type DiscoverOptions struct {
	Port    int           // UDP port to probe; default DiscoveryPort
	Targets []string      // addresses to probe; default every broadcast address of this computer
	Wait    time.Duration // how long to listen; default 1.5 seconds
}

// broadcastTargets lists the broadcast address of every private network this
// computer is on, plus the general one.
func broadcastTargets() []string {
	out := []string{"255.255.255.255"}

	addrs, _ := net.InterfaceAddrs()
	for _, ad := range addrs {
		n, ok := ad.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}

		ip, mask := n.IP.To4(), n.Mask
		if len(mask) == 16 {
			mask = mask[12:]
		}

		b := make(net.IP, 4)
		for i := range b {
			b[i] = ip[i] | ^mask[i]
		}

		if s := b.String(); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	return out
}

// Discover looks for computers that are sharing on the local network.
func Discover(ctx context.Context, opts DiscoverOptions) ([]Found, error) {
	if opts.Port == 0 {
		opts.Port = DiscoveryPort
	}

	if opts.Wait == 0 {
		opts.Wait = 1500 * time.Millisecond
	}

	if len(opts.Targets) == 0 {
		opts.Targets = broadcastTargets()
	}

	pc, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil, err
	}
	defer pc.Close()

	sent := 0

	for _, t := range opts.Targets {
		ua, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(t, strconv.Itoa(opts.Port)))
		if err != nil {
			continue
		}

		if _, err := pc.WriteTo([]byte(probe), ua); err == nil {
			sent++
		}
	}

	if sent == 0 {
		return nil, errors.New("could not send on any network; check that this computer is connected")
	}

	deadline := time.Now().Add(opts.Wait)
	_ = pc.SetReadDeadline(deadline)

	go func() { <-ctx.Done(); _ = pc.SetReadDeadline(time.Now()) }()

	var out []Found

	buf := make([]byte, 512)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}

		var a announcement
		if json.Unmarshal(buf[:n], &a) != nil || a.Molt != 1 || a.Port <= 0 || a.Port > 65535 {
			continue
		}

		ua, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}

		addr := net.JoinHostPort(ua.IP.String(), strconv.Itoa(a.Port))
		if !slices.ContainsFunc(out, func(f Found) bool { return f.Addr == addr }) {
			out = append(out, Found{Name: a.Name, Addr: addr})
		}
	}

	return out, ctx.Err()
}
