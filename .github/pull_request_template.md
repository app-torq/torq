<!--
Thanks for contributing! Please open or find an issue first for anything larger than a small fix,
so we can agree on the approach before you put time into it.
-->

## What and why

<!-- What changes for users or operators, and why. Link the issue: "Closes #123". -->

## How it was tested

<!-- Tests added or changed, and what you checked by hand (screens, browsers, phone width). -->

## Checklist

- [ ] `make build-web check test` passes, and `make e2e` (the whole suite) for changes to the web app
- [ ] New or changed text and API error codes have English, German and Catalan keys (`npm run i18n:check --prefix web`)
- [ ] API changes are additive and in `openapi.yaml`, with `APIVersion` and `info.version` raised (see `docs/api.md`)
- [ ] New settings are in `.env.example` (and the README table if common)
- [ ] Screenshots for visible changes, also at phone width
- [ ] Changes users or operators notice have a docs PR in [torq-wiki](https://github.com/app-torq/torq-wiki), or don't need one
