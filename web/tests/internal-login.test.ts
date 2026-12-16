import { describe, expect, it } from 'vitest'
import { acceptsLogin, internalOrigin } from '../src/lib/internal-login'

describe('internal Gitea login', () => {
  const host = 'https://git.example.test'
  const gitea = { name: 'gitea', authURL: host + '/login/oauth/authorize?redirect_uri=' }
  const github = { name: 'github', authURL: 'https://github.com/login/oauth/authorize' }
  it('keeps other deployments configurable', () => {
    expect(internalOrigin('')).toBeNull()
    expect(acceptsLogin(github, null)).toBe(true)
  })
  it('limits discovery and sign-in to the configured instance', () => {
    expect(internalOrigin(host+'/')).toBe(host)
    expect(acceptsLogin(gitea,host)).toBe(true)
    expect(acceptsLogin(github,host)).toBe(false)
    for (const authURL of ['https://gitea.com/',host+'.invalid/', 'bad URL', 'http://git.example.test/']) {
      expect(acceptsLogin({...gitea,authURL},host)).toBe(false)
    }
  })
  it('requires an absolute HTTPS origin', () => {
    for (const value of ['http://git.local',host+'/path','/']) {
      expect(() => internalOrigin(value)).toThrow()
    }
  })
})
