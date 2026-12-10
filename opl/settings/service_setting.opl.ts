import { Namespace, Context } from "@ory/keto-namespace-types"

class profile_user implements Namespace {}

class tenancy_access implements Namespace {
  related: {
    member: (profile_user | SubjectSet<tenancy_access, "member">)[]
    service: (profile_user | SubjectSet<tenancy_access, "service">)[]
  }
}

class service_setting implements Namespace {
  related: {
    owner: profile_user[]
    admin: profile_user[]
    operator: profile_user[]
    viewer: profile_user[]
    member: profile_user[]
    service: (profile_user | tenancy_access)[]

    granted_setting_view: (profile_user | service_setting)[]
    granted_setting_manage: (profile_user | service_setting)[]
    granted_setting_secret_manage: (profile_user | service_setting)[]
    granted_setting_secret_read: (profile_user | service_setting)[]
  }

  permits = {
    setting_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.member.includes(ctx.subject) ||
      this.related.operator.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.viewer.includes(ctx.subject) ||
      this.related.granted_setting_view.includes(ctx.subject),

    setting_manage: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.member.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_setting_manage.includes(ctx.subject),

    setting_secret_manage: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.granted_setting_secret_manage.includes(ctx.subject),

    setting_secret_read: (ctx: Context): boolean =>
      this.related.granted_setting_secret_read.includes(ctx.subject),
  }
}
