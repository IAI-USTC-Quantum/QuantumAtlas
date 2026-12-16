import { test, expect } from '@playwright/test'

test('an admin can inspect both providers and filter unlinked Gitea accounts', async ({ page, baseURL }) => {
  const record = {
    id: 'bindingadmin001', name: 'Admin',
    email: 'admin@example.invalid', collectionName: 'users', collectionId: '_pb_users_auth_',
    github_login: 'legacy-admin', gitea_login: 'team-admin', github_bound: true,
    gitea_bound: true, is_admin: true, is_superadmin: true, disabled: false,
    created: '2026-01-01 12:00:00.000Z', updated: '',
  }
  const users = [
    record,
    { ...record, id: 'other', name: '', email: 'member@example.invalid', gitea_login: 'old-stamp', gitea_bound: false, github_login: 'legacy-user', is_superadmin: false },
    { ...record, id: 'fresh', name: 'New user', email: 'new@example.invalid', github_login: '', github_bound: false, gitea_login: '', is_superadmin: false, is_admin: false },
    { ...record, id: 'unknown', name: 'Unknown', email: 'unknown@example.invalid', github_bound: undefined, gitea_bound: undefined },
  ]
  const encode = (x: object) => Buffer.from(JSON.stringify(x)).toString('base64url')
  const token = encode({ alg: 'HS256', typ: 'JWT' }) + '.' +
    encode({ id: record.id, exp: Math.floor(Date.now() / 1000) + 3600 }) + '.synthetic'
  await page.addInitScript(session => {
    localStorage.setItem('pocketbase_auth', JSON.stringify(session))
  }, { token, record })
  await page.route('**/*', async route => {
    const { origin, pathname } = new URL(route.request().url())
    if (origin !== baseURL) return route.abort()
    if (!pathname.startsWith('/api/')) return route.continue()
    if (pathname === '/api/collections/users/auth-refresh') return route.fulfill({ json: { token, record } })
    if (pathname === '/api/me') return route.fulfill({ json: record })
    if (pathname === '/api/admin/whoami') return route.fulfill({ json: { is_admin: true, is_user_admin: true, is_superadmin: true } })
    if (pathname === '/api/admin/users') return route.fulfill({ json: { users, total: users.length } })
    return route.fulfill({ json: {} })
  })
  await page.goto('/zh/admin/users')
  const rows = page.locator('tbody tr')
  await expect(rows).toHaveCount(4)
  await expect(rows.first()).toContainText('@team-admin')
  await expect(rows.first()).toContainText('@legacy-admin')
  await expect(rows.nth(1)).not.toContainText('old-stamp')
  await expect(rows.nth(1)).toContainText('未绑定')
  await expect(rows.nth(2)).toContainText('已绑定')
  await expect(rows.last()).toContainText('状态未知')
  await expect(rows.first().locator('button:enabled')).toHaveCount(0)
  for (const width of [1440, 1024, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 860 })
    await page.evaluate(() => document.fonts.ready)
    expect(await page.locator('table').evaluate(el => el.getBoundingClientRect().right <= window.innerWidth + 1)).toBe(true)
    if (process.env.BINDING_SCREENSHOTS && (width === 1440 || width === 390)) {
      await page.screenshot({ path: process.env.BINDING_SCREENSHOTS + '/admin-' + width + '.png', fullPage: true })
    }
  }
  const filter = page.getByRole('button', { name: '仅看未绑定 Gitea（1）' })
  await filter.click()
  await expect(rows).toHaveCount(1)
  await expect(rows.first()).toContainText('@legacy-user')
  await filter.click()
  await expect(rows).toHaveCount(4)
})
