package authz

import "github.com/pitabwire/frame/v3/security"

const (
	NamespaceSetting       = "service_setting"
	NamespaceTenancyAccess = "tenancy_access"
	NamespaceProfileUser   = "profile_user"
)

// Permissions in the service_setting namespace, as declared by the
// settings proto (service_permissions).
const (
	PermissionSettingManage       = "setting_manage"
	PermissionSettingView         = "setting_view"
	PermissionSettingSecretManage = "setting_secret_manage"
	// PermissionSettingSecretRead is bound to no role: tenancy grants it per
	// service account to the integration that consumes a secret.
	PermissionSettingSecretRead = "setting_secret_read"
)

const (
	RoleOwner    = "owner"
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
	RoleMember   = "member"
	RoleService  = "service"
)

// GrantedRelation returns the relation name prefixed with "granted_" for use in
// OPL direct grant relations.
func GrantedRelation(permission string) string {
	return "granted_" + permission
}

// RolePermissions returns the permissions granted by each role, matching the
// proto role_bindings. No role holds PermissionSettingSecretRead.
func RolePermissions() map[string][]string {
	return map[string][]string{
		RoleOwner: {
			PermissionSettingManage, PermissionSettingView, PermissionSettingSecretManage,
		},
		RoleAdmin: {
			PermissionSettingManage, PermissionSettingView, PermissionSettingSecretManage,
		},
		RoleOperator: {
			PermissionSettingView,
		},
		RoleViewer: {
			PermissionSettingView,
		},
		RoleMember: {
			PermissionSettingManage, PermissionSettingView,
		},
		RoleService: {
			PermissionSettingManage, PermissionSettingView,
		},
	}
}

// BuildAccessTuple creates a tenancy_access#member tuple for a user.
func BuildAccessTuple(tenancyPath, profileID string) security.RelationTuple {
	return security.RelationTuple{
		Object:   security.ObjectRef{Namespace: NamespaceTenancyAccess, ID: tenancyPath},
		Relation: RoleMember,
		Subject:  security.SubjectRef{Namespace: NamespaceProfileUser, ID: profileID},
	}
}

// BuildServiceAccessTuple creates a tenancy_access#service tuple for a service bot.
func BuildServiceAccessTuple(tenancyPath, profileID string) security.RelationTuple {
	return security.RelationTuple{
		Object:   security.ObjectRef{Namespace: NamespaceTenancyAccess, ID: tenancyPath},
		Relation: RoleService,
		Subject:  security.SubjectRef{Namespace: NamespaceProfileUser, ID: profileID},
	}
}

// BuildServiceInheritanceTuples creates bridge tuples that allow service bots
// to inherit functional permissions via subject sets.
// Only the bridge tuple is needed — the OPL permits already check the service
// role directly, so explicit granted_* tuples per permission are redundant.
func BuildServiceInheritanceTuples(tenancyPath string) []security.RelationTuple {
	return []security.RelationTuple{{
		Object:   security.ObjectRef{Namespace: NamespaceSetting, ID: tenancyPath},
		Relation: RoleService,
		Subject: security.SubjectRef{
			Namespace: NamespaceTenancyAccess,
			ID:        tenancyPath,
			Relation:  RoleService,
		},
	}}
}
