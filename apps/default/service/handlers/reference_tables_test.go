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

package handlers_test

import (
	"strings"
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"github.com/pitabwire/frame/v3/datastore"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/service/authz"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

// TestPeopleReadReferenceData: profile types, relationship types and
// countries are global reference data. A person whose tenancy is bound to
// their own partition still resolves them when adding an address or a
// relationship type, and an owner creating a profile
// resolves the profile type.
func (s *ProfilePartitionSuite) TestPeopleReadReferenceData() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newPartitionFixture(t, dep)
		profileID := f.victim.GetId()
		personCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, f.homeTenant, f.homePart, profileID), t)

		withAddress, err := f.server.AddAddress(personCtx, &profilev1.AddAddressRequest{
			Id: profileID,
			Address: &profilev1.AddressObject{
				Id: util.IDString(), Name: "home", Country: "KEN", City: "Nairobi", Extra: "near the main market",
			},
		})
		require.NoError(t, err, "a person could not resolve the country")
		assert.Len(t, withAddress.GetData().GetAddresses(), 1)

		dbPool := f.server.Service.DatastoreManager().GetPool(f.ctx, datastore.DefaultPoolName)
		relationships := repository.NewRelationshipRepository(f.ctx, dbPool, f.server.Service.WorkManager())
		relType, err := relationships.RelationshipType(personCtx, profilev1.RelationshipType_AFFILIATED)
		require.NoError(t, err, "a person could not resolve the relationship type")
		assert.NotEmpty(t, relType.GetID())

		ownerID := "owner-" + util.RandomAlphaNumericString(6)
		ownerCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, f.homeTenant, f.homePart, ownerID), t)
		s.SeedTenantRole(ownerCtx, f.server.Service, f.homeTenant, f.homePart, ownerID, authz.RoleOwner)
		created, err := f.server.Create(ownerCtx, &profilev1.CreateRequest{
			Type:    profilev1.ProfileType_PERSON,
			Contact: strings.ToLower(util.RandomAlphaNumericString(10)) + "@reference.testing.com",
		})
		require.NoError(t, err, "an owner could not resolve the profile type")
		assert.Equal(t, profilev1.ProfileType_PERSON, created.GetData().GetType())
	})
}
