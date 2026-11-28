import { expect, test } from '@playwright/test'

test.use({ locale: 'en-US' })

test('anonymous landing explains the project without requesting private catalog data', async ({ page }) => {
  const apiRequests: string[] = []
  await page.route('**/api/**', async (route) => {
    apiRequests.push(new URL(route.request().url()).pathname)
    await route.abort()
  })

  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Trace quantum computing research to its sources' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'Documentation' })).toHaveAttribute('href', '/doc/')
  await expect(page.getByRole('link', { name: 'Read the contribution guide' })).toHaveAttribute(
    'href', '/doc/client/contribute-content.html',
  )
  await page.getByRole('button', { name: '中文' }).click()
  await expect(page.getByRole('heading', { name: '从原始文献追溯量子计算研究' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh')
  expect(apiRequests).toEqual([])

  await page.getByRole('link', { name: '登录' }).click()
  await expect(page).toHaveURL(/\/login$/)
  await page.goto('/en/papers?q=test')
  await expect(page).toHaveURL(/\/login\?from=/)
  expect(new URL(page.url()).searchParams.get('from')).toBe('/en/papers?q=test')
})
