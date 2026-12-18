package repository_test

import (
	"os"
	"testing"

	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/frame/v3/security"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/service/models"
)

// TestOverdoBotProfiles checks the profiles of Overdo's two service accounts:
// the ids tenancy holds, the name people see for the bot, the bot profile
// type, and that running the migration again changes nothing.
func (rts *RepositoryTestSuite) TestOverdoBotProfiles() {
	t := rts.T()

	rts.WithTestDependancies(t, func(t *testing.T, dep *definition.DependencyOption) {
		ctx, svc := rts.CreateService(t, dep)
		ctx = security.SkipTenancyChecksOnClaims(ctx)
		db := svc.DatastoreManager().GetPool(ctx, datastore.DefaultPoolName).DB(ctx, false)

		load := func() []models.Profile {
			var profiles []models.Profile
			require.NoError(t, db.Where("id IN ?", []string{"dcinh94pf2tc541s3750", "dcinh94pf2tc541s37c0"}).
				Order("id").Find(&profiles).Error)
			return profiles
		}

		profiles := load()
		require.Len(t, profiles, 2)
		for i, want := range []struct{ name, handle string }{
			{"service-overdo", "service.overdo"},
			{"Overdo", "bot.overdo"},
		} {
			require.Equal(t, want.name, profiles[i].Properties.GetString("au_name"))
			require.Equal(t, want.handle, profiles[i].Handle)
			require.Equal(t, "bjt4h376abi8cg3kgr80", profiles[i].ProfileTypeID)
		}

		patch, err := os.ReadFile("../../migrations/0001/20261219_overdo_bot_profiles.sql")
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(patch)).Error)
		require.Equal(t, profiles, load())
	})
}
