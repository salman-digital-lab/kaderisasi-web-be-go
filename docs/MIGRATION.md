# Migration from Adonis web-be

This service replaced the AdonisJS public member API (`../kaderisasi-web-be`). It
listens on port **3333** and serves every `/v2` route web-be had, with the same
contract. During phases 0–6 it reverse-proxied unported routes to Adonis
(`WEB_BE_LEGACY_URL`); phase 7 removed the proxy, so the variable is now ignored.

HTTP and middleware live in `internal/webapi`. The learner JWT lives in
`internal/auth`, and sqlc queries in `database/queries` → `internal/dbgen`.

## Phases

| Phase | Scope | Status |
| --- | --- | --- |
| 0 | Service, config, request id/logging, CORS, learner JWT, auth middleware, proxy, `/health` | **Done** |
| 1 | `auth/*`: register, login, Google, check-email, forgot/reset password (SMTP mailer), logout | **Done**: `scripts/contract-auth.mjs` passes 47/47 |
| 2 | Public reads: activities, categories, clubs, monthly achievements, certificate verify/show (with throttle) | **Done**: `scripts/contract-public.mjs` passes 210/210, byte for byte |
| 3 | Profiles, picture, history, notifications, achievements, ruang-curhat, members/submit | **Done**: `scripts/contract-members.mjs` passes 180/180 (one key-order note, below) |
| 4 | Activity and club registrations | **Done**: covered by `scripts/contract-forms.mjs` |
| 5 | Custom forms, sessions, responses, uploads | **Done**: `scripts/contract-forms.mjs` passes 264/264 together with phase 4, including concurrent duplicate registrations |
| 6 | Courses and the remaining certificate routes | **Done**: `scripts/contract-courses.mjs` passes 181/181 |
| 7 | Remove the proxy; native `404` for unknown routes; production cut-over | **Done**: `scripts/contract-routing.mjs` passes 25/25; live in production since 2026-10-21 (below) |

Every phase must pass the contract diff against Adonis for the routes it moves, plus
`make check` and `make test-unit`. It also ports the matching web-be Japa specs.

## Contract checks

`make test-contract` runs `scripts/contract-auth.mjs` (phase 1),
`scripts/contract-public.mjs` (phase 2), `scripts/contract-members.mjs` (phase 3) and
`scripts/contract-forms.mjs` (phases 4 and 5) and `scripts/contract-courses.mjs` (phase 6) on the
shared harness in `scripts/contract-lib.mjs`.
Each one does the following:

1. Creates an owned schema `web_go_<run>` in the test database and migrates it with Ace
   from `../kaderisasi-admin-be`.
2. Starts Adonis web-be and this service against that schema, with a synthetic `APP_KEY`
   and a local SMTP sink.
3. Sends the same requests to both, then compares status, content type, JSON body
   (including key order) and the resulting `public_users`/`profiles` rows.
4. Runs the Go integration tests (`-tags=integration`) inside the same schema.
5. Drops the schema, also on failure. A results summary is written to
   `.artifacts/contract-auth.json`.

Every compared request is also appended to `.artifacts/contract-calls.log` (method, path,
Adonis status), so route coverage can be checked against `node ace list:routes --json`:
all 58 web-be routes are exercised, and all but three with a 2xx answer (the two club
routes that never succeed in web-be, and Google sign-in, which needs real Google and is
covered by unit tests against a fake).

It needs `../kaderisasi-web-be` with `node_modules`, `../kaderisasi-admin-be` with
`node_modules`, and `../env/test/*`. Ports 3346/3347 must be free.

Phase 1 coverage:
- every validation shape;
- JSON, form and query-string input;
- duplicate and mixed-case emails;
- a null password, a non-scrypt hash, and inactive accounts;
- tokens used across the two implementations;
- recovery email headers and HTML;
- reset links mailed by one side and accepted by the other.

Phase 2 coverage: synthetic fixtures for activities, clubs (rich text, media, registration
info and open/closed states), leadership roles, the monthly leaderboard and issued
certificates, including malformed snapshots. Requests cover:
- every pagination edge (0, negative, fractional, NaN, Infinity, repeated parameters);
- search wildcards and filters that fail in PostgreSQL;
- encoded route parameters;
- ISO month forms;
- the shared 30-per-minute certificate throttle.

Responses are compared byte for byte, including key order and error text.

Google sign-in is checked against Adonis for its validation and configuration answers.
The code exchange and ID-token checks are unit-tested against a fake Google
(`internal/google`), and `google_account.spec.ts` is ported as an integration test
(`internal/member`).

## Compatibility rules implemented in phase 0

- **Learner JWT** (`internal/auth/public.go`): HS256 with `APP_KEY`, payload
  `{userId, email, aud: "kaderisasi-public", iat, exp}`, 1-day expiry. Tokens are
  byte-identical to `@maximemrf/adonisjs-jwt`/`jsonwebtoken` output for the same inputs.
  `TestPublicAccessAdonisInteroperability` checks both directions through
  `scripts/crypto-fixture.cjs`.
- **Accepted tokens**: same as the Adonis guard (valid signature, `exp` checked when
  present, numeric `userId` of an existing `public_users` row; account status is not
  checked), with two deliberate tightenings:
  - only HS256 is accepted;
  - a token with a non-learner audience (for example an admin token) is rejected.
    Adonis ignores the audience and would read an admin id as a learner id.
  Legacy tokens without `aud` stay valid.
- **Token source**: a cookie named exactly `token` wins, otherwise the text after
  `Bearer ` in `Authorization`. Adonis's fallback regex also matched cookie names
  ending in `token` (for example `admin_refresh_token`), which could only cause false
  401s; that quirk is not reproduced.
- **401 from `auth`**: plain text `Unauthorized access`, `text/plain; charset=utf-8`.
  The JWT guard has no JSON renderer, so Adonis falls back to the plain message.
- **`courseAudience`**: `Cache-Control: private, no-store`. The bearer header token must
  have the learner audience, an `exp`, and the authenticated user's id; otherwise
  `401 {"message":"UNAUTHORIZED"}`.
- **CORS** (`config/cors.ts`: origin `*` with credentials, methods
  `GET,HEAD,POST,PUT,DELETE`, any requested header, max age 90). Go answers every
  preflight (`OPTIONS` with `Origin`, always 204) and adds the origin and credentials
  headers to every other response.
- **Request id**: a valid `X-Request-Id` (≤128 chars, `[A-Za-z0-9._:-]`) is kept,
  otherwise a UUID is issued. The id is forwarded to Adonis, which reuses it, and is sent
  back once.
- **Logging**: `>=400` warns and `>=500` errors, with `request_id` and `actor_user_id`
  fields. Successful requests log at debug level.
- **Proxy** (phases 0–6, removed in phase 7): method, path, query, body, cookies and
  headers were forwarded unchanged to Adonis.

## Deliberate deviations (phase 1)

- **Framework error bodies:** Adonis runs with `NODE_ENV=development` (the prod env file
  says so too), so bodyparser errors include `frames` with server stack traces. Go returns
  the same status, `message`, `name` and `status` without frames. For malformed JSON, V8's
  `SyntaxError` wording is reproduced only for a truncated document ("Unexpected end of
  JSON input"); other syntax errors say "Invalid JSON body".
- **500 `GENERAL_ERROR` bodies from database failures** carry Go/pgx error text, not
  knex's `insert into ... - <message>` text.
- **Nested form/query keys** (`a[b]=`, `a.b=`) are not expanded the way the `qs` library
  does. No auth route reads nested input.
- **Education entries must name their institution.** Adonis accepted an education entry
  with an empty `institution`. Go rejects it on `PUT /v2/profiles` and `members/submit`
  (Vine-style `required` issue on `education_history.N.institution`, from
  `validators.EducationInstitutions`), and on custom form submissions and guest
  registrations (`422 INVALID_FORM_SUBMISSION`, from `forms.ValidateSubmission` and
  `forms.GuestEducationErrors`). An optional `current_education` answer left entirely
  blank is still accepted. The mirrored schemas and `forms.Validate` are unchanged, so the
  differential unit tests still compare like for like; `make test-contract` will differ
  from Adonis only for payloads with an institution-less entry.
- **Profile strings are checked against their column lengths.** Adonis had no length rule,
  so a value longer than its `profiles` varchar column (for example a pasted Instagram
  profile link in `instagram`, 50 characters) failed in PostgreSQL and came back as
  `500 GENERAL_ERROR`. Go rejects it before the write on `PUT /v2/profiles` and
  `members/submit` with a Vine-style `maxLength` issue (same status and body shape as the
  other validation issues there; `message` is "The instagram field must not be greater
  than 50 characters"), from `validators.ProfileLengths`. Limits: `name` and `linkedin`
  255, `country` 100, `personal_id`, `line`, `instagram` and `tiktok` 50, `whatsapp` 35.
  The mirrored schemas are unchanged.
- **Activity registration enforces `activities.minimum_level`.** Adonis never checked it;
  only the activity page hid the register button. For a logged-in member whose
  `profiles.level` is below the activity's minimum (a missing level counts as 0), Go
  answers `403 MINIMUM_LEVEL_NOT_MET` on `POST /v2/custom-forms/register` and on the
  activity form's session and upload routes (`forms.RequireLevel`). Guests are exempt:
  they have no level, and guest registration is opt-in per activity. So that the form
  page can turn the member away up front, `GET /v2/custom-forms/by-feature` adds
  `minimum_level` to `data` for `activity_registration` (not for `view=success`).
  `make test-contract` differs from Adonis on that extra key and for under-level members.
- **Institutions come from the universities list.** Adonis stored any text. Go accepts an
  institution only when it is a `universities.name`, or a name the member's stored profile
  already holds for a non-school entry (so profiles saved earlier stay editable). SMA/SMK
  (`degree: "high_school"`) entries are exempt: schools are free text. Applied on
  `PUT /v2/profiles` and `members/submit` (issue with rule `database.exists` on
  `education_history.N.institution`), and on custom form answers and guest data
  (`422`, "Institusi pada … harus dipilih dari daftar."). See `internal/webapi/institutions.go`.
- **`extra_data` (jsonb)** is passed through compacted. JavaScript's reordering of
  integer-like object keys is not reproduced.
- **Unicode edge cases:** a lone UTF-16 surrogate, and the few characters whose lower-case
  form differs between JavaScript and Go (e.g. `İ`).

## Phase 2 notes

- **Rich text:** `internal/richtext` ports htmlparser2 12 (tokenizer, parser, entity
  decoding), sanitize-html 2.17.6 with web-be's allowlist, launder's `naughtyHref`, and
  the postcss rules the `style` filter relies on. `TestSanitizeMatchesSanitizeHTML`
  compares it byte for byte with the Node library on handwritten cases plus 20,000
  generated inputs. Set `RICHTEXT_FUZZ=<n>` for a wider run with a random seed
  (200,000 inputs matched). The CSS emulation is not a full postcss: exotic style
  values (nested blocks mixed with declarations, comments inside words) could still
  differ. Only the `text-align` keyword values are ever kept.
- **Database error text** now matches knex (`<sql with $n> - <PostgreSQL message>`) for
  the phase 2 queries, including invalid ids and filters and a negative `per_page`. The
  phase 1 note about pgx error text still applies to the auth routes.
- **Route parameters** are read undecoded from the request target, as Adonis does
  (`%20SAL-0002` is not a valid code; `slug-with-%C3%BC` does not match `slug-with-ü`).
- **`month`** (monthly leaderboard) supports Luxon's common ISO forms: calendar,
  ordinal and week dates, an optional time, and `Z`/offset. Rarer Luxon inputs are
  treated as invalid, which (like Adonis) queries `month IS NULL`.
- **Repeated `category` / `club_id`** query parameters use the first value; knex would
  build an array comparison. The frontend never repeats them.
- **Throttle:** the same per-process buckets keyed by `request.ip()` (proxy-addr trusting
  loopback only), shared by both certificate routes. Behind Coolify's proxy every
  client still shares one bucket, as with Adonis today.

## Phase 3 notes

- **Twin schemas.** Mutating routes run against two owned schemas (`web_go_<run>_a` for
  Adonis, `_g` for Go) seeded identically, so database state is compared row by row after
  the same request sequence. Each server gets its own fake S3; object keys, content types,
  ACLs and deletions are compared.
- **Validation** (`internal/vine`, `internal/validators`): every web-be validator is ported
  and fuzzed against web-be's own modules (`scripts/webbe-validators-fixture.mjs`, 4,812
  cases), including the `vine.file` macro (size, then extension; ordered `meta`).
- **Multipart** (`internal/webapi/body.go`, `internal/filetype`): bodyparser's
  `{...query, ...body}` merge, empty strings to `null`, and file-type 20.5 detection
  (magic bytes for supported extensions, otherwise the name's extension; OOXML via
  `[Content_Types].xml`), checked against the Node library.
- **Profile updates** keep Lucid's dirty tracking (`birth_date` is always dirty;
  `updated_at` only moves when something changed) and knex's insert/update error text.
- **Known differences:**
  - Profile pictures are encoded with govips, not sharp: same limits (40 MP input),
    resize (512×512 inside), format (WebP q82) and key layout, but the bytes differ.
  - Adonis preloads `university`/`province`/`city` concurrently, so their key order in
    `GET /v2/profiles` varies between Adonis runs. Go always uses that declaration order.
  - Responses where Adonis serializes `error.stack` or framework 500 frames carry the
    same status and message without stack text.
  - V8's legacy (non-ISO) `Date` parsing is supported for the common forms only.

## Phase 4 and 5 notes

- **Registrations** keep web-be's transactions and row locks (activity `FOR UPDATE` on guest
  and form registration, registration `FOR UPDATE` on questionnaire edits and club
  cancellation, form `FOR UPDATE` before a club registration). A response returned inside a
  transaction still commits it, as with `db.transaction`. Club unique violations answer
  `409 ALREADY_REGISTERED`.
- **Forms** (`internal/forms`): submission validation, routing, `schemaHash` (ICU collation
  via `golang.org/x/text/collate`) and the attachment claim rules are ported and fuzzed
  against web-be's own modules (`scripts/forms-fixture.mjs`, `scripts/collate-fixture.mjs`).
  Standalone submissions validate `profile_data` sections like any other section.
- **Uploads**: `processFormFile` is ported. PDFs are checked by `internal/pdfcheck`, a
  lenient structural reader matched against pdf-lib (`scripts/pdf-fixture.mjs`); it is not a
  full PDF parser, so unusual files could still be judged differently. Images are converted
  with govips (2400×2400 inside, WebP q85): dimensions match sharp, bytes and sizes do not.
  Objects are written with `ACL: private` and `Cache-Control: private, no-store` under
  `custom-forms/<form id>/<uuid>.<ext>`, and orphaned objects are removed as in web-be.
- **Multipart** parsing follows `@poppinss/multiparty`: `name`/`filename` come from its
  `Content-Disposition` regexes (control characters allowed, `%22`/`\"` and `&#NNNN;`
  decoded, text after the last backslash). Go's `mime/multipart` is not used because it
  rejects such headers and strips directories from file names.
- **Session tokens** in the harness are random per server, so requests that carry one are
  sent with the token each server issued.
- **Known differences:** Adonis preloads a club registration's `club` and `roles`
  concurrently, so their key order varies; Go always writes `club` first. Uncaught errors
  answer with the same `message`, `name` and `status` but without debug `frames`.

## Phase 6 notes

- **Courses** keep `course_service.ts`'s queries (published, `minimum_level` against the
  member's profile level, soft-deleted lessons and documents excluded), its pagination
  (`page` ≤ 1,000,000, `per_page` ≤ 100, unescaped `ILIKE` search) and its
  `course_lesson_progress` upsert. Course ids must match `^[1-9]\d*$` and fit an int4;
  anything else is `404 COURSE_NOT_FOUND`. Documents stream from S3 as
  `attachment; filename="materi.pdf"; filename*=UTF-8''<encodeURIComponent(name)>`.
- **Owner certificate routes** (`registrations/:id`, `:id/download`, `code/:code/access`,
  `code/:code/download`) return the stored snapshots (`buildIssuedResponseData`) and keep
  the issued-only, revoked (`410`) and replacement-code (`current_code`) rules. Malformed
  template snapshots fail with V8's `TypeError` message, as the uncaught Adonis error does.
- With phase 6 every web-be route is served by Go.

## Phase 7 notes

- **Unknown routes** answer like Adonis's `E_ROUTE_NOT_FOUND`:
  `404 {"message":"Cannot <METHOD>:<raw path>","name":"Exception","status":404}`, with CORS
  headers, for any method on any path no route matches (including a known path with
  another method; Go's `405` is never produced).
- **Path matching** follows the Adonis router: one trailing slash is ignored
  (`/v2/activities/` lists activities), nothing is cleaned or redirected, and an empty,
  `.` or `..` segment can fill a route parameter (`/v2/activities//` asks for the slug `""`)
  but never a literal segment (`/v2//activities` is a 404). Paths are case-sensitive.
- `GET /health` answers `{"status":"ok"}`; `HEAD` is accepted wherever `GET` is.
- CORS headers are now added to every response (there are no proxied responses left).

## New routes after the migration

- **Pembinaan Beasiswa Perintis** (`/v2/perintis/*`, `internal/perintis`,
  `internal/webapi/perintis_routes.go`) is a new feature for
  `kaderisasi-perintis-fe`, not a web-be port, so `make test-contract` does not
  cover it. It deliberately uses its own contract: `{"message":"OK","data":…}`
  with camelCase fields, Indonesian failure messages, JSON bodies (uploads as
  data URLs up to 5 MB) and private files streamed by `GET /v2/perintis/files`.
  Sign-in stays on the existing `/v2/auth/*` routes. See
  `../kaderisasi-admin-be-go/docs/PERINTIS.md` for the data, shared code and
  verification (`go test -tags=integration ./internal/perintis/`).
- **P3RI committee registration** (`/v2/p3ri/*`, `internal/p3ri`,
  `internal/webapi/p3ri_routes.go`) is a new feature for `p3ri-salmanitb`
  (p3ri.salmanitb.com), not a web-be port, so `make test-contract` does not cover
  it. Same contract style as Perintis: `{"message":"OK","data":…}`, Indonesian
  failure messages, uploads as data URLs up to 5 MB, private files streamed by
  `GET /v2/p3ri/files`. See `docs/P3RI.md`.
- **Member email change** (`/v2/profiles/email-change*`,
  `PUT /v2/auth/confirm-email-change`, `internal/emailchange`,
  `internal/webapi/email_change_routes.go`) is new for `kaderisasi-web-fe`'s
  profile page, not a web-be port, so `make test-contract` does not cover it.
  Refusals answer `{"message": CODE}` with a real status (not web-be's 500). See
  `docs/EMAIL_CHANGE.md`.

## Behaviour kept on purpose (looks odd, but clients depend on it)

- `GET /v2/activities` answers with the key `messages` (not `message`).
- Club descriptions and registration info are sanitized; activity descriptions are not.
- The default monthly leaderboard queries today's date, not the first of the month.

- Auth validation failures answer **500**, with `{message: <first message>, error: [...]}`.
  `forgot-password` answers `{message: "GENERAL_ERROR", error: "Validation failure"}`.
- Login looks the email up after lower-casing it, so a stored mixed-case email cannot log
  in with a password; Google sign-in matches case-insensitively. Login does not check
  `account_status`.
- A password hash that is not scrypt simply fails with `401 WRONG_PASSWORD`.
- Logout only answers `LOGOUT_SUCCESS`; learner JWTs cannot be revoked.
- Reset links are reusable until they expire (30 minutes).

### Client IP note

Adonis trusts `X-Forwarded-For` only from loopback (its default `trustProxy`). Behind
Coolify's proxy, web-be already sees the proxy's address as `request.ip()`, so the
public certificate throttle is effectively shared across clients today. Routing through
web-api keeps that behavior. Phase 2 moved the throttle into Go with the same keying.
Making it per client (trusting the Coolify proxy's `X-Forwarded-For`) is a deliberate
behavior change for later; it needs the proxy's address range.

## Running locally

```sh
# kaderisasi-web-be-go (reads ../env/test/web-be-test-env)
make run
```

`kaderisasi-web-fe` keeps using `http://localhost:3333/v2`. Adonis web-be is no longer
needed to run the site; `make test-contract` still starts it (on its own ports) as the
reference while its checkout exists.

## Deployment (Coolify)

The existing application `kaderisasi-web-be-prod` (`z4os8owcgg8g80cwwokcc000`, domain
`https://api-kaderisasi.salmanitb.com`, container port 3333, health check `GET /health`)
is switched in place, as the admin API was (`../kaderisasi-admin-be-go/docs/COOLIFY.md`):

- repository `salman-digital-lab/kaderisasi-web-be-go`, branch `main`;
- build pack `dockerfile` (`/Dockerfile`), start command `/app/web-api`, no install/build
  overrides, `inject_build_args_to_dockerfile` disabled;
- domain, port, health check and all environment variables kept. The Go binary reads the
  same names as web-be (`APP_KEY`, `DB_*`, `SMTP_*`, `MAIL_FROM`, `RESET_PASSWORD_URL`,
  `DRIVE_*`, `GOOGLE_*`, `TZ`, `PORT`, `HOST`); `WEB_BE_LEGACY_URL` is not read.

The Dockerfile builds the pinned, minimal libvips 8.18.6 (CGO) and runs `go vet` and the unit
tests, including the Node interop fixtures, during the build. The runtime image has no Node.
`.dockerignore` is an allowlist, so env files and local artifacts never reach the build.

Before switching, validate the image in a temporary internal application with no public
domain and the same environment, and record the current Adonis image for rollback.

Rollback: `coolify app rollback run z4os8owcgg8g80cwwokcc000 --commit <saved Adonis image>`
and restore repository `salman-digital-lab/kaderisasi-web-be`, build pack `railpack` and
start command `node build/bin/server.js`. No database step is involved; credentials,
tokens and stored data stay interoperable in both directions. Keep that rollback path for
one release, then archive `kaderisasi-web-be`.

### Smoke checks after a deployment (read-only)

`/health`; `/v2/activities`, `/v2/clubs`, `/v2/achievements/monthly`,
`/v2/certificates/verify/<code>` compared with the previous answers; an unauthenticated
`/v2/profiles` (plain-text 401); an unknown route (Adonis-style 404); a credentialed CORS
preflight from `https://kaderisasi.salmanitb.com`.

### Production cut-over record

Completed **2026-10-21 at about 12:58 WIB** (05:58 UTC) on `kaderisasi-web-be-prod`. The repository
was made public first (as `kaderisasi-web-be` and `kaderisasi-admin-be-go` are), because Coolify's
only Git source is public GitHub; its full history was scanned for env values, keys and database
hosts beforehand, with no findings.

- Commit deployed: `33156546ab9d6391d9187d4d34e046f1bc48d5e8` (deployment `ivecwkacddeqdajpwpbh9n7v`).
- Validation first, in a temporary internal app with the same 28 environment variables (copied app to
  app, never printed): the Linux image build ran `go vet` and every unit package, the container became
  healthy, and 32 read-only production requests (lists, details, forms, leaderboard, certificate
  lookups, 401, 404) plus the credentialed CORS preflight and two read-only auth calls answered
  byte-for-byte like live Adonis. The temporary app was then deleted.
- Switch: repository, build pack `dockerfile`, start command `/app/web-api`, build-arg injection off,
  30-second stop grace. Domain, port, health check and all environment variables unchanged.
- Health sampling on the public domain every ~2 s: three `503` samples at 05:58:36–05:58:42 UTC while
  the container was replaced (no rolling update with a custom container name), then `200` throughout.
- After the switch: the 404 body has no debug frames and request ids are UUIDs (the Go service);
  `/health`, public lists, `401` on member routes and the CORS preflight answer as before; the live
  website's home, activity list and detail, clubs, leaderboard, certificate verification and login
  pages render from the API.
- Not done on production: signed-in flows (login with a real account, registration, uploads). Those
  writes are left to a member's own manual check.
- Rollback image: Adonis `cb92e3238de230c48cd0b0172bf2d732172e5f85` (settings snapshot in the ignored,
  restricted `.artifacts/deployment/`).
- Coolify's log endpoint returns no lines for this app (also for the admin API); container health and
  external checks were used instead.
- Automatic deployment stays enabled on `main`, but no GitHub webhook from this repository is
  configured, so new commits deploy only when triggered (`coolify deploy uuid z4os8owcgg8g80cwwokcc000`).

