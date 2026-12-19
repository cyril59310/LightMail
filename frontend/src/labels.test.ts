import { describe, expect, it } from 'vitest'
import { hasLabel, LABEL_COLORS, labelsOf, nextLabelColor, withLabel } from './labels'
import type { Label } from './types'

const work: Label = { id: 1, name: 'Travail', color: '#2563eb', keyword: 'travail', protected: false }
const home: Label = { id: 2, name: 'Maison', color: '#16a34a', keyword: 'maison', protected: false }

describe('labels', () => {
  it('matches keywords without case', () => {
    expect(hasLabel({ keywords: ['$Forwarded', 'Travail'] }, work)).toBe(true)
    expect(hasLabel({ keywords: ['travail_2'] }, work)).toBe(false)
    expect(hasLabel({}, work)).toBe(false)
    expect(labelsOf({ keywords: ['maison', 'TRAVAIL'] }, [home, work])).toEqual([home, work])
  })

  it('puts a label on and takes it off', () => {
    const on = withLabel({ keywords: ['$Forwarded'] }, work, true)
    expect(on.keywords).toEqual(['$Forwarded', 'travail'])
    expect(withLabel(on, work, true).keywords).toEqual(['$Forwarded', 'travail'])
    expect(withLabel({ keywords: ['TRAVAIL', 'maison'] }, work, false).keywords).toEqual(['maison'])
  })

  it('picks an unused colour', () => {
    expect(nextLabelColor([])).toBe(LABEL_COLORS[0])
    expect(nextLabelColor([work])).toBe(LABEL_COLORS[1])
    expect(nextLabelColor([work, home])).toBe(LABEL_COLORS[2])
  })
})
