package events

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

const VerificationAttemptEventHandlerName = "contact.verification.attempt.queue"

// AttemptStateSuccess marks an attempt CheckVerification accepted: the right
// code, within the attempt limit, before expiry was checked.
const AttemptStateSuccess = models.VerificationAttemptSucceeded

// AttemptStateFailed marks any other attempt.
const AttemptStateFailed = "Fail"

type ContactVerificationAttemptedQueue struct {
	ContactRepo      repository.ContactRepository
	VerificationRepo repository.VerificationRepository
}

func NewContactVerificationAttemptedQueue(
	contactRepo repository.ContactRepository,
	verificationRepo repository.VerificationRepository,
) *ContactVerificationAttemptedQueue {
	return &ContactVerificationAttemptedQueue{
		ContactRepo:      contactRepo,
		VerificationRepo: verificationRepo,
	}
}
func (vaq *ContactVerificationAttemptedQueue) Name() string {
	return VerificationAttemptEventHandlerName
}

func (vaq *ContactVerificationAttemptedQueue) PayloadType() any {
	return &models.VerificationAttempt{}
}

func (vaq *ContactVerificationAttemptedQueue) Validate(_ context.Context, payload any) error {
	notification, ok := payload.(*models.VerificationAttempt)
	if !ok {
		return errors.New("invalid payload type, expected *models.VerificationAttempt")
	}

	if notification.GetID() == "" {
		return errors.New("invalid payload type, expected Id on *models.VerificationAttempt to have been set ")
	}
	return nil
}

func (vaq *ContactVerificationAttemptedQueue) Execute(ctx context.Context, payload any) error {
	attempt, ok := payload.(*models.VerificationAttempt)
	if !ok {
		return errors.New("invalid payload type, expected *models.VerificationAttempt")
	}

	logger := util.Log(ctx).WithFields(map[string]any{
		"attempt_id": attempt.GetID(),
		"type":       vaq.Name(),
	})

	verification, err := vaq.VerificationRepo.GetByID(ctx, attempt.VerificationID)
	if err != nil {
		if data.ErrorIsNoRows(err) {
			logger.WithError(err).Warn("verification attempt for an unknown verification, dropped")
			return nil
		}
		logger.WithError(err).Error("failed to get verification")
		return err
	}

	// Only an attempt whose code matches is stored as a success; the code
	// is compared here again so a payload's state alone proves nothing.
	// The stored time comes from the attempt id, never from the payload.
	codeMatches := verification.Code != "" &&
		subtle.ConstantTimeCompare([]byte(verification.Code), []byte(attempt.Data)) == 1
	if attempt.State == AttemptStateSuccess && !codeMatches {
		attempt.State = AttemptStateFailed
	}
	attempt.Version = 0
	attempt.CreatedAt = time.Time{}
	attempt.ModifiedAt = time.Time{}

	err = vaq.VerificationRepo.SaveAttempt(ctx, attempt)
	if err != nil {
		if data.ErrorIsDuplicateKey(err) {
			logger.Debug("verification attempt already exists, skipping duplicate")
			return nil
		}
		logger.WithError(err).Error("failed to save verification attempt")
		return err
	}

	if attempt.State != AttemptStateSuccess || verification.ExpiresAt.Before(time.Now()) {
		return nil
	}

	// The contact may be stored in another partition than the attempt.
	contactCtx := tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: VerificationPrincipal,
		Reason:      "apply a checked contact verification",
		AllowGlobal: true,
	})
	contact, err := vaq.ContactRepo.GetByID(contactCtx, verification.ContactID)
	if err != nil {
		logger.WithField("contact_id", verification.ContactID).WithError(err).Error("failed to get contact")
		return nil
	}

	// CheckVerification records when the code was checked; that time is
	// kept, so the record says when the check happened, not when this
	// queue ran.
	if verification.VerifiedAt.Before(time.Unix(0, 0)) {
		verification.VerifiedAt = time.Now()
		_, err = vaq.VerificationRepo.Update(ctx, verification, "verified_at")
		if err != nil {
			logger.WithError(err).Error("failed to save verification")
			return err
		}
	}

	contact.VerificationID = verification.ID

	_, err = vaq.ContactRepo.Update(contactCtx, contact, "verification_id")
	if err != nil {
		logger.WithField("contact_id", contact.GetID()).WithError(err).Error("failed to save contact")
		return nil
	}

	return vaq.linkPending(contactCtx, logger, contact, verification)
}

// linkPending links a contact waiting for the verification's profile. A
// contact that meanwhile belongs to another profile is never moved: the
// wait is dropped and the refusal logged for audit.
func (vaq *ContactVerificationAttemptedQueue) linkPending(
	ctx context.Context,
	logger *util.LogEntry,
	contact *models.Contact,
	verification *models.Verification,
) error {
	if contact.PendingProfileID == "" {
		return nil
	}
	if verification.RequestedBy == "" && contact.ProfileID == "" {
		// A platform service checked the contact (a sign-in): its link wins,
		// and the person's unconfirmed claim is dropped.
		logger.WithFields(map[string]any{
			"contact_id":         contact.GetID(),
			"pending_profile_id": contact.PendingProfileID,
		}).Info("audit: a platform verification dropped a pending claim on the contact")
		return vaq.ContactRepo.ClearPending(ctx, contact.GetID())
	}
	if contact.PendingProfileID != verification.ProfileID || verification.RequestedBy != contact.PendingProfileID {
		return nil
	}
	log := logger.WithFields(map[string]any{
		"contact_id":         contact.GetID(),
		"pending_profile_id": contact.PendingProfileID,
	})
	if contact.ProfileID != "" && contact.ProfileID != contact.PendingProfileID {
		log.WithField("profile_id", contact.ProfileID).
			Warn("audit: verified contact belongs to another profile; it was not moved")
		return vaq.ContactRepo.ClearPending(ctx, contact.GetID())
	}
	linked, err := vaq.ContactRepo.LinkPending(ctx, contact.GetID(), contact.PendingProfileID)
	if err != nil {
		log.WithError(err).Error("failed to link verified contact")
		return err
	}
	if !linked {
		log.Warn("audit: verified contact was linked elsewhere first; it was not moved")
		return vaq.ContactRepo.ClearPending(ctx, contact.GetID())
	}
	log.Info("audit: verified contact linked to the profile waiting for it")
	return nil
}
