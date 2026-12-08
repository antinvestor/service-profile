import { Namespace, Context } from "@ory/keto-namespace-types"

class profile_user implements Namespace {}

class tenancy_access implements Namespace {
  related: {
    member: (profile_user | tenancy_access)[]
    service: profile_user[]
  }
}

class service_geolocation implements Namespace {
  related: {
    owner: profile_user[]
    admin: profile_user[]
    operator: profile_user[]
    viewer: profile_user[]
    member: profile_user[]
    service: (profile_user | tenancy_access)[]

    granted_location_ingest: (profile_user | service_geolocation)[]
    granted_area_view: (profile_user | service_geolocation)[]
    granted_area_manage: (profile_user | service_geolocation)[]
    granted_route_definition_view: (profile_user | service_geolocation)[]
    granted_route_view: (profile_user | service_geolocation)[]
    granted_route_manage: (profile_user | service_geolocation)[]
    granted_track_view: (profile_user | service_geolocation)[]
    granted_nearby_view: (profile_user | service_geolocation)[]
    granted_area_subjects_view: (profile_user | service_geolocation)[]
    granted_scheduler_run: (profile_user | service_geolocation)[]
  }

  permits = {
    location_ingest: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_location_ingest.includes(ctx.subject),

    area_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.member.includes(ctx.subject) ||
      this.related.operator.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.viewer.includes(ctx.subject) ||
      this.related.granted_area_view.includes(ctx.subject),

    area_manage: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_area_manage.includes(ctx.subject),

    route_definition_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.member.includes(ctx.subject) ||
      this.related.operator.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.viewer.includes(ctx.subject) ||
      this.related.granted_route_definition_view.includes(ctx.subject),

    route_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_route_view.includes(ctx.subject),

    route_manage: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_route_manage.includes(ctx.subject),

    track_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_track_view.includes(ctx.subject),

    nearby_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_nearby_view.includes(ctx.subject),

    area_subjects_view: (ctx: Context): boolean =>
      this.related.admin.includes(ctx.subject) ||
      this.related.owner.includes(ctx.subject) ||
      this.related.service.includes(ctx.subject) ||
      this.related.granted_area_subjects_view.includes(ctx.subject),

    scheduler_run: (ctx: Context): boolean =>
      this.related.service.includes(ctx.subject) ||
      this.related.granted_scheduler_run.includes(ctx.subject),
  }
}
