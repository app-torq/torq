import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import type { VehicleType } from '../../lib/types'
import { VehicleAvatar } from './VehicleAvatar'

describe('VehicleAvatar', () => {
  const cases = [['car', 'car'], ['van', 'van'], ['motorcycle', 'motorbike'], ['tractor', 'car']] as const
  for (const [type, icon] of cases) {
    it(`shows the ${icon} icon for a ${type}`, () => {
      const { container } = render(<VehicleAvatar vehicle={{ avatar_url: null, make: 'Fiat', vehicle_type: type as VehicleType }} />)
      expect(container.querySelector('svg')).toHaveClass(`lucide-${icon}`)
    })
  }
})
