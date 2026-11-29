package engine

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// DropPageOnlyValues removes extracted values that appear in this turn's
// page context but nowhere in the subject's own evidence (prior and seed
// fields, documents, structured answers, transcript, latest message). Page
// context describes what the subject is looking at, so a value found only
// there was lifted from the page, not stated by the subject. List values
// are filtered element by element.
func DropPageOnlyValues(extracted, prior Fields, ev Evidence, latest string) Fields {
	if len(extracted) == 0 || len(ev.Context) == 0 {
		return extracted
	}
	var page strings.Builder
	for _, d := range ev.Context {
		page.WriteString(d.Text)
		page.WriteByte('\n')
	}
	pageText := normalizeForMatch(page.String())

	var subject strings.Builder
	subject.WriteString(BuildUserCorpus(ev, latest))
	for _, f := range []Fields{prior, ev.SeedFields} {
		if raw, err := json.Marshal(f); err == nil {
			subject.WriteByte('\n')
			subject.Write(raw)
		}
	}
	subjectText := normalizeForMatch(subject.String())

	pageOnly := func(v any) bool {
		forms := valueForms(v)
		if len(forms) == 0 {
			return false
		}
		inPage := false
		for _, f := range forms {
			if strings.Contains(subjectText, f) {
				return false
			}
			if strings.Contains(pageText, f) {
				inPage = true
			}
		}
		return inPage
	}

	out := Fields{}
	for k, v := range extracted {
		switch list := v.(type) {
		case []any:
			kept := make([]any, 0, len(list))
			for _, item := range list {
				if !pageOnly(item) {
					kept = append(kept, item)
				}
			}
			if len(kept) > 0 {
				out[k] = kept
			}
		case []string:
			kept := make([]string, 0, len(list))
			for _, item := range list {
				if !pageOnly(item) {
					kept = append(kept, item)
				}
			}
			if len(kept) > 0 {
				out[k] = kept
			}
		default:
			if !pageOnly(v) {
				out[k] = v
			}
		}
	}
	return out
}

// normalizeForMatch lower-cases, turns punctuation into spaces and drops
// digit-group separators, padded with spaces for whole-word matching.
func normalizeForMatch(s string) string {
	var b strings.Builder
	b.WriteByte(' ')
	runes := []rune(strings.ToLower(s))
	for i, r := range runes {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == ',' && i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]):
			// 150,000 → 150000
		default:
			b.WriteByte(' ')
		}
	}
	b.WriteByte(' ')
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}

// valueForms returns the whole-word forms a value can take in text.
func valueForms(v any) []string {
	var raw []string
	switch x := v.(type) {
	case string:
		raw = append(raw, x)
	case json.Number:
		raw = append(raw, x.String())
	case float64:
		raw = append(raw, strconv.FormatFloat(x, 'f', -1, 64))
	case int, int64, int32:
		raw = append(raw, fmt.Sprint(x))
	case bool, nil:
		return nil
	default:
		raw = append(raw, fmt.Sprint(x))
	}
	var out []string
	for _, r := range raw {
		n := strings.TrimSpace(normalizeForMatch(r))
		if len([]rune(n)) < 2 {
			continue
		}
		out = append(out, " "+n+" ")
	}
	return out
}
