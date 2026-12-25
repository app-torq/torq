import { Car, Motorbike, Van } from 'lucide-react'
import { knownVehicleType, type Vehicle } from '../../lib/types'

const icons = { car: Car, van: Van, motorcycle: Motorbike }

export function VehicleAvatar({ vehicle, size = 48 }: { vehicle: Pick<Vehicle, 'avatar_url' | 'make' | 'vehicle_type'>; size?: number }) {
  const style = { width: size, height: size }
  if (vehicle.avatar_url) {
    return <img src={vehicle.avatar_url} alt="" style={style} loading="lazy" className="shrink-0 rounded-md border border-zinc-800 object-cover" />
  }
  // Without a photo, the icon tells the vehicle types apart.
  const Icon = icons[knownVehicleType(vehicle.vehicle_type)]
  return (
    <div style={style} className="flex shrink-0 items-center justify-center rounded-md border border-zinc-800 bg-zinc-950 text-zinc-600" aria-hidden>
      <Icon size={Math.round(size * 0.5)} />
    </div>
  )
}
