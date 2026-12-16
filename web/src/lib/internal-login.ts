// The operator can pin this build to an internal Gitea instance. Server-side
// OAuth provider settings remain authoritative for the actual sign-in.
export function internalOrigin(value?: string): string | null {
  if (!value?.trim()) return null
  const url = new URL(value.trim())
  if (url.protocol !== 'https:' || url.username || url.password ||
      url.pathname !== '/' || url.search || url.hash) {
    throw new Error('VITE_INTERNAL_GITEA_ORIGIN must be an HTTPS origin')
  }
  return url.origin
}

export const internalGitea = internalOrigin(import.meta.env.VITE_INTERNAL_GITEA_ORIGIN)
export const loginHost = internalGitea ? new URL(internalGitea).host : null

export function acceptsLogin(provider: { name: string; authURL: string }, origin = internalGitea) {
  if (!origin) return true
  if (provider.name !== 'gitea') return false
  try {
    const url = new URL(provider.authURL)
    return url.origin === origin && !url.username && !url.password
  } catch {
    return false
  }
}
