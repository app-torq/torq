# The torq API

torq's web app and the torq mobile app both use the same REST API under `/api/v1`. This page explains how to
sign in, how a client checks a server before signing in, and which changes the API promises not to make.

The contract itself is [`openapi.yaml`](../openapi.yaml) (OpenAPI 3.1) in the repository root. Every release
also has it attached, so a client can pin the exact contract of a server version. Tests in
`internal/httpapi` fail whenever the contract and the server disagree: about which operations exist, who may
call them, or what a response looks like.

## Signing in

| Client | Sign in with | Then send | Extra header on non-GET requests |
|---|---|---|---|
| Browser | `POST /api/v1/auth/login` | the `torq_session` cookie | `X-Torq-Request: 1` |
| App or script | `POST /api/v1/auth/login` with `"token": true` | `Authorization: Bearer <token>` | none |

A token sign-in looks like this:

```sh
curl -s -X POST https://torq.example.com/api/v1/auth/login \
  -H 'Content-Type: application/json' -H 'X-Torq-Request: 1' \
  -d '{"username": "marek", "password": "…", "token": true, "device_name": "Marek'\''s iPhone"}'
```

The response contains `user`, `instance` and `token`, and sets no cookie. `POST /api/v1/setup` accepts the
same two fields, so an app can also create the first account on a fresh server.

- Tokens are ordinary sessions: they expire after 30 days without use, and every use extends them.
- `POST /api/v1/auth/logout` with a token revokes that token only.
- Settings → Devices in the web app lists every signed-in browser and app and can sign them out
  (`GET`/`DELETE /api/v1/me/sessions`). Changing the password signs out everything else, tokens included.
- Accounts with two-factor sign-in answer a correct password with `401 auth.mfa_required` instead of a
  session; see [Two-factor sign-in](#two-factor-sign-in-and-passkeys-api-level-11). Clients that don't
  support it can show that error as is.
- When a request carries a bearer token, only the token counts. An invalid token is rejected even if the
  request also has a valid cookie.
- `Authorization` headers with other schemes, such as basic auth added by a reverse proxy in front of torq,
  are ignored, and the cookie works as usual. A proxy must not forward a *bearer* token of its own to torq,
  or browser sign-ins break.

### Why bearer requests skip the CSRF header

Browsers attach cookies to requests from other sites on their own, so cookie requests must prove they come
from the torq web app. That is what `X-Torq-Request: 1` and the `Origin` check do. Browsers never add an
`Authorization` header to a cross-site request unless the server allows it through CORS, and torq sends no
CORS headers. **Keep it that way**: adding CORS headers to torq, or in a proxy in front of it, would make the
bearer exemption unsafe.

## Checking a server

`GET /api/v1/instance` needs no sign-in. Clients call it when a user enters a server address:

```json
{
  "api_version": 1,
  "version": "v1.1.0",
  "setup_required": false,
  "demo_mode": false,
  "token_auth": true,
  "spec_autofill": true,
  "max_upload_mb": 25
}
```

- `api_version` is the API level. Compare it to decide which features to offer (`api_version >= 2`, …).
- `version` is the build's version string, for display only. It can be a tag or a commit hash, so never
  parse it to detect features.
- Servers older than torq 1.1.0 have no `/instance` and answer `404`. Treat that as level 0: those servers
  have no token sign-in, so an app can't use them.
- `demo_mode` and `max_upload_mb: 0` tell a client to hide account changes and uploads.
- `branding` (API level 7) holds the instance name an admin set (`name`, empty when unset) and `logo_url`
  (`null` without a logo). Show them next to or instead of the torq logo. `logo_url` is versioned, so a
  cached logo can be kept until the URL changes. The logo can be PNG, JPEG or SVG; display it as an image
  only. In `GET /auth/me`, `branding` also has `contact` (address, phone, email, website) for printed or
  shared documents.
- `public_links` (API level 9) is `false` when an admin turned public vehicle links off. Hide the share
  controls then.
- `passkeys` (API level 11) is `true` when passkeys work on the server (it has `TORQ_BASE_URL`). Offer
  passkey sign-in only then.

## Compatibility

App versions and self-hosted servers update independently, so within `/api/v1` the API only grows:

- No operation, field or error code is removed or renamed.
- No request field becomes required, and no field changes its meaning.
- New operations, fields, error codes and values are allowed.
- `api_version` rises by one with every release that adds something, and `info.version` in `openapi.yaml`
  always matches it.

Clients in turn must ignore fields they don't know, and handle unknown values in fields whose description
lists the possible values (`status`, `fuel_type`, …), since those lists can grow.

A change that breaks these rules needs a new `/api/v2`.

## Units

The API is metric, whatever the user's preferences: distances in km (`*_km`), volumes in mL (`*_ml`),
torque in Nm, pressure in bar, displacement in cm³ and power in kW (`power_kw`, whole kW) and W
(`power_w`, the precise value). Convert only for display and input:

- A vehicle's distances (odometer, service and repair entries, reminder intervals) use its
  `odometer_unit` (`km` or `mi`), since that is what its odometer shows.
- A vehicle's displacement and power use its `displacement_unit` and `power_unit` when they are set
  (API level 4); `null` means the user's preference.
- Everything else uses the signed-in user's preferences from `GET /auth/me`: `distance_unit`, `volume_unit`,
  `torque_unit`, `pressure_unit`, `displacement_unit` and `power_unit`, plus `date_format` and `time_format`.
- Small lengths (valve clearance, spark plug gap, sag) are always in mm and shown in `length_unit` (`mm` or `in`,
  API level 22).
- A service item's `quantity_unit` is the unit the amount was typed in (`L`, `mL`, `qt`, `gal`, `fl_oz`);
  `quantity_ml` is always the amount.

Integer storage loses nothing for whole miles, cubic inches or horsepower (sent as `power_w`). Still, send
an unchanged stored value back as it was rather than converting it twice.

### Hour meters (API level 6)

Operating hours are sent as numbers in hours with at most one decimal (`1250.4`) and are never converted.

- A vehicle lists its hour meters in `hour_meters` (at most one for now; treat it as a list). Service
  entries, repair completions and reminder completions carry hours in `meter_readings` /
  `completion_meter_readings`, keyed by `hour_meter_id`.
- `has_odometer: false` marks a vehicle tracked by hours only. Its `current_odometer_km` stays an integer
  (0) so older clients keep working, but it means nothing; show the hours instead. Likewise,
  `odometer_recorded` / `completion_odometer_recorded` say whether an entry's `odometer_km` /
  `completion_odometer_km` was recorded.
- Reminders can have an hours interval (`hour_meter_id`, `interval_hours`, `lead_hours`); `state_trigger`
  can then be `hours`. A `PATCH /reminders/{id}` without `hour_meter_id` keeps the hours settings.

### Vehicle types (API level 8)

- `vehicle_type` on vehicles is `car`, `motorcycle` or `van` (API level 41); more types may follow, so treat
  unknown values like `car`. It defaults to `car` on create, and a `PATCH` without it keeps the stored type.
- The catalog cascade takes `vehicle_type` (`car` when omitted, so older clients see what they always saw).
  Motorcycles and vans have no generations: call `GET /catalog/engines?vehicle_type=motorcycle&make=…&model=…`
  without `generation` to list a model's versions, each with its displacement, power and years of first
  registration (`year_from`, `year_to`). `GET /catalog/kba` is not filtered.
- The spec sheet has a nested `motorcycle` object (final drive, sprockets, chain, fork oil per fork leg in
  mL, valve clearance ranges in mm). It is stored for every vehicle type. **`PUT /vehicles/{id}/specs`
  without `motorcycle` keeps the stored motorcycle values**; send the object only when you show those
  fields, and then send all of them.
- Service categories carry `vehicle_type` (`car`, `motorcycle`, or `null` for all types; those of `car` also
  apply to vans), and `GET /service-categories?vehicle_type=…` lists those that apply to a type. The list of `builtin_key`
  values grows with new built-ins (`chain_maintenance`, `chain_sprockets`, `valve_clearance`, `fork_oil`,
  `final_drive_oil`, `drive_belt`); show an unknown key through your generic fallback.

### Share links (API level 9)

A vehicle can have one public, read-only link that opens without an account, e.g. for a workshop or a
buyer. Users with the `shares.manage` permission on the vehicle manage it; the controls belong next to the
vehicle's QR code.

- `GET /vehicles/{id}/share` returns `{"share": null}` or the link. `PUT /vehicles/{id}/share` turns it on
  (`201`) or changes its options (`200`): `include_costs`, `include_license_plate` and `include_vin`, all
  off for a new link; omitted options keep their value. The token stays the same when options change.
- `POST /vehicles/{id}/share/renew` issues a new token and retires the old one at once.
  `DELETE /vehicles/{id}/share` turns the link off; turning it on again creates a new token.
- `share.path` is `/s/<token>`. Prefix it with the server address the user entered to get the link to show,
  copy or encode in a QR code.
- `GET /shared/{token}` is the public record behind the link and needs no sign-in: vehicle profile,
  readings, service history, reminders, spec sheet, the instance branding and the instance's default
  `formats` for displaying values to a visitor. It never contains notes, attachments, user names or IDs,
  and repair projects only when the owner included them (API level 32); `license_plate`, `vin` and the cost
  fields are `null` unless the owner included them. Signed-in
  requests also get `vehicle_id`, to open the vehicle in the app. Category names follow `Accept-Language`
  (`de` or `en`).
- An unknown, renewed, turned-off or paused link (the vehicle is archived, or an admin turned public links
  off) always answers the same `404 not_found`. After 10 failed lookups from one address, further ones get
  `429 auth.throttled` with `retry_after_s`. Responses carry `Cache-Control: no-store`,
  `X-Robots-Tag: noindex, nofollow, noarchive` and `Referrer-Policy: no-referrer`.
- `PUT` and `renew` return `409 share.disabled` while public links are off, and `demo.shares_locked` in the
  demo. Admins list all links with `GET /shares` (no tokens) and switch the feature with
  `public_links_enabled` in `PATCH /settings/instance`.

### Roles and permissions (API level 10)

Every user has one role: a set of permissions plus whether its users see every vehicle or only the ones
assigned to them. The built-in roles are `admin` (Administrator, everything), `member` (every permission
but `catalog.update`, all vehicles; what every member could do before level 10) and `viewer` (read only,
all vehicles); administrators add their own.

- **What the signed-in user may do:** `GET /auth/me` (and the login and setup responses) include
  `user.permissions` and `user.all_vehicles`. Every vehicle in a response carries `permissions`: the
  per-vehicle permissions the user holds on that vehicle, empty when they may only read it. Hide the actions
  a user can't use; the server checks every request anyway.
- **Permissions:** per vehicle `vehicles.edit`, `vehicles.delete`, `specs.edit`, `service_logs.write`,
  `service_logs.delete`, `reminders.write`, `repairs.write`, `repairs.delete`, `shares.manage`,
  `history.export`; garage-wide `vehicles.create`, `categories.manage`, `repair_lists.manage`,
  `catalog.update`. The list can grow: treat unknown keys as "not granted" and look up new ones in
  `GET /roles`. Each operation in `openapi.yaml` names the permission it needs in `x-torq-permission`;
  operations about a vehicle's data without one only need the vehicle to be visible. Attachments follow the
  record they belong to.
- **Hidden vehicles:** a vehicle the user can't see, and every record belonging to it, answers
  `404 not_found` exactly like a record that doesn't exist. Lists, the dashboard, the cost report, tag lists
  and priority counts only cover visible vehicles; a `vehicle_id` filter for a hidden vehicle returns an
  empty list.
- **Missing permission:** a visible vehicle answers `403 auth.forbidden` for a change the role doesn't allow.
- **Older clients:** `role` stays `admin` (Administrator role) or `member` (every other role), and creating or
  changing a user with `role: "admin"` or `"member"` still works. New clients send `role_id`.
- **Administration** (Administrator only): `GET/POST /roles`, `PATCH/DELETE /roles/{id}` (`move_to` when the
  role has users; the Administrator role can't be changed, built-in roles can't be deleted:
  `role.builtin_locked`), `GET/PUT /users/{id}/vehicle-access` (assignments with `level` `view` or `edit`;
  they only apply while the user's role uses assigned vehicles) and `GET /vehicles/{id}/access` (who sees a
  vehicle, and how). Changes apply on each affected user's next request.

### Two-factor sign-in and passkeys (API level 11)

Users can add an authenticator app (6-digit codes, 30-second steps), passkeys and single-use recovery
codes. Administrators can require a second factor per role (`require_mfa`) or per user (`mfa_required`).

**Signing in with a password**

1. `POST /auth/login` as before. Without a second factor nothing changes. With one, the answer is
   `401 auth.mfa_required` with `params.challenge` and `params.methods` (`totp`, `recovery_code`,
   `passkey`). No cookie and no token are issued.
2. `POST /auth/mfa` with `{"challenge": …, "code": "123456"}` or `{"challenge": …, "recovery_code": …}`
   answers like a successful login (with `token` when step 1 asked for one). For a passkey, get options with
   `POST /auth/mfa/passkey-options` and send the assertion as `passkey`.
3. A challenge lasts 5 minutes and takes 5 wrong answers (`auth.mfa_invalid` with
   `params.attempts_left`), then `auth.mfa_challenge_expired`. Failures also count towards the sign-in
   throttle (`auth.throttled`).

**Signing in with a passkey only**: `POST /auth/passkey/options` returns `{session, options}`; pass
`options.publicKey` to the platform's passkey API and send the result to `POST /auth/passkey` with
`session` (plus `token`/`device_name` for apps). Only passkeys that verify the user (PIN, biometrics)
work here; they count as both factors. Passkeys are bound to the server's address and need
`TORQ_BASE_URL`; otherwise these routes answer `409 passkey.unavailable`.

**Required but not set up**: `user.mfa_setup_required` in `/auth/me` and the login response. Until the
user adds a factor, every request except the ones marked `x-torq-mfa-setup: true` in `openapi.yaml`
answers `403 auth.mfa_setup_required`. Show only the setup then.

**Self-service** (`/me/mfa`, `/me/totp`, `/me/totp/confirm`, `/me/recovery-codes`, `/me/passkeys…`):
`POST /me/totp` returns the `secret` and an `otpauth://` `uri` for a QR code; `POST /me/totp/confirm`
turns it on. The first factor returns `recovery_codes`, shown once. Removing the last factor while one is
required answers `409 mfa.required`. Administrators remove a user's factors with
`DELETE /users/{id}/mfa`, which also ends that user's sessions. In the demo, all of this is locked.

### What a role sees (API level 12)

Roles can hide parts of a vehicle's data with eight garage-wide "see" permissions (scope `view` in
`GET /roles`): `service_logs.view`, `repairs.view`, `reminders.view` and `reports.view` hide whole areas;
`costs.view`, `notes.view`, `attachments.view` and `vehicle_ids.view` (VIN and license plate) hide fields.
Administrators see everything; every role from before level 12 has all eight, and new roles start with
all eight.

- **Areas:** operations marked `x-torq-see` in `openapi.yaml` answer `403 auth.forbidden` without that
  permission. The dashboard, the timeline and the history export leave hidden areas out, vehicles report
  zero `reminder_counts` without `reminders.view`, and the vehicle's `permissions` drop the changes that
  belong to a hidden area: changing an area needs seeing it.
- **Fields:** hidden values are left out of every response and export: `null` where a field can be `null`,
  empty text, empty attachment lists, 0 for totals. Search doesn't match hidden notes. Attachment files
  answer `403 auth.forbidden` without `attachments.view`; the vehicle photo stays visible. Read
  `user.permissions` to know which values are hidden rather than empty.
- **Saving:** a hidden field keeps its stored value when the user saves the record; new records get it
  empty. Send each service entry item with its `id` so an edited item keeps its cost; an item without
  `id` is new. Share link options for costs, VIN and plate answer `403 auth.forbidden` without the
  matching permission.

### Sharing vehicles (API level 13)

Users whose role has the per-vehicle permission `vehicle_access.share` can give other users access to a
vehicle themselves. No role has it after the update; administrators grant it in the role editor.

- **Who may share:** the vehicle's `permissions` contain `vehicle_access.share` when the caller may share it:
  an Edit assignment that didn't come from another user's share (no passing on), or a role that sees all
  vehicles and may change something on them.
- **Sharing:** `PUT /vehicles/{id}/shared-with` with `{"username": "…", "level": "view" | "edit"}` creates
  the caller's share or changes its level. The username is matched exactly (case-insensitive); there is no
  way for non-administrators to list or search users. Recipients are active users whose role sees only
  assigned vehicles. Every other recipient (unknown, disabled, administrator, all-vehicles role, the caller,
  or someone who already holds the vehicle through another assignment) gets the same
  `422 sharing.refused`; repeated refusals answer `429 auth.throttled`. What Edit allows is still decided by
  the recipient's role.
- **Listing and taking back:** `GET /vehicles/{id}/shared-with` lists only the caller's shares on the
  vehicle, `DELETE /vehicles/{id}/shared-with/{user_id}` ends one. Both work after the caller lost the
  permission. A share ends by itself when the sharer no longer holds the vehicle as above or is deleted.
- **Origin:** assignments in `GET/PUT /users/{id}/vehicle-access` and `GET /vehicles/{id}/access` carry
  `origin` (`admin`, `created`, `shared`) and `granted_by`. An assignment an administrator adds or whose
  level they change becomes `admin`; unchanged ones keep their origin. Vehicles carry `shared_by` for the
  user they were shared with.

### Legal links (API level 14)

Operators can link their legal notice and privacy policy; torq hosts no texts.

- **Showing them:** `GET /instance` (no sign-in) and the `instance` object returned with `/auth/me`, sign-in
  and setup carry `legal`: `null` when the administrator hasn't turned the links on or set none, otherwise
  `{"legal_notice_url": "…" | null, "privacy_policy_url": "…" | null, "links": [{"label": "…", "url": "…"}]}`.
  Clients label the two standard links in their own language and show extra links with the label as entered,
  as plain text. Every URL is a full http(s) address.
- **Setting them:** administrators send `legal` with `PATCH /settings/instance`:
  `{"enabled": true, "legal_notice_url": "…", "privacy_policy_url": "…", "links": [...]}` (empty strings for
  unset addresses, at most five links, labels up to 40 characters). It replaces all four values; turning the
  links off keeps them. `GET /settings/instance` returns the same object. The demo always shows its fixed links
  and answers changes with `403 demo.legal_locked`.

### Accessories (API level 15)

Parts and extensions fitted to a vehicle after purchase (a tow bar, a winch, wheels), kept apart from the service
logbook and projects.

- **Routes:** `GET` and `POST /vehicles/{id}/accessories` (the list comes with `total_cents`, part and installation
  costs of all accessories, removed ones included), `GET`, `PUT` (replaces) and `DELETE /accessories/{id}`, and
  `POST /accessories/{id}/attachments` for invoices, manuals, approval documents and photos.
- **Fields:** `name` and `installed_on` are required; `manufacturer`, `model`, `part_number`, `supplier`, `notes`,
  `purchased_on` (not after `installed_on`), `removed_on` (not before it; removed accessories stay listed),
  `warranty_until`, `installed_odometer_km` (ignored for vehicles without an odometer), `installed_hours`
  (`{"hour_meter_id", "hours"}`), `part_cost_cents`, `installation_cost_cents`. Responses add `warranty_expired`
  and `total_cents`; attachments come only with single-accessory responses.
- **Permissions:** `accessories.view` (a "see" permission), `accessories.write` and `accessories.delete` (per
  vehicle). The update gives them to every role that has the matching service logbook permission. Costs follow
  `costs.view`, notes `notes.view`, files `attachments.view`; `PUT` keeps what the caller can't see.
- **Elsewhere:** the cost report has `by_source.accessories_cents` (dated by purchase, else installation; part costs
  count as `parts_cents`, installation costs as `other_cents`), the history export has `accessories` (CSV rows with
  `record_type` `accessory`), and public links have `include_accessories` (off by default); the public record's
  `accessories` never contains costs, supplier, notes or files.

### Email (API level 16)

Notification mail through an SMTP server the operator provides. Off until an administrator sets it up; every user
chooses the mails they get.

- **Availability:** the `instance` object (`GET /instance`, `/auth/me`, sign-in, setup) has `email_available`: true
  when a server is configured and switched on (never in the demo).
- **Your address and mails:** `GET` and `PUT /me/email` with
  `{"email": "…", "due_soon": bool, "overdue": bool, "weekly": bool, "monthly": bool}` (all off by default; `PUT`
  replaces all five). Addresses are ASCII (an international domain in its `xn--` form), at most 254 characters,
  without a display name, and unique across accounts regardless of case (`409 user.email_taken`). A summary turned
  on starts with the next scheduled summary. `POST /me/email/test` sends a test mail to the saved address
  (`409 email.not_configured` while mail isn't available). The signed-in user also carries `email`.
- **What is sent:** one mail when a reminder becomes due soon or overdue, and weekly or monthly summaries on the
  instance's summary schedule (empty summaries are skipped). Mails cover only vehicles the user sees and need
  `reminders.view`; the license plate needs `vehicle_ids.view`. They use the user's language and formats.
- **Administrators:** `GET` and `PUT /settings/email` (`enabled`, `host`, `port`, `security` `tls`/`starttls`/`none`,
  `username`, `password`, `from_address`, `from_name`; the password is never returned, `password_set` tells whether
  one is stored; omitting it keeps it, `""` removes it; credentials need `tls` or `starttls`). With `source`
  `environment` the server comes from `TORQ_SMTP_*` and only `enabled` can change (`409 email.managed_by_environment`).
  `POST /settings/email/test` (`{"to": "…"}`) sends right away, also while switched off, and answers
  `{"result": {"ok", "error", "detail"}}` with `error` one of `email.auth_failed`, `email.unreachable`,
  `email.tls_failed`, `email.rejected`, `email.temporary`, `email.failed`. `GET /settings/email/deliveries` is the
  delivery log. `GET /users`, `POST /users` and `PATCH /users/{id}` carry `email`. The demo answers changes with
  `403 demo.email_locked`.

### Password reset by email (API level 17)

A user who forgot their password asks for a link by email. Available when `instance.password_reset` is true: email
is on, the server has `TORQ_BASE_URL` (links are never built from request headers) and the administrator allows it.

- **Requesting:** `POST /auth/password-reset` with `{"login": "username or address"}` always answers `202 {}`,
  whether or not an account matched, so it reveals nothing. A mail goes only to the confirmed address saved on a
  matching, enabled account (at most 3 per account and hour); one client may ask 10 times an hour (`429
  auth.throttled`). Apps can offer this and show a neutral message; the link in the mail opens the web app.
- **The link:** `<TORQ_BASE_URL>/reset-password#<token>`, single use, valid for 30 minutes; a newer request, any
  password change and an address change end it. Only a hash of the token is stored, and the mail log never holds it.
  `POST /auth/password-reset/complete` with `{"token", "new_password"}` sets the password (`204`), ends every
  session and bearer token of the account and doesn't sign in: the next sign-in asks for the second factor as before.
  An unusable link answers `400 auth.link_invalid`; guessing is throttled like failed sign-ins.
- **Confirmed addresses:** an address a user sets themselves (`PUT /me/email`, or an administrator changing their
  own) is unconfirmed until they open the link mailed to it, `<TORQ_BASE_URL>/confirm-email#<token>` (24 hours),
  which calls `POST /auth/email/confirm` with `{"token"}`. Addresses administrators set for others count as
  confirmed. `GET /me/email` has `confirmed`, users have `email_confirmed`; `POST /me/email/confirmation` sends the
  mail again (`202`, `204` when confirmed already, `409 email.reset_unavailable`, at most 3 an hour). Reminder mail
  works with unconfirmed addresses as before.
- **Notices:** after any password change, and to the old address when a confirmed address changes, the account gets
  a notice without a link.
- **Administrators:** `GET /settings/email` has `password_reset_enabled`, `password_reset_available` and
  `base_url_configured`; `PUT` takes an optional `password_reset_enabled`. The delivery log has the kinds
  `password_reset`, `email_confirm`, `password_changed` and `email_changed`, and `email.link_expired` for a link mail
  that couldn't be sent in time (also after a restart, since tokens are kept only in memory until sent). The demo
  answers `403 demo.accounts_locked`.

### Invitations by email (API level 18)

Administrators can invite a user by email instead of handing over a password. Available when `instance.invitations`
is true: email is on and the server has `TORQ_BASE_URL`. Creating users with a password (`POST /users`) stays.

- **Inviting:** `POST /users/invitations` with `{"email", "role_id", "mfa_required", "locale", "vehicles"}` (only
  `email` is required; `vehicles` is a list of `{"vehicle_id", "level"}` as in `PUT /users/{id}/vehicle-access`)
  answers `201 {"user": …}`. The user exists right away but is **pending**: it has `username: ""` and an
  `invitation` object (`sent_at`, `expires_at`, `expired`, `invited_by`), can't sign in, gets no password reset or
  reminder mail, and doesn't count as an administrator. A taken address answers `409 user.email_taken`; without mail
  or `TORQ_BASE_URL`, `409 email.invitations_unavailable`.
- **Managing:** `POST /users/{id}/invitation` sends a new link (`202`, earlier links stop working, at most 5 mails
  per invitation and hour); `DELETE /users/{id}/invitation` revokes it and deletes the pending user (`204`). Both
  answer `409 user.not_invited` once the invitation was accepted. A new `email` in `PATCH /users/{id}` moves a
  pending invitation to that address. Setting a password, resetting second factors and disabling answer
  `409 user.invitation_pending` for pending users. Role, vehicles and the second-factor requirement can be changed
  as for any user.
- **Accepting:** the link is `<TORQ_BASE_URL>/accept-invitation#<token>`, single use, valid for 7 days. The web page
  calls `POST /auth/invitation` (`{"token"}` → `{"email", "display_name", "expires_at"}`, doesn't use the link),
  `POST /auth/invitation/username` (`{"token", "username"}` → `{"available"}`) and
  `POST /auth/invitation/accept` (`{"token", "username", "display_name", "password"}` → `{"username"}`). Accepting
  confirms the address and never signs in; the person signs in afterwards, with a second factor if required.
  Apps manage invitations but leave accepting to the browser.
- The delivery log has the kind `invitation`. The demo answers `403 demo.accounts_locked`.

### History as PDF (API level 19)

torq renders the vehicle history as an A4 PDF itself, for clients that can't print a web page (the
mobile app) and for email.

- `GET /vehicles/{id}/history?format=pdf` answers `application/pdf` as a download named like the JSON and
  CSV exports (`torq-<make>-<model>-<date>.pdf`). It needs `history.export` like them, takes the same
  `include_costs` and `include_notes`, and leaves out what the caller's role doesn't see. Labels, dates,
  numbers, money and units follow the caller's preferences; distances use the vehicle's odometer unit.
  Photos and receipts are not embedded; entries list their attachments' names. The garage logo appears
  when it is a PNG or JPEG.
- `POST /vehicles/{id}/history/email` with `{"include_costs", "include_notes"}` (both optional, default
  true) sends that PDF right away to the caller's own confirmed address and answers `200` with the same
  `result` as `POST /me/email/test`. There is no recipient field. `409 email.not_configured` when email is
  off, `409 email.address_unconfirmed` without a confirmed address (offer the user's email settings),
  `429 auth.throttled` after 5 mails per user and hour, `demo.email_locked` in the demo. The email log
  lists it with the kind `history`, without the PDF. Offer the button when `instance.email_available` is
  true.
- `GET /shared/{token}/pdf?lang=de` is the public record of a share link as a PDF: what the link allows,
  never notes, repairs or attachments, in the garage's default formats. `lang` (`en` or `de`) picks the
  language, else `Accept-Language`. It answers and is throttled exactly like `GET /shared/{token}`.

### Single sign-on (API level 20)

An operator can connect torq to one OpenID Connect provider (Authentik, Keycloak, Authelia, Pocket ID, …) with the
`TORQ_OIDC_*` variables. For now the provider sign-in is for the web app only: it runs in the browser and ends with
the session cookie. Apps keep signing in with a password and token; a flow that ends in a bearer token can follow in
a later API level.

- `instance.oidc` is `{"label"}` (the button's name, `null` for the client's default text) or `null` when no
  provider is configured. `instance.local_sign_in` is `false` when only administrators may sign in with a password
  or passkey. Then `POST /auth/login` and `POST /auth/passkey` answer `401 auth.invalid_credentials` for everyone
  else, also with the right password, so an app should tell the user to sign in in the browser.
- The browser flow: `POST /auth/oidc/start` with `{"purpose": "sign_in" | "link" | "invitation", …}` answers
  `{"redirect_url"}`, and the provider sends the browser back to `GET /auth/oidc/callback`, which always redirects
  into the web app (see `openapi.yaml` for the targets and error codes).
- Users: `oidc` is the account's link (`{"label", "linked_at", "last_login_at"}`) or `null`; `has_password` says
  whether the account has a password (accounts created through the provider have none). `DELETE /me/oidc` removes
  the caller's link while another way in remains (`409 auth.oidc_last_method` otherwise); administrators use
  `DELETE /users/{id}/oidc`. Removing a link signs out the sessions started with it.
- `GET /me/sessions` items have `sign_in_method`: `oidc` or `local`.
- With `instance.local_sign_in` false, `POST /auth/password`, `POST /me/passkeys/options` and
  `POST /auth/invitation/accept` answer `409 auth.local_signin_disabled` for users who aren't administrators.

### Changed behavior in v1.21.1 (API level 20)

A security release; no new operations or fields, so the API level stays 20. Clients should expect:

- `429 auth.throttled` (with `retry_after_s`) from `POST /auth/passkey/options` (30 starts per IP in ten
  minutes), `POST /me/email/test` (five per hour), and from `POST /auth/password-reset/complete` and
  `POST /auth/invitation/accept` while the same IP already runs password checks.
- A second-factor challenge started with a password ends when that password is changed or reset.
- Email deliveries can end as `failed` with `last_error` `email.recipient_changed`: a queued reminder, summary or
  history mail whose recipient was disabled, deleted, changed their address or lost access. Webhook deliveries can
  end with `last_error` `disabled` when the webhook was turned off while they waited.
- `GET /catalog/meta` gives `update.error` only to users with `catalog.update`; others get `null`.
- `GET /reports/costs` adds up only the areas the user's role sees (`service_logs.view`, `repairs.view`,
  `accessories.view`).
- `POST /auth/password` for an account without a password answers `422` with `current_password:
  auth.invalid_credentials`.

### Corrected readings (API level 21)

Odometer and hour meter readings that came from the initial value, a manual update or a completed reminder can be
corrected or deleted.

- `PATCH /vehicles/{id}/odometer-readings/{reading_id}` with `{"odometer_km"?, "reading_date"?, "confirm_decrease"?,
  "confirm_large_jump"?}` and `DELETE` on the same path (optional body `{"confirm_decrease"}`), both with
  `vehicles.edit`; `PATCH`/`DELETE /hour-meters/{id}/readings/{reading_id}` take `hours` instead. They answer
  `{vehicle, reminders}` like the manual update.
- Afterwards the current value is worked out from the readings that are left: the newest manual update or initial
  value, or a higher reading recorded after it. When that lowers the current value, the request needs
  `confirm_decrease` (`409 odometer.decrease_requires_confirmation` / `hour_meter.…`, same params as the manual
  update); a large jump needs `confirm_large_jump`.
- A corrected value below the reading before it (the newest other reading on or before its date) also needs
  `confirm_decrease`. That error adds `previous_km` / `previous_hours` and `previous_date`, so a client can say which
  reading it is below and offer a note (an instrument cluster or engine was replaced).
- Readings carry an optional `note` (up to 200 characters), shown to callers with `notes.view`. `PATCH` takes `note`
  (absent keeps it, `""` clears it; a note alone is not a correction), and so do the manual updates
  (`POST /vehicles/{id}/odometer`, `POST /hour-meters/{id}/readings`). Without `notes.view` a sent note is ignored.
- Readings with `service_log_id` or `repair_log_id` belong to that record: `409 odometer.reading_linked` /
  `hour_meter.reading_linked`. Change them by editing the service entry or project.
- The last remaining reading can't be deleted: `409 odometer.last_reading` / `hour_meter.last_reading`.
- Deleted readings no longer count anywhere, including the cost report's distance and hours.
- The instance setting `mark_reading_corrections` (`GET`/`PATCH /settings/instance`, default `false`) decides what the
  lists show. Off: only readings that count, without correction fields. On: corrected readings carry
  `original_odometer_km` / `original_hours`, `original_reading_date` and `corrected_at`, and deleted readings are
  listed with `deleted_at`. Show them struck through and without actions.

### Accessories in the history (API level 21)

- `GET /vehicles/{id}/timeline` also lists accessories, for callers with `accessories.view`: `accessory_installed` on
  `installed_on` and, once removed, `accessory_removed` on `removed_on`. `id` is the accessory (open it with
  `GET /accessories/{id}`), `title` its name. `total_cents` is the part plus installation cost for the fitting and
  minus `refund_cents` for the removal (0 without one, and 0 without `costs.view` as for every entry).
  `odometer_recorded` is false when no reading was recorded. Show unknown kinds with a generic fallback.
- Accessories have `refund_cents` (what was received back when it was removed, e.g. sold or returned),
  `removed_odometer_km` and `removed_hours`. All three need `removed_on` (`removed_on: validation.required`
  otherwise). On `PUT /accessories/{id}` a field you leave out keeps its stored value and `null` clears it, so
  clients built before level 21 don't lose them. Roles without `costs.view` don't see or change `refund_cents`.
- `GET /reports/costs` subtracts refunds in the period of the removal date: `accessories_cents`, `parts_cents` and
  `total_cents` are net, and the new `accessory_refunds_cents` says how much was subtracted. A period with only a
  removal can be negative.
- History exports: accessories carry `refund_cents` (with costs), `removed_odometer_km` and
  `removed_meter_readings`; the CSV has an `accessory_removal` row per removed accessory with the refund as a negative
  cost. Public links show the reading at removal, never the refund.

### Service plan, parts and suspension (API level 22)

- A vehicle has a service plan: the intervals from its owner's manual, one item per service category, each with
  `interval_km`, `interval_months` and/or `interval_hours` and a `note`. `GET /vehicles/{id}/service-plan` returns it
  in plan order with, per item, `category_applies` (false when the category is archived or meant for another vehicle
  type) and the vehicle's `reminder` for that category, if any, so you can show where a reminder differs from the plan.
- `PUT /vehicles/{id}/service-plan` replaces the whole plan (`items[]`, in order). It never changes reminders: to apply
  a plan interval to a reminder, send `PATCH /reminders/{id}` with the complete reminder and the plan's intervals.
  Field errors are named `items.N.field`.
- `POST /vehicles/{id}/service-plan/reminders` creates a reminder for every plan item (or the ones in
  `service_category_ids`) whose category has no reminder on the vehicle yet. It returns `created` (reminders) and
  `skipped` with a `reason` (`exists`, `category_unavailable`, `no_odometer`, `no_hour_meter`; the list can grow, so
  show an unknown reason through a generic fallback) and `paused` for an existing paused reminder.
- When a user picks a category for a new reminder, prefill its intervals from the plan item, else from the category's
  default. `POST /reminders` itself doesn't read the plan.
- `POST /vehicles/{id}/autofill-service-plan` suggests intervals from the web (optional feature, like
  `autofill-specs`), keyed by `service_category_id`. It saves nothing.
- The spec sheet has two more nested objects with the same rule as `motorcycle`: `parts` (tyre sizes, spark plug
  type, gap range in mm and count, oil filter part number; every vehicle type) and `suspension` (preload, compression
  and rebound clicks, sag in mm; shown for motorcycles). **A `PUT /vehicles/{id}/specs` without one of them keeps its
  stored values and their `meta` entries**, so clients built before level 22 never clear them. `meta` keys for nested
  fields are the field names without the object (`tire_size_front`, `chain_links`).
- `autofill-specs` also returns the parts keys and, for motorcycles, the motorcycle keys; fork oil comes as
  `fork_oil_capacity_ml`, clearance and gap ranges as `value` and `value_max`.
- New built-in categories: `fork_service`, `rear_shock_service` (motorcycles) and `tyres` (all types). A custom
  category used in a plan can't be deleted (`category.in_use`).
- History exports have a top-level `service_plan[]`; the CSV appends `interval_km`, `interval_months` and
  `interval_hours`, filled on `service_plan` rows.

### Work log for repair projects (API level 23)

- Every repair project carries `total_minutes` (sum of all logged work log durations, `0` when none) on both
  summaries (`GET /repairs`, dashboard open repairs) and project details (`GET /repairs/{id}`). Project details also
  carry `work_log[]`, ordered oldest first (`logged_on ASC, id ASC`), where each entry has `id`, `repair_log_id`,
  `logged_on` (`YYYY-MM-DD`, not in the future), `note` (1–10,000 characters), `duration_minutes` (`1`–`1440` or
  `null`), `created_at` and `updated_at`.
- `POST /repairs/{id}/work-log` adds an entry (`201 {"entry": ...}`), `PATCH /repair-work-log/{id}` updates it
  (`200 {"entry": ...}`; omitted fields keep their value and `"duration_minutes": null` clears it), and
  `DELETE /repair-work-log/{id}` removes it (`204`). All three require `repairs.write` on the project's vehicle and
  bump the project's `updated_at`. Entries can be added in every project status.
- Roles without `notes.view` still see `logged_on`, `duration_minutes` and `total_minutes`, with `note` returned as
  `""`; they receive `403 auth.forbidden` on `POST /repairs/{id}/work-log`, and `PATCH` keeps the stored note
  untouched.
- Photos stay owned by the repair project and can be linked to a work log entry: `POST /repairs/{id}/attachments`
  accepts an optional multipart `work_log_entry_id` field before `file` (entries belonging to another project are
  rejected with `422` and `repair.work_log_wrong_project`). Linked attachments carry `work_log_entry_id` on
  `Attachment`. Deleting a work log entry clears `work_log_entry_id` and keeps the photos on the project.
- History exports (`HistoryRepair`) include `total_minutes` and `work_log[]` for completed projects, omitting entry
  notes when `include_notes=0` or the caller lacks `notes.view`. Public share links continue to exclude repairs.

### Search across the whole garage (API level 24)

- `GET /api/v1/search` (`member`) searches across visible vehicles and their records: `vehicle` (make, model, chassis
  code, engine code, and VIN/license plate when `vehicle_ids.view` is granted), `service` (category, brand,
  specification, OEM/aftermarket part numbers, and notes when `notes.view` is granted), `project` (title, symptom, root
  cause, special tools, fault codes, tags, parts, and procedure/work-log notes when `notes.view` is granted),
  `accessory` (name, manufacturer, model, part number, and notes when `notes.view` is granted), and `spec` (oil filter
  part number, fluid/tyre/spark-plug specs, and custom entries).
- Query parameters: `q` (required, 2–200 characters after trimming; case-insensitive multi-word AND with `"…"` for
  phrases), optional `vehicle_id` (positive integer), optional `kinds` (comma-separated subset of `vehicle`, `service`,
  `project`, `accessory`, `spec`), and optional `limit` (per-kind cap, 1–100, default `20`).
- Part-number fields are matched ignoring spaces, dashes and dots (`1K0 698 151` matches `1K0-698-151` and
  `1K0698151`).
- Results return `{query, items, truncated}` where each `SearchHit` has `kind`, `id`, `vehicle` (`{id, name}`), `date`
  (`YYYY-MM-DD` or `null`), `title`, `matched_field`, and a short `excerpt`. Hits are ranked exact part number or fault
  code first, then title matches, then other fields, with newer records first within each tier.
- Areas hidden by the caller's role (`service_logs.view`, `repairs.view`, `accessories.view`), hidden vehicles, hidden
  fields (`notes.view`, `vehicle_ids.view`), and cost fields are never searched. Public share links do not expose search.

### Service item defaults (API level 25)

- `GET /vehicles/{id}/service-item-defaults` (vehicle permission `service_logs.write`, area `service_logs.view`)
  returns, per service category, the values a new service entry item can be filled with: `plan` (the service plan
  item's parts) and `last` (the most recent entry item with the category, with its entry's ID, date and odometer).
  `exclude_service_log_id` skips the entry being edited. Costs, cost type and notes are never included; the plan's
  parts are returned without `reminders.view`.
- Service plan items carry `parts` (`brand`, `specification`, `quantity_ml`, `quantity_unit`, `oem_part_number`,
  `aftermarket_part_number`), `null` when the item has none. The quantity is in mL; `quantity_unit` is the unit it was
  entered in. **A `PUT /vehicles/{id}/service-plan` item without `parts` keeps the stored parts of its category**, so
  clients built before level 25 never clear them; `"parts": null` clears them. Field errors are named
  `items.N.parts.<field>`.

### ZIP archives on spec entries (API level 25)

- `POST /spec-entries/{id}/attachments` also takes ZIP archives (detected from the content, `mime_type`
  `application/zip`; Office files such as `.docx` count as ZIP too). torq stores them as uploaded and never opens or
  extracts them, so there is no list of contents or preview.
- `GET /attachments/{id}` always serves a ZIP archive as a download (`Content-Disposition: attachment`), with or
  without `?download=1`.
- Every other upload (service entries, repair projects, accessories, vehicle photo) still answers
  `415 attachment.type_not_allowed` for a ZIP archive. Public share links don't expose spec entry files.

### Data import (API level 26)

- **torq JSON export (`torq.vehicle-history/v1`):**
  - `POST /import/torq/preview` and `POST /import/torq` (`vehicles.create` plus the write/view permissions for any
    non-empty section in the document; max 10 MiB; unknown fields ignored for forward compatibility).
  - Always creates a new vehicle atomically with its hour meters, structured specs, custom spec entries, service plan,
    service logs, completed repairs (with parts, torque specs, fault codes, and work log), and accessories. Scoped
    creators receive edit access to the newly created vehicle.
  - Built-in service categories match by `category_key` or English/German name; unrecognized names create custom
    categories when the caller has `categories.manage`, otherwise fall back to built-in `other` with a warning
    (`import.category_fallback_other`). Attachments in JSON exports are metadata-only and are skipped
    (`import.attachments_not_restored`).
  - API level 39: the JSON export (`GET /vehicles/{id}/history?format=json`) carries `vehicle.fuel_logging` and, with
    `fuel.view`, the vehicle's `fill_ups` (oldest first; prices and totals only with costs, notes only with notes).
    Share links never include fill-ups. The import recreates the fill-ups with their odometer readings (needs
    `fuel.write` and `fuel.view`; a missing price or total is derived from the other) and switches fuel logging on
    when the export had it on and the caller has `fuel_logging.manage`; otherwise logging stays off and the preview
    warns `import.fuel_logging_not_restored`.
- **Vehicle record batch import:**
  - `POST /vehicles/{id}/import/preview` and `POST /vehicles/{id}/import` (`member` on vehicle `{id}`, requiring the
    write and view permissions for each non-empty section: `services`, `repairs`, `accessories`; max 10 MiB and
    5,000 records per batch).
  - All quantities are strictly metric (`odometer_km`, `quantity_ml`, `cost_cents`). The preview checks row-level
    validation, flags likely duplicates against existing vehicle records (`import.duplicate_entry`), and reports any
    `odometer_update_km`. The commit writes atomically and raises `current_odometer_km` if a higher odometer was
    imported on a vehicle with `has_odometer = true`.
  - API level 39: an optional `fill_ups` section (`fill_date`, `odometer_km`, `volume_ml`, `total_cost_cents`,
    `full_tank`, `missed_previous`, `notes`; `fuel.write` and `fuel.view`) imports fuel fill-ups with their odometer
    readings; the price per litre is derived from the total. While the vehicle's fuel logging is off, the preview
    reports `fuel_logging_will_enable` and the commit switches it on (`fuel_logging_enabled`) if the caller has
    `fuel_logging.manage` on the vehicle; otherwise both answer `409 fuel.logging_off`.
- **Export addition:** `HistoryServiceItem` in `GET /vehicles/{id}/history?format=json` now includes optional
  `category_key` (empty for custom categories).
- In demo mode, all four import routes answer `403 demo.imports_locked`.

### Tyre and wheel sets & service item axle (API level 27)

- **Tyre and wheel sets (#104):**
  - `GET`/`POST /vehicles/{id}/tyre-sets` and `GET`/`PUT`/`DELETE /tyre-sets/{id}` manage summer, winter, all-season,
    or other tyre and wheel sets per vehicle (brand, model, single or staggered front/rear tyre sizes and `WWYY` DOT
    codes, wheel/rim details, storage location, optional purchase date and cost, retired flag, notes). Responses also
    report derived `mounted`, `distance_km`, `latest_tread`, and `tread_count`.
  - `GET`/`POST /vehicles/{id}/tyre-swaps` and `PUT`/`DELETE /tyre-swaps/{id}` record seasonal mounts, swaps
    (automatically unmounting the currently mounted set when `unmounted_set_id` is omitted), and unmounts with optional
    odometer or hour-meter readings.
  - `GET`/`POST /tyre-sets/{id}/tread` and `PUT`/`DELETE /tyre-tread/{id}` log per-wheel tread depth measurements in
    millimetres (`front_left_mm`, `front_right_mm`, `rear_left_mm`, `rear_right_mm` for cars; `front_mm`, `rear_mm` for
    motorcycles).
  - Role permissions `tyres.view`, `tyres.write`, and `tyres.delete` gate all tyre endpoints (backfilled for roles that
    already hold `accessories.*`). Purchase costs require `costs.view`, notes require `notes.view`, and hidden fields
    are preserved unchanged on `PUT`.
  - Timeline (`kind: "tyre_swap"`), cost reports (`by_source.tyres_cents`), JSON/CSV/PDF history exports (`tyre_sets`,
    `tyre_swaps`), and public share links (`include_tyres`, omitting purchase costs and notes) all include tyre data.
- **Front/rear axle on service items (#117):**
  - `ServiceItem`, `ServiceItemInput`, `HistoryServiceItem`, and `PublicServiceItem` accept and return an optional
    nullable `axle` (`both`, `front`, or `rear`).
  - Within one service entry, a category may appear twice when paired as distinct `front` and `rear` items (used for
    `Tires` and `Brake Pads/Rotors`); duplicate same-axle items or combining `both` with `front`/`rear` still answer
    `422 service_log.duplicate_category`. Since API level 39, items of one category with different `name`s are
    allowed too; the pair rule applies per name.

### Scoped API tokens (API level 28)

- **Scoped automation tokens (#105):**
  - `GET /me/api-tokens`, `POST /me/api-tokens`, and `DELETE /me/api-tokens/{id}` let a signed-in user list, create,
    and revoke scoped API tokens (demo-locked with `403 demo.accounts_locked`). Tokens are returned once at creation
    with prefix `torq_pat_` and stored as SHA-256 digests only.
  - Send `Authorization: Bearer torq_pat_...` (no `X-Torq-Request` header needed; never accepted in the session cookie).
  - Supported scopes (`x-torq-token-scope` and `apiToken` in `security`):
    - `readings:write`: `POST /vehicles/{id}/odometer`, `POST /hour-meters/{id}/readings`
    - `reminders:read`: `GET /reminders`, `GET /reminders/{id}`
    - `vehicles:read`: `GET /vehicles`, `GET /vehicles/{id}`, `GET /vehicles/{id}/odometer-readings`, `GET /hour-meters/{id}/readings`
  - Every token is bounded by its scopes, its vehicle selection (`all_vehicles` or explicit `vehicle_ids`), optional
    `expires_at`, and the owning user's current role permissions, vehicle visibility, enabled state, and MFA setup state.
  - Answers contain only what the token's scopes cover. Without `reminders:read`, `reminders` in the answer to a
    reading is empty and `reminder_counts` is zero. Without `vehicles:read`, the vehicle in the answer to a reading
    keeps only `id`, `vehicle_type`, `make`, `model`, `archived`, `current_odometer_km`, `has_odometer`, `hour_meters`,
    `odometer_unit`, `permissions` and the timestamps; its identifiers and technical data (`vin`, `license_plate`,
    `hsn`, `tsn`, `model_year`, displacement, power, `fuel_type`, `avatar_url`, `shared_by`) are null and
    `chassis_code`/`engine_code` are `""`.

### Accessories across the garage (API level 29)

- `GET /api/v1/accessories` (`member`, area `accessories.view`) lists the accessories of every vehicle the caller can
  see, newest installation first, in the same shape as `GET /vehicles/{id}/accessories`: `{items, total_cents}`.
  Optional `vehicle_id` narrows it to one vehicle; a vehicle the caller can't see gives an empty list. No pagination.

### Passkeys in the Android app (API level 30)

- **Android app passkeys (#129):** passkey sign-in, passkeys as second factor and adding passkeys under
  `/me/passkeys` also accept responses from the torq Android app (`tech.torqapp.mobile`). Their origin is
  `android:apk-key-hash:` followed by the unpadded base64url SHA-256 digest of the app's signing certificate.
  The release build is trusted by default; operators add other builds with `TORQ_ANDROID_APK_FINGERPRINTS`.
  Other app origins answer `passkey.invalid` as before. Passkeys still need `TORQ_BASE_URL`.
- `GET /.well-known/assetlinks.json` (public, outside `/api/v1`, not in `openapi.yaml`) publishes the Digital
  Asset Links statement Android checks before it offers a server's passkeys to the app. Android fetches it
  from the root of the host in `TORQ_BASE_URL`: if a reverse proxy serves torq under a sub-path, forward
  `/.well-known/assetlinks.json` at the host root to torq as well.
- Apps offer passkey sign-in only when `api_version` is 30 or higher.

### QR pairing (API level 30)

- **Pair the mobile app by scanning a QR code (#128):**
  - `POST /me/device-link` (`member`, no body, demo-locked with `403 demo.accounts_locked`) answers `201` with
    `{code, expires_at, server, url}`. `url` is the QR code content:
    `torq://pair?server=<server, URL-encoded>&code=<code>`.
  - `server` is `TORQ_BASE_URL` when it is set, otherwise the scheme and host of the request that created the code
    (`https` when the request came over HTTPS, directly or through a trusted proxy).
  - A code is valid for 2 minutes and works once. Creating a new code makes the previous one invalid, and so does
    ending the session that created it (sign-out or revocation). Only the SHA-256 digest is stored.
  - `POST /auth/device-link/claim` (`public`) with `{code, device_name?}` signs in as the code's user and answers `200`
    with the same `MeResponse` as `POST /auth/login` with `"token": true`: the bearer token is always returned, never
    the session cookie. The new session shows up under `/me/sessions` with `device_name`.
  - No second factor is asked: the session that created the code already passed it. The new session keeps that
    session's sign-in method: a code created in a single sign-on session pairs a session with `sign_in_method: oidc`.
  - An unknown, used, replaced or expired code, or one whose user is disabled, answers `400 auth.device_link_invalid`.
    Failures count against the per-IP throttle shared with password sign-in, which answers `429 auth.throttled`.

### Service plan at a glance (API level 30)

- **Last done and what's left per plan item (#131):** every item of `GET`/`PUT /vehicles/{id}/service-plan` has two
  new fields, both always present and `null` when they don't apply:
  - `last_done`: the latest service entry of the vehicle with an item in the plan item's category (latest by
    `service_date`, then `odometer_km`, then ID): `{service_log_id, date, odometer_km, hours}`. `odometer_km` is
    `null` when the vehicle has no odometer or the entry recorded none; `hours` is the entry's reading of the
    vehicle's first hour meter, or `null`. `null` as a whole when the work was never logged.
  - `next_due`: the plan item's intervals counted from `last_done`: `{odometer_km, date, hours, remaining_km,
    remaining_days, remaining_hours, state}`. Remaining values are negative when overdue. `state` is `upcoming`,
    `due_soon` or `overdue`, with the warning margins a new reminder gets (1,000 km, 30 days, a tenth of the hours
    interval, each kept below the interval). The vehicle's reminder for the category doesn't change it. `null`
    without `last_done` or when none of the intervals can be counted from it.

### Tyre set files, wheels cost and swap service entries (API level 31)

- **Files on tyre sets (#146):** `POST /tyre-sets/{id}/attachments` (`member`, `tyres.write`, area `tyres.view`,
  multipart like the other uploads, demo-locked with `403 demo.uploads_locked`) attaches a photo or PDF to a tyre
  set. The caller also needs `attachments.view`. `GET`/`POST`/`PUT` of a single set return them in `attachments`
  (omitted when there are none, empty without `attachments.view`); `GET /vehicles/{id}/tyre-sets` doesn't. The files
  are served, captioned and deleted through `/attachments/{id}` like any other: changing or deleting one needs
  `tyres.write`, seeing one `tyres.view` and `attachments.view`. Deleting the set deletes its files.
- **Wheels cost:** tyre sets have an optional `wheels_cost_cents` for the wheels (rims), next to `purchase_cost_cents`,
  which now means the cost of the tyres; existing values stay as entered. `total_cents` (always present) is the sum,
  0 when neither is set. Both are hidden without `costs.view` (`null` and 0) and kept unchanged on `PUT`. On `PUT`
  an omitted `wheels_cost_cents` clears it, like the other fields of the set. The cost report's
  `by_source.tyres_cents` counts tyres and wheels.
- **Swap service entries:** tyre swaps have an optional `service_log_id`, the service entry the swap was done in. It
  must belong to the same vehicle, otherwise `422 validation.failed` with `service_log_id: validation.invalid_choice`.
  The swap and the entry stay separate records; deleting the entry clears the link. Callers without
  `service_logs.view` see `null`, can't set it on create, and keep the stored link on `PUT`.
- **History export:** `tyre_sets` carry `wheels_cost_cents` and `total_cents` (only with costs, `total_cents` only when
  either cost is set) and `attachments`. Public share links still show neither costs nor files of tyre sets.

### Markdown in text fields (API level 31)

- **`instance.markdown` (#147):** `true` when the operator set `TORQ_MARKDOWN=true`. Clients then render notes and
  long descriptions as basic Markdown: bold (`**`), italic (`*` or `_`), strikethrough (`~~`), numbered (`1.`) and
  bulleted (`-`, `*`) lists, inline code and fenced code blocks. Raw HTML, links and images are not rendered.
- Nothing changes on the server: text is validated, stored and returned exactly as typed, with the flag on or off.
- Rendered fields: `notes` of service entries, accessories, tyre sets, tyre swaps and tread measurements; `symptom`,
  `root_cause` and `procedure_notes` of repair projects; `note` of work log entries. Short fields (titles, names,
  captions) stay plain text.

### Repair projects and vehicle photo on share links (API level 32)

- **Repair projects (#152):** share links have two new options, `include_repairs` and `include_repair_diagnosis`, both
  off by default and in `PUT /vehicles/{id}/share` and the `share` object. Setting either needs `repairs.view`
  (otherwise `403 auth.forbidden`), and a link with `include_repairs` is only shown to roles with it.
  `include_repair_diagnosis` is stored as given but only has an effect while `include_repairs` is on. The public
  record gains `repairs` (always present, empty unless included): the vehicle's completed projects only, each
  with `title`, `completed_on`, `odometer_km`, `odometer_recorded`, `meter_readings`, `parts` (`name`, part
  numbers, `aftermarket_brand`, `quantity`, `unit_cost_cents`) and `parts_total_cents`. The costs are `null` unless
  the link includes costs; `symptom` and `root_cause` are `null` unless it includes the diagnosis. Procedure notes,
  special tools, torque specs, the work log, attachments, fault codes, suppliers and part status are never
  included. The link's PDF lists the same projects.
- **Vehicle photo (#153):** share links have an `include_photo` option, off by default and set like the others; it
  needs no extra permission. While it is on and the vehicle has a photo, the public record's `vehicle.photo_url` is
  the path of `GET /shared/{token}/photo` (otherwise `null`). That route answers like the other `/shared` routes
  for invalid links and serves the photo re-encoded as a JPEG of at most 1600 px on its longer side, without EXIF
  or other metadata (no GPS position). It is `404 not_found` when the option is off, the vehicle has no photo, or
  the photo can't be decoded (HEIC/HEIF); for a valid link that 404 doesn't count toward the throttle. The
  original upload is never reachable through a link. The link's PDF shows the photo in its header while the
  option is on. Signed-in users can add it to their own history PDF with `include_photo=1` on
  `GET /vehicles/{id}/history?format=pdf` (default off; ignored for JSON and CSV) and `"include_photo": true` in
  the body of `POST /vehicles/{id}/history/email`.

### Confirmed addresses for reminder emails (API level 33)

- **`instance.email_confirmation`:** `true` when email is on and `TORQ_BASE_URL` is set, so users can confirm their
  own address by link.
- **Reminder and digest mail:** due soon and overdue mails and the weekly and monthly summaries go only to
  confirmed addresses (`confirmed` in `GET /me/email`). Opt-ins on an unconfirmed address are kept but send
  nothing until the address is confirmed; mails already queued for an address that isn't confirmed are dropped.
- **Confirmation links:** `POST /me/email/confirmation` (and the confirmation mail after changing the address)
  works whenever `email_confirmation` is `true`, independent of the administrator's password-reset switch;
  otherwise it is still `409 email.reset_unavailable`.
- Addresses an administrator enters for another user count as confirmed, as before.

### Reference library (API level 34)

- **Documents (#170):** PDFs such as workshop manuals and wiring diagrams, each belonging to one vehicle or, with
  `vehicle_id: null`, to all vehicles (a general document). `GET /library/documents` lists the documents of the
  vehicles the caller sees plus the general ones as `{items}`, by title; `vehicle_id` narrows it to one vehicle
  (plus the general documents), `general=true` to the general documents. `GET`/`PATCH`/`DELETE
  /library/documents/{id}` read, change (`title`, `note`, `vehicle_id`; `null` moves the document to the general
  ones) and delete one; `GET /library/documents/{id}/file` serves the PDF inline (or as a download with
  `download=1`) with Range support and `Cache-Control: private, no-store`.
- **Upload:** `POST /library/documents` takes a multipart form with `title`, `note` and `vehicle_id` **before** the
  `file` part. Only PDFs are accepted (`415 library.not_pdf`), up to `instance.library_max_upload_mb`
  (`413 library.too_large` with `params.max_mb`). The answer (`201`) is `{document}` with `status: "queued"`.
- **Response shapes:** like the rest of the API, single resources are wrapped: upload, `GET`/`PATCH` of a
  document and reindex answer `{document: LibraryDocument}`, `GET /library/documents/{id}/pages/{page}` answers
  `{page: {page, has_text, text_source, caption, text}}`. Lists are `{items}`, the search `{items, truncated}`.
- **Indexing:** the server extracts each page's text in the background: `status` goes `queued` → `indexing` →
  (`ocr` →) `ready`, or `failed` with `failure` set to `library.unreadable`, `library.encrypted`, `library.timeout`
  or `library.file_missing`. `page_count` and `pages_without_text` are set by indexing. `POST
  /library/documents/{id}/reindex` (`202`) queues a ready or failed document again. `GET
  /library/documents/{id}/pages` lists `{page, has_text, text_source, caption}` (`text_source`: `pdf`, `ocr` or
  `none`); `GET /library/documents/{id}/pages/{page}` adds the page's `text`.
- **Search:** `GET /library/search?q=&vehicle_id=&limit=` searches page texts and captions with the rules of
  `GET /search` (prefix matching, all words must match, quoted phrases) and answers `{items, truncated}`; each hit
  has `document_id`, `document_title`, `vehicle_id`, `page`, a plain-text `excerpt` and `match` (`text` or
  `caption`). `limit` is 1–100, default 20.
- **Captions and bookmarks:** `PUT /library/documents/{id}/pages/{page}/caption` with `{caption}` (at most 500
  characters; empty clears it) answers `{page}` without the text; the caption is searchable at once. Before the
  document has been indexed it answers `409 library.not_indexed`, for a page beyond `page_count` `404`. `GET
  /library/documents/{id}/bookmarks` lists `{items: [{id, page, label, created_at}]}` by page; `POST` on it with
  `{page, label?}` answers `201 {bookmark}`, `PATCH /library/bookmarks/{id}` (`{page?, label?}`) `{bookmark}` and
  `DELETE /library/bookmarks/{id}` `204`. Labels have at most 200 characters; `page` must be at least 1 and, once
  the document has been indexed, at most its `page_count`. Changing captions and bookmarks needs the same right as
  changing the document; `bookmark_count` on the document counts its bookmarks.
- **Garage search:** `GET /search` has a new kind `library` (a matching page of a document) that it returns **only
  when `kinds` names it**, so older clients never receive it; without `library.view` it is left out like other
  hidden kinds. A library hit has the document's `id` and `title`, `date: null`, `matched_field` `text` or
  `caption`, the new field `page`, and `vehicle` set to the document's vehicle or **`null` for a general
  document** (`vehicle` is never null for the other kinds). With `vehicle_id` it searches that vehicle's documents
  and the general ones.
- **Permissions:** `library.view` (see the library), `library.write` and `library.delete` (per vehicle: a vehicle's
  documents) and `library.manage` (garage-wide: the general documents). Existing roles got them from
  `attachments.view`, `repairs.write`, `repairs.delete` and `repair_lists.manage`. Without `library.view` every
  library route answers `403 auth.forbidden`; a document of a vehicle the caller can't see answers `404`. Each
  document says whether the caller may change it (`can_edit`) and delete it (`can_delete`); `created_by_id` is
  the user who added it.
- **Instance:** `instance.library_max_upload_mb` (0 in the demo), `instance.ocr` (pages without text get text
  recognition) and `instance.webdav` (`null`, or `{label}` when the WebDAV import is set up).
- **WebDAV import:** when `instance.webdav` is set, each user stores their own account for the configured server
  (Nextcloud, ownCloud or any WebDAV share). `GET /me/webdav` answers `{configured: false}` or `{configured: true,
  username, verified_at}`, never the password; `PUT /me/webdav` `{username, password}` checks them with the server
  first and stores them only if it accepts them (`422 webdav.credentials_invalid`, `502 webdav.unreachable`;
  repeated failures `429 auth.throttled`); `DELETE /me/webdav` (`204`) removes them, also while the integration is
  off. `GET
  /library/webdav/files?path=` lists the folders and PDFs in a folder as `{path, items: [{name, path, type, size_bytes?,
  modified_at?}]}` (`type`: `folder` or `file`; `path` is relative to the account's root, empty for the root).
  `POST /library/webdav/import` `{path, title?, vehicle_id?}` downloads one file and adds it like an upload (same
  permissions, `library.not_pdf`, `library.too_large`): `201 {document}` with `source: "webdav"` and `source_path`.
  Errors: `404 webdav.disabled` when the integration is off (all routes but `DELETE /me/webdav`), `409 webdav.not_configured` without
  stored credentials (also when they must be entered again), `422 webdav.path_invalid`, `404 not_found`, `502
  webdav.listing_too_large`. These routes need a session or a full API token. The password is stored encrypted with
  the key in the data directory and only ever sent to the configured server.
- Uploads, imports, changes, deletes and reindexing answer `403 demo.uploads_locked` in demo mode. Deleting a vehicle
  deletes its documents and their files; general documents stay.

### Fuel logging (API level 35)

- **Switch (#184):** fuel logging is off for every vehicle until it is switched on. Vehicles carry a read-only
  `fuel_logging` boolean; `PUT /vehicles/{id}/fuel-logging` with `{"enabled": bool}` switches it and answers
  `{"fuel_logging": bool}`. It needs the per-vehicle permission `fuel_logging.manage`; vehicle `PATCH`/`PUT` don't
  change it.
- **Fill-ups:** `GET`/`POST /vehicles/{id}/fill-ups` and `GET`/`PUT`/`DELETE /fill-ups/{id}`. A fill-up has
  `fill_date`, optional `odometer_km`, `volume_ml`, optional `price_per_l_cents` (a number, may have decimals) and
  `total_cost_cents`, `full_tank` (default `true`), `missed_previous` (default `false`) and `notes`. Given only one
  of price and total, the server derives the other. Single fill-ups are wrapped (`{fill_up}`); the list is
  `{items, summary}`, newest first, with `summary` holding `count`, `total_volume_ml`, `total_cost_cents`,
  `measured_distance_km` and `measured_volume_ml`. A fill-up with an odometer records an odometer reading with
  `source: "fuel_fill_up"` and `fuel_fill_up_id`, like a service entry does.
- **Economy:** a full fill-up that closes a measured segment carries `economy_distance_km` and `economy_volume_ml`
  (otherwise `null`); the average over all segments is `measured_volume_ml` over `measured_distance_km`. Both are
  metric: clients compute L/100 km, km/L or mpg themselves.
- **While off:** creating, replacing and deleting fill-ups answers `409 fuel.logging_off`; listing still works and
  the fill-ups are kept.
- **Permissions:** `fuel.view` (see), `fuel.write` and `fuel.delete` (per vehicle), copied from
  `service_logs.view/write/delete` for existing roles; `fuel_logging.manage` (per vehicle) was granted to every
  role with `vehicles.edit`. Price, total and notes follow `costs.view` and `notes.view` like elsewhere.
- **Economy unit:** users have `fuel_economy_unit` (`l_per_100km`, `km_per_l`, `mpg_us` or `mpg_uk`) next to the
  other unit preferences, settable with `PATCH /me/preferences` and in setup; the instance default is
  `defaults.fuel_economy_unit` in the instance settings, copied to new users. Omitted in a request, the stored value
  stays. It only decides how clients show economy; values are still sent metric.
- **Cost report:** `by_source.fuel_cents` is the fill-ups' total cost by fill date, per vehicle and for the garage,
  included in `total_cents`, the cost per distance and `by_cost_type.other_cents`. Fill-ups count whether or not
  fuel logging is on, and only for roles with `fuel.view`.

### Tool inventory (API level 36)

- **Storage (#185):** three levels, garage-wide rather than per vehicle. Locations: `POST /tool-locations`,
  `GET`/`PATCH`/`DELETE /tool-locations/{id}`, order with `PUT /tool-locations/order` (`{"ids": [...]}`, every
  location exactly once). Units: `POST /tool-units`, `GET`/`PATCH`/`DELETE /tool-units/{id}`, order within a
  location with `PUT /tool-locations/{id}/units/order`; a unit has `kind` (`toolbox`, `cabinet`, `shelving`, `wall`,
  `other`) and a grid of `columns` × `rows` (1 to 50). Compartments: `POST /tool-compartments`,
  `GET`/`PATCH`/`DELETE /tool-compartments/{id}`; a compartment has `kind` (`drawer`, `shelf`, `bin`, `other`) and
  covers `col_span` × `row_span` cells from its 0-based `col`/`row`. It must lie within the grid
  (`validation.out_of_bounds`) and not overlap another one (`tools.cells_taken`); shrinking a unit's grid below its
  compartments answers `409 tools.layout_too_small` with `params.compartments`. `GET /tool-storage` returns the
  whole tree with tool counts and `unstored_count`.
- **Moving and deleting:** `PATCH` with a new `location_id` (unit) or `unit_id` (compartment) moves it with
  everything inside. Deleting a level deletes the levels below; their tools are kept without a place.
- **Tools:** `GET`/`POST /tools`, `GET`/`PUT`/`DELETE /tools/{id}`. A tool has `name`, `category` (free text;
  suggestions from `GET /tool-categories`), `power_source` (`manual`, `battery`, `corded`, `air`, `hydraulic` or
  empty), `size_mm` and `standard` (`metric`, `sae` or empty; SAE sizes are shown in inches but stored in mm),
  `brand`, `model_number`, `voltage_v`, `material`, `notes`, and its place: `compartment_id`, `unit_id` (directly on
  the unit) or neither. `place` resolves the location, unit and compartment names. `status` is `available`, `lent`,
  `borrowed` or `missing`; `status_person` is required for `lent` and `borrowed`, `status_date` is optional. `PUT`
  replaces the whole tool. `GET /tools` takes `q` (name, category, brand, model number, material, notes, or a size
  such as `10 mm` or `3/8`), `status` and `stored=false`, and returns at most 500 tools.
- **Repair projects:** repairs carry `tools`, the inventory tools the project needs, set in order with `PUT
  /repairs/{id}/tools` (`{"tool_ids": [...]}`). That needs `repairs.write` on the vehicle and `tools.view`; without
  `tools.view` the field is empty. `GET /tools/{id}` lists the projects that need the tool (`repairs`, empty without
  `repairs.view`). Deleting a tool removes it from those projects.
- **QR labels:** storage labels encode the web app's address of the level (`/tools/locations/{id}`,
  `/tools/units/{id}`, `/tools/compartments/{id}`); there is no label endpoint.
- **Permissions:** `tools.view`, `tools.write` and `tools.delete`, garage-wide. Existing roles with `repairs.write`
  got `tools.view` and `tools.write`, those with `repairs.delete` got `tools.delete`, and the built-in Viewer got
  `tools.view`.

### Condition reports and inspections (API level 37)

- **Condition reports (#186):** `GET`/`POST /vehicles/{id}/condition-reports`, `GET`/`PUT`/`DELETE
  /condition-reports/{id}`. A report has `report_date`, optional `odometer_km`, `title`, `notes`, ten optional
  `measurements` in mm (`tread_front_left_mm` … `tread_rear_right_mm`, `tread_front_mm`/`tread_rear_mm` for
  motorcycles, `pad_front_mm`, `pad_rear_mm`, `disc_front_mm`, `disc_rear_mm`) and always six `areas`
  (`body_paint`, `interior`, `underbody_rust`, `leaks`, `tyres`, `brakes`) with a `rating` (`good`, `fair`, `poor`,
  `not_checked`) and a `note`. `PUT` updates the areas it is given and replaces the measurements. A report with an
  odometer records a reading with `source: "condition_report"` and `condition_report_id`.
- **Findings:** `POST /condition-reports/{id}/areas/{area}/findings`, `PUT`/`DELETE /condition-findings/{id}`.
  Photos go to `POST /condition-reports/{id}/areas/{area}/attachments` and `POST
  /condition-findings/{id}/attachments` (images only, `415 attachment.not_image` otherwise); finding photos carry
  `phase` (`before` or `after`), sent as a form field before the file or changed with `PATCH /attachments/{id}`.
- **Repair project from a finding or defect:** `POST /condition-findings/{id}/repair` and `POST
  /inspection-defects/{id}/repair` create a planned project (photos copied) and link it (`repair_id`); a second
  call answers `409 condition.finding_has_repair` / `inspections.defect_has_repair`. It also needs `repairs.write`.
  Repairs carry `origin` (`null`, or `kind` `condition_finding` / `inspection_defect` with where it came from).
- **Inspections:** off per vehicle until switched on; vehicles carry `inspection_tracking`, switched with `PUT
  /vehicles/{id}/inspection-tracking` `{"enabled": bool}` (answers `{vehicle}`, needs `inspection_tracking.manage`).
  Types: `GET`/`POST /vehicles/{id}/inspection-types`, `PUT`/`DELETE /inspection-types/{id}` (`name`,
  `interval_months`, `lead_days`). Inspections: `GET`/`POST /vehicles/{id}/inspections`, `GET`/`PUT`/`DELETE
  /inspections/{id}` with `inspection_type_id`, `inspection_date`, optional `odometer_km` (reading source
  `inspection`), `result` (`passed`, `passed_with_defects`, `failed`), `defects` (reconciled by `id` on `PUT`),
  `notes` and `next_due_date` (defaults to the date plus the interval). Files: `POST /inspections/{id}/attachments`
  (PDFs and images). While off, writes answer `409 inspections.tracking_off`; reading still works.
- **Inspection reminders:** each type whose latest inspection has a `next_due_date` has a reminder with
  `inspection_type_id` set and baseline source `inspection`. It follows the inspections; editing, deleting or
  marking it done answers `409 reminders.inspection_managed` (pausing works). While inspections are off, these
  reminders are hidden and not notified.
- **Permissions:** `condition_reports.view/write/delete` (copied from `repairs.*`), `inspections.view/write/delete`
  (copied from `service_logs.*`), `inspection_tracking.manage` (granted to roles with `vehicles.edit`).

### Brake pads and rotors (API level 38)

- **Two built-in categories (#211):** `brake_pads` and `brake_rotors` replace `brake_pads_rotors` and sort where it
  sat. Show their translated names like the other built-ins.
- **The combined category is archived:** `brake_pads_rotors` is listed only with `include_archived=true`. Items
  logged with it keep it, so the history stays as recorded, and an entry holding it stays editable: `PUT
  /service-logs/{id}` accepts an archived category the entry already has. New entries, and entries without it, still
  answer `422 service_log.category_archived`. Reminders and service plan items on it moved to `brake_pads`.
- **Reminders and the plan fall back:** for `brake_pads` and `brake_rotors`, until the vehicle has an entry with the
  category, the latest `brake_pads_rotors` entry counts as the last time it was done (baseline source
  `service_log`, the plan's `last_done`).
- **Defaults per axle:** in `GET /vehicles/{id}/service-item-defaults`, `last` carries `axle` (`both`, `front`,
  `rear` or `null`), and each item has `last_by_axle` with `front`, `rear` and `both`: the most recent item for that
  axle, counting items for both axles or without an axle for each of them (`null` without such an item). `last` stays
  the most recent item of any axle. Fill a front and a rear item from `front` and `rear`.
- **Tyre swaps per axle (#214, #237):** tyre swaps carry `axle` (`all`, `front` or `rear`) and tyre sets
  `mounted_axle`; timeline items of kind `tyre_swap` carry the swap's `axle` too. Show the axle for `front` and
  `rear`; `all` reads as before.
- **Spare wheel (#236):** `GET`, `PUT` and `DELETE /vehicles/{id}/spare-wheel` hold one spare per vehicle
  (`{"spare_wheel": ...}`, `null` when none is recorded; `PUT` answers 201 when it creates it). `kind` is
  `full_size`, `space_saver` or `none` (repair kit or run-flats: tyre and wheel details are cleared);
  `max_speed_kmh` is kept only for a space saver. Its `purchase_cost_cents` counts in `by_source.tyres_cents`.
  Permissions and hidden costs and notes work as for tyre sets. The history export carries it as `spare_wheel`
  (and a `spare_wheel` CSV row), and a share with `include_tyres` as `spare_wheel` without cost or notes.
- **Damage map (#187):** `GET`/`POST /vehicles/{id}/damage-marks`, `GET`/`PUT`/`DELETE /damage-marks/{id}`,
  `POST /damage-marks/{id}/attachments` (images only), and `GET /vehicles/{id}/condition-findings` (all findings
  of the vehicle's condition reports for linking). Up to 500 marks per vehicle (`409 damage_marks.limit_reached`);
  uses the `condition_reports.*` permissions.
- **Languages (#225):** `locale` is now an open list of language codes (Catalan `ca` added alongside `en` and `de`).

### Named service items (API level 39)

- **Several items of one category (#227):** service entry items carry `name` (string, `""` when none; up to 120
  characters, trimmed). An entry may hold several items of the same category when their names differ, compared
  case-insensitively, e.g. three `engine_oil` items named `Oil`, `Oil filter` and `Drain plug gasket`, each with its
  own brand, specification, part numbers and cost. Two items of a category with the same name (or both without one)
  still answer `422 service_log.duplicate_category`, except a single `front` and `rear` pair. `name` is optional in
  requests: omitted on an existing item (one sent with its `id` on `PUT`) keeps the stored name, as costs are kept
  for users who can't see them; omitted on a new item means none, and `""` clears it.
- **Defaults per name:** in `GET /vehicles/{id}/service-item-defaults`, `last` and the `last_by_axle` items carry
  `name`, and each item has `last_by_name`: for each name used with the category, the most recent item with that
  name, newest first (empty array when none). Fill a named item from the entry with the same name.
- **Elsewhere:** the logbook search (`q`) and the garage search match item names (`matched_field` `name`); the
  history export, share links (`PublicServiceItem`) and the torq JSON import carry `name`. The import merges items
  of one category and axle only when their names match.

### Vehicle sale and handover package (API level 40)

- **Sale (#188):** vehicles carry `sale` (read; `null` unless sold): `sold_on`, `odometer_km` and `price_cents`
  (`null` without `costs.view`). `PUT /vehicles/{id}/sale` marks the vehicle as sold and archives it, or corrects
  the sale of a sold one; `POST /vehicles/{id}/unarchive` clears it.
- **Handover package:** `GET /vehicles/{id}/handover/documents` lists the files that can go into the package
  (`{"documents": [...]}`, each with `kind` `attachment` or `library`, `id`, `section`, `entry_title`, `entry_date`,
  `file_name`, `mime_type` and `size_bytes`), only those the caller may open in the app. `GET /vehicles/{id}/handover`
  answers a ZIP with the history PDF, the torq JSON history (with the options of the history export) and the files
  chosen in `attachment_ids` and `library_document_ids` (comma-separated), one folder per section in the caller's
  language. An id that isn't in the caller's list answers `404 not_found`. Both need `history.export`.

### V-belt category (API level 41)

- **One more built-in category (#254):** `v_belt` (V-belt or serpentine belt) sorts right after `timing_belt_chain`,
  applies to every vehicle type and defaults to 90,000 km or 72 months. `drive_belt` stays the motorcycle's
  final-drive belt. Custom categories users created for the V-belt are unchanged.

### Vans (API level 41)

- **Vehicle type `van` (#259):** vehicles, share links and the history export can carry `vehicle_type` `van`. Vans
  use the fields, tyres and damage outlines of cars; clients that treat unknown types like `car` need no change.
- `GET /service-categories?vehicle_type=van` lists what `car` lists. No category carries `van` itself: show those
  of `car` for vans too.
- The catalog cascade takes `vehicle_type=van`. As for motorcycles there are no generations: call
  `GET /catalog/engines` without `generation`. `counts.vans` in `GET /catalog/meta` is the number of van rows,
  included in `vehicles`. Without `vehicle_type` the cascade still answers with cars.

### Cost report without archived vehicles (API level 41)

- **Archived filter (#257):** `GET /reports/costs` takes `archived`: `all` (default) covers every vehicle the caller
  sees, `false` leaves archived (also sold) vehicles out and `true` covers only them. Totals, breakdowns, the distance
  and `by_vehicle` follow it. With `vehicle_id` it is ignored; other values answer `400 request.malformed`.

### Paged reading history (API level 41)

- **Paging (#262):** `GET /vehicles/{id}/odometer-readings` and `GET /hour-meters/{id}/readings` take `limit` (1–200)
  and `offset`. Without `limit` they answer with the 500 newest matching readings, as before. `total` now counts every
  matching reading instead of stopping at 500.
- **Previous value:** each reading has `previous_odometer_km` or `previous_hours`, the value of the reading before it,
  even when that one is on another page or outside `from`/`to`. It is left out for the first reading and for deleted
  ones, and can be higher than the reading's own value, e.g. after replacing the instrument cluster. To show the
  distance in miles, convert and round both values first and then subtract, so it matches the values on screen.

Errors are JSON with a dotted code and never prose, so each client translates them:

```json
{"error": {"code": "validation.failed", "fields": {"odometer_km": "validation.required"}}}
```

Codes every operation can return are listed in the contract's description; `x-torq-error-codes` on each
operation lists its specific ones, and `x-torq-access` says who may call it (`public`, `member`, `admin`).
