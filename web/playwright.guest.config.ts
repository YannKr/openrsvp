import { defineConfig } from '@playwright/test';

// Tests of the pages guests see. They need no backend: the built app is served
// by `vite preview` and every API answer is made up in the test. Run
// `npm run build` first.
const port = 4179;

export default defineConfig({
	testDir: './tests/guest',
	outputDir: './test-results',
	fullyParallel: true,
	forbidOnly: !!process.env.CI,
	reporter: 'list',
	use: {
		baseURL: `http://localhost:${port}`,
		viewport: { width: 375, height: 812 }
	},
	webServer: {
		command: `npm run preview -- --port ${port} --strictPort`,
		url: `http://localhost:${port}`
	}
});
