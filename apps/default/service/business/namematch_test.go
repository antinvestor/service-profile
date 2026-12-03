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

package business_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/service/business"
)

func TestNameKey_FoldsCaseDiacriticsOrderAndHonorifics(t *testing.T) {
	tests := []struct {
		name string
		a, b string
	}{
		{"order", "John Kamau", "KAMAU JOHN"},
		{"diacritics", "José Müller", "jose muller"},
		{"punctuation", "O'Brien-Smith, Anne", "anne o brien smith"},
		{"honorific", "Dr. Amina Yusuf", "Amina Yusuf"},
		{"whitespace", "  Amina   Yusuf ", "Amina Yusuf"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, business.NameKey(tc.a), business.NameKey(tc.b))
		})
	}
}

func TestNamesConsistent(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical", "John Kamau", "John Kamau", true},
		{"reordered upper case", "John Kamau", "KAMAU JOHN", true},
		{"initial for first name", "J. Kamau", "John Kamau", true},
		{"initials only", "J K", "John Kamau", true},
		{"extra middle name", "John Kamau", "John Mwangi Kamau", true},
		{"married name added", "Mary Wanjiku", "Mary Wanjiku Otieno", true},
		{"first name only (M-Pesa)", "JOHN", "John Kamau", true},
		{"diacritics", "Zoë Ndlovu", "Zoe Ndlovu", true},
		{"one-letter typo", "Mohamed Ali", "Mohammed Ali", true},
		{"honorific", "Dr John Kamau", "John Kamau", true},
		{"empty carries no signal", "", "John Kamau", true},
		{"three names two shared", "John Kamau Peter", "John Kamau Mwangi", true},
		{"sibling shares surname", "Peter Kamau", "John Kamau", false},
		{"different person", "Grace Achieng", "John Kamau", false},
		{"initial mismatch", "P. Kamau", "John Kamau", false},
		{"first name only differs", "PETER", "John Kamau", false},
		{"short tokens are not fuzzed", "Ann Lee", "Ana Lee", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, business.NamesConsistent(tc.a, tc.b), "%q vs %q", tc.a, tc.b)
			require.Equal(t, tc.want, business.NamesConsistent(tc.b, tc.a), "symmetry: %q vs %q", tc.b, tc.a)
		})
	}
}

func TestClusterNames(t *testing.T) {
	tests := []struct {
		name  string
		names []string
		want  int
	}{
		{"none", nil, 0},
		{"same person variants", []string{"John Kamau", "J Kamau", "KAMAU JOHN", "John Mwangi Kamau"}, 1},
		{"two people", []string{"John Kamau", "Grace Achieng", "J. Kamau"}, 2},
		{"three people", []string{"John Kamau", "Grace Achieng", "Peter Otieno"}, 3},
		{"blank names ignored", []string{"", "  ", "John Kamau"}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, business.ClusterNames(tc.names))
		})
	}
}
