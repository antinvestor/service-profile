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

package business

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Fuzzy token matching: a token of at least fuzzyMinLen runes may differ
// from its counterpart by one edit (a typo or a transliteration variant
// such as "Mohamed"/"Mohammed"); one of at least fuzzyWideLen by two.
const (
	fuzzyMinLen  = 4
	fuzzyWideLen = 8
	// fullTokensNeeded is how many full (non-initial) tokens two names
	// must share before they count as the same person, when the shorter
	// name has that many.
	fullTokensNeeded = 2
)

// honorifics are dropped before names are compared.
//
//nolint:gochecknoglobals // fixed lookup table
var honorifics = map[string]struct{}{
	"mr": {}, "mrs": {}, "ms": {}, "miss": {}, "dr": {}, "prof": {},
	"eng": {}, "hon": {}, "sir": {}, "madam": {}, "mx": {},
}

// NameTokens normalises a person's name into comparable tokens: case and
// diacritics folded, punctuation dropped, honorifics removed. Order is
// kept; callers that need an order-free key use NameKey.
func NameTokens(name string) []string {
	folded, _, err := transform.String(
		transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC),
		name,
	)
	if err != nil {
		folded = name
	}
	folded = strings.ToLower(folded)
	fields := strings.FieldsFunc(folded, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	tokens := make([]string, 0, len(fields))
	for _, f := range fields {
		if _, skip := honorifics[f]; skip {
			continue
		}
		tokens = append(tokens, f)
	}
	return tokens
}

// NameKey is an order-free, case- and diacritic-insensitive key for a name:
// its sorted tokens. Two names with the same key are the same string of
// name parts in any order.
func NameKey(name string) string {
	tokens := NameTokens(name)
	slices.Sort(tokens)
	return strings.Join(tokens, " ")
}

// fullTokenCount counts the tokens that are not initials.
func fullTokenCount(tokens []string) int {
	n := 0
	for _, t := range tokens {
		if len([]rune(t)) > 1 {
			n++
		}
	}
	return n
}

// NamesConsistent reports whether two names plausibly belong to the same
// person. It tolerates order ("Kamau John" / "John Kamau"), initials
// ("J. Kamau"), case, diacritics, honorifics, a missing or extra name
// ("Mary Wanjiku" / "Mary Wanjiku Otieno") and small spelling variants.
//
// The name with fewer full (non-initial) tokens is the short one. Its full
// tokens must match tokens of the other name, all of them up to
// fullTokensNeeded; each of its initials must start a remaining token of
// the other name. An empty name is consistent with anything: it carries no
// signal.
func NamesConsistent(a, b string) bool {
	ta, tb := NameTokens(a), NameTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return true
	}
	if fullTokenCount(ta) > fullTokenCount(tb) {
		ta, tb = tb, ta
	}
	used := make([]bool, len(tb))

	matched := 0
	for _, t := range ta {
		if len([]rune(t)) <= 1 {
			continue
		}
		if i := matchToken(t, tb, used); i >= 0 {
			used[i] = true
			matched++
		}
	}
	if matched < min(fullTokenCount(ta), fullTokensNeeded) {
		return false
	}
	for _, t := range ta {
		if len([]rune(t)) == 1 && !matchInitial(t, tb, used) {
			return false
		}
	}
	return true
}

// matchToken returns the index of an unused token in pool equal to t or
// within the fuzzy edit budget, or -1.
func matchToken(t string, pool []string, used []bool) int {
	for i, p := range pool {
		if !used[i] && p == t {
			return i
		}
	}
	for i, p := range pool {
		if used[i] || len([]rune(p)) <= 1 {
			continue
		}
		if withinEditBudget(t, p) {
			return i
		}
	}
	return -1
}

// matchInitial reports whether initial t starts an unused token of pool (an
// initial in pool included), marking it used.
func matchInitial(t string, pool []string, used []bool) bool {
	for i, p := range pool {
		if used[i] {
			continue
		}
		if strings.HasPrefix(p, t) {
			used[i] = true
			return true
		}
	}
	return false
}

func withinEditBudget(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	shorter := min(len(ra), len(rb))
	if shorter < fuzzyMinLen {
		return false
	}
	budget := 1
	if shorter >= fuzzyWideLen {
		budget = 2
	}
	return levenshtein(ra, rb, budget) <= budget
}

// levenshtein computes edit distance, stopping early once every cell of a
// row exceeds limit (the result is then limit+1).
func levenshtein(a, b []rune, limit int) int {
	if d := len(a) - len(b); d > limit || -d > limit {
		return limit + 1
	}
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			rowMin = min(rowMin, cur[j])
		}
		if rowMin > limit {
			return limit + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// ClusterNames groups names into sets of mutually plausible names (greedy,
// first-fit against each cluster's first member) and returns the number of
// clusters: how many distinct people the names appear to belong to.
func ClusterNames(names []string) int {
	var heads []string
	for _, n := range names {
		if len(NameTokens(n)) == 0 {
			continue
		}
		found := false
		for _, h := range heads {
			if NamesConsistent(h, n) {
				found = true
				break
			}
		}
		if !found {
			heads = append(heads, n)
		}
	}
	return len(heads)
}
