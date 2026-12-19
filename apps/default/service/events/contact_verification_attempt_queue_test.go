package events_test

import (
	"context"
	"testing"
	"time"

	"github.com/pitabwire/frame/v3"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/rs/xid"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/antinvestor/service-profile/apps/default/service/events"
	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
	"github.com/antinvestor/service-profile/apps/default/tests"
)

type ContactVerificationAttemptQueueTestSuite struct {
	tests.ProfileBaseTestSuite
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) getVerificationAttemptEvtQ(
	ctx context.Context,
	svc *frame.Service,
) (*events.ContactVerificationAttemptedQueue, repository.VerificationRepository) {
	workMan := svc.WorkManager()
	dbPool := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName)

	contactRepo := repository.NewContactRepository(ctx, dbPool, workMan)
	verificationRepo := repository.NewVerificationRepository(ctx, dbPool, workMan)

	return events.NewContactVerificationAttemptedQueue(contactRepo, verificationRepo), verificationRepo
}

func TestContactVerificationAttemptQueueSuite(t *testing.T) {
	suite.Run(t, new(ContactVerificationAttemptQueueTestSuite))
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_Name() {
	t := cvaqts.T()

	cvaqts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)

		queue, _ := cvaqts.getVerificationAttemptEvtQ(ctx, svc)
		require.Equal(t, events.VerificationAttemptEventHandlerName, queue.Name())
	})
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_PayloadType() {
	t := cvaqts.T()

	cvaqts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)

		queue, _ := cvaqts.getVerificationAttemptEvtQ(ctx, svc)
		payloadType := queue.PayloadType()

		// Should return a pointer to models.VerificationAttempt
		_, ok := payloadType.(*models.VerificationAttempt)
		require.True(t, ok, "PayloadType should return *models.VerificationAttempt")
	})
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_Validate() {
	t := cvaqts.T()

	cvaqts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)

		queue, _ := cvaqts.getVerificationAttemptEvtQ(ctx, svc)

		// Test valid payload
		validPayload := &models.VerificationAttempt{
			VerificationID: util.IDString(),
			Data:           "123456",
			State:          "Success",
			DeviceID:       util.IDString(),
			IPAddress:      "192.168.1.1",
			RequestID:      util.IDString(),
		}
		validPayload.GenID(ctx)

		err := queue.Validate(ctx, validPayload)
		require.NoError(t, err)

		// Test invalid payload type
		invalidPayload := "invalid"
		err = queue.Validate(ctx, invalidPayload)
		require.Error(t, err)
		require.Contains(t, err.Error(), "invalid payload type, expected *models.VerificationAttempt")
	})
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_Execute_Success() {
	t := cvaqts.T()

	cvaqts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)

		queue, verificationRepo := cvaqts.getVerificationAttemptEvtQ(ctx, svc)

		// Create test verification first
		verification := &models.Verification{
			ProfileID: util.IDString(),
			ContactID: util.IDString(),
			Code:      "123456",
		}
		verification.GenID(ctx)
		err := verificationRepo.Create(ctx, verification)
		require.NoError(t, err)

		// Create verification attempt
		attempt := &models.VerificationAttempt{
			VerificationID: verification.GetID(),
			Data:           "123456",
			State:          "Success",
			DeviceID:       util.IDString(),
			IPAddress:      "192.168.1.1",
			RequestID:      util.IDString(),
		}
		attempt.GenID(ctx)

		// Execute the queue handler
		err = queue.Execute(ctx, attempt)
		require.NoError(t, err)

		// Verify the final state
		attemptList, err := verificationRepo.GetAttempts(ctx, verification.GetID())
		require.NoError(t, err)
		require.Len(t, attemptList, 1)
		require.Equal(t, attempt.GetID(), attemptList[0].GetID())
	})
}

func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_Execute_InvalidPayload() {
	t := cvaqts.T()

	cvaqts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)

		queue, _ := cvaqts.getVerificationAttemptEvtQ(ctx, svc)

		// Test with invalid payload type
		invalidPayload := "invalid"
		err := queue.Execute(ctx, invalidPayload)
		require.Error(t, err)
		require.Contains(t, err.Error(), "invalid payload type, expected *models.VerificationAttempt")
	})
}

// TestContactVerificationAttemptedQueue_StoresOnlyCheckedFacts: an attempt
// is stored as a success only when its code matches the verification's,
// and its time always comes from its id, whatever the payload carries.
func (cvaqts *ContactVerificationAttemptQueueTestSuite) TestContactVerificationAttemptedQueue_StoresOnlyCheckedFacts() {
	cvaqts.WithTestDependancies(cvaqts.T(), func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := cvaqts.CreateService(t, dep)
		queue, verificationRepo := cvaqts.getVerificationAttemptEvtQ(ctx, svc)

		testCases := []struct {
			name      string
			state     string
			code      string
			version   uint
			createdAt time.Time
			wantState string
		}{
			{name: "matching code", state: events.AttemptStateSuccess, code: "123456",
				wantState: events.AttemptStateSuccess},
			{name: "success claimed with another code", state: events.AttemptStateSuccess, code: "654321",
				wantState: events.AttemptStateFailed},
			{name: "success claimed with no code", state: events.AttemptStateSuccess,
				wantState: events.AttemptStateFailed},
			{name: "failure with matching code stays a failure", state: events.AttemptStateFailed, code: "123456",
				wantState: events.AttemptStateFailed},
			{name: "payload time and version are ignored", state: events.AttemptStateSuccess, code: "123456",
				version: 7, createdAt: time.Now().Add(-48 * time.Hour), wantState: events.AttemptStateSuccess},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				verification := &models.Verification{
					ProfileID: util.IDString(),
					ContactID: util.IDString(),
					Code:      "123456",
					ExpiresAt: time.Now().Add(time.Hour),
				}
				verification.GenID(ctx)
				require.NoError(t, verificationRepo.Create(ctx, verification))

				attempt := &models.VerificationAttempt{
					VerificationID: verification.GetID(),
					Data:           tc.code,
					State:          tc.state,
				}
				attempt.GenID(ctx)
				attempt.Version = tc.version
				attempt.CreatedAt = tc.createdAt
				idTime, err := xid.FromString(attempt.GetID())
				require.NoError(t, err)

				require.NoError(t, queue.Execute(ctx, attempt))

				stored, err := verificationRepo.GetAttempts(ctx, verification.GetID())
				require.NoError(t, err)
				require.Len(t, stored, 1)
				require.Equal(t, tc.wantState, stored[0].State)
				require.True(t, idTime.Time().Equal(stored[0].CreatedAt),
					"stored time %s comes from the id, %s", stored[0].CreatedAt, idTime.Time())
			})
		}
	})
}
