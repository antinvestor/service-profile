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
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/data"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"

	"github.com/antinvestor/service-profile/apps/default/service/models"
)

// PropertyJurisdiction is the profile property naming the legal jurisdiction
// a person is subject to, as an ISO 3166-1 alpha-2 code (e.g. "KE"). It is
// stored upper-case and must name a country the service knows.
const PropertyJurisdiction = "jurisdiction"

// PropertyPreferredCurrency is the ISO 4217 code a person prefers to pay
// in, e.g. "KES" or "USD". Products may honour it only among the
// currencies they offer the person's locality. Empty clears it.
const PropertyPreferredCurrency = "preferred_currency"

// PropertyPreferredLanguage is the BCP 47 language a person prefers for
// pages and messages, e.g. "en" or "sw", stored canonicalised. Empty
// clears it.
const PropertyPreferredLanguage = "preferred_language"

// Institution (company) profile property keys. They reuse the person
// display name/avatar keys so profile widgets and resolvers render an
// institution's name and logo without special cases, and add the details a
// job seeker needs to recognise the brand.
const (
	// PropertyCompanyName is the institution's display name (au_name).
	PropertyCompanyName = "au_name"
	// PropertyCompanyLogo is the logo URL: https:// or mxc:// (au_avater_uri).
	PropertyCompanyLogo = "au_avater_uri"
	// PropertyCompanyDescription is the plain-text company description.
	PropertyCompanyDescription = "description"
	// PropertyCompanyWebsite is the company's http(s) website.
	PropertyCompanyWebsite = "website"
	// PropertyCompanyIndustry is the company's industry or sector.
	PropertyCompanyIndustry = "industry"
	// PropertyCompanyCountry is the ISO 3166-1 alpha-2 country of operation.
	PropertyCompanyCountry = "country"
	// PropertyCompanyCity is the city the company operates from.
	PropertyCompanyCity = "city"
	// PropertyExternalRef is a caller-owned stable reference that makes
	// creating a profile idempotent: creating another profile with the same
	// external_ref returns the existing one. It is immutable.
	PropertyExternalRef = "external_ref"
)

const (
	companyNameMinLength        = 2
	companyNameMaxLength        = 100
	companyDescriptionMaxLength = 2000
	companyIndustryMaxLength    = 100
	companyCityMaxLength        = 100
	companyLogoMaxLength        = 500
	companyWebsiteMaxLength     = 300
)

var (
	iso3166Alpha2      = regexp.MustCompile(`^[A-Z]{2}$`)
	iso4217Alpha3      = regexp.MustCompile(`^[A-Z]{3}$`)
	externalRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,199}$`)
	mxcPattern         = regexp.MustCompile(`^mxc://[^/\s]+/[^/\s]+$`)
)

// validateProperties checks and normalises the typed profile properties in
// place. Properties without a declared type pass through unchanged.
func (pb *profileBusiness) validateProperties(ctx context.Context, props data.JSONMap) error {
	if err := rejectReservedProperties(props); err != nil {
		return err
	}
	if err := validatePreferences(props); err != nil {
		return err
	}
	if raw, ok := props[PropertyExternalRef]; ok {
		ref, err := validateExternalRef(raw)
		if err != nil {
			return err
		}
		props[PropertyExternalRef] = ref
	}
	raw, ok := props[PropertyJurisdiction]
	if !ok {
		return nil
	}
	code, isString := raw.(string)
	if !isString {
		return connect.NewError(connect.CodeInvalidArgument,
			"jurisdiction must be an ISO 3166-1 alpha-2 country code")
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if !iso3166Alpha2.MatchString(code) {
		return connect.Errorf(connect.CodeInvalidArgument,
			"jurisdiction %q is not an ISO 3166-1 alpha-2 country code", raw)
	}
	known, err := pb.addressBusiness.IsCountryISO2(ctx, code)
	if err != nil {
		return err
	}
	if !known {
		return connect.Errorf(connect.CodeInvalidArgument,
			"jurisdiction %q is not a known ISO 3166-1 country", code)
	}
	props[PropertyJurisdiction] = code
	return nil
}

// institutionPropertyValidators maps each company profile property to its
// checker. Each checker receives the raw value and returns the normalised
// value to store.
func (pb *profileBusiness) institutionPropertyValidators() map[string]func(context.Context, any) (any, error) {
	return map[string]func(context.Context, any) (any, error){
		PropertyCompanyName: func(_ context.Context, raw any) (any, error) {
			return validateCompanyName(raw)
		},
		PropertyCompanyLogo: func(_ context.Context, raw any) (any, error) {
			return validateCompanyLogo(raw)
		},
		PropertyCompanyDescription: func(_ context.Context, raw any) (any, error) {
			return validateCompanyText(raw, "description", companyDescriptionMaxLength, true)
		},
		PropertyCompanyWebsite: func(_ context.Context, raw any) (any, error) {
			return validateCompanyWebsite(raw)
		},
		PropertyCompanyIndustry: func(_ context.Context, raw any) (any, error) {
			return validateCompanyText(raw, "industry", companyIndustryMaxLength, false)
		},
		PropertyCompanyCity: func(_ context.Context, raw any) (any, error) {
			return validateCompanyText(raw, "city", companyCityMaxLength, false)
		},
		PropertyCompanyCountry: func(ctx context.Context, raw any) (any, error) {
			return pb.validateCompanyCountry(ctx, raw)
		},
	}
}

// validateInstitutionProperties checks and normalises the company profile
// properties. Only the keys present in the patch are checked and rewritten,
// so a partial update leaves the other stored fields alone.
func (pb *profileBusiness) validateInstitutionProperties(ctx context.Context, props data.JSONMap) error {
	for key, validate := range pb.institutionPropertyValidators() {
		raw, ok := props[key]
		if !ok {
			continue
		}
		normalized, err := validate(ctx, raw)
		if err != nil {
			return err
		}
		props[key] = normalized
	}
	return nil
}

func validateCompanyName(raw any) (string, error) {
	name, err := validateCompanyText(raw, "company name", companyNameMaxLength, false)
	if err != nil {
		return "", err
	}
	if n := len([]rune(name)); n < companyNameMinLength || n > companyNameMaxLength {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"company name must be %d-%d characters", companyNameMinLength, companyNameMaxLength)
	}
	return name, nil
}

func validateExternalRef(raw any) (string, error) {
	ref, ok := raw.(string)
	if !ok {
		return "", connect.NewError(connect.CodeInvalidArgument, "external_ref must be text")
	}
	ref = strings.TrimSpace(ref)
	if !externalRefPattern.MatchString(ref) {
		return "", connect.NewError(connect.CodeInvalidArgument,
			"external_ref must be 1-200 letters, digits, dots, colons, underscores or hyphens")
	}
	return ref, nil
}

func validateCompanyText(raw any, field string, limit int, multiline bool) (string, error) {
	s, ok := raw.(string)
	if !ok {
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s must be text", field)
	}
	s = strings.TrimSpace(s)
	if len([]rune(s)) > limit {
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s must be at most %d characters", field, limit)
	}
	for _, r := range s {
		if !unicode.IsControl(r) {
			continue
		}
		if multiline && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s must not contain control characters", field)
	}
	return s, nil
}

func validateCompanyLogo(raw any) (string, error) {
	logo, err := validateCompanyText(raw, "logo", companyLogoMaxLength, false)
	if err != nil {
		return "", err
	}
	if logo == "" {
		return "", nil
	}
	if strings.HasPrefix(logo, "mxc://") {
		if !mxcPattern.MatchString(logo) {
			return "", connect.NewError(connect.CodeInvalidArgument, "logo mxc reference is invalid")
		}
		return logo, nil
	}
	u, parseErr := url.Parse(logo)
	if parseErr != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, "logo must be an https URL")
	}
	return logo, nil
}

func validateCompanyWebsite(raw any) (string, error) {
	website, err := validateCompanyText(raw, "website", companyWebsiteMaxLength, false)
	if err != nil {
		return "", err
	}
	if website == "" {
		return "", nil
	}
	if strings.ContainsAny(website, " \t\r\n") {
		return "", connect.NewError(connect.CodeInvalidArgument, "website must be a valid http(s) URL")
	}
	u, parseErr := url.Parse(website)
	if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", connect.NewError(connect.CodeInvalidArgument, "website must be a valid http(s) URL")
	}
	return website, nil
}

func (pb *profileBusiness) validateCompanyCountry(ctx context.Context, raw any) (string, error) {
	country, ok := raw.(string)
	if !ok {
		return "", connect.NewError(connect.CodeInvalidArgument, "country must be an ISO 3166-1 alpha-2 code")
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if country == "" {
		return "", nil
	}
	if !iso3166Alpha2.MatchString(country) {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"country %q is not an ISO 3166-1 alpha-2 country code", raw)
	}
	known, err := pb.addressBusiness.IsCountryISO2(ctx, country)
	if err != nil {
		return "", err
	}
	if !known {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"country %q is not a known ISO 3166-1 country", country)
	}
	return country, nil
}

// validatePreferences checks and canonicalises the preference properties.
func validatePreferences(props data.JSONMap) error {
	if raw, ok := props[PropertyPreferredCurrency]; ok {
		code, err := canonicalCurrency(raw)
		if err != nil {
			return err
		}
		props[PropertyPreferredCurrency] = code
	}
	if raw, ok := props[PropertyPreferredLanguage]; ok {
		tag, err := canonicalLanguage(raw)
		if err != nil {
			return err
		}
		props[PropertyPreferredLanguage] = tag
	}
	return nil
}

// canonicalCurrency returns an upper-case known ISO 4217 code, or "".
func canonicalCurrency(raw any) (string, error) {
	code, isString := raw.(string)
	if !isString {
		return "", connect.NewError(connect.CodeInvalidArgument,
			"preferred_currency must be an ISO 4217 currency code")
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return "", nil
	}
	if !iso4217Alpha3.MatchString(code) {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"preferred_currency %q is not an ISO 4217 currency code", raw)
	}
	if _, err := currency.ParseISO(code); err != nil {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"preferred_currency %q is not a known ISO 4217 currency", code)
	}
	return code, nil
}

// canonicalLanguage returns a canonical BCP 47 tag, or "".
func canonicalLanguage(raw any) (string, error) {
	tag, isString := raw.(string)
	if !isString {
		return "", connect.NewError(connect.CodeInvalidArgument,
			"preferred_language must be a BCP 47 language tag")
	}
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return "", nil
	}
	parsed, err := language.Parse(tag)
	if err != nil || parsed == language.Und {
		return "", connect.Errorf(connect.CodeInvalidArgument,
			"preferred_language %q is not a BCP 47 language tag", raw)
	}
	return parsed.String(), nil
}

// reservedCommands are the payment-name commands carried by an update.
type reservedCommands struct {
	observation  *PaymentNameObservation
	reviewStatus *string
}

func (c reservedCommands) empty() bool { return c.observation == nil && c.reviewStatus == nil }

// isReservedProperty reports whether key is one of the payment-name keys
// that are never stored as profile properties.
func isReservedProperty(key string) bool {
	switch key {
	case PropertyPaymentNameObservation, PropertyPaymentIdentityReview, PropertyPaymentIdentity:
		return true
	default:
		return false
	}
}

// rejectReservedProperties refuses the payment-name keys where they are
// not commands (profile creation, for example), so they can never be
// stored as ordinary — visible, searchable — properties.
func rejectReservedProperties(props data.JSONMap) error {
	for key := range props {
		if isReservedProperty(key) {
			return connect.Errorf(connect.CodeInvalidArgument, "%s cannot be set here", key)
		}
	}
	return nil
}

// splitReservedProperties authorises and parses the reserved payment-name
// keys and returns the remaining properties. Nothing is applied yet, so a
// request whose ordinary properties are invalid records nothing.
func (pb *profileBusiness) splitReservedProperties(
	ctx context.Context,
	props data.JSONMap,
	scoped bool,
) (data.JSONMap, reservedCommands, error) {
	var cmds reservedCommands
	observation, hasObservation := props[PropertyPaymentNameObservation]
	reviewStatus, hasReview := props[PropertyPaymentIdentityReview]
	_, hasComputed := props[PropertyPaymentIdentity]
	if !hasObservation && !hasReview && !hasComputed {
		return props, cmds, nil
	}
	if hasComputed {
		return nil, cmds, connect.Errorf(connect.CodeInvalidArgument, "%s is computed and cannot be written",
			PropertyPaymentIdentity)
	}
	if !IsInternalCaller(ctx) {
		return nil, cmds, connect.NewError(connect.CodePermissionDenied,
			"payment name properties are reserved for internal services")
	}
	if scoped {
		return nil, cmds, connect.NewError(connect.CodeInvalidArgument,
			"payment name properties cannot be scoped")
	}
	if pb.paymentIdentity == nil {
		return nil, cmds, connect.NewError(connect.CodeUnimplemented, "payment name review is not enabled")
	}

	if hasObservation {
		obs, observedAt, err := ParsePaymentNameObservation(observation, time.Now())
		if err != nil {
			return nil, cmds, err
		}
		obs.ObservedAt = observedAt.Format(time.RFC3339)
		cmds.observation = &obs
	}
	if hasReview {
		status, _ := reviewStatus.(string)
		cmds.reviewStatus = &status
	}

	rest := data.JSONMap{}
	for k, v := range props {
		if !isReservedProperty(k) {
			rest[k] = v
		}
	}
	return rest, cmds, nil
}

// applyReservedCommands runs the payment-name commands of an update.
func (pb *profileBusiness) applyReservedCommands(
	ctx context.Context,
	profile *models.Profile,
	cmds reservedCommands,
) error {
	if cmds.observation != nil {
		if err := pb.paymentIdentity.Observe(ctx, profile, *cmds.observation); err != nil {
			return err
		}
	}
	if cmds.reviewStatus != nil {
		if err := pb.paymentIdentity.SetReviewStatus(ctx, profile.GetID(), *cmds.reviewStatus); err != nil {
			return err
		}
	}
	return nil
}
