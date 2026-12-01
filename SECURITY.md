# Security policy

## Reporting a vulnerability

Please report security issues privately through GitHub:
[Report a vulnerability](https://github.com/app-torq/torq/security/advisories/new). Don't open a public issue,
pull request or discussion for them.

Include what you found, how to reproduce it (requests, settings, version) and what an attacker gains. Reports are
answered as soon as possible, in English or German.

## Supported versions

Fixes go into the latest release only. torq is a single container that updates in place, so please update to the
newest version before reporting, and keep your installation current.

## How fixes are published

A security fix ships in a release whose notes start with "Security fixes", together with a
[GitHub security advisory](https://github.com/app-torq/torq/security/advisories) that names the affected versions,
and a post on the [torq blog](https://docs.torq-app.tech/blog) (RSS and Atom feeds). Reporters are credited in the
advisory unless they prefer not to be.

## Scope

In scope: the torq server and web app in this repository and the published image `ghcr.io/app-torq/torq`.
Out of scope: your reverse proxy, identity provider, mail server and host; the public demo's shared login is
deliberately public.
