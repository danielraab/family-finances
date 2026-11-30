# release-pipeline Specification

## Purpose
TBD - created by archiving change go-serves-frontend-docker-ci. Update Purpose after archive.
## Requirements
### Requirement: Single container image combines frontend and backend

A container image build process SHALL produce one image containing the
compiled backend with the frontend's static export embedded, requiring no
additional files or companion containers at runtime.

#### Scenario: Image runs standalone

- **WHEN** the built container image is run with no other services attached
- **THEN** it serves both the frontend site and its `/api/` routes on its
  configured port

### Requirement: CI lints and tests both packages on every push and pull request

Continuous integration SHALL run the frontend's lint and static-build checks,
and the backend's format, vet, and test checks, on every push to `master` and
every pull request, independent of whether an image is published for that run.

Continuous integration SHALL also run a contract check on every push to
`master` and every pull request: it SHALL lint `openapi/openapi.yaml`,
regenerate the frontend's committed API types from it, re-sync the committed
`backend/openapi.yaml` copy from it, and fail if either generated artifact
differs from what is committed.

Continuous integration SHALL build the combined production container image on
every pull request and every push to `master` after the frontend, backend, and
contract checks succeed. These image builds SHALL NOT authenticate with or push
to a registry.

#### Scenario: Frontend check failure blocks publishing
- **WHEN** the frontend lint check or static build fails
- **THEN** CI reports failure and does not build or push a container image

#### Scenario: Backend check failure blocks publishing
- **WHEN** the backend `gofmt`, `go vet`, or `go test` check fails
- **THEN** CI reports failure and does not build or push a container image

#### Scenario: Contract drift blocks the build
- **WHEN** `openapi/openapi.yaml` changed but the committed generated artifacts do not match
- **THEN** the contract check reports failure and no container image is built or pushed

#### Scenario: Malformed OpenAPI document blocks the build
- **WHEN** `openapi/openapi.yaml` does not lint clean
- **THEN** the contract check reports failure

#### Scenario: Pull requests do not publish
- **WHEN** CI runs for a pull request and required checks pass
- **THEN** CI builds the combined production container image without authenticating with or pushing to a registry

#### Scenario: Master pushes do not publish
- **WHEN** CI runs for a push to `master` and required checks pass
- **THEN** CI builds the combined production container image without authenticating with or pushing to a registry

#### Scenario: Ordinary branch pushes do not publish
- **WHEN** CI runs for a push that is not to `master` or a git tag
- **THEN** no pull-request-only CI job runs and no container image is built or pushed to the registry

### Requirement: Pushing a git tag publishes an image tagged with that tag

WHEN all checks pass for a push of a git tag, CI SHALL build the container
image and push it to the GitHub Container Registry tagged with that git
tag's name, plus `latest`. The image build SHALL stamp the binary with
that git tag and the commit it was built from (see `build-version`), so
the published image reports its own identity at runtime.

#### Scenario: Tag push publishes

- **WHEN** a git tag is pushed and the frontend and backend checks pass
- **THEN** CI builds the container image and pushes it to the registry
  tagged with the pushed tag's name and with `latest`
- **AND** the image's `GET /api/version` reports that tag as `version`
  and the tagged commit's hash as `commit`

#### Scenario: Failing checks block a tag publish

- **WHEN** a git tag is pushed but the frontend or backend checks fail
- **THEN** CI reports failure and does not build or push a container image

### Requirement: CI reports non-blocking translation coverage

Continuous integration SHALL run an `i18n-coverage` job on every pull request
and every push to `master`, independently of the frontend, contract, and
backend checks. The job SHALL compute the translation-coverage report defined
by the `web-client-i18n` capability.

The job SHALL publish the report to the GitHub Actions job summary on every
run, and SHALL additionally publish one self-updating comment on pull requests.
Its outcome SHALL NOT block image builds, other CI jobs, or pull-request merges.

#### Scenario: Coverage report runs alongside other checks
- **WHEN** CI runs for a pull request or a push to `master`
- **THEN** the `i18n-coverage` job runs independently of the frontend, contract, and backend jobs

#### Scenario: Job summary always shows the report
- **WHEN** the `i18n-coverage` job completes
- **THEN** the GitHub Actions job summary contains the translation-coverage table

#### Scenario: Pull requests get a self-updating comment
- **WHEN** the `i18n-coverage` job runs for a pull request
- **THEN** the pull request has exactly one coverage comment reflecting the latest run

#### Scenario: A coverage shortfall does not block anything
- **WHEN** a non-English locale is below 100% coverage
- **THEN** the job may fail without blocking a container image build or other CI job

