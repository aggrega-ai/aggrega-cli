// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package composecore

import (
	"errors"
	"strings"
	"testing"

	"github.com/aggrega-ai/aggrega-cli/internal/compiler/renderer"
	"github.com/aggrega-ai/aggrega-cli/internal/plugincondition"
)

// portsFragment is one contributor's compose fragment holding a single service
// of the node's name that publishes the given short-form port entries.
func portsFragment(node string, ports ...string) renderer.EmittedFile {
	body := "services:\n  " + node + ":\n    image: app:1.0\n    ports:\n"
	for _, p := range ports {
		body += "      - \"" + p + "\"\n"
	}
	return renderer.EmittedFile{
		Name:         node + ".compose-fragment.yaml",
		Origin:       renderer.EmitOriginArtifactsInline,
		Body:         []byte(body),
		Intermediate: true,
	}
}

// TestAssembleRefusesTwoServicesPublishingOneHostPort proves two services that
// publish one host address, port and protocol halt the assembly under the
// output-name collision condition, naming both services and the port, and that
// publications which do not collide in Compose assemble.
func TestAssembleRefusesTwoServicesPublishingOneHostPort(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		alpha   []string
		zeta    []string
		collide bool
		want    []string
	}{
		{name: "one host port twice", alpha: []string{"8080:8080"}, zeta: []string{"8080:8080"}, collide: true,
			want: []string{`"alpha"`, `"zeta"`, "8080"}},
		{name: "same host port onto different container ports", alpha: []string{"8080:80"}, zeta: []string{"8080:9090"}, collide: true,
			want: []string{`"alpha"`, `"zeta"`, "8080"}},
		{name: "same host address and port", alpha: []string{"127.0.0.1:8080:80"}, zeta: []string{"127.0.0.1:8080:81"}, collide: true,
			want: []string{`"alpha"`, `"zeta"`, "127.0.0.1", "8080"}},
		{name: "explicit tcp against the tcp default", alpha: []string{"8080:80/tcp"}, zeta: []string{"8080:80"}, collide: true,
			want: []string{`"alpha"`, `"zeta"`, "8080"}},
		{name: "different host addresses", alpha: []string{"127.0.0.1:8080:80"}, zeta: []string{"127.0.0.2:8080:80"}},
		{name: "tcp against udp", alpha: []string{"8080:80/tcp"}, zeta: []string{"8080:80/udp"}},
		{name: "different host ports", alpha: []string{"8080:80"}, zeta: []string{"8081:80"}},
		{name: "interpolated host port written the same", alpha: []string{"${P:-8080}:80"}, zeta: []string{"${P:-8080}:81"}, collide: true,
			want: []string{`"alpha"`, `"zeta"`, "host port ${P:-8080}/tcp on all addresses"}},
		{name: "container port only publishes no fixed host port", alpha: []string{"80"}, zeta: []string{"80"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := assembleTwo(portsFragment("alpha", tc.alpha...), portsFragment("zeta", tc.zeta...))
			if !tc.collide {
				if err != nil {
					t.Fatalf("assemble refused publications that do not collide: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("assemble accepted two services publishing one host port; want a halt")
			}
			if !errors.Is(err, plugincondition.ErrPluginOutputNameCollision()) {
				t.Errorf("halt is not the output-name collision condition: %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("halt does not name %s: %s", want, err.Error())
				}
			}
		})
	}
}

// TestAssembleOneServicePublishingAPortTwiceIsNotACollision proves the check
// compares services with each other: a service listing a host port twice is no
// collision between two services.
func TestAssembleOneServicePublishingAPortTwiceIsNotACollision(t *testing.T) {
	t.Parallel()
	_, err := assembleTwo(portsFragment("alpha", "8080:80", "8080:80"), portsFragment("zeta", "9090:80"))
	if err != nil {
		t.Fatalf("assemble refused one service listing a port twice: %v", err)
	}
}
