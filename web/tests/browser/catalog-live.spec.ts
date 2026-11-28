import { expect, PAPER_ID, test, TITLE } from './fixtures'

test.use({ admin: false })
test.skip(process.env.VITE_READER_API !== 'live', 'Requires a build using the live API client')

test('the live catalog displays indexed metadata and opens the selected paper', async ({ page, api }) => {
  const abstract = 'Synthetic abstract with <strong>literal markup</strong>.'
  api.documents[PAPER_ID].bibliography = {
    openalex_id: 'W34567',
    publication_year: 2019,
    cited_by_count: 0,
    abstract,
  }

  await page.goto('/en/papers')
  const row = page.getByRole('row').filter({ hasText: TITLE })
  await expect(row.getByText('2019')).toBeVisible()
  await expect(row.getByText('0 citations')).toBeVisible()
  await row.getByRole('link', { name: TITLE }).click()
  await expect(page.getByRole('heading', { name: TITLE })).toBeVisible()
  await expect(page.getByText(abstract)).toBeVisible()
  await expect(page.getByRole('link', { name: 'OpenAlex', exact: true })).toHaveAttribute('href', 'https://openalex.org/W34567')
  await expect(page.getByRole('link', { name: 'arXiv', exact: true })).toHaveAttribute('href', 'https://arxiv.org/abs/2601.00001')
})
