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

package events

import (
	"context"
	"errors"
	"io"
	"time"

	commonv1 "buf.build/gen/go/antinvestor/common/protocolbuffers/go/common/v1"
	"buf.build/gen/go/antinvestor/notification/connectrpc/go/v2/notification/v1/notificationv1connect"
	notificationv1 "buf.build/gen/go/antinvestor/notification/protocolbuffers/go/notification/v1"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/tenancy"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/repository"
)

const ContactReclaimedEventHandlerName = "contact.reclaimed.queue"

// ContactReclaimedNotice asks for the other contacts of a profile to be told
// that one of its contacts was moved to the person who proved it.
type ContactReclaimedNotice struct {
	ContactID     string    `json:"contact_id"`
	FromProfileID string    `json:"from_profile_id"`
	ReclaimedAt   time.Time `json:"reclaimed_at"`
}

type ContactReclaimedQueue struct {
	cfg             *config.ProfileConfig
	contactRepo     repository.ContactRepository
	notificationCli notificationv1connect.NotificationServiceClient
}

func NewContactReclaimedQueue(
	cfg *config.ProfileConfig,
	contactRepo repository.ContactRepository,
	notificationCli notificationv1connect.NotificationServiceClient,
) *ContactReclaimedQueue {
	return &ContactReclaimedQueue{cfg: cfg, contactRepo: contactRepo, notificationCli: notificationCli}
}

func (q *ContactReclaimedQueue) Name() string { return ContactReclaimedEventHandlerName }

func (q *ContactReclaimedQueue) PayloadType() any { return &ContactReclaimedNotice{} }

func (q *ContactReclaimedQueue) Validate(_ context.Context, payload any) error {
	notice, ok := payload.(*ContactReclaimedNotice)
	if !ok {
		return errors.New("invalid payload type, expected *ContactReclaimedNotice")
	}
	if notice.ContactID == "" || notice.FromProfileID == "" {
		return errors.New("a reclaimed contact notice needs the contact and the profile it left")
	}
	return nil
}

// Execute tells each contact still linked to the profile the contact left.
// The message carries no detail of the contact that moved. Delivery is best
// effort: a failure is logged, not retried, so a missing template cannot
// hold the queue.
func (q *ContactReclaimedQueue) Execute(ctx context.Context, payload any) error {
	notice, ok := payload.(*ContactReclaimedNotice)
	if !ok {
		return errors.New("invalid payload type, expected *ContactReclaimedNotice")
	}
	logger := util.Log(ctx).WithFields(map[string]any{
		"contact_id": notice.ContactID,
		"profile_id": notice.FromProfileID,
		"type":       q.Name(),
	})

	// The profile's contacts may be stored in any partition.
	contactCtx := tenancy.WithSystemPrincipal(ctx, tenancy.SystemPrincipal{
		ServiceName: VerificationPrincipal,
		Reason:      "tell a profile's contacts that one of them was reclaimed",
		AllowGlobal: true,
	})
	contacts, err := q.contactRepo.GetByProfileID(contactCtx, notice.FromProfileID)
	if err != nil {
		logger.WithError(err).Warn("could not load the contacts to tell of a reclaimed contact")
		return nil
	}

	vars := data.JSONMap{"reclaimed_at": notice.ReclaimedAt.UTC().Format(time.RFC3339)}
	variables := vars.ToProtoStruct()
	messages := make([]*notificationv1.Notification, 0, len(contacts))
	for _, c := range contacts {
		if c.GetID() == notice.ContactID {
			continue
		}
		messages = append(messages, &notificationv1.Notification{
			Recipient: &commonv1.ContactLink{
				ProfileType: "Profile",
				ProfileId:   notice.FromProfileID,
				ContactId:   c.GetID(),
			},
			Payload:     variables,
			Language:    c.Language,
			Template:    q.cfg.MessageTemplateContactReclaimed,
			OutBound:    true,
			AutoRelease: true,
		})
	}
	if len(messages) == 0 {
		return nil
	}

	resp, err := q.notificationCli.Send(ctx, &notificationv1.SendRequest{Data: messages})
	if err != nil {
		logger.WithError(err).Warn("could not tell a profile's contacts of a reclaimed contact")
		return nil
	}
	defer func() { _ = resp.Close() }()
	for {
		if _, err = resp.Receive(); err != nil {
			if !errors.Is(err, io.EOF) {
				logger.WithError(err).Warn("telling a profile's contacts of a reclaimed contact failed")
			}
			return nil
		}
	}
}
