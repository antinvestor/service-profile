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

// Package notifications declares the message templates the profile service
// sends and registers them with the notification service from the setup Job.
package notifications

import (
	"context"
	"fmt"
	"text/template"

	notificationv1 "buf.build/gen/go/antinvestor/notification/protocolbuffers/go/notification/v1"
	"google.golang.org/protobuf/types/known/structpb"
)

// SetupStepName names the setup step that registers the templates.
const SetupStepName = "notification-templates"

// Owner is recorded in each registered template's extra.
const Owner = "service_profile"

// Channel bodies, keyed as the notification service routes them.
const (
	ChannelSMS   = "sms"
	ChannelEmail = "email"
	subjectKey   = "subject"
	language     = "en"
)

// Template is one message in every channel it is delivered on.
type Template struct {
	Name      string
	Subject   string
	Bodies    map[string]string
	Variables []string
}

// ContactReclaimed tells a profile's other contacts that one of its contacts
// was given to the person who proved they control it. It names no contact.
func ContactReclaimed(name string) Template {
	return Template{
		Name:    name,
		Subject: "A contact was removed from your account",
		Bodies: map[string]string{
			ChannelSMS: "One of the contacts on your account was removed on {{.reclaimed_at}} because " +
				"someone else proved it is theirs. If you did not expect this, contact support.",
			ChannelEmail: "Hello,\n\n" +
				"One of the email addresses or phone numbers on your account was removed on {{.reclaimed_at}}. " +
				"The person who receives messages at it proved it is theirs by entering a code we sent to it, " +
				"and it now belongs to their own account.\n\n" +
				"Your account and your other contacts are unchanged.\n\n" +
				"If you expected this, there is nothing to do. If you did not, contact support and do not " +
				"share any code you receive.",
		},
		Variables: []string{"reclaimed_at"},
	}
}

// All lists every template the service sends that it registers itself.
func All(contactReclaimedName string) []Template {
	return []Template{ContactReclaimed(contactReclaimedName)}
}

// Saver is the slice of the notification client the sync needs.
type Saver interface {
	TemplateSave(
		ctx context.Context, req *notificationv1.TemplateSaveRequest,
	) (*notificationv1.TemplateSaveResponse, error)
}

// SaveRequest builds the upsert request for t. Every body must parse.
func (t Template) SaveRequest() (*notificationv1.TemplateSaveRequest, error) {
	data := map[string]any{subjectKey: t.Subject}
	for channel, body := range t.Bodies {
		if _, err := template.New(t.Name).Option("missingkey=error").Parse(body); err != nil {
			return nil, fmt.Errorf("template %s, %s body: %w", t.Name, channel, err)
		}
		data[channel] = body
	}
	dataStruct, err := structpb.NewStruct(data)
	if err != nil {
		return nil, err
	}
	vars := make([]any, 0, len(t.Variables))
	for _, v := range t.Variables {
		vars = append(vars, v)
	}
	extra, err := structpb.NewStruct(map[string]any{"owner": Owner, "variables": vars})
	if err != nil {
		return nil, err
	}
	return &notificationv1.TemplateSaveRequest{
		Name:         t.Name,
		LanguageCode: language,
		Data:         dataStruct,
		Extra:        extra,
	}, nil
}

// Sync upserts every template; TemplateSave is keyed by name, so it is
// idempotent. It returns how many were registered before a failure.
func Sync(ctx context.Context, cli Saver, templates []Template) (int, error) {
	for i, t := range templates {
		req, err := t.SaveRequest()
		if err != nil {
			return i, err
		}
		if _, err = cli.TemplateSave(ctx, req); err != nil {
			return i, fmt.Errorf("register template %s: %w", t.Name, err)
		}
	}
	return len(templates), nil
}
