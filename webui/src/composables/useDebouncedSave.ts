import { onBeforeUnmount, reactive, shallowRef } from 'vue'

/** Options of useDebouncedSave. */
export interface DebouncedSaveOptions<C, V> {
    /**
     * What the changes belong to (e.g. the id of the record they change), read
     * when a batch is taken, so a batch goes to the target it was made for even
     * if the target changes while an earlier batch is still being sent.
     */
    target: () => C
    /** How long after the last change a save starts, in ms. */
    delay: number
    /** Called with the error of a failed save; the changes it carried are dropped. */
    onError: (err: unknown) => void
    /**
     * Sends what is pending when the page is unloaded (`pagehide`), where the
     * usual `send` may be dropped by the browser (e.g. a fetch with keepalive).
     * Without it nothing is sent then.
     */
    sendOnPageHide?: (target: C, changes: Record<string, V>) => Promise<unknown>
}

/**
 * Collects changes by key and sends them in one batch `delay` ms after the
 * last one; a later change of a key replaces the earlier one. `flush` sends
 * what is pending at once. Batches are sent one after the other, in order, so
 * an older value never lands after a newer one, with one exception: when the
 * page is unloaded (`pagehide`), the batches still waiting their turn and what
 * is pending are merged in order (newer values win) and go through
 * `sendOnPageHide` at once, one call per target; the waiting batches are then
 * skipped by the queue, so a page restored from the back/forward cache does not
 * send their older values after it. That send can race the batch already being
 * sent and, should that one land last, its older value wins. What is pending is
 * also flushed when the calling component unmounts. `discard` drops what is
 * pending and the batches still waiting their turn, without sending them (for
 * a target that is gone); the batch being sent is left alone. `busy(key)` tells
 * (reactively) whether a key has a change pending or in a batch not settled
 * yet (for a key sent on `pagehide`, until that send settles).
 */
export function useDebouncedSave<C, V>(
    send: (target: C, changes: Record<string, V>) => Promise<unknown>,
    opts: DebouncedSaveOptions<C, V>
) {
    const pending = shallowRef<Record<string, V>>({})
    // How many unsettled batches carry each key.
    const inFlight = reactive(new Map<string, number>())
    let timer: ReturnType<typeof setTimeout> | undefined
    let queue: Promise<void> = Promise.resolve()

    function stopTimer() {
        if (timer !== undefined) clearTimeout(timer)
        timer = undefined
    }

    function hold(keys: string[], by: number) {
        for (const k of keys) {
            const n = (inFlight.get(k) ?? 0) + by
            if (n > 0) inFlight.set(k, n)
            else inFlight.delete(k)
        }
    }

    /** Holds keys busy until p settles; a failure goes to onError. */
    function track(keys: string[], p: Promise<unknown>): Promise<void> {
        hold(keys, 1)
        return p.then(() => undefined, opts.onError).finally(() => hold(keys, -1))
    }

    // Batches flushed but not yet started, in order; one takes itself out when
    // its turn comes, and sends nothing if pagehide sent it already.
    const waiting: { target: C; changes: Record<string, V>; skipped: boolean }[] = []

    /** Sends what is pending now; resolves once every batch sent so far settled. */
    function flush(): Promise<void> {
        stopTimer()
        const changes = pending.value
        const keys = Object.keys(changes)
        if (keys.length) {
            const batch = { target: opts.target(), changes, skipped: false }
            pending.value = {}
            waiting.push(batch)
            queue = track(
                keys,
                queue.then(() => {
                    waiting.splice(waiting.indexOf(batch), 1)
                    return batch.skipped ? undefined : send(batch.target, batch.changes)
                })
            )
        }
        return queue
    }

    /** Records a change; `immediate` sends it (with whatever is pending) at once. */
    function change(key: string, value: V, immediate = false) {
        pending.value = { ...pending.value, [key]: value }
        stopTimer()
        if (immediate) void flush()
        else timer = setTimeout(() => void flush(), opts.delay)
    }

    /** Drops what is pending and the batches not started yet, sending nothing. */
    function discard() {
        stopTimer()
        pending.value = {}
        for (const batch of waiting) batch.skipped = true
    }

    /** Whether key has a change pending or in a batch that has not settled. */
    function busy(key: string): boolean {
        return key in pending.value || inFlight.has(key)
    }

    onBeforeUnmount(() => void flush())

    // At once and outside the queue: the page may be gone before the batch
    // being sent settles. The price: if that batch carries the same key and
    // reaches the server last, its older value is what stays.
    const sendOnPageHide = opts.sendOnPageHide
    if (sendOnPageHide) {
        const onPageHide = () => {
            stopTimer()
            const byTarget = new Map<C, Record<string, V>>()
            const add = (target: C, changes: Record<string, V>) =>
                byTarget.set(target, { ...byTarget.get(target), ...changes })
            for (const batch of waiting) {
                if (batch.skipped) continue
                batch.skipped = true
                add(batch.target, batch.changes)
            }
            if (Object.keys(pending.value).length) {
                add(opts.target(), pending.value)
                pending.value = {}
            }
            for (const [target, changes] of byTarget)
                void track(Object.keys(changes), sendOnPageHide(target, changes))
        }
        window.addEventListener('pagehide', onPageHide)
        onBeforeUnmount(() => window.removeEventListener('pagehide', onPageHide))
    }

    return { change, flush, discard, busy }
}
