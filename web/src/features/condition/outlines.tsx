import type { ReactNode, SVGProps } from 'react'
import { knownVehicleType, type VehicleType } from '../../lib/types'

/** The five views of the damage map, in the order the map shows them. */
export type OutlineView = 'top' | 'left' | 'right' | 'front' | 'rear'

export const OUTLINE_VIEWS: OutlineView[] = ['top', 'left', 'right', 'front', 'rear']

interface Size {
  width: number
  height: number
}

// Hand-drawn line art (specs/034-damage-map research R3). Side views are drawn
// with the front to the left (the left side); the right side is the mirror image
// (the van's has its sliding door on top of that).
// The top view also has the front to the left. Strokes use currentColor so the
// outlines follow the theme.

const glass = { fill: 'currentColor', fillOpacity: 0.08 } as const
const detail = { strokeWidth: 1.5, strokeOpacity: 0.7 } as const

type Shape<T> = Omit<SVGProps<T>, 'ref'>

function P(props: Shape<SVGPathElement>) {
  return <path vectorEffect="non-scaling-stroke" {...props} />
}
function R(props: Shape<SVGRectElement>) {
  return <rect vectorEffect="non-scaling-stroke" {...props} />
}
function C(props: Shape<SVGCircleElement>) {
  return <circle vectorEffect="non-scaling-stroke" {...props} />
}
function E(props: Shape<SVGEllipseElement>) {
  return <ellipse vectorEffect="non-scaling-stroke" {...props} />
}

/** Mirrors its content horizontally within a view of the given width. */
function Mirror({ width, children }: { width: number; children: ReactNode }) {
  return <g transform={`translate(${width} 0) scale(-1 1)`}>{children}</g>
}

/** A shape drawn on the left half and mirrored onto the right half of a symmetric view. */
function Pair({ width, children }: { width: number; children: ReactNode }) {
  return (
    <>
      {children}
      <Mirror width={width}>{children}</Mirror>
    </>
  )
}

function Ground({ y, from, to }: { y: number; from: number; to: number }) {
  return <P d={`M${from} ${y}H${to}`} strokeOpacity={0.3} />
}

// ---- Car -----------------------------------------------------------------

const car: Record<OutlineView, Size> = {
  top: { width: 400, height: 200 },
  left: { width: 400, height: 200 },
  right: { width: 400, height: 200 },
  front: { width: 200, height: 180 },
  rear: { width: 200, height: 180 },
}

function CarWheel({ cx }: { cx: number }) {
  return (
    <>
      <C cx={cx} cy={158} r={30} />
      <C cx={cx} cy={158} r={19} {...detail} />
      <C cx={cx} cy={158} r={5} {...detail} />
    </>
  )
}

function CarSide() {
  return (
    <>
      <Ground y={188} from={6} to={394} />
      {/* body, front to the left, with both wheel arches */}
      <P d="M22 166L16 150Q12 128 20 118Q26 110 44 106L140 94L196 58Q250 50 300 56L352 92Q378 96 384 106L388 128Q390 150 384 166H351A36 36 0 1 0 281 166H127A36 36 0 1 0 57 166Z" />
      {/* side windows */}
      <P d="M156 92L202 63Q224 59 246 58V92Z" {...glass} />
      <P d="M254 92V58Q280 58 296 61L336 92Z" {...glass} />
      {/* doors and handles */}
      <P d="M150 96Q146 130 148 164M250 94V164M340 96Q346 116 343 130" {...detail} />
      <P d="M198 108H214M294 108H310" {...detail} />
      {/* mirror */}
      <P d="M158 92L150 82Q156 78 166 80L166 90" />
      {/* headlight, tail light, bumper lines */}
      <P d="M22 116L46 110L50 118L22 123Z" />
      <P d="M386 108L366 110L368 120L388 122" />
      <P d="M17 142L52 144M388 142L354 144" {...detail} />
      <CarWheel cx={92} />
      <CarWheel cx={316} />
    </>
  )
}

function CarTop() {
  return (
    <>
      {/* wheels peeking out beside the body */}
      <R x={62} y={16} width={60} height={9} rx={3} />
      <R x={62} y={175} width={60} height={9} rx={3} />
      <R x={286} y={16} width={60} height={9} rx={3} />
      <R x={286} y={175} width={60} height={9} rx={3} />
      {/* body seen from above, front to the left */}
      <P d="M44 30Q22 34 16 70V130Q22 166 44 170Q200 180 362 174Q384 170 386 140V60Q384 30 362 26Q200 20 44 30Z" />
      {/* windscreen, roof, rear window */}
      <P d="M140 38L196 50V150L140 162Z" {...glass} />
      <R x={196} y={50} width={100} height={100} rx={6} />
      <P d="M296 50L342 42V158L296 150Z" {...glass} />
      {/* bonnet creases, boot lid */}
      <P d="M42 60Q90 52 140 50M42 140Q90 148 140 150M362 46Q374 100 362 154" {...detail} />
      {/* mirrors */}
      <P d="M150 32L146 14H162L166 31M150 168L146 186H162L166 169" />
      {/* headlights and tail lights */}
      <P d="M24 52Q30 38 50 34M24 148Q30 162 50 166" {...detail} />
      <P d="M382 50Q378 36 366 32M382 150Q378 164 366 168" {...detail} />
    </>
  )
}

/** The car's silhouette seen from the front or the rear. */
function CarEnd({ children }: { children: ReactNode }) {
  return (
    <>
      <Ground y={172} from={4} to={196} />
      {/* tyres below the body */}
      <R x={24} y={150} width={26} height={22} rx={3} />
      <R x={150} y={150} width={26} height={22} rx={3} />
      {/* body and greenhouse */}
      <P d="M18 150L14 110Q14 96 26 92H174Q186 96 186 110L182 150Z" />
      <P d="M30 92L48 40Q100 32 152 40L170 92" />
      <Pair width={200}>
        {/* mirror */}
        <P d="M32 82L12 80Q8 86 12 92L28 92" />
      </Pair>
      {children}
    </>
  )
}

function CarFront() {
  return (
    <CarEnd>
      <P d="M38 88L54 45Q100 38 146 45L162 88Z" {...glass} />
      <Pair width={200}>
        <P d="M22 104L60 106L58 118L24 115Z" />
      </Pair>
      <R x={70} y={104} width={60} height={16} rx={4} />
      <R x={80} y={126} width={40} height={10} rx={1.5} {...detail} />
      <P d="M28 142H172" {...detail} />
    </CarEnd>
  )
}

function CarRear() {
  return (
    <CarEnd>
      <P d="M44 88L58 48Q100 42 142 48L156 88Z" {...glass} />
      <Pair width={200}>
        <P d="M17 100L52 102L50 114L19 112Z" />
      </Pair>
      <P d="M56 96V124H144V96" {...detail} />
      <R x={76} y={110} width={48} height={12} rx={1.5} />
      <P d="M18 134H182" {...detail} />
      <E cx={152} cy={147} rx={7} ry={3} {...detail} />
    </CarEnd>
  )
}

// ---- Van -----------------------------------------------------------------

const van: Record<OutlineView, Size> = {
  top: { width: 440, height: 200 },
  left: { width: 440, height: 220 },
  right: { width: 440, height: 220 },
  front: { width: 200, height: 230 },
  rear: { width: 200, height: 230 },
}

function VanWheel({ cx }: { cx: number }) {
  return (
    <>
      <C cx={cx} cy={180} r={28} />
      <C cx={cx} cy={180} r={17} {...detail} />
      <C cx={cx} cy={180} r={5} {...detail} />
    </>
  )
}

/** What both sides of a van share, front to the left; children draw the cargo area's side. */
function VanSide({ children }: { children: ReactNode }) {
  return (
    <>
      <Ground y={208} from={6} to={434} />
      {/* body with a short bonnet, front to the left, with both wheel arches */}
      <P d="M14 178L10 158Q8 138 14 124Q18 112 32 106L78 90L122 26Q130 13 146 13L416 12Q428 12 429 24L432 150V178H386A34 34 0 0 0 318 178H116A34 34 0 0 0 48 178Z" />
      {/* cab window, door and handle */}
      <P d="M118 88V62L136 36Q139 32 145 32H172V88Z" {...glass} />
      <P d="M94 94V138Q114 146 120 170H180V22" {...detail} />
      <P d="M158 104H172" {...detail} />
      {/* mirror */}
      <R x={99} y={64} width={12} height={26} rx={4} />
      {/* headlight, tail light, bumper lines */}
      <P d="M16 121L46 107L54 113Q42 127 14 131Z" />
      <P d="M430 96H422V142H431.5" />
      <P d="M10 154L48 156M390 156H432" {...detail} />
      <VanWheel cx={82} />
      <VanWheel cx={352} />
      {children}
    </>
  )
}

function VanLeft() {
  return (
    <VanSide>
      {/* closed cargo area: pressed panels, crease, fuel flap */}
      <R x={192} y={32} width={104} height={56} rx={6} {...detail} />
      <R x={308} y={32} width={106} height={56} rx={6} {...detail} />
      <P d="M302 22V144M188 104H414M126 158H312" {...detail} />
      <R x={190} y={114} width={18} height={18} rx={3} />
    </VanSide>
  )
}

function VanRight() {
  return (
    <Mirror width={van.right.width}>
      <VanSide>
        {/* sliding door with handle, and its rail along the rear quarter */}
        <g data-part="sliding-door">
          <P d="M186 24H296V170H186Z" />
          <P d="M196 104H212" />
          <R x={296} y={98} width={118} height={6} rx={2} />
        </g>
        <R x={198} y={34} width={86} height={54} rx={6} {...detail} />
        <R x={308} y={32} width={106} height={56} rx={6} {...detail} />
        <P d="M186 158H296" {...detail} />
      </VanSide>
    </Mirror>
  )
}

function VanTop() {
  return (
    <>
      {/* wheels peeking out beside the body */}
      <R x={56} y={13} width={52} height={8} rx={3} />
      <R x={56} y={179} width={52} height={8} rx={3} />
      <R x={326} y={11} width={52} height={8} rx={3} />
      <R x={326} y={181} width={52} height={8} rx={3} />
      {/* body seen from above, front to the left */}
      <P d="M110 22L40 30Q14 36 10 68V132Q14 164 40 170L110 178H422Q432 178 432 168V32Q432 22 422 22Z" />
      {/* windscreen, roof with cross ribs */}
      <P d="M80 36Q68 100 80 164L128 154Q120 100 128 46Z" {...glass} />
      <P d="M138 32H416Q422 32 422 38V162Q422 168 416 168H138Q126 100 138 32Z" />
      <P d="M180 44V156M224 44V156M268 44V156M312 44V156M356 44V156M400 44V156" {...detail} />
      {/* bonnet creases, seam of the rear doors */}
      <P d="M20 66Q44 56 72 54M20 134Q44 144 72 146M422 100H432" {...detail} />
      {/* mirrors */}
      <P d="M118 22L113 5H126L131 22M118 178L113 195H126L131 178" />
      {/* headlights */}
      <P d="M17 58Q24 42 46 37M17 142Q24 158 46 163" {...detail} />
    </>
  )
}

/** The van's silhouette seen from the front or the rear. */
function VanEnd({ children }: { children: ReactNode }) {
  return (
    <>
      <Ground y={220} from={4} to={196} />
      {/* tyres below the body */}
      <R x={28} y={196} width={24} height={24} rx={3} />
      <R x={148} y={196} width={24} height={24} rx={3} />
      <P d="M20 196Q16 160 18 124L28 34Q30 18 46 17Q100 13 154 17Q170 18 172 34L182 124Q184 160 180 196Z" />
      <Pair width={200}>
        {/* mirror */}
        <R x={3} y={76} width={12} height={32} rx={4} />
        <P d="M15 98H20.5" />
      </Pair>
      {children}
    </>
  )
}

function VanFront() {
  return (
    <VanEnd>
      <P d="M31 104L42 40Q100 33 158 40L169 104Q100 114 31 104Z" {...glass} />
      {/* bonnet, headlights, grille, plate, bumper */}
      <P d="M32 114Q38 130 60 140H140Q162 130 168 114" {...detail} />
      <Pair width={200}>
        <P d="M22 126L52 142L50 158L21 150Z" />
      </Pair>
      <R x={62} y={146} width={76} height={18} rx={4} />
      <P d="M19 172H181" {...detail} />
      <R x={78} y={178} width={44} height={11} rx={1.5} {...detail} />
    </VanEnd>
  )
}

function VanRear() {
  return (
    <VanEnd>
      {/* barn doors with windows, hinges and handle */}
      <P d="M41 30H159L166 100V176H34V100Z" />
      <P d="M100 30V176" />
      <Pair width={200}>
        <P d="M50 42H91V88H46Z" {...glass} />
        <P d="M36 78H43M34 156H41" {...detail} />
        {/* tail light */}
        <R x={22} y={106} width={8} height={48} rx={1.5} />
      </Pair>
      <P d="M107 108V124" />
      <R x={46} y={126} width={42} height={12} rx={1.5} {...detail} />
      <P d="M19 182H181" {...detail} />
    </VanEnd>
  )
}

// ---- Motorcycle ----------------------------------------------------------

const motorcycle: Record<OutlineView, Size> = {
  top: { width: 400, height: 140 },
  left: { width: 400, height: 240 },
  right: { width: 400, height: 240 },
  front: { width: 140, height: 240 },
  rear: { width: 140, height: 240 },
}

function BikeWheel({ cx }: { cx: number }) {
  return (
    <>
      <C cx={cx} cy={176} r={52} />
      <C cx={cx} cy={176} r={40} {...detail} />
      <C cx={cx} cy={176} r={7} {...detail} />
    </>
  )
}

function MotorcycleSide() {
  return (
    <>
      <Ground y={228} from={6} to={394} />
      <BikeWheel cx={74} />
      <BikeWheel cx={326} />
      {/* fork, front fender, headlight */}
      <P d="M70 176L122 64M80 178L132 68" />
      <P d="M24 147A58 58 0 0 1 118 139" />
      <C cx={106} cy={76} r={11} {...glass} />
      {/* handlebar and mirror */}
      <P d="M126 64L136 46L156 42" />
      <P d="M135 48L130 26" {...detail} />
      <E cx={128} cy={20} rx={10} ry={6} />
      {/* tank, seat, tail with tail light */}
      <P d="M130 76Q146 58 188 58Q230 58 248 82L238 102H150Z" />
      <P d="M246 84Q272 92 300 88L352 78Q362 76 366 84" />
      <P d="M240 102H300L366 84L382 84Q388 90 380 96L318 114" />
      <R x={372} y={87} width={10} height={6} rx={2} transform="rotate(-12 377 90)" />
      {/* engine with cylinder fins */}
      <P d="M150 104H236L244 150L218 178H168L146 146Z" />
      <P d="M156 118H232M154 130H236M160 142H238" {...detail} />
      {/* swingarm, shock, exhaust, footpeg */}
      <P d="M238 156L326 170V182L238 168Z" />
      <P d="M248 104L286 160" {...detail} />
      <P d="M176 178Q186 198 222 198L290 194" />
      <P d="M288 186L350 172L356 186L294 202Z" />
      <P d="M222 172H246" />
      {/* rear fender */}
      <P d="M297 126A58 58 0 0 1 381 156" {...detail} />
    </>
  )
}

function MotorcycleTop() {
  return (
    <>
      {/* wheels as thin ellipses */}
      <E cx={66} cy={70} rx={46} ry={9} />
      <P d="M344 58.7A52 12 0 0 1 344 81.3" />
      <P d="M96 62H122M96 78H122" {...detail} />
      {/* headlight, handlebar with grips, mirrors */}
      <P d="M114 56Q102 70 114 84" />
      <P d="M134 16Q120 70 134 124" />
      <R x={128} y={4} width={12} height={14} rx={4} />
      <R x={128} y={122} width={12} height={14} rx={4} />
      <P d="M130 30L150 20M130 110L150 120" {...detail} />
      <E cx={156} cy={16} rx={8} ry={5} />
      <E cx={156} cy={124} rx={8} ry={5} />
      {/* tank, seat, tail */}
      <P d="M150 50Q200 38 244 52L252 70L244 88Q200 102 150 90Q140 70 150 50Z" />
      <P d="M248 58Q290 56 330 62Q350 70 330 78Q290 84 248 82Z" />
      <P d="M334 63L370 66Q376 70 370 74L334 77" />
      {/* exhaust on the right side (top of the screen) */}
      <P d="M262 46L352 40L356 48L264 54Z" />
    </>
  )
}

function MotorcycleBars() {
  return (
    <>
      <P d="M14 60Q70 74 126 60" />
      <Pair width={140}>
        <R x={4} y={54} width={16} height={10} rx={4} />
        <P d="M34 63L24 32" {...detail} />
        <E cx={22} cy={25} rx={12} ry={7} />
      </Pair>
    </>
  )
}

function MotorcycleFront() {
  return (
    <>
      <Ground y={232} from={4} to={136} />
      {/* engine outline behind the fork, footpegs */}
      <Pair width={140}>
        <P d="M48 112L30 122L28 168L50 182" {...detail} />
        <P d="M14 188H36" />
      </Pair>
      {/* tyre, fender, fork legs */}
      <R x={59} y={130} width={22} height={102} rx={11} />
      <P d="M56 150L57 132Q70 124 83 132L84 150" />
      <R x={45} y={70} width={9} height={84} rx={3} />
      <R x={86} y={70} width={9} height={84} rx={3} />
      {/* fly screen, headlight, indicators */}
      <P d="M50 68L56 44Q70 40 84 44L90 68" {...glass} />
      <C cx={70} cy={88} r={14} {...glass} />
      <Pair width={140}>
        <R x={26} y={88} width={12} height={7} rx={3} />
        <P d="M38 91H45" {...detail} />
      </Pair>
      <MotorcycleBars />
    </>
  )
}

function MotorcycleRear() {
  return (
    <>
      <Ground y={232} from={4} to={136} />
      {/* swingarm, footpegs */}
      <Pair width={140}>
        <P d="M54 190L42 150" />
        <P d="M14 176H36" />
      </Pair>
      {/* tyre and hugger */}
      <R x={56} y={146} width={28} height={86} rx={13} />
      {/* seat, tail with tail light, plate, indicators */}
      <P d="M44 96Q70 82 96 96" {...detail} />
      <P d="M38 112L44 96Q70 88 96 96L102 112Q70 124 38 112Z" />
      <R x={58} y={100} width={24} height={8} rx={3} {...glass} />
      <R x={52} y={124} width={36} height={22} rx={2} />
      <Pair width={140}>
        <R x={24} y={112} width={12} height={7} rx={3} />
      </Pair>
      {/* exhaust on the right side */}
      <R x={100} y={156} width={22} height={30} rx={9} />
      <C cx={111} cy={171} r={5} {...detail} />
      <MotorcycleBars />
    </>
  )
}

// ---- All types -----------------------------------------------------------

const sizes: Record<VehicleType, Record<OutlineView, Size>> = { car, van, motorcycle }

const drawings: Record<VehicleType, Record<OutlineView, ReactNode>> = {
  car: {
    top: <CarTop />,
    left: <CarSide />,
    right: <Mirror width={car.right.width}><CarSide /></Mirror>,
    front: <CarFront />,
    rear: <CarRear />,
  },
  van: {
    top: <VanTop />,
    left: <VanLeft />,
    right: <VanRight />,
    front: <VanFront />,
    rear: <VanRear />,
  },
  motorcycle: {
    top: <MotorcycleTop />,
    left: <MotorcycleSide />,
    right: <Mirror width={motorcycle.right.width}><MotorcycleSide /></Mirror>,
    front: <MotorcycleFront />,
    rear: <MotorcycleRear />,
  },
}

/** The size of a view's drawing; marks are placed at x·width, y·height. Unknown types use the car. */
export function outlineViewBox(type: string, view: OutlineView): Size {
  return sizes[knownVehicleType(type)][view]
}

/** The outline of a vehicle type in one view as an SVG group, for use inside an `<svg>` with `outlineViewBox`. */
export function OutlineShapes({ type, view }: { type: string; view: OutlineView }) {
  const known = knownVehicleType(type)
  return (
    <g
      aria-hidden="true"
      data-outline={`${known}-${view}`}
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {drawings[known][view]}
    </g>
  )
}

/** The outline of a vehicle type in one view as a standalone SVG. */
export function VehicleOutline({ type, view, className }: { type: string; view: OutlineView; className?: string }) {
  const { width, height } = outlineViewBox(type, view)
  return (
    <svg viewBox={`0 0 ${width} ${height}`} className={className} aria-hidden="true">
      <OutlineShapes type={type} view={view} />
    </svg>
  )
}
