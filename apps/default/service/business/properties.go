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
	"regexp"
	"strings"
	"time"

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

var (
	iso3166Alpha2 = regexp.MustCompile(`^[A-Z]{2}$`)
	iso4217Alpha3 = regexp.MustCompile(`^[A-Z]{3}$`)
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
