import { fileURLToPath } from 'node:url'
import { defineConfig } from '@playwright/test'

const studentRoot = fileURLToPath(new URL('../student/', import.meta.url))
const host = '127.0.0.1'
const port = 4192
const baseURL = `http://${host}:${port}`

export default defineConfig({
  testDir: './e2e',
  testMatch: ['student-record-removal.spec.ts', 'student-services.spec.ts'],
  outputDir: '../../output/playwright/student',
  use: {
    baseURL,
    browserName: 'chromium',
    launchOptions: { channel: 'chrome' },
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  webServer: {
    cwd: studentRoot,
    command: `node_modules/.bin/vite --host ${host} --port ${port} --strictPort`,
    url: `${baseURL}/student/`,
    reuseExistingServer: false,
  },
})
