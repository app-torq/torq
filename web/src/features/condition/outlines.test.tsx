import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import { VEHICLE_TYPES } from '../../lib/types'
import { OUTLINE_VIEWS, OutlineShapes, VehicleOutline, outlineViewBox } from './outlines'

describe('vehicle outlines', () => {
  it('lists the five views in map order', () => {
    expect(OUTLINE_VIEWS).toEqual(['top', 'left', 'right', 'front', 'rear'])
  })

  for (const type of VEHICLE_TYPES) {
    for (const view of OUTLINE_VIEWS) {
      it(`draws the ${type} ${view} view in its viewBox`, () => {
        const { container } = render(<VehicleOutline type={type} view={view} className="w-full" />)
        const svg = container.querySelector('svg')
        const { width, height } = outlineViewBox(type, view)
        expect(svg?.getAttribute('viewBox')).toBe(`0 0 ${width} ${height}`)
        expect(svg?.getAttribute('class')).toBe('w-full')
        const group = svg?.querySelector('g[aria-hidden="true"]')
        expect(group?.getAttribute('data-outline')).toBe(`${type}-${view}`)
        expect(group?.querySelectorAll('path, rect, circle, ellipse').length).toBeGreaterThan(0)
      })
    }
  }

  it('mirrors the left side for the right side', () => {
    const { container } = render(<VehicleOutline type="car" view="right" />)
    expect(container.querySelector('g[transform]')?.getAttribute('transform')).toBe('translate(400 0) scale(-1 1)')
  })

  it('draws the sliding door only on the right side of a van', () => {
    const right = render(<VehicleOutline type="van" view="right" />).container
    expect(right.querySelector('g[transform] [data-part="sliding-door"]')).not.toBeNull()
    const left = render(<VehicleOutline type="van" view="left" />).container
    expect(left.querySelector('[data-part="sliding-door"]')).toBeNull()
  })

  it('falls back to the car for unknown vehicle types', () => {
    expect(outlineViewBox('tractor', 'front')).toEqual(outlineViewBox('car', 'front'))
    const { container } = render(
      <svg>
        <OutlineShapes type="tractor" view="top" />
      </svg>,
    )
    expect(container.querySelector('g')?.getAttribute('data-outline')).toBe('car-top')
  })
})
