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
