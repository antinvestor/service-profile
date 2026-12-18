package authz

import "github.com/pitabwire/frame/v3/security"

const (
	NamespaceProfile       = "service_profile"
	NamespaceTenancyAccess = "tenancy_access"
	NamespaceProfileUser   = "profile_user"
)

const (
	PermissionProfileView         = "profile_view"
	PermissionProfileCreate       = "profile_create"
	PermissionProfileUpdate       = "profile_update"
	PermissionProfilesMerge       = "profile_merge"
	PermissionContactsManage      = "contact_manage"
	PermissionRosterView          = "roster_view"
	PermissionRosterManage        = "roster_manage"
	PermissionAddressManage       = "address_manage"
	PermissionRelationshipsView   = "relationship_view"
	PermissionRelationshipsManage = "relationship_manage"
	// PermissionAccountResolve maps chain addresses to profiles. It is bound
	// to the service role only.
	PermissionAccountResolve = "account_resolve"
	// PermissionBotProfileEnsure creates service account bot profiles. It is
	// bound to no role, not even the service role: only tenancy's service
	// account is granted it, by name.
	PermissionBotProfileEnsure = "bot_profile_ensure"
	// PermissionContactReclaim gives a never-proven contact to the person
	// who has just proven it. It is bound to no role, not even the service
	// role: only the sign-in service's account is granted it, by name.
	PermissionContactReclaim = "contact_reclaim"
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

// RolePermissions returns the permissions granted by each role. A person
// changes their own profile, contacts and addresses through the self-service
// paths, so no human role holds profile_update, profile_merge,
// contact_manage or address_manage: those are for platform services.
func RolePermissions() map[string][]string {
	partitionAdmin := []string{
		PermissionProfileView, PermissionProfileCreate,
		PermissionRosterView, PermissionRosterManage,
		PermissionRelationshipsView, PermissionRelationshipsManage,
	}
	return map[string][]string{
		RoleOwner: partitionAdmin,
		RoleAdmin: partitionAdmin,
		RoleOperator: {
			PermissionRosterView, PermissionRosterManage, PermissionRelationshipsView,
		},
		RoleViewer: {
			PermissionRosterView, PermissionRelationshipsView,
		},
		RoleMember: {},
		RoleService: {
			PermissionProfileView, PermissionProfileCreate, PermissionProfileUpdate,
			PermissionProfilesMerge, PermissionContactsManage,
			PermissionRosterView, PermissionRosterManage, PermissionAddressManage,
			PermissionRelationshipsView, PermissionRelationshipsManage, PermissionAccountResolve,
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
		Object:   security.ObjectRef{Namespace: NamespaceProfile, ID: tenancyPath},
		Relation: RoleService,
		Subject: security.SubjectRef{
			Namespace: NamespaceTenancyAccess,
			ID:        tenancyPath,
			Relation:  RoleService,
		},
	}}
}
