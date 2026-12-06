import { describe, expect, it } from 'vitest'
import { centreOf, isInView, midpoint } from '@/lib/viewport'

describe('viewport', () => {
    it('finds the centre of a rectangle', () => {
        expect(centreOf({ x: 800, y: 0, width: 100, height: 40 })).toEqual({ x: 850, y: 20 })
    })

    it('finds the midpoint of two points', () => {
        expect(midpoint({ x: 50, y: 20 }, { x: 250, y: -80 })).toEqual({ x: 150, y: -30 })
    })

    const size = { width: 800, height: 600 }

    it('sees a point inside the canvas, its edges included', () => {
        const at = { x: 0, y: 0, zoom: 1 }
        expect(isInView({ x: 0, y: 0 }, at, size)).toBe(true)
        expect(isInView({ x: 400, y: 300 }, at, size)).toBe(true)
        expect(isInView({ x: 800, y: 600 }, at, size)).toBe(true)
    })

    it('does not see a point beyond any side of the canvas', () => {
        const at = { x: 0, y: 0, zoom: 1 }
        expect(isInView({ x: -1, y: 300 }, at, size)).toBe(false)
        expect(isInView({ x: 801, y: 300 }, at, size)).toBe(false)
        expect(isInView({ x: 400, y: -1 }, at, size)).toBe(false)
        expect(isInView({ x: 400, y: 601 }, at, size)).toBe(false)
    })

    it('places a point through the pan and the zoom', () => {
        // on screen at 850 * 0.5 - 100 = 325, 20 * 0.5 + 50 = 60
        expect(isInView({ x: 850, y: 20 }, { x: -100, y: 50, zoom: 0.5 }, size)).toBe(true)
        // on screen at 850 * 2 - 100 = 1600
        expect(isInView({ x: 850, y: 20 }, { x: -100, y: 0, zoom: 2 }, size)).toBe(false)
    })
})
