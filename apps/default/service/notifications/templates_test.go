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

package notifications_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"text/template"

	notificationv1 "buf.build/gen/go/antinvestor/notification/protocolbuffers/go/notification/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antinvestor/service-profile/apps/default/config"
	"github.com/antinvestor/service-profile/apps/default/service/notifications"
)

type recordingSaver struct {
	saved []*notificationv1.TemplateSaveRequest
	err   error
}

func (r *recordingSaver) TemplateSave(
	_ context.Context, req *notificationv1.TemplateSaveRequest,
) (*notificationv1.TemplateSaveResponse, error) {
	if r.err != nil {
		return nil, r.err
	}
	r.saved = append(r.saved, req)
	return &notificationv1.TemplateSaveResponse{}, nil
}

// TestContactReclaimedTemplate: the template is registered under the name
// the queue sends with, with an email subject and an SMS and an email body
// that render from the queue's payload alone, name no contact, and tell the
// reader what to do if they did not expect it.
func TestContactReclaimedTemplate(t *testing.T) {
	cfg := config.ProfileConfig{MessageTemplateContactReclaimed: "template.profilev1.contact.reclaimed"}
	saver := &recordingSaver{}
	registered, err := notifications.Sync(t.Context(), saver, notifications.All(cfg.MessageTemplateContactReclaimed))
	require.NoError(t, err)
	assert.Equal(t, 1, registered)
	require.Len(t, saver.saved, 1)

	req := saver.saved[0]
	assert.Equal(t, cfg.MessageTemplateContactReclaimed, req.GetName())
	assert.Equal(t, "en", req.GetLanguageCode())
	assert.Equal(t, notifications.Owner, req.GetExtra().AsMap()["owner"])
	data := req.GetData().AsMap()
	assert.NotEmpty(t, data["subject"])

	payload := map[string]any{"reclaimed_at": "2026-12-19T10:00:00Z"}
	for _, channel := range []string{notifications.ChannelSMS, notifications.ChannelEmail} {
		body, ok := data[channel].(string)
		require.True(t, ok, "no %s body", channel)
		tpl, parseErr := template.New(channel).Option("missingkey=error").Parse(body)
		require.NoError(t, parseErr)
		var out strings.Builder
		require.NoError(t, tpl.Execute(&out, payload), "%s body needs more than the queue sends", channel)
		text := out.String()
		assert.Contains(t, text, "2026-12-19T10:00:00Z")
		assert.Contains(t, text, "If you did not", "%s body does not say what to do", channel)
		assert.Contains(t, text, "contact support")
		assert.NotContains(t, body, "detail", "%s body refers to the contact", channel)
		assert.NotContains(t, body, "contact_id")
	}
}

func TestSyncReportsAFailedSave(t *testing.T) {
	saver := &recordingSaver{err: errors.New("unavailable")}
	registered, err := notifications.Sync(t.Context(), saver, notifications.All("template.profilev1.contact.reclaimed"))
	require.Error(t, err)
	assert.Equal(t, 0, registered)
}

func TestTemplatesWithABrokenBodyAreRefused(t *testing.T) {
	broken := notifications.Template{
		Name:   "template.profilev1.broken",
		Bodies: map[string]string{notifications.ChannelSMS: "{{.unclosed"},
	}
	_, err := notifications.Sync(t.Context(), &recordingSaver{}, []notifications.Template{broken})
	require.Error(t, err)
}
