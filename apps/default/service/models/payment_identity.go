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

package models

import (
	"time"

	"github.com/pitabwire/frame/v3/data"
)

// Payment identity review statuses.
const (
	PaymentIdentityStatusOK      = "ok"
	PaymentIdentityStatusReview  = "review"
	PaymentIdentityStatusCleared = "cleared"
)

// PaymentNameSignal is a payer name a payment provider reported for a
// successful payment made for a profile (M-Pesa registered name, card
// holder name, …). It is a verification signal for name consistency only.
//
// Purpose (Kenya Data Protection Act, s.25 purpose limitation): spotting
// registrations whose payments are made under names that do not match the
// profile, for admin review. Data minimisation: one row per distinct name
// (by NameKey) per profile, and only the most recent few names are kept;
// the payer's phone or email is never stored, only the contact_id the
// payment used. Rows are never exposed to the profile owner or other
// users; internal service callers (admin tooling) read them.
type PaymentNameSignal struct {
	data.BaseModel

	ProfileID string `gorm:"type:varchar(50);not null;uniqueIndex:idx_payment_name_signal_profile_name,priority:1"`
	// NameKey is NameKey(Name): order-, case- and diacritic-free.
	NameKey string `gorm:"type:varchar(255);not null;uniqueIndex:idx_payment_name_signal_profile_name,priority:2;index:idx_payment_name_signal_name"`
	// Name is the name as the provider reported it (trimmed).
	Name string `gorm:"type:varchar(255);not null"`
	// Provider is the payment integration that reported the name.
	Provider string `gorm:"type:varchar(50)"`
	// ContactID is the profile-service contact the payment was made from,
	// when known.
	ContactID   string    `gorm:"type:varchar(50);index:idx_payment_name_signal_contact"`
	FirstSeenAt time.Time `gorm:"not null"`
	LastSeenAt  time.Time `gorm:"not null"`
	Count       int       `gorm:"not null;default:1"`
}

// TableName pins the table name.
func (PaymentNameSignal) TableName() string { return "payment_name_signals" }

// PaymentIdentityReview is the per-profile outcome of comparing payment
// names with the profile name and with each other. A review only flags a
// profile for an admin to look at: it never blocks or renames anyone.
type PaymentIdentityReview struct {
	data.BaseModel

	ProfileID string `gorm:"type:varchar(50);not null;uniqueIndex:idx_payment_identity_review_profile"`
	Status    string `gorm:"type:varchar(16);not null;index:idx_payment_identity_review_status"`
	// Reasons lists why the profile is under review, comma separated and
	// sorted (see business ReviewReason* constants).
	Reasons               string    `gorm:"type:varchar(255);not null;default:''"`
	SharedContactProfiles int       `gorm:"not null;default:0"`
	SharedNameProfiles    int       `gorm:"not null;default:0"`
	EvaluatedAt           time.Time `gorm:"not null"`
	// ClearedReasons are the reasons an admin cleared; the profile goes
	// back to review only when a reason outside this set appears.
	ClearedReasons string `gorm:"type:varchar(255);not null;default:''"`
	ClearedBy      string `gorm:"type:varchar(50)"`
	ClearedAt      *time.Time
}

// TableName pins the table name.
func (PaymentIdentityReview) TableName() string { return "payment_identity_reviews" }
