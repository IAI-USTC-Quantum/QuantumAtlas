import { describe, expect, it } from 'vitest'
import { readerSource } from '../src/lib/reader-shared'

const first = { source_id: 'a', sha256: 'abc', size_bytes: 123, origin: 'arxiv:v1' }
const second = { ...first, source_id: 'b', origin: 'arxiv:v2', is_current: true }

describe('reader PDF selection', () => {
  it('can open the sole PDF while its first parse is pending', () => {
    expect(readerSource([first], undefined)).toBe(first)
  })
  it('never guesses a version or substitutes the current PDF for a pinned source', () => {
    expect(readerSource([], undefined)).toBeNull()
    expect(readerSource([first, { ...second, is_current: false }], undefined)).toBeNull()
    expect(readerSource([first, second], undefined)).toBe(second)
    expect(readerSource([first, second], 'a')).toBe(first)
    expect(readerSource([second], 'missing')).toBeNull()
  })
})
