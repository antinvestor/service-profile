# Company (institution) profiles

A company is a profile-service **INSTITUTION** profile (`ProfileType.INSTITUTION`).
Its `properties` hold the brand details applicants see beside a job:

| Property | Notes |
|----------|-------|
| `au_name` | Display name, 2-100 plain-text characters. Reuses the person display name key so profile widgets and resolvers work unchanged. |
| `au_avater_uri` | Logo URL: `https://` (public job pages) or durable `mxc://server/mediaId`. Reuses the person avatar key. |
| `description` | Plain-text company description, at most 2000 characters (newlines allowed). |
| `website` | `http://` or `https://` URL, at most 300 characters. |
| `industry` | Industry or sector, at most 100 characters. |
| `country` | ISO 3166-1 alpha-2 country code (`KE`); stored upper-case and checked against known countries. |
| `city` | City, at most 100 characters. |
| `external_ref` | Optional caller-owned idempotency reference, 1-200 `[A-Za-z0-9_.:-]` characters. Globally unique among live profiles and immutable after creation. |

## Creating a company profile

Platform services (an internal service account) create an institution
profile without a contact:

```go
resp, err := profileClient.Create(ctx, &profilev1.CreateRequest{
    Type: profilev1.ProfileType_INSTITUTION,
    // CreateRequest.contact is required by the wire contract (3-255 chars);
    // for a platform-service institution a non-address value is a reference,
    // not a contact, and no contact is attached.
    Contact: externalRef,
    Properties: props, // includes external_ref
})
```

A retry with the same `external_ref` returns the existing profile instead of
creating a duplicate. `external_ref` cannot be changed by `Update`; a patch
repeating the current value is ignored and any other value is refused.

`Update` records changed properties in the property ledger; a partial update
keeps the fields the profile was created with (the JSONB cache overlays the
latest ledger entries on those creation values, so partial updates never lose
them). People may still create institution profiles with a real contact (as
before), but cannot create a contactless company profile.

## Updating

`Update` accepts a partial property patch. Company validation runs on every
institution property patch and normalises the values in place. An empty
string clears a field (for example a removed logo or website). `country` is
validated against the seeded countries table; `website` must be http(s);
`au_avater_uri` must be `https://` or a well-formed `mxc://` reference.

## Notes

- Profiles are homed in the platform root partition; platform services call
  from their home partition (no workspace `X-Partition-Id` header).
- Wiki: the ATS company workspace stores the profile id and reuses one
  profile across all of its jobs; see
  `stawi-opportunities/opportunities/docs/superpowers/specs/2026-12-27-company-profiles.md`.
