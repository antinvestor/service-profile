package business

import (
	"context"
	"errors"
	"fmt"

	commonv1 "buf.build/gen/go/antinvestor/common/protocolbuffers/go/common/v1"
	settingsv1 "buf.build/gen/go/antinvestor/settingz/protocolbuffers/go/settings/v1"
	"connectrpc.com/connect/v2"
	"github.com/antinvestor/common/freshlogin"
	"github.com/pitabwire/frame/v3/data"
	"github.com/pitabwire/frame/v3/security"
	"github.com/pitabwire/frame/v3/security/authorizer"
	"github.com/pitabwire/frame/v3/workerpool"
	"github.com/pitabwire/util"

	"github.com/antinvestor/service-profile/apps/settings/service/authz"
	"github.com/antinvestor/service-profile/apps/settings/service/models"
	"github.com/antinvestor/service-profile/apps/settings/service/repository"
	"github.com/antinvestor/service-profile/apps/settings/service/secrets"
)

type SettingsBusiness interface {
	Get(context.Context, *settingsv1.GetRequest) (*settingsv1.GetResponse, error)
	List(context.Context, *settingsv1.ListRequest) ([]*settingsv1.SettingObject, error)
	Set(context.Context, *settingsv1.SetRequest) (*settingsv1.SetResponse, error)
	Delete(context.Context, *settingsv1.DeleteRequest) (*settingsv1.DeleteResponse, error)
	ResolveSecret(context.Context, *settingsv1.ResolveSecretRequest) (*settingsv1.ResolveSecretResponse, error)
	Search(
		ctx context.Context,
		msg *commonv1.SearchRequest,
	) (workerpool.JobResultPipe[[]*settingsv1.SettingObject], error)
}

// PermissionChecker checks a service_setting permission for the caller in
// ctx (authorizer.FunctionChecker).
type PermissionChecker interface {
	Check(ctx context.Context, permission string) error
}

type settingsBusiness struct {
	refRepo   repository.ReferenceRepository
	valRepo   repository.SettingValRepository
	auditRepo repository.SettingAuditRepository
	box       *secrets.Box
	checker   PermissionChecker
}

func NewSettingsBusiness(
	refRepo repository.ReferenceRepository,
	valRepo repository.SettingValRepository,
	auditRepo repository.SettingAuditRepository,
	box *secrets.Box,
	checker PermissionChecker,
) SettingsBusiness {
	return &settingsBusiness{
		refRepo:   refRepo,
		valRepo:   valRepo,
		auditRepo: auditRepo,
		box:       box,
		checker:   checker,
	}
}

// require checks permission inline, on top of the interceptor's per-RPC check:
// whether a setting is secret is only known once it is loaded.
func (nb *settingsBusiness) require(ctx context.Context, permission string) error {
	err := nb.checker.Check(ctx, permission)
	if err == nil {
		return nil
	}
	if errors.Is(err, authorizer.ErrPermissionDenied) ||
		errors.Is(err, authorizer.ErrInvalidSubject) ||
		errors.Is(err, authorizer.ErrInvalidObject) {
		return connect.NewError(connect.CodePermissionDenied,
			fmt.Sprintf("%s is required for secret and protected settings", permission))
	}
	return connect.NewError(connect.CodeUnavailable, fmt.Sprintf("check %s: %v", permission, err))
}

// actor is who the audit trail records: the caller's profile id, else its
// token subject; "system" only for work without any caller.
func actor(ctx context.Context) string {
	claims := security.ClaimsFromContext(ctx)
	if claims == nil {
		return "system"
	}
	if id := claims.GetProfileID(); id != "" {
		return id
	}
	if claims.Subject != "" {
		return claims.Subject
	}
	return "system"
}

// fingerprintOf identifies a value in the audit trail. A credential still in
// plain text has none: an unkeyed hash of it would let audit readers confirm
// guesses.
func fingerprintOf(ref *models.SettingRef, val *models.SettingVal) string {
	if val == nil {
		return ""
	}
	if isSecret(ref, val) {
		return val.Fingerprint
	}
	return secrets.PlainFingerprint(val.Detail)
}

func auditEntry(
	ctx context.Context,
	action string,
	ref *models.SettingRef,
	secret bool,
	oldFingerprint, newFingerprint string,
) *models.SettingAudit {
	return &models.SettingAudit{
		Ref:            ref.GetID(),
		Action:         action,
		Actor:          actor(ctx),
		Module:         ref.Module,
		Object:         ref.Object,
		ObjectID:       ref.ObjectID,
		Language:       ref.Language,
		Name:           ref.Name,
		Secret:         secret,
		OldFingerprint: oldFingerprint,
		NewFingerprint: newFingerprint,
	}
}

// load finds a setting's reference and its value; either may be nil. Get and
// Set keep the historical lookup (an empty object id or language matches
// any); exact demands every field, empty ones included, to match, for
// Delete and ResolveSecret.
func (nb *settingsBusiness) load(
	ctx context.Context,
	key *settingsv1.Setting,
	exact bool,
) (*models.SettingRef, *models.SettingVal, error) {
	var sRef *models.SettingRef
	var err error
	if exact {
		if key.GetName() == "" || key.GetModule() == "" {
			return nil, nil, connect.NewError(connect.CodeInvalidArgument,
				"a setting key needs at least a module and a name")
		}
		sRef, err = nb.refRepo.GetExact(ctx, key.GetModule(),
			key.GetName(), key.GetObject(), key.GetObjectId(), key.GetLang())
	} else {
		sRef, err = nb.refRepo.GetByNameAndObjectAndLanguage(ctx, key.GetModule(),
			key.GetName(), key.GetObject(), key.GetObjectId(), key.GetLang())
	}
	if err != nil {
		if data.ErrorIsNoRows(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	vals, err := nb.valRepo.GetByRef(ctx, sRef.GetID())
	if err != nil && !data.ErrorIsNoRows(err) {
		return nil, nil, err
	}
	if len(vals) == 0 {
		return sRef, nil, nil
	}
	return sRef, vals[0], nil
}

func (nb *settingsBusiness) Get(
	ctx context.Context,
	req *settingsv1.GetRequest,
) (*settingsv1.GetResponse, error) {
	sRef, sVal, err := nb.load(ctx, req.GetKey(), false)
	if err != nil {
		return nil, err
	}
	if sVal == nil {
		return &settingsv1.GetResponse{
			Data: &settingsv1.SettingObject{Id: "", Key: req.GetKey(), Value: ""},
		}, nil
	}
	if isSecret(sRef, sVal) {
		if err = nb.require(ctx, authz.PermissionSettingSecretManage); err != nil {
			return nil, err
		}
	}
	return &settingsv1.GetResponse{Data: toAPI(sRef, sVal)}, nil
}

func (nb *settingsBusiness) Set(
	ctx context.Context,
	req *settingsv1.SetRequest,
) (*settingsv1.SetResponse, error) {
	ref := req.GetKey()

	sRef, sVal, err := nb.load(ctx, ref, false)
	if err != nil {
		return nil, err
	}

	sensitive := isSensitive(ref, sRef)
	secret := req.GetSecret() || (sVal != nil && sVal.Secret) || sensitive
	if secret || isProtected(ref, sRef) {
		if err = nb.requireRestrictedWrite(ctx); err != nil {
			return nil, err
		}
	}
	// The lookup above lets a key with empty fields match a fuller one. A
	// credential is only ever written to the setting its key names.
	if sensitive && sRef != nil && !sameKey(ref, sRef) {
		if sRef, sVal, err = nb.load(ctx, ref, true); err != nil {
			return nil, err
		}
	}

	if sRef == nil {
		sRef = &models.SettingRef{
			Name:     ref.GetName(),
			Object:   ref.GetObject(),
			ObjectID: ref.GetObjectId(),
			Language: ref.GetLang(),
			Module:   ref.GetModule(),
		}
		if err = nb.refRepo.Create(ctx, sRef); err != nil {
			return nil, err
		}
	}

	if sVal == nil {
		sVal, err = nb.createValue(ctx, sRef, req.GetValue(), secret)
	} else {
		err = nb.updateValue(ctx, sVal, sRef, req.GetValue(), secret)
	}
	if err != nil {
		return nil, err
	}
	return &settingsv1.SetResponse{Data: toAPI(sRef, sVal)}, nil
}

func (nb *settingsBusiness) createValue(
	ctx context.Context,
	sRef *models.SettingRef,
	value string,
	secret bool,
) (*models.SettingVal, error) {
	sVal := &models.SettingVal{Ref: sRef.GetID()}
	sVal.GenID(ctx)
	if err := nb.writeValue(ctx, sVal, sRef, value, secret); err != nil {
		return nil, err
	}
	entry := auditEntry(ctx, models.AuditActionCreate, sRef, secret, "", fingerprintOf(sRef, sVal))
	if err := nb.valRepo.CreateAudited(ctx, sVal, entry); err != nil {
		return nil, fmt.Errorf("create setting value: %w", err)
	}
	return sVal, nil
}

func (nb *settingsBusiness) updateValue(
	ctx context.Context,
	sVal *models.SettingVal,
	sRef *models.SettingRef,
	value string,
	secret bool,
) error {
	oldFingerprint := fingerprintOf(sRef, sVal)
	if err := nb.writeValue(ctx, sVal, sRef, value, secret); err != nil {
		return err
	}
	entry := auditEntry(ctx, models.AuditActionUpdate, sRef, secret, oldFingerprint, fingerprintOf(sRef, sVal))
	if err := nb.valRepo.UpdateAudited(ctx, sVal, entry); err != nil {
		if errors.Is(err, repository.ErrSettingValVersionConflict) {
			return connect.NewError(connect.CodeAborted,
				"setting was modified concurrently, retry with the latest value")
		}
		return fmt.Errorf("update setting value: %w", err)
	}
	return nil
}

func (nb *settingsBusiness) writeValue(
	ctx context.Context,
	sVal *models.SettingVal,
	sRef *models.SettingRef,
	value string,
	secret bool,
) error {
	if secret {
		if err := nb.box.Seal(ctx, sVal, sRef, value); err != nil {
			return fmt.Errorf("seal secret setting: %w", err)
		}
		return nil
	}
	sVal.Detail = value
	return nil
}

// requireRestrictedWrite allows storing, replacing or deleting a secret or a
// protected setting (see protectedSettings): the caller needs
// setting_secret_manage (else PermissionDenied) and, being a person, a login
// from the last five minutes (else Unauthenticated "fresh login required",
// which clients answer by re-authenticating and retrying). Service accounts
// are exempt from the login check.
func (nb *settingsBusiness) requireRestrictedWrite(ctx context.Context) error {
	if err := nb.require(ctx, authz.PermissionSettingSecretManage); err != nil {
		return err
	}
	return freshlogin.Require(ctx, freshlogin.DefaultMaxAge)
}

func (nb *settingsBusiness) Delete(
	ctx context.Context,
	req *settingsv1.DeleteRequest,
) (*settingsv1.DeleteResponse, error) {
	sRef, sVal, err := nb.load(ctx, req.GetKey(), true)
	if err != nil {
		return nil, err
	}

	secret := isSecret(sRef, sVal)
	if secret || isProtected(req.GetKey(), sRef) {
		if err = nb.requireRestrictedWrite(ctx); err != nil {
			return nil, err
		}
	}
	if sRef == nil {
		return nil, connect.NewError(connect.CodeNotFound, "setting not found")
	}

	response := &settingsv1.SettingObject{Id: "", Key: sRef.ToAPI()}
	if sVal != nil {
		response = toAPI(sRef, sVal)
	}
	entry := auditEntry(ctx, models.AuditActionDelete, sRef, secret, fingerprintOf(sRef, sVal), "")
	// Deleting keeps the row, so a credential in plain text goes with it.
	if err = nb.valRepo.DeleteAudited(ctx, sVal, sRef, entry, secret); err != nil {
		return nil, fmt.Errorf("delete setting: %w", err)
	}
	return &settingsv1.DeleteResponse{Data: response}, nil
}

// ResolveSecret returns a setting's plaintext for a service account holding
// setting_secret_read. The interceptor checks the permission per RPC; it is
// checked again here so the business layer never decrypts without it. A
// secret read is audited before the value is returned: if the audit cannot
// be written, the value is not returned.
func (nb *settingsBusiness) ResolveSecret(
	ctx context.Context,
	req *settingsv1.ResolveSecretRequest,
) (*settingsv1.ResolveSecretResponse, error) {
	if err := nb.require(ctx, authz.PermissionSettingSecretRead); err != nil {
		return nil, err
	}

	sRef, sVal, err := nb.load(ctx, req.GetKey(), true)
	if err != nil {
		return nil, err
	}
	if sVal == nil {
		return nil, connect.NewError(connect.CodeNotFound, "setting not found")
	}

	value, err := nb.box.Open(ctx, sVal, sRef)
	if err != nil {
		util.Log(ctx).WithError(err).WithField("setting_id", sVal.GetID()).Error("could not open secret setting")
		return nil, connect.NewError(connect.CodeInternal, "secret setting could not be decrypted")
	}

	if isSecret(sRef, sVal) {
		entry := auditEntry(ctx, models.AuditActionSecretRead, sRef, true, sVal.Fingerprint, sVal.Fingerprint)
		if err = nb.auditRepo.Create(ctx, entry); err != nil {
			return nil, fmt.Errorf("write setting audit: %w", err)
		}
	}

	resolved := toAPI(sRef, sVal)
	resolved.Value = value
	return &settingsv1.ResolveSecretResponse{Data: resolved}, nil
}

func (nb *settingsBusiness) List(
	ctx context.Context,
	req *settingsv1.ListRequest,
) ([]*settingsv1.SettingObject, error) {
	setting := req.GetKey()
	settingsList, err := nb.refRepo.SearchRef(ctx, setting.GetModule(),
		setting.GetName(), setting.GetObject(), setting.GetObjectId(), setting.GetLang())
	if err != nil {
		return nil, err
	}

	var results []*settingsv1.SettingObject
	var referenceList []string
	sRefMap := map[string]*models.SettingRef{}
	for _, sRef := range settingsList {
		referenceList = append(referenceList, sRef.GetID())
		sRefMap[sRef.GetID()] = sRef
	}

	sValList, getErr := nb.valRepo.GetByRef(ctx, referenceList...)
	if getErr != nil {
		if !data.ErrorIsNoRows(getErr) {
			return results, data.ErrorConvertToAPI(getErr)
		}
	}

	// Secret settings are listed (metadata and fingerprint only) to holders
	// of setting_secret_manage, and left out for everyone else.
	showSecrets, err := nb.mayListSecrets(ctx, sRefMap, sValList)
	if err != nil {
		return nil, err
	}
	for _, val := range sValList {
		sRef, ok := sRefMap[val.Ref]
		if !ok || (isSecret(sRef, val) && !showSecrets) {
			continue
		}
		results = append(results, toAPI(sRef, val))
	}

	return results, nil
}

// mayListSecrets reports whether the caller may see the secret settings
// among vals; the permission is only checked when there is one.
func (nb *settingsBusiness) mayListSecrets(
	ctx context.Context,
	refs map[string]*models.SettingRef,
	vals []*models.SettingVal,
) (bool, error) {
	hasSecret := false
	for _, val := range vals {
		if ref, ok := refs[val.Ref]; ok {
			hasSecret = hasSecret || isSecret(ref, val)
		}
	}
	if !hasSecret {
		return false, nil
	}
	err := nb.require(ctx, authz.PermissionSettingSecretManage)
	if err == nil {
		return true, nil
	}
	if connect.CodeOf(err) == connect.CodePermissionDenied {
		return false, nil
	}
	return false, err
}

func (nb *settingsBusiness) Search(
	_ context.Context,
	_ *commonv1.SearchRequest,
) (workerpool.JobResultPipe[[]*settingsv1.SettingObject], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, "not implemented")
}
