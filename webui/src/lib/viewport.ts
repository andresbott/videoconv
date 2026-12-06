// Pure geometry of a pannable, zoomable canvas such as Vue Flow's: points and
// boxes in flow coordinates, a viewport that maps them onto the screen.

export interface Point {
    x: number
    y: number
}

export interface Size {
    width: number
    height: number
}

export type Rect = Point & Size

// The pan (in screen pixels) and the zoom, as Vue Flow's getViewport answers.
export interface Viewport {
    x: number
    y: number
    zoom: number
}

export function centreOf(r: Rect): Point {
    return { x: r.x + r.width / 2, y: r.y + r.height / 2 }
}

export function midpoint(a: Point, b: Point): Point {
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
}

// Whether a flow point shows on a canvas of the given size, its edges included.
export function isInView(p: Point, viewport: Viewport, canvas: Size): boolean {
    const x = p.x * viewport.zoom + viewport.x
    const y = p.y * viewport.zoom + viewport.y
    return x >= 0 && x <= canvas.width && y >= 0 && y <= canvas.height
}
