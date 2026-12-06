// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Cognitio s.r.l.

package pluginstrust

import (
	"fmt"
	"os"

	"github.com/aggrega-ai/aggrega-cli/pkg/validator/envelope"
	"go.yaml.in/yaml/v3"
)

// Load reads the trust record at path, validates it against the embedded JSON
// Schema, and returns the typed value.
//
// Return contract:
//   - A read failure, a schema-validation failure, or a typed-unmarshal failure
//     returns (nil, err).
//   - On success it returns (*Trust, nil).
//
// A record whose plugin coordinate is empty is refused as well, naming its
// position: the schema's description of the key states the coordinate's form but
// does not bound its length, so the refusal is this loader's. It is returned
// under the same envelope condition, because the document does not satisfy what
// its kind requires of a record.
//
// A schema violation is returned as the structured envelope violation the
// validating layer produced, unchanged — an *envelope.Error carrying every
// finding with its position in the file. No condition of this package's own is
// registered for it: "this document failed its kind's schema" is one condition
// with one home, and a second sentinel meaning the same thing would give a
// caller two things to match on for one failure.
//
// File absence is returned as the underlying read error, so a caller can
// recognise it with errors.Is against fs.ErrNotExist and decide what absence
// means for it. It means no resolution has recorded anything yet, which is a
// first-run state rather than a fault: the record is created by the resolution
// that first has something to record, not authored ahead of it.
func Load(path string) (*Trust, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("pluginstrust: read %s: %w", path, err)
	}

	if _, err := envelope.ValidateBytes(envelope.KindPluginsTrust, data, path); err != nil {
		return nil, err
	}

	t := &Trust{}
	if err := yaml.Unmarshal(data, t); err != nil {
		return nil, fmt.Errorf("pluginstrust: typed unmarshal %s: %w", path, err)
	}
	for i, p := range t.Plugins {
		if p.Plugin == "" {
			return nil, fmt.Errorf("%w: %s: plugins[%d].plugin is empty; a record must name the plugin's identity coordinate, as in `governance/<name>`",
				envelope.ErrEntityEnvelope(), path, i)
		}
	}
	return t, nil
}
