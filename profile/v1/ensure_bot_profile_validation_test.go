// Copyright 2023-2026 Ant Investor Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package profilev1_test

import (
	"testing"

	"buf.build/go/protovalidate"

	profilev1 "github.com/antinvestor/service-profile/profile/v1"
)

// TestEnsureBotProfileRequestIDRule checks the EnsureBotProfileRequest.id
// rule in the stubs generated from this repository's proto: generated ids
// and the exact legacy id synchronise_partitions are accepted, and every
// other id, including near misses of the legacy id, is refused.
func TestEnsureBotProfileRequestIDRule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id    string
		valid bool
	}{
		{id: "d86tt34pf2tddudk9q0g", valid: true},
		{id: "0123456789abcdefghij0123456789abcdefghij", valid: true},
		{id: "synchronise_partitions", valid: true},
		{id: "0123456789abcdefghi", valid: false},
		{id: "0123456789abcdefghij0123456789abcdefghijk", valid: false},
		{id: "D86TT34PF2TDDUDK9Q0G", valid: false},
		{id: "other_bot_profile_id_x", valid: false},
		{id: "synchronise_partitions2", valid: false},
		{id: "xsynchronise_partitions", valid: false},
		{id: "synchronise_partition", valid: false},
		{id: "Synchronise_partitions", valid: false},
		{id: "synchronise-partitions", valid: false},
		{id: "synchronise_partitions\n", valid: false},
		{id: "", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			t.Parallel()
			err := protovalidate.Validate(&profilev1.EnsureBotProfileRequest{
				Id: tt.id, ClientId: "svc", Name: "svc",
			})
			if tt.valid && err != nil {
				t.Fatalf("id %q refused: %v", tt.id, err)
			}
			if !tt.valid && err == nil {
				t.Fatalf("id %q accepted", tt.id)
			}
		})
	}
}
