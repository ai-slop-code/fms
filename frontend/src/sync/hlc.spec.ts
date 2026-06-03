import { describe, expect, it } from 'vitest'
import { nextHlc } from './hlc'

describe('nextHlc', () => {
  it('increments the counter when the wall clock does not advance', () => {
    const a = nextHlc(null, 'node', 1000)
    const b = nextHlc(a, 'node', 1000)
    expect(a).toBe('1000-0-node')
    expect(b).toBe('1000-1-node')
  })

  it('resets the counter when the wall clock advances', () => {
    const a = nextHlc('1000-3-node', 'node', 2000)
    expect(a).toBe('2000-0-node')
  })

  it('produces a total, monotonic order', () => {
    let prev = nextHlc(null, 'node', 500)
    const clocks = [500, 500, 500, 501, 400]
    for (const now of clocks) {
      const next = nextHlc(prev, 'node', now)
      expect(next > prev).toBe(true)
      prev = next
    }
  })
})
