import { expect, test } from '@playwright/test'

for (const language of ['zh', 'en']) {
  test('Public research home and protected links ' + language, async ({ page }) => {
    const privateRequests: string[] = []
    await page.route('**/api/**', async route => {
      const path = new URL(route.request().url()).pathname
      if (path.startsWith('/api/papers') || path.startsWith('/api/admin')) privateRequests.push(path)
      await route.fulfill({ json: {} })
    })
    await page.setViewportSize({ width: language === 'zh' ? 1366 : 375, height: 900 })
    await page.goto('/' + language)
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(
      language === 'zh' ? '探索量子计算文献' : 'Explore quantum research',
    )
    await expect(page.locator('a[href$="/pursuit-session/"]')).toBeVisible()
    await expect(page.locator('a[href$="/downloader"]')).toBeVisible()
    await expect(page.locator('a[href$="/papers/search"]')).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    expect(privateRequests).toEqual([])
    if (process.env.QA_PORTAL_SCREENSHOTS) {
      await page.screenshot({ path: process.env.QA_PORTAL_SCREENSHOTS + '/' + language + '.png', fullPage: true })
    }
    await page.getByRole('searchbox').fill('quantum optics')
    await page.getByRole('searchbox').press('Enter')
    await expect(page).toHaveURL(/\/login\?from=/)
    const target = new URL(new URL(page.url()).searchParams.get('from')!, page.url())
    expect(target.pathname).toBe('/' + language + '/papers/search')
    expect(target.searchParams.get('q')).toBe('quantum optics')
    await page.goto('/' + language + '/')
    await page.locator('a[href$="/downloader"]').click()
    await expect(page).toHaveURL(/\/login\?from=/)
    expect(new URL(page.url()).searchParams.get('from')).toBe('/' + language + '/downloader')
    expect(privateRequests).toEqual([])
  })
}

test('CLI quickstart adapts to this host and copies only the selected command', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.route('**/api/**', route => route.fulfill({ json: {} }))
  await page.goto('/zh')
  await page.getByRole('link', { name: 'CLI', exact: true }).click()
  const panel = page.locator('#cli')
  await expect(panel).toBeInViewport()
  await expect(panel.locator('a[href="/doc/guide/cli.html"]')).toBeVisible()
  await expect(panel.locator('code').first()).toHaveText('uv tool install qatlas-cli')
  await expect(panel.locator('code').nth(1)).toHaveText('qatlas config set server_url ' + new URL(page.url()).origin)
  await expect(panel.locator('code').nth(2)).toHaveText('qatlas auth login')
  await expect(panel.locator('code').last()).toContainText('qatlas search')
  for (const [tool, command] of [['pipx', 'pipx install qatlas-cli'], ['pip', 'python -m pip install qatlas-cli'], ['uv', 'uv tool install qatlas-cli']]) {
    await panel.getByRole('button', { name: tool, exact: true }).click()
    await panel.getByRole('button', { name: '复制安装命令' }).click()
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(command)
  }
  for (const width of [320, 360, 390, 768, 1024, 1280]) {
    await page.setViewportSize({ width, height: 840 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
  await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
  await panel.getByRole('button', { name: '复制登录命令' }).click()
  await expect(panel.getByText('请手动复制')).toBeVisible()
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('qatlas auth login')
})
