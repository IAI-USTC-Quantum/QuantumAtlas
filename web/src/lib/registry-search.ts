import { useQuery } from '@tanstack/react-query'
import { authHeaders, type SearchHit } from './api'

type Match = {
  input: string
  matched: boolean
  ambiguous?: boolean
  truncated?: boolean
  qatlas_id?: string
  paper?: Pick<SearchHit, 'title' | 'year' | 'authors' | 'doi' | 'arxiv_id' | 'paper_id' | 'has_md' | 'status'>
}

async function lookup(id: string): Promise<SearchHit | null> {
  const response = await fetch('/api/papers/match', {
    method: 'POST',
    headers: { ...authHeaders(), 'content-type': 'application/json' },
    body: JSON.stringify({ inputs: [id] }),
    signal: AbortSignal.timeout(3000),
  })
  // The shortcut is optional. A missing service must not prevent a search.
  if (response.status >= 500 || response.status === 404) return null
  if (!response.ok) throw new Error(String(response.status))
  const data = await response.json() as { results: Match[] }
  const row = data.results?.[0]
  if (data.results?.length !== 1 || row?.input !== id || !row.matched ||
      row.ambiguous || row.truncated || !row.paper?.title || !row.qatlas_id ||
      row.qatlas_id !== row.paper.paper_id) return null
  return { ...row.paper, source: 'catalog', score: 1 }
}

export function useRegistrySearch(id: string | null) {
  return useQuery({
    queryKey: ['registry-search', id],
    enabled: id !== null,
    retry: false,
    staleTime: 30_000,
    queryFn: async () => {
      try {
        return await lookup(id!)
      } catch (error) {
        if (error instanceof TypeError || (error instanceof DOMException && error.name === 'TimeoutError')) return null
        throw error
      }
    },
  })
}
