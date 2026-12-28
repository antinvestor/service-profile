# service-profile

The profile service repository contains code necessary to run the service that identifies ant investor actors. This service will answer the question related to who is this and how details like how do we contact them.

### How do I get set up? ###

* The api definition is found at bitbucket.org/antinvestor/api/service
* To update the proto service you need to run the command :
    `protoc -I ../api/service/profile/v1/ ../api/service/profile/v1/papi.proto --go_out=plugins=grpc:grpc/profile`
    `protoc -I ../api/service/health/v1/ ../api/service/health/v1/health.proto --go_out=plugins=grpc:grpc/health`
    `protoc -I ../api/service/notification/v1/ ../api/service/notification/v1/notification.proto --go_out=plugins=grpc:grpc/notification`

    with that in place update the implementation appropriately considering the profile project bare bones.

* Database fixtures and migrations are combined and will be run automatically before the container starts during deployments.

* Dependencies
    Running this project requires an sql database and access to the authentication service
    
* How to run tests execute the command :
    `go test ./...`
    
* Deployment :

    This is an automated process done via bitbucket pipelines.
    Once the code is ready for deployment, merging to develop deploys to the staging environment.
    Merging to master deploys to production so all changes must be thoroughly validated before merging.

## Profile accounts

A PERSON profile owns a chain account. The service derives the address from an
identity salt keyed by a secret read from a mounted file (`ACCOUNTS_SALT_FILE`),
using stawi's derivation code (vendored in
`apps/default/service/accounts/derive`), and stores it on the profile
(`ProfileObject.accounts`). Services map addresses back to profiles with
`ResolveAccounts`, which needs the `account_resolve` permission (service role
only). The service publishes `profile.account_created` and
`profile.accounts_merged` facts.

The `jurisdiction` profile property takes an ISO 3166-1 alpha-2 code.

## Company profiles

Institution profiles hold company brand details (name, logo, description,
website, industry, location) under the same `au_name` / `au_avater_uri` keys
as people, plus `description`, `website`, `industry`, `country` and `city`.
Platform services can create a contactless institution profile and make it
idempotent with `external_ref`. See [docs/COMPANY_PROFILES.md](docs/COMPANY_PROFILES.md).

For configuration and key setup, see
[docs/PROFILE_ACCOUNTS.md](docs/PROFILE_ACCOUNTS.md).

## Development Setup

### Git Hooks

This repository includes a pre-commit hook that automatically runs `make format` before each commit to ensure consistent code formatting.

**Enable the hook:**
```bash
git config core.hooksPath .githooks
```

**What it does:**
- Detects staged `.go` files
- Runs `make format` to apply gofmt/goimports
- If formatting changes any files, the commit is blocked
- You must review and stage the formatted files before committing again

**To disable temporarily:**
```bash
git commit --no-verify
```
    

