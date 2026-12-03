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
	"encoding/json"
	"testing"

	profilev1 "buf.build/gen/go/antinvestor/profile/protocolbuffers/go/profile/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/frametests/definition"
	"github.com/pitabwire/util"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/antinvestor/service-profile/apps/default/service/business"
)

// TestPaymentNameReview_ThroughBoundTenancy drives the payment-name flow the
// way production does: tenancy bound by the interceptor, an internal
// service recording names and the person updating from a product
// partition that is not the profile's home partition.
func (s *ProfilePartitionSuite) TestPaymentNameReview_ThroughBoundTenancy() {
	s.WithTestDependancies(s.T(), func(t *testing.T, dep *definition.DependencyOption) {
		f := s.newPartitionFixture(t, dep)
		profileID := f.victim.GetId()

		userCtx := bindLikeInterceptor(s.WithAuthClaims(f.ctx, f.homeTenant, util.IDString(), profileID), t)
		// An internal service holding the service role, as the payment
		// service does.
		paymentCtx := f.serviceCtx

		update := func(ctx2 any, props map[string]any) error {
			st, err := structpb.NewStruct(props)
			require.NoError(t, err)
			ctx := userCtx
			if ctx2 == "payment" {
				ctx = paymentCtx
			}
			_, err = f.server.Update(ctx, &profilev1.UpdateRequest{Id: profileID, Properties: st})
			return err
		}

		require.NoError(t, update("user", map[string]any{"au_name": "John Kamau", "preferred_currency": "usd"}))

		obs, err := json.Marshal(business.PaymentNameObservation{Name: "Grace Achieng", Provider: "mpesa"})
		require.NoError(t, err)

		// The person cannot plant or clear payment names on their profile.
		err = update("user", map[string]any{business.PropertyPaymentNameObservation: string(obs)})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		require.NoError(t, update("payment", map[string]any{business.PropertyPaymentNameObservation: string(obs)}))

		own, err := f.server.GetById(userCtx, &profilev1.GetByIdRequest{Id: profileID})
		require.NoError(t, err)
		props := own.GetData().GetProperties().AsMap()
		require.Equal(t, "USD", props[business.PropertyPreferredCurrency])
		for k, v := range props {
			require.NotContains(t, v, "Achieng", "payer name leaked into property %s", k)
		}

		err = update("user", map[string]any{business.PropertyPaymentIdentityReview: "cleared"})
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.NoError(t, update("payment", map[string]any{business.PropertyPaymentIdentityReview: "cleared"}))

		// A name change by the person from the product partition still
		// re-evaluates (and must not fail the update).
		require.NoError(t, update("user", map[string]any{"au_name": "Grace Achieng"}))
	})
}
