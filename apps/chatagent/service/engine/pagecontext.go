package engine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// DropPageOnlyValues removes extracted values that appear in this turn's
// page context but nowhere in the subject's own evidence (prior and seed
// fields, documents, structured answers, transcript, latest message). Page
// context describes what the subject is looking at, so a value found only
// there was lifted from the page, not stated by the subject. List values
// are filtered element by element.
//
// Values are compared in canonical forms, so a reworded copy is still a
// copy: a country by name, ISO code or a major city in it (Kenya = KE =
// Nairobi), an amount by its number (KES 150k = 150000), and a phrase by its
// word stems. A leading "[… | …]" reference a product puts on a subject turn
// is not the subject's words and is ignored.
func DropPageOnlyValues(extracted, prior Fields, ev Evidence, latest string) Fields {
	if len(extracted) == 0 || len(ev.Context) == 0 {
		return extracted
	}
	var page strings.Builder
	for _, d := range ev.Context {
		page.WriteString(d.Text)
		page.WriteByte('\n')
	}
	pageText := newMatchText(page.String())

	subjectEv := ev
	subjectEv.Messages = make([]Message, 0, len(ev.Messages))
	for _, m := range ev.Messages {
		if strings.EqualFold(strings.TrimSpace(m.Role), "user") {
			m.Content = StripReferenceTag(m.Content)
		}
		subjectEv.Messages = append(subjectEv.Messages, m)
	}
	subjectEv.Context = nil
	var subject strings.Builder
	subject.WriteString(BuildUserCorpus(subjectEv, StripReferenceTag(latest)))
	for _, f := range []Fields{prior, ev.SeedFields} {
		if raw, err := json.Marshal(f); err == nil {
			subject.WriteByte('\n')
			subject.Write(raw)
		}
	}
	subjectText := newMatchText(subject.String())

	pageOnly := func(v any) bool {
		return pageText.mentions(v) && !subjectText.mentions(v)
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

var referenceTag = regexp.MustCompile(`^\s*\[[^\[\]\n]*\|[^\[\]\n]*\]\s*`)

// StripReferenceTag removes a leading "[… | …]" reference (for example a
// product's "[Re job <id> | <title> | <company>]") from a subject turn.
func StripReferenceTag(s string) string {
	return referenceTag.ReplaceAllString(s, "")
}

// compoundNames are place phrases whose words would otherwise each name a
// country ("Latin American" is not the US, "British Columbia" not the UK).
//
//nolint:gochecknoglobals // read-only lookup table
var compoundNames = [][]string{
	{"latin", "american"}, {"south", "american"}, {"central", "american"}, {"north", "american"},
	{"african", "american"}, {"british", "columbia"}, {"new", "mexico"}, {"new", "england"},
	{"new", "south", "wales"}, {"west", "indian"}, {"east", "indian"},
}

// withoutCompoundNames returns words with compound place phrases blanked.
func withoutCompoundNames(words []string) []string {
	out := append([]string(nil), words...)
	for _, phrase := range compoundNames {
		for i := 0; i+len(phrase) <= len(out); i++ {
			if slices.Equal(out[i:i+len(phrase)], phrase) {
				for j := i; j < i+len(phrase); j++ {
					out[j] = ""
				}
			}
		}
	}
	return out
}

// matchText is a text prepared for canonical comparisons.
type matchText struct {
	norm      string // lower-case words, single-spaced, padded
	words     []string
	stems     map[string]bool
	numbers   map[float64]bool
	countries map[string]bool // ISO codes named (by code, name or city)
}

func newMatchText(s string) matchText {
	norm := normalizeForMatch(s)
	t := matchText{norm: norm, words: strings.Fields(norm), stems: map[string]bool{},
		numbers: map[float64]bool{}, countries: map[string]bool{}}
	for _, w := range t.words {
		t.stems[stemWord(w)] = true
	}
	for _, n := range numbersIn(s) {
		t.numbers[n] = true
	}
	names := countryNames()
	placeWords := withoutCompoundNames(t.words)
	for n := 1; n <= 4; n++ {
		for i := 0; i+n <= len(placeWords); i++ {
			gram := strings.Join(placeWords[i:i+n], " ")
			if code, ok := names[gram]; ok {
				t.countries[code] = true
			}
		}
	}
	// A code counts only written in capitals ("KE", never "us").
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len(w) == 2 && strings.ToUpper(w) == w && isCountryCode(w) {
			t.countries[w] = true
		}
	}
	return t
}

// mentions reports whether the text holds the value in any canonical form.
func (t matchText) mentions(v any) bool {
	switch x := v.(type) {
	case nil, bool:
		return false
	case json.Number:
		f, err := x.Float64()
		return err == nil && t.numbers[f]
	case float64:
		return t.numbers[x]
	case int:
		return t.numbers[float64(x)]
	case int64:
		return t.numbers[float64(x)]
	case string:
		return t.mentionsString(x)
	default:
		return t.mentionsString(fmt.Sprint(x))
	}
}

func (t matchText) mentionsString(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if code := countryCode(s); code != "" && t.countries[code] {
		return true
	}
	if nums := numbersIn(s); looksMonetary(s, nums) && t.numbers[nums[0]] {
		return true
	}
	n := strings.TrimSpace(normalizeForMatch(s))
	if len([]rune(n)) >= 2 && strings.Contains(t.norm, " "+n+" ") {
		return true
	}
	// Every content-word stem present: a reworded copy of the same phrase.
	words := strings.Fields(n)
	content := 0
	for _, w := range words {
		if stopWords[w] {
			continue
		}
		content++
		if !t.stems[stemWord(w)] {
			return false
		}
	}
	return content > 0 && len([]rune(n)) >= 3
}

// looksMonetary reports a value that is one amount, bare or with a
// currency ("150000", "KES 150k", "$90,000").
func looksMonetary(s string, nums []float64) bool {
	if len(nums) != 1 {
		return false
	}
	rest := strings.TrimSpace(numberRe.ReplaceAllString(s, " "))
	return len(rest) <= 4
}

//nolint:gochecknoglobals // read-only lookup table
var stopWords = map[string]bool{"of": true, "and": true, "the": true, "a": true, "an": true, "in": true, "for": true, "to": true, "at": true}

// stemWord strips common English suffixes, enough to equate reworded job
// titles (accountant / accounting, engineer / engineering).
func stemWord(w string) string {
	for _, suf := range []string{"ments", "ment", "ings", "ing", "ants", "ant", "ance", "ers", "er", "ors", "or",
		"ists", "ist", "ions", "ion", "ies", "es", "s", "e"} {
		if len(w)-len(suf) >= 4 && strings.HasSuffix(w, suf) {
			w = strings.TrimSuffix(w, suf)
			if suf == "ies" {
				w += "y"
			}
			return stemWord(w)
		}
	}
	return w
}

var numberRe = regexp.MustCompile(`(?i)(\d[\d,]*(?:\.\d+)?)\s*(thousand|grand|million|mil|mn|k|m)?\b`)

// numbersIn reads the numbers in s with their multipliers ("150k",
// "150 thousand", "1.2m").
func numbersIn(s string) []float64 {
	var out []float64
	for _, m := range numberRe.FindAllStringSubmatch(s, -1) {
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(m[2]) {
		case "k", "thousand", "grand":
			v *= 1_000
		case "m", "million", "mil", "mn":
			v *= 1_000_000
		}
		out = append(out, v)
	}
	return out
}

// majorCities maps big cities to their country, so a city the subject or
// the page names counts as naming its country.
var majorCities = map[string]string{ //nolint:gochecknoglobals // read-only lookup table
	"nairobi": "KE", "mombasa": "KE", "kisumu": "KE", "nakuru": "KE", "eldoret": "KE",
	"lagos": "NG", "abuja": "NG", "ibadan": "NG", "port harcourt": "NG", "kano": "NG",
	"accra": "GH", "kumasi": "GH", "kampala": "UG", "entebbe": "UG", "kigali": "RW",
	"dar es salaam": "TZ", "dodoma": "TZ", "arusha": "TZ", "addis ababa": "ET",
	"johannesburg": "ZA", "cape town": "ZA", "durban": "ZA", "pretoria": "ZA",
	"cairo": "EG", "alexandria": "EG", "casablanca": "MA", "rabat": "MA", "tunis": "TN",
	"dakar": "SN", "abidjan": "CI", "kinshasa": "CD", "lusaka": "ZM", "harare": "ZW",
	"maputo": "MZ", "luanda": "AO", "windhoek": "NA", "gaborone": "BW",
	"dubai": "AE", "abu dhabi": "AE", "doha": "QA", "riyadh": "SA", "jeddah": "SA",
	"london": "GB", "manchester": "GB", "new york": "US", "san francisco": "US",
	"toronto": "CA", "berlin": "DE", "paris": "FR", "amsterdam": "NL", "rotterdam": "NL",
	"mumbai": "IN", "bangalore": "IN", "bengaluru": "IN", "delhi": "IN", "singapore": "SG",
}

var countryAliases = map[string]string{ //nolint:gochecknoglobals // read-only lookup table
	"usa": "US", "america": "US", "united states of america": "US",
	"uk": "GB", "britain": "GB", "great britain": "GB", "england": "GB",
	"uae": "AE", "emirates": "AE", "ivory coast": "CI", "drc": "CD",
	// Demonyms name the country too ("Kenyan roles", "I'm Nigerian"); not
	// those that are also language names (French, German, Dutch, Somali,
	// Filipino).
	"kenyan": "KE", "nigerian": "NG", "ghanaian": "GH", "ugandan": "UG", "south african": "ZA",
	"rwandan": "RW", "tanzanian": "TZ", "ethiopian": "ET", "egyptian": "EG", "moroccan": "MA",
	"zambian": "ZM", "zimbabwean": "ZW", "cameroonian": "CM", "senegalese": "SN", "ivorian": "CI",
	"congolese": "CD", "malawian": "MW", "mozambican": "MZ", "namibian": "NA", "botswanan": "BW",
	"motswana": "BW", "sudanese": "SD", "tunisian": "TN", "algerian": "DZ",
	"american": "US", "british": "GB", "canadian": "CA", "indian": "IN", "irish": "IE",
	"emirati": "AE", "australian": "AU", "saudi": "SA", "qatari": "QA",
}

//nolint:gochecknoglobals // lazily built, then read-only, lookup tables
var (
	countryNamesOnce sync.Once
	countryNameMap   map[string]string // lower-case name → ISO code
	countryCodeSet   map[string]bool
)

// countryNames is every ISO 3166 country's English short name, common
// aliases and major cities, mapped to the ISO code.
func countryNames() map[string]string {
	countryNamesOnce.Do(func() {
		countryNameMap, countryCodeSet = map[string]string{}, map[string]bool{}
		names := display.English.Regions()
		for a := 'A'; a <= 'Z'; a++ {
			for b := 'A'; b <= 'Z'; b++ {
				code := string([]rune{a, b})
				r, err := language.ParseRegion(code)
				if err != nil || !r.IsCountry() || r.String() != code {
					continue
				}
				countryCodeSet[code] = true
				if n := strings.TrimSpace(normalizeForMatch(names.Name(r))); n != "" {
					countryNameMap[n] = code
				}
			}
		}
		for k, v := range countryAliases {
			countryNameMap[k] = v
		}
		for k, v := range majorCities {
			countryNameMap[k] = v
		}
	})
	return countryNameMap
}

func isCountryCode(s string) bool {
	countryNames()
	return countryCodeSet[strings.ToUpper(s)]
}

// countryCode returns the ISO code a value names, or "".
func countryCode(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 2 && isCountryCode(s) {
		return strings.ToUpper(s)
	}
	return countryNames()[strings.TrimSpace(normalizeForMatch(s))]
}

// normalizeForMatch lower-cases, turns punctuation into spaces and drops
// digit-group separators, padded with spaces for whole-word matching.
func normalizeForMatch(s string) string {
	var b strings.Builder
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
	return " " + strings.Join(strings.Fields(b.String()), " ") + " "
}
