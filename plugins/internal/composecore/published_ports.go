// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
	cerrors "github.com/aggrega-ai/aggrega-cli/pkg/errors"
)

// hostBinding is the host side of one published port: the address it is bound
// to (empty when the entry names none), the port as written, and the protocol
// (tcp when the entry names none). Compose refuses to start two services that
// hold the same hostBinding.
type hostBinding struct {
	ip, port, proto string
}

// String names the binding the way a halt reports it.
func (b hostBinding) String() string {
	addr := "all addresses"
	if b.ip != "" {
		addr = "address " + b.ip
	}
	return fmt.Sprintf("host port %s/%s on %s", b.port, b.proto, addr)
}

// maxExpandedHostRange bounds how many ports one host range expands to, so a
// malformed range is compared as written rather than expanded.
const maxExpandedHostRange = 65535

// publishedHostBindings reads the host side of one short-form `ports` entry
// ([host-ip:][host-port:]container-port[/protocol]). An entry that names no
// host port publishes no fixed host side and yields nothing. A numeric host
// range yields one binding per port; any other host text is compared as written.
func publishedHostBindings(entry string) []hostBinding {
	spec, proto, hasProto := strings.Cut(strings.TrimSpace(entry), "/")
	if !hasProto || proto == "" {
		proto = "tcp"
	}
	// Split on ':' outside a bracketed IPv6 address.
	var parts []string
	depth, start := 0, 0
	for i, r := range spec {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
		case ':':
			if depth == 0 {
				parts = append(parts, spec[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, spec[start:])

	var ip, host string
	switch len(parts) {
	case 2:
		host = parts[0]
	case 3:
		ip, host = parts[0], parts[1]
	default:
		return nil
	}
	if host == "" {
		return nil
	}
	lo, hi, isRange := strings.Cut(host, "-")
	if isRange {
		l, errL := strconv.Atoi(lo)
		h, errH := strconv.Atoi(hi)
		if errL == nil && errH == nil && l <= h && h-l < maxExpandedHostRange {
			out := make([]hostBinding, 0, h-l+1)
			for p := l; p <= h; p++ {
				out = append(out, hostBinding{ip: ip, port: strconv.Itoa(p), proto: proto})
			}
			return out
		}
	}
	return []hostBinding{{ip: ip, port: host, proto: proto}}
}

// checkPublishedPortCollisions halts the assembly when two services of the
// merged file publish the same host address, port and protocol, which Compose
// cannot start. It reads only the `ports` entries the merged services hold,
// compares strings the author wrote, and judges no meaning of a port number.
// Services are walked in name order and entries as written, so the message is a
// function of the document alone. One service listing a binding twice is not a
// collision between services.
func checkPublishedPortCollisions(services map[string]Service) error {
	names := make([]string, 0, len(services))
	for name := range services {
		names = append(names, name)
	}
	sort.Strings(names)

	var order []hostBinding
	holders := map[hostBinding][]string{}
	for _, name := range names {
		for _, entry := range services[name].Ports {
			for _, b := range publishedHostBindings(entry) {
				held := holders[b]
				if len(held) == 0 {
					order = append(order, b)
				}
				if len(held) == 0 || held[len(held)-1] != name {
					holders[b] = append(held, name)
				}
			}
		}
	}

	var parts []string
	for _, b := range order {
		if len(holders[b]) < 2 {
			continue
		}
		quoted := make([]string, len(holders[b]))
		for i, n := range holders[b] {
			quoted[i] = fmt.Sprintf("%q", n)
		}
		parts = append(parts, fmt.Sprintf("%s is published by services %s", b, strings.Join(quoted, " and ")))
	}
	if len(parts) == 0 {
		return nil
	}
	return cerrors.Wrap(plugincondition.ErrPluginOutputNameCollision(),
		cerrors.TranslationError, cerrors.SourceLocation{},
		fmt.Sprintf("compose AssembleBoundary: published host-port collisions across services: %s; Compose cannot start two services on one host address, port and protocol — change the host port of one of them, or publish only the container port", strings.Join(parts, "; ")))
}
