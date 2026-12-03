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
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/telemetry"
	"github.com/pitabwire/util"
	"go.opentelemetry.io/otel/attribute"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

// Reserved profile property keys for payment name consistency. They are
// commands and computed views, never stored as profile properties, so the
// names never reach the properties cache, its full-text index or the
// profile owner. Only internal service callers may use them.
const (
	// PropertyPaymentNameObservation records a payer name a payment
	// provider reported. Value: a JSON object string, see
	// PaymentNameObservation.
	PropertyPaymentNameObservation = "payment_name_observation"
	// PropertyPaymentIdentityReview sets the review status: "cleared"
	// (an admin looked and is satisfied) or "review" (re-open).
	PropertyPaymentIdentityReview = "payment_identity_review"
	// PropertyPaymentIdentity is the computed summary returned to internal
	// callers listing reviews (a JSON object string). It cannot be written.
	PropertyPaymentIdentity = "payment_identity"

	// SearchExtraPaymentIdentityReview, in SearchRequest.extras, lists
	// profiles by review status ("review", "cleared" or "all") instead of
	// running a text search. Internal callers only.
	SearchExtraPaymentIdentityReview = "payment_identity_review"
)

// Review reasons.
const (
	ReviewReasonProfileNameMismatch = "profile_name_mismatch"
	ReviewReasonManyPayerNames      = "many_payer_names"
	ReviewReasonSharedPayerContact  = "shared_payer_contact"
	ReviewReasonSharedPayerName     = "shared_payer_name"
)

const (
	maxPayerNameRunes = 255
	// maxPayerNameBytes is the varchar(255) column limit; case/diacritic
	// folding can lengthen a name's key past its rune count.
	maxPayerNameBytes = 255
	maxPayerFieldLen  = 50
	// sharedNameMinTokens: a single given name ("JOHN") is far too common
	// to say anything about who registered several profiles.
	sharedNameMinTokens = 2
	// maxReevaluatedPeers bounds how many other profiles one observation
	// re-evaluates when a shared contact or name crosses its threshold.
	maxReevaluatedPeers = 50
)

// profileNameKeys are the profile properties holding the person's name, in
// precedence order (au_name is written by service-authentication).
//
//nolint:gochecknoglobals // fixed lookup table
var profileNameKeys = []string{"au_name", "name", "display_name", "displayName", "full_name", "fullName"}

// profileNamePartKeys are split given/family name properties.
//
//nolint:gochecknoglobals // fixed lookup table
var profileNamePartKeys = []string{"given_name", "givenName", "family_name", "familyName"}

// PaymentNameObservation is the payload of PropertyPaymentNameObservation.
type PaymentNameObservation struct {
	// Name is the payer name exactly as the provider reported it.
	Name string `json:"name"`
	// Provider is the integration that reported it (e.g. "mpesa").
	Provider string `json:"provider"`
	// ContactID is the profile-service contact the payment came from.
	ContactID string `json:"contact_id,omitempty"`
	// ObservedAt is when the payment succeeded (RFC 3339); now if empty.
	ObservedAt string `json:"observed_at,omitempty"`
}

// PaymentNameSummary is one retained payer name in PaymentIdentitySummary.
type PaymentNameSummary struct {
	Name           string `json:"name"`
	Provider       string `json:"provider"`
	FirstSeen      string `json:"first_seen"`
	LastSeen       string `json:"last_seen"`
	Count          int    `json:"count"`
	MatchesProfile bool   `json:"matches_profile"`
}

// PaymentIdentitySummary is the value of PropertyPaymentIdentity.
type PaymentIdentitySummary struct {
	Status                string               `json:"status"`
	Reasons               []string             `json:"reasons"`
	EvaluatedAt           string               `json:"evaluated_at"`
	ProfileName           string               `json:"profile_name"`
	Names                 []PaymentNameSummary `json:"names"`
	SharedContactProfiles int                  `json:"shared_contact_profiles"`
	SharedNameProfiles    int                  `json:"shared_name_profiles"`
	ClearedBy             string               `json:"cleared_by,omitempty"`
	ClearedAt             string               `json:"cleared_at,omitempty"`
}

// PaymentIdentityBusiness records payer names reported by payments and
// flags profiles whose payment names do not fit, for admin review. It
// never blocks a profile and never changes its name.
type PaymentIdentityBusiness interface {
	// Observe records an observation for profile and re-evaluates it.
	Observe(ctx context.Context, profile *models.Profile, obs PaymentNameObservation) error
	// Reevaluate re-runs the comparison (e.g. after the profile name
	// changed). A profile with no payment names is left alone.
	Reevaluate(ctx context.Context, profile *models.Profile) error
	// SetReviewStatus clears or re-opens a profile's review.
	SetReviewStatus(ctx context.Context, profileID, status string) error
	// Summary returns the profile's summary, or nil when it has none.
	Summary(ctx context.Context, profile *models.Profile) (*PaymentIdentitySummary, error)
	// ListReviews lists reviews by status filter ("review", "cleared",
	// "all"), most recently evaluated first; tenantID ("" for every
	// tenant) narrows the list.
	ListReviews(
		ctx context.Context,
		tenantID, filter string,
		limit, offset int,
	) ([]*models.PaymentIdentityReview, error)
	// MoveOnMerge moves a merged profile's payer names to the surviving
	// profile, drops the merged profile's review and re-evaluates.
	MoveOnMerge(ctx context.Context, target *models.Profile, mergedProfileID string) error
}

type paymentIdentityBusiness struct {
	cfg         *config.ProfileConfig
	repo        repository.PaymentIdentityRepository
	profileRepo repository.ProfileRepository
	flags       telemetry.Counter
	now         func() time.Time
}

// NewPaymentIdentityBusiness returns the payment identity business.
func NewPaymentIdentityBusiness(
	cfg *config.ProfileConfig,
	repo repository.PaymentIdentityRepository,
	profileRepo repository.ProfileRepository,
) PaymentIdentityBusiness {
	return &paymentIdentityBusiness{
		cfg:         cfg,
		repo:        repo,
		profileRepo: profileRepo,
		flags: telemetry.NewBusinessMetrics("service_profile").Counter(
			"profile_payment_identity_flags_total",
			"Profiles newly flagged for payment-name review, by reason.",
		),
		now: time.Now,
	}
}

// IsInternalCaller reports whether the request comes from an internal
// service (or a platform operator holding the internal role).
func IsInternalCaller(ctx context.Context) bool {
	claims := security.ClaimsFromContext(ctx)
	return claims != nil && claims.IsInternalSystem()
}

// ProfileName returns the person's name from profile properties.
func ProfileName(props data.JSONMap) string {
	str := func(key string) string {
		v, _ := props[key].(string)
		return strings.TrimSpace(v)
	}
	for _, k := range profileNameKeys {
		if n := str(k); n != "" {
			return n
		}
	}
	given := firstNonEmpty(str(profileNamePartKeys[0]), str(profileNamePartKeys[1]))
	family := firstNonEmpty(str(profileNamePartKeys[2]), str(profileNamePartKeys[3]))
	return strings.TrimSpace(given + " " + family)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// touchesProfileName reports whether a property patch may change the name.
func touchesProfileName(props data.JSONMap) bool {
	for _, k := range slices.Concat(profileNameKeys, profileNamePartKeys) {
		if _, ok := props[k]; ok {
			return true
		}
	}
	return false
}

// ParsePaymentNameObservation decodes and validates an observation value.
func ParsePaymentNameObservation(raw any, now time.Time) (PaymentNameObservation, time.Time, error) {
	var obs PaymentNameObservation
	switch v := raw.(type) {
	case string:
		if err := json.Unmarshal([]byte(v), &obs); err != nil {
			return obs, time.Time{}, connect.Errorf(connect.CodeInvalidArgument,
				"%s must be a JSON object: %v", PropertyPaymentNameObservation, err)
		}
	case map[string]any:
		encoded, err := json.Marshal(v)
		if err != nil {
			return obs, time.Time{}, connect.Errorf(connect.CodeInvalidArgument,
				"%s: %v", PropertyPaymentNameObservation, err)
		}
		if err = json.Unmarshal(encoded, &obs); err != nil {
			return obs, time.Time{}, connect.Errorf(connect.CodeInvalidArgument,
				"%s: %v", PropertyPaymentNameObservation, err)
		}
	default:
		return obs, time.Time{}, connect.Errorf(connect.CodeInvalidArgument,
			"%s must be a JSON object", PropertyPaymentNameObservation)
	}
	return validateObservation(obs, now)
}

// validateObservation normalises and checks an observation.
func validateObservation(obs PaymentNameObservation, now time.Time) (PaymentNameObservation, time.Time, error) {
	obs.Name = strings.Join(strings.Fields(obs.Name), " ")
	obs.Provider = strings.ToLower(strings.TrimSpace(obs.Provider))
	obs.ContactID = strings.TrimSpace(obs.ContactID)
	switch {
	case len(NameTokens(obs.Name)) == 0:
		return obs, time.Time{}, connect.NewError(connect.CodeInvalidArgument, "payer name is empty")
	case utf8.RuneCountInString(obs.Name) > maxPayerNameRunes ||
		len(NameKey(obs.Name)) > maxPayerNameBytes || len(obs.Name) > maxPayerNameBytes:
		return obs, time.Time{}, connect.NewError(connect.CodeInvalidArgument, "payer name is too long")
	case len(obs.Provider) > maxPayerFieldLen || len(obs.ContactID) > maxPayerFieldLen:
		return obs, time.Time{}, connect.NewError(connect.CodeInvalidArgument, "provider or contact_id is too long")
	}
	observedAt := now
	if obs.ObservedAt != "" {
		t, err := time.Parse(time.RFC3339, obs.ObservedAt)
		if err != nil {
			return obs, time.Time{}, connect.Errorf(connect.CodeInvalidArgument, "observed_at: %v", err)
		}
		// A clock in the future would pin last_seen_at; never trust it.
		if t.Before(now) {
			observedAt = t
		}
	}
	return obs, observedAt.UTC(), nil
}

func (pi *paymentIdentityBusiness) Observe(
	ctx context.Context,
	profile *models.Profile,
	obs PaymentNameObservation,
) error {
	obs, observedAt, err := validateObservation(obs, pi.now())
	if err != nil {
		return err
	}
	signal := &models.PaymentNameSignal{
		ProfileID:   profile.GetID(),
		NameKey:     NameKey(obs.Name),
		Name:        obs.Name,
		Provider:    obs.Provider,
		ContactID:   obs.ContactID,
		FirstSeenAt: observedAt,
		LastSeenAt:  observedAt,
		Count:       1,
	}
	// The signal belongs to the profile's tenancy, not the caller's.
	signal.TenantID = profile.TenantID
	signal.PartitionID = profile.PartitionID
	signal.GenID(ctx)
	if err = pi.repo.UpsertSignal(ctx, signal); err != nil {
		return data.ErrorConvertToAPI(err)
	}
	if err = pi.repo.PruneSignals(ctx, profile.GetID(), max(pi.cfg.PaymentNamesRetained, 1)); err != nil {
		return data.ErrorConvertToAPI(err)
	}
	if err = pi.Reevaluate(ctx, profile); err != nil {
		return err
	}
	pi.reevaluatePeers(ctx, profile, signal)
	return nil
}

// reevaluatePeers re-checks the other profiles paid for from the same
// contact or under the same name, so all of them are flagged once a
// shared payer crosses its threshold, not only the latest one.
func (pi *paymentIdentityBusiness) reevaluatePeers(
	ctx context.Context,
	profile *models.Profile,
	signal *models.PaymentNameSignal,
) {
	peers := pi.sharedPayerPeers(ctx, profile.TenantID, signal)
	delete(peers, profile.GetID())
	n := 0
	for id := range peers {
		if n >= maxReevaluatedPeers {
			break
		}
		n++
		peer, err := pi.profileRepo.GetByID(security.SkipTenancyChecksOnClaims(ctx), id)
		if err != nil {
			util.Log(ctx).WithError(err).WithField("profile_id", id).
				Warn("payment identity: could not load peer profile")
			continue
		}
		if err = pi.Reevaluate(ctx, peer); err != nil {
			util.Log(ctx).WithError(err).WithField("profile_id", id).
				Warn("payment identity: could not re-evaluate peer profile")
		}
	}
}

// sharedPayerPeers lists the profiles sharing signal's contact or name once
// that share has reached its review threshold.
func (pi *paymentIdentityBusiness) sharedPayerPeers(
	ctx context.Context,
	tenantID string,
	signal *models.PaymentNameSignal,
) map[string]struct{} {
	peers := map[string]struct{}{}
	add := func(ids []string, err error, threshold int) {
		if err != nil {
			util.Log(ctx).WithError(err).Warn("payment identity: could not list profiles sharing a payer")
			return
		}
		if len(ids) < threshold {
			return
		}
		for _, id := range ids {
			peers[id] = struct{}{}
		}
	}
	if signal.ContactID != "" {
		ids, err := pi.repo.ProfilesWithContact(ctx, tenantID, signal.ContactID)
		add(ids, err, pi.cfg.SharedPayerContactProfiles)
	}
	if len(NameTokens(signal.Name)) >= sharedNameMinTokens {
		ids, err := pi.repo.ProfilesWithName(ctx, tenantID, signal.NameKey)
		add(ids, err, pi.cfg.SharedPayerNameProfiles)
	}
	return peers
}

type evaluation struct {
	reasons       []string
	sharedContact int
	sharedName    int
}

func (pi *paymentIdentityBusiness) evaluate(
	ctx context.Context,
	profile *models.Profile,
	signals []*models.PaymentNameSignal,
) (evaluation, error) {
	var ev evaluation
	reasons := map[string]struct{}{}
	profileName := ProfileName(profile.Properties)

	names := make([]string, 0, len(signals))
	for _, s := range signals {
		names = append(names, s.Name)
		if !NamesConsistent(profileName, s.Name) {
			reasons[ReviewReasonProfileNameMismatch] = struct{}{}
		}
		if s.ContactID != "" {
			ids, err := pi.repo.ProfilesWithContact(ctx, profile.TenantID, s.ContactID)
			if err != nil {
				return ev, data.ErrorConvertToAPI(err)
			}
			ev.sharedContact = max(ev.sharedContact, len(ids))
		}
		if len(NameTokens(s.Name)) >= sharedNameMinTokens {
			ids, err := pi.repo.ProfilesWithName(ctx, profile.TenantID, s.NameKey)
			if err != nil {
				return ev, data.ErrorConvertToAPI(err)
			}
			ev.sharedName = max(ev.sharedName, len(ids))
		}
	}
	if ClusterNames(names) >= pi.cfg.PaymentNamesForReview {
		reasons[ReviewReasonManyPayerNames] = struct{}{}
	}
	if ev.sharedContact >= pi.cfg.SharedPayerContactProfiles {
		reasons[ReviewReasonSharedPayerContact] = struct{}{}
	}
	if ev.sharedName >= pi.cfg.SharedPayerNameProfiles {
		reasons[ReviewReasonSharedPayerName] = struct{}{}
	}
	for r := range reasons {
		ev.reasons = append(ev.reasons, r)
	}
	slices.Sort(ev.reasons)
	return ev, nil
}

func splitReasons(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

func (pi *paymentIdentityBusiness) Reevaluate(ctx context.Context, profile *models.Profile) error {
	signals, err := pi.repo.Signals(ctx, profile.GetID())
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}
	review, err := pi.repo.Review(ctx, profile.GetID())
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}
	if len(signals) == 0 && review == nil {
		return nil
	}
	ev, err := pi.evaluate(ctx, profile, signals)
	if err != nil {
		return err
	}

	previous := ""
	if review == nil {
		review = &models.PaymentIdentityReview{ProfileID: profile.GetID()}
		review.TenantID = profile.TenantID
		review.PartitionID = profile.PartitionID
	} else {
		previous = review.Status
	}
	prevReasons := splitReasons(review.Reasons)

	review.Reasons = strings.Join(ev.reasons, ",")
	review.SharedContactProfiles = ev.sharedContact
	review.SharedNameProfiles = ev.sharedName
	review.EvaluatedAt = pi.now().UTC()
	switch {
	case len(ev.reasons) == 0:
		review.Status = models.PaymentIdentityStatusOK
	case previous == models.PaymentIdentityStatusCleared && isSubset(ev.reasons, splitReasons(review.ClearedReasons)):
		review.Status = models.PaymentIdentityStatusCleared
	default:
		review.Status = models.PaymentIdentityStatusReview
	}

	if err = pi.repo.SaveReview(ctx, review); err != nil {
		return data.ErrorConvertToAPI(err)
	}

	if review.Status == models.PaymentIdentityStatusReview {
		for _, r := range ev.reasons {
			if previous != models.PaymentIdentityStatusReview || !slices.Contains(prevReasons, r) {
				pi.flags.Add(ctx, 1, attribute.String("reason", r))
			}
		}
		// Names and contacts stay out of logs: the profile id is enough
		// for an admin to find the review.
		if previous != models.PaymentIdentityStatusReview {
			util.Log(ctx).WithField("profile_id", profile.GetID()).
				WithField("reasons", review.Reasons).
				Info("profile flagged for payment name review")
		}
	}
	return nil
}

func (pi *paymentIdentityBusiness) MoveOnMerge(
	ctx context.Context,
	target *models.Profile,
	mergedProfileID string,
) error {
	signals, err := pi.repo.Signals(ctx, mergedProfileID)
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}
	for _, s := range signals {
		moved := &models.PaymentNameSignal{
			ProfileID: target.GetID(), NameKey: s.NameKey, Name: s.Name,
			Provider: s.Provider, ContactID: s.ContactID,
			FirstSeenAt: s.FirstSeenAt, LastSeenAt: s.LastSeenAt, Count: s.Count,
		}
		moved.TenantID = target.TenantID
		moved.PartitionID = target.PartitionID
		moved.GenID(ctx)
		if err = pi.repo.UpsertSignal(ctx, moved); err != nil {
			return data.ErrorConvertToAPI(err)
		}
	}
	if err = pi.repo.DeleteProfileData(ctx, mergedProfileID); err != nil {
		return data.ErrorConvertToAPI(err)
	}
	if err = pi.repo.PruneSignals(ctx, target.GetID(), max(pi.cfg.PaymentNamesRetained, 1)); err != nil {
		return data.ErrorConvertToAPI(err)
	}
	return pi.Reevaluate(ctx, target)
}

func isSubset(sub, set []string) bool {
	for _, s := range sub {
		if !slices.Contains(set, s) {
			return false
		}
	}
	return true
}

func (pi *paymentIdentityBusiness) SetReviewStatus(ctx context.Context, profileID, status string) error {
	review, err := pi.repo.Review(ctx, profileID)
	if err != nil {
		return data.ErrorConvertToAPI(err)
	}
	if review == nil {
		return connect.NewError(connect.CodeNotFound, "profile has no payment name review")
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case models.PaymentIdentityStatusCleared:
		now := pi.now().UTC()
		review.Status = models.PaymentIdentityStatusCleared
		review.ClearedReasons = review.Reasons
		review.ClearedAt = &now
		review.ClearedBy = ""
		if claims := security.ClaimsFromContext(ctx); claims != nil {
			review.ClearedBy, _ = claims.GetSubject()
		}
	case models.PaymentIdentityStatusReview:
		review.ClearedReasons = ""
		review.ClearedAt = nil
		review.ClearedBy = ""
		review.Status = models.PaymentIdentityStatusOK
		if review.Reasons != "" {
			review.Status = models.PaymentIdentityStatusReview
		}
	default:
		return connect.Errorf(connect.CodeInvalidArgument,
			"%s must be %q or %q", PropertyPaymentIdentityReview,
			models.PaymentIdentityStatusCleared, models.PaymentIdentityStatusReview)
	}
	if err = pi.repo.SaveReview(ctx, review); err != nil {
		return data.ErrorConvertToAPI(err)
	}
	return nil
}

func (pi *paymentIdentityBusiness) Summary(
	ctx context.Context,
	profile *models.Profile,
) (*PaymentIdentitySummary, error) {
	review, err := pi.repo.Review(ctx, profile.GetID())
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}
	signals, err := pi.repo.Signals(ctx, profile.GetID())
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}
	if review == nil && len(signals) == 0 {
		return nil, nil //nolint:nilnil // nothing recorded is not an error
	}
	profileName := ProfileName(profile.Properties)
	summary := &PaymentIdentitySummary{
		Status:      models.PaymentIdentityStatusOK,
		Reasons:     []string{},
		ProfileName: profileName,
		Names:       make([]PaymentNameSummary, 0, len(signals)),
	}
	if review != nil {
		summary.Status = review.Status
		if r := splitReasons(review.Reasons); r != nil {
			summary.Reasons = r
		}
		summary.EvaluatedAt = review.EvaluatedAt.UTC().Format(time.RFC3339)
		summary.SharedContactProfiles = review.SharedContactProfiles
		summary.SharedNameProfiles = review.SharedNameProfiles
		summary.ClearedBy = review.ClearedBy
		if review.ClearedAt != nil {
			summary.ClearedAt = review.ClearedAt.UTC().Format(time.RFC3339)
		}
	}
	for _, s := range signals {
		summary.Names = append(summary.Names, PaymentNameSummary{
			Name:           s.Name,
			Provider:       s.Provider,
			FirstSeen:      s.FirstSeenAt.UTC().Format(time.RFC3339),
			LastSeen:       s.LastSeenAt.UTC().Format(time.RFC3339),
			Count:          s.Count,
			MatchesProfile: NamesConsistent(profileName, s.Name),
		})
	}
	return summary, nil
}

func (pi *paymentIdentityBusiness) ListReviews(
	ctx context.Context,
	tenantID, filter string,
	limit, offset int,
) ([]*models.PaymentIdentityReview, error) {
	var statuses []string
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "", models.PaymentIdentityStatusReview:
		statuses = []string{models.PaymentIdentityStatusReview}
	case models.PaymentIdentityStatusCleared:
		statuses = []string{models.PaymentIdentityStatusCleared}
	case "all":
		statuses = []string{models.PaymentIdentityStatusReview, models.PaymentIdentityStatusCleared}
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument,
			"%s must be review, cleared or all", SearchExtraPaymentIdentityReview)
	}
	reviews, err := pi.repo.ListReviews(ctx, tenantID, statuses, limit, offset)
	if err != nil {
		return nil, data.ErrorConvertToAPI(err)
	}
	return reviews, nil
}

const (
	defaultReviewPageSize = 50
	maxReviewPageSize     = 200
)

func (pb *profileBusiness) ListPaymentIdentityReviews(
	ctx context.Context,
	tenantID, filter string,
	count, offset int,
) ([]*profilev1.ProfileObject, error) {
	if pb.paymentIdentity == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, "payment name review is not enabled")
	}
	if count <= 0 {
		count = defaultReviewPageSize
	}
	count = min(count, maxReviewPageSize)
	offset = max(offset, 0)

	reviews, err := pb.paymentIdentity.ListReviews(ctx, tenantID, filter, count, offset)
	if err != nil {
		return nil, err
	}
	// Internal callers read across tenants, as with every internal
	// profile read; tenantID narrows the list when given.
	readCtx := security.SkipTenancyChecksOnClaims(ctx)
	out := make([]*profilev1.ProfileObject, 0, len(reviews))
	for _, review := range reviews {
		profile, getErr := pb.profileRepo.GetByID(readCtx, review.ProfileID)
		if getErr != nil {
			util.Log(ctx).WithError(getErr).WithField("profile_id", review.ProfileID).
				Warn("payment identity review names a profile that cannot be read")
			continue
		}
		obj, apiErr := pb.ToAPI(readCtx, profile)
		if apiErr != nil {
			return nil, apiErr
		}
		summary, sumErr := pb.paymentIdentity.Summary(ctx, profile)
		if sumErr != nil {
			return nil, sumErr
		}
		if summary != nil {
			encoded, encErr := json.Marshal(summary)
			if encErr != nil {
				return nil, encErr
			}
			props := data.JSONMap(obj.GetProperties().AsMap())
			props[PropertyPaymentIdentity] = string(encoded)
			obj.Properties = props.ToProtoStruct()
		}
		out = append(out, obj)
	}
	return out, nil
}
