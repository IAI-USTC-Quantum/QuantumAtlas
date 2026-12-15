import { test, expect } from './fixtures'
import type { Page } from '@playwright/test'

const stamp = '2026-11-19T14:20:00Z'
const longError = 'PDF validation failed · ' + 'x'.repeat(300)

async function capture(page: Page, name: string) {
  const main = page.locator('main')
  expect(await main.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  if (process.env.QA_PORTAL_SCREENSHOTS) {
    await page.evaluate(() => window.scrollTo(0, 0))
    await page.screenshot({
      path: process.env.QA_PORTAL_SCREENSHOTS + '/' + name + '.png',
      fullPage: true,
    })
  }
}

test.describe('pipeline and worker monitoring', () => {
  test.use({ language: 'zh' })
  test('distinguishes totals from current jobs, pauses polling and lazily opens traces and credentials', async ({
    page,
  }) => {
    let requests = 0
    let tokens = 0
    const jobs = Array.from({ length: 200 }, (_, i) => ({
      paper_id: 'qa_paper_' + i,
      input: '10.1038/s41467-018-' + (10000 + i),
      updated_at: stamp,
      submitted_at: stamp,
      state: i === 0 ? 'running' : i === 1 ? 'queued' : i % 5 === 2 ? 'failed' : 'done',
      active: i < 2,
      phase: i === 0 ? 'downloading_pdf' : i === 1 ? 'queued' : i % 5 === 2 ? 'fetch' : 'pdf_ready',
      strategy: i < 2 ? '' : 'arxiv',
      error: i % 5 === 2 ? longError : '',
      trace: [{ strategy: 'publisher', url: 'https://example.invalid/trace/' + i, ms: 420 }],
      events: [],
    }))
    await page.route('**/api/downloader/jobs', (route) => {
      requests++
      return route.fulfill({
        json: {
          jobs,
          counters: { queued: 1402, in_flight: 1, succeeded: 1360, failed: 40, skipped: 0 },
        },
      })
    })
    await page.route('**/api/admin/mineru/status', (route) =>
      route.fulfill({
        json: {
          running: false,
          converted_today: 1940,
          daily_cap: 4000,
          last_run: { processed: 300, converted: 299, failed: 1 },
          next_run_at: stamp,
        },
      }),
    )
    await page.route('**/api/admin/mineru/tokens', (route) => {
      tokens++
      return route.fulfill({
        json: { managed: true, tokens: [{ id: 'fake', available: true, masked: 'test…fixture' }] },
      })
    })
    await page.goto('/zh/admin/pipelines')
    const main = page.locator('main')
    await expect(main.locator('li > button[aria-expanded]')).toHaveCount(10)
    await expect(main.getByText('299', { exact: true })).toBeVisible()
    await expect(main.getByText('1402', { exact: true })).toBeVisible()
    await expect(
      main.getByText('排队', { exact: false }).filter({ has: page.locator('strong') }),
    ).toHaveText(/排队\s*1$/)
    await expect(main.getByText(/example.invalid/)).toHaveCount(0)
    expect(tokens).toBe(0)
    await capture(page, 'monitor-pipeline')
    await main.getByRole('button', { name: '暂停' }).click()
    const before = requests
    await page.clock.install()
    await page.clock.fastForward(12_000)
    expect(requests).toBe(before)
    await main.getByRole('button', { name: '下一页' }).click()
    await expect(main.getByText('10.1038/s41467-018-10010')).toBeVisible()
    await main.locator('button[aria-pressed]').filter({ hasText: /^失败/ }).click()
    await main.getByRole('searchbox').fill('10052')
    await main.getByRole('button', { name: /10052/ }).click()
    await expect(main.getByText('https://example.invalid/trace/52')).toBeVisible()
    await main.getByRole('button', { name: '刷新', exact: true }).click()
    await expect.poll(() => requests).toBe(before + 1)
    await expect(main.getByText('https://example.invalid/trace/52')).toBeVisible()
    await page.setViewportSize({ width: 360, height: 860 })
    await capture(page, 'monitor-pipeline-mobile')
    await main.getByRole('button', { name: '令牌', exact: true }).click()
    await expect(page.getByRole('dialog').getByText('test…fixture')).toBeVisible()
    await expect(page.getByRole('button', { name: '移除' })).toBeDisabled()
    expect(tokens).toBe(1)
  })

  test('500 workers and 500 jobs render only two pages of rows, with independent filters and confirmation', async ({
    page,
  }) => {
    const workers = Array.from({ length: 500 }, (_, i) => ({
      id: 'node-' + i,
      name: 'worker-' + String(i).padStart(3, '0'),
      status: i === 1 ? 'pending' : i === 4 ? 'draining' : i === 5 ? 'revoked' : 'approved',
      last_seen: i === 2 ? stamp : new Date(Date.now() - 10000).toISOString(),
      capacity: 4,
      running: i % 4,
      browser_ok: i !== 3,
      disk_free_bytes: 1024 ** 3,
      spool_bytes: 0,
      last_error: i === 2 ? longError : '',
    }))
    const jobs = workers.map((w, i) => ({
      id: 'task-' + i,
      identifier: 'arxiv:2101.' + (10000 + i),
      state: i === 0 ? 'staged' : i === 2 ? 'failed' : 'done',
      worker_id: w.id,
      updated_at: stamp,
      error: i === 2 ? longError : '',
    }))
    let writes = 0
    await page.route('**/api/admin/downloader/workers', (route) =>
      route.fulfill({ json: { enabled: true, workers, jobs } }),
    )
    await page.route('**/api/admin/downloader/workers/*/*', (route) => {
      writes++
      return route.fulfill({ json: {} })
    })
    await page.goto('/zh/admin/downloader-workers')
    const main = page.locator('main')
    await expect(main.locator('li > button[aria-expanded]')).toHaveCount(20)
    await capture(page, 'monitor-fleet')
    await main.getByRole('button', { name: /^需关注/ }).click()
    await expect(main.locator('li > button[aria-expanded]')).toHaveCount(12)
    await main.getByRole('button', { name: /worker-002/ }).click()
    await expect(main.getByText(/1 GiB/)).toBeVisible()
    await main.getByRole('searchbox', { name: /搜索标识/ }).fill('worker-499')
    await expect(main.getByText('arxiv:2101.10499')).toBeVisible()
    await page.setViewportSize({ width: 375, height: 844 })
    await capture(page, 'monitor-fleet-mobile')
    await main.getByRole('button', { name: /^待审批/ }).click()
    await main.getByRole('button', { name: /worker-001/ }).click()
    await main.getByRole('button', { name: '批准', exact: true }).click()
    await expect(page.getByRole('dialog')).toContainText('worker-001')
    await page.getByRole('button', { name: '取消' }).click()
    expect(writes).toBe(0)
  })
})

test('disabled fleet offers no mutation actions', async ({ page }) => {
  await page.route('**/api/admin/downloader/workers', (route) =>
    route.fulfill({ json: { enabled: false, workers: [], jobs: [] } }),
  )
  await page.goto('/en/admin/downloader-workers')
  await expect(page.getByText('Downloader worker fleet is not enabled')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Create token' })).toHaveCount(0)
})

test.describe('ordinary users', () => {
  test.use({ admin: false })
  test('do not start admin monitoring queries', async ({ page, api }) => {
    for (const path of ['pipelines', 'downloader-workers']) {
      await page.goto('/en/admin/' + path)
      await expect(page.locator('main [role="alert"]')).toBeVisible()
    }
    expect(
      api.requests.filter(({ path }) =>
        /^\/api\/(admin\/(mineru|downloader)|downloader)/.test(path),
      ),
    ).toEqual([])
  })
})
