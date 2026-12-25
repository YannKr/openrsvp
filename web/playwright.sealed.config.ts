import { defineConfig } from '@playwright/test';

// Tests of sealed events with the real server: the tests start their own, on a
// database of its own. Build the binary first with `make build`, or name another
// one in OPENRSVP_BIN. The tests of the locks alone (crypto.spec.ts) need none.
export default defineConfig({
	testDir: './tests/sealed',
	outputDir: './test-results',
	workers: process.env.CI ? 1 : 2,
	timeout: 60_000,
	forbidOnly: !!process.env.CI,
	reporter: 'list',
	// Name a browser that is installed already in CHROMIUM_PATH.
	use: { launchOptions: { executablePath: process.env.CHROMIUM_PATH } }
});
