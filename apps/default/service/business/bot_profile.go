package business

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/security"

	"github.com/antinvestor/service-profile/apps/default/service/models"
	"github.com/antinvestor/service-profile/internal/outbox"
)

// profilePrimaryKey is the primary key constraint of the profiles table.
const profilePrimaryKey = "profiles_pkey"

// botProfileIDPattern admits the generated ids tenancy binds service
// accounts to (xids, and the longer ids some seeds use) and refuses
// placeholders.
var botProfileIDPattern = regexp.MustCompile(`^[0-9a-z]{20,40}$`)

// Legacy bot profile ids predate generated ids and do not match
// botProfileIDPattern; each is accepted by exact match only.
//
// legacySynchronisePartitionsBotProfileID is the profile id the
// synchronise-partitions service account has been bound to since before
// tenancy generated ids. About 200 grants name it, and rebinding the account
// to a generated id would churn every one of them, so the id is kept.
//
// Add an id here only for an existing service account binding, never to
// admit a new id format.
const legacySynchronisePartitionsBotProfileID = "synchronise_partitions"

// isValidBotProfileID reports whether id may name a bot profile: a
// generated id, or one of the known legacy ids.
func isValidBotProfileID(id string) bool {
	return id == legacySynchronisePartitionsBotProfileID || botProfileIDPattern.MatchString(id)
}

var (
	// ErrBotProfileIDNotBot refuses an id held by a profile that is not a bot.
	ErrBotProfileIDNotBot = errors.New("profile id is held by a profile that is not a bot")
	// ErrBotProfileIDUnavailable refuses an id that a profile no longer
	// visible (a deleted one) still holds.
	ErrBotProfileIDUnavailable = errors.New("profile id is not available")
)

// EnsureBotProfile returns the bot profile a service account acts as,
// creating it under id when no profile holds that id. created reports
// whether this call created it. An id held by a profile of another type is
// refused with FailedPrecondition and the profile is left unchanged.
//
// Concurrent calls for one id are safe: the primary key admits one row, and
// a call that loses the insert returns the winner's profile.
func (pb *profileBusiness) EnsureBotProfile(
	ctx context.Context,
	id, clientID, name string,
) (*profilev1.ProfileObject, bool, error) {
	id = strings.TrimSpace(id)
	clientID = strings.TrimSpace(clientID)
	name = strings.TrimSpace(name)
	if !isValidBotProfileID(id) {
		return nil, false, connect.NewError(connect.CodeInvalidArgument,
			"id must be 20 to 40 lowercase letters and digits, or the legacy id "+
				legacySynchronisePartitionsBotProfileID)
	}
	if clientID == "" || name == "" {
		return nil, false, connect.NewError(connect.CodeInvalidArgument, "client_id and name are required")
	}

	// Bot profiles are platform records looked up by id in any tenant, as
	// GetByID does.
	ctx = security.SkipTenancyChecksOnClaims(ctx)

	existing, err := pb.profileRepo.GetByID(ctx, id)
	if err == nil {
		obj, botErr := pb.existingBotProfile(ctx, existing)
		return obj, false, botErr
	}
	if !data.ErrorIsNoRows(err) {
		return nil, false, data.ErrorConvertToAPI(fmt.Errorf("get profile %s: %w", id, err))
	}

	botType, err := pb.profileRepo.GetTypeByUID(ctx, profilev1.ProfileType_BOT)
	if err != nil {
		return nil, false, data.ErrorConvertToAPI(fmt.Errorf("get bot profile type: %w", err))
	}

	profile := &models.Profile{
		ProfileTypeID: botType.ID,
		ProfileType:   *botType,
		Properties: data.JSONMap{
			"au_name":     name,
			"description": "Service account bot (" + clientID + ")",
		},
	}
	profile.ID = id

	// The bot belongs to no tenant, like the bots SQL migrations seed, rather
	// than to the tenancy of whoever asked for it.
	createErr := pb.insertWithHandle(ctx, profile, func() error {
		return pb.profileRepo.CreatePlatformProfile(ctx, profile, func(created *models.Profile) []*outbox.Event {
			return []*outbox.Event{ProfileCreatedFact(ctx, created)}
		})
	})
	if createErr != nil {
		if !isProfilePrimaryKeyConflict(createErr) {
			return nil, false, data.ErrorConvertToAPI(fmt.Errorf("create bot profile %s: %w", id, createErr))
		}
		// Another call created the profile first, or a deleted profile
		// still holds the id.
		winner, getErr := pb.profileRepo.GetByID(ctx, id)
		if data.ErrorIsNoRows(getErr) {
			return nil, false, connect.NewError(connect.CodeAlreadyExists, ErrBotProfileIDUnavailable.Error()).
				WithCause(errors.Join(createErr, getErr))
		}
		if getErr != nil {
			// The conflict is left out: its message would read as a
			// duplicate and hide a retryable failure behind AlreadyExists.
			return nil, false, data.ErrorConvertToAPI(fmt.Errorf("get bot profile %s after conflict: %w", id, getErr))
		}
		obj, botErr := pb.existingBotProfile(ctx, winner)
		return obj, false, botErr
	}

	obj, err := pb.profileFromCreated(profile, nil, nil)
	if err != nil {
		return nil, false, err
	}
	return obj, true, nil
}

// existingBotProfile returns profile when it is a bot, and refuses it
// otherwise.
func (pb *profileBusiness) existingBotProfile(
	ctx context.Context,
	profile *models.Profile,
) (*profilev1.ProfileObject, error) {
	if models.ProfileTypeIDToEnum(profile.ProfileType.UID) != profilev1.ProfileType_BOT {
		return nil, connect.NewError(connect.CodeFailedPrecondition, ErrBotProfileIDNotBot.Error())
	}
	return pb.ToAPI(ctx, profile)
}

func isProfilePrimaryKeyConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation && pgErr.ConstraintName == profilePrimaryKey
}
