// Search input is intentionally stricter than the downloader's classifier:
// only an entire DOI or DOI-resolver URL becomes an identity lookup. A topic
// mentioning a DOI must stay a text query; extracting a substring loses intent.
export type SearchInput =
  | { doi: string; text?: never }
  | { text: string; doi?: never }

const DOI = /^10\.\d{4,9}\/\S+$/u
const CONTROL = /\p{Cc}/u

export function parseSearchInput(input: string): SearchInput {
  const text = input.trim()
  let candidate = text

  if (/^https?:\/\//i.test(text)) {
    // URL() silently removes tabs/newlines; don't let that turn prose or a
    // malformed pasted link into an unintended exact lookup.
    if (/\s/u.test(text) || CONTROL.test(text)) return { text }
    try {
      const url = new URL(text)
      if (!['doi.org', 'dx.doi.org'].includes(url.hostname.toLowerCase()) ||
          url.username || url.password || url.port) return { text }
      // Only decode resolver paths, once. Literal DOI suffixes can contain
      // percent signs, punctuation and slashes; never strip those heuristically.
      candidate = decodeURIComponent(url.pathname.slice(1))
    } catch {
      return { text }
    }
  } else {
    candidate = candidate.replace(/^doi:\s*/i, '')
  }

  if (!DOI.test(candidate) || CONTROL.test(candidate)) return { text }
  return { doi: candidate.toLowerCase() }
}

// Only whole identifiers go through the optional registry shortcut. Never
// match a title here: search and strict title disambiguation are distinct.
export function registryIdentifier(input: SearchInput): string | null {
  if (input.doi) return input.doi
  const value = input.text ?? ''
  if (/^(?:qa_[0-9a-z]{26}|(?:openalex:\s*)?w\d{1,15})$/i.test(value)) return value
  const arxiv = /^(?:\d{4}\.\d{4,6}|(?:[a-z][a-z.-]*\/)?\d{7})(?:v\d+)?$/i
  const id = value.replace(/^arxiv:\s*/i, '')
  if (arxiv.test(id)) return id
  if (!/^https?:\/\//i.test(value) || /\s/.test(value) || CONTROL.test(value)) return null
  try {
    const url = new URL(value)
    if (url.port || url.username || url.password) return null
    if (url.hostname === 'openalex.org' && /^\/w\d{1,15}\/?$/i.test(url.pathname)) {
      return url.pathname.split('/')[1]
    }
    if (!['arxiv.org', 'www.arxiv.org', 'export.arxiv.org'].includes(url.hostname)) return null
    const path = url.pathname.match(/^\/(?:pdf|abs|html)\/(.+?)(?:\.pdf)?\/?$/i)?.[1]
    return path && arxiv.test(path) ? path : null
  } catch {
    return null
  }
}
