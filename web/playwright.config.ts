import { defineConfig, devices } from '@playwright/test'
import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

// Runs against TORQ_E2E_URL (e.g. the container in CI), or starts ../bin/torq
// with a fresh data directory.
const external = process.env.TORQ_E2E_URL
const port = 18090
const oidcPort = 18091
const dataDir = mkdtempSync(join(tmpdir(), 'torq-e2e-'))

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL: external ?? `http://127.0.0.1:${port}`,
    locale: 'en-US',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  ...(external
    ? {}
    : {
        // The fake single sign-on provider (#46) starts first; torq reaches
        // it on first use, not at startup.
        webServer: [
          {
            command: 'node e2e/oidc-provider.mjs',
            url: `http://127.0.0.1:${oidcPort}/health`,
            reuseExistingServer: false,
            env: { PORT: String(oidcPort), CLIENT_ID: 'torq-e2e', CLIENT_SECRET: 'e2e-secret' },
          },
          {
            command: '../bin/torq',
            url: `http://127.0.0.1:${port}/healthz`,
            reuseExistingServer: false,
            // The suite expects the optional spec auto-fill to be off, even when
            // a developer's .env (exported by the Makefile) sets its keys.
            // Passkeys need the server address; v28 opens the app on localhost
            // for them (an IP address can't be a passkey's domain). Single
            // sign-on returns to that address too (v37).
            env: {
              TORQ_DATA_DIR: dataDir, TORQ_LISTEN_ADDR: `127.0.0.1:${port}`, TORQ_LOG_LEVEL: 'warn', GEMINI_API_KEY: '', TAVILY_API_KEY: '',
              TORQ_BASE_URL: `http://localhost:${port}`,
              TORQ_OIDC_ISSUER: `http://127.0.0.1:${oidcPort}`, TORQ_OIDC_CLIENT_ID: 'torq-e2e', TORQ_OIDC_CLIENT_SECRET: 'e2e-secret',
              TORQ_OIDC_LABEL: 'Test ID', TORQ_OIDC_AUTO_CREATE: 'true', TORQ_OIDC_ROLE_MAPPING: 'e2e-admins=admin',
            },
          },
        ],
      }),
})
