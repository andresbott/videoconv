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
 * an older value never lands after a newer one, with one exception: what is
 * pending when the page is unloaded goes through `sendOnPageHide` at once,
 * outside that order, so it can race a batch still being sent and, should that
 * one land last, the older value wins. What is pending is also flushed when the
 * calling component unmounts. `busy(key)` tells (reactively) whether a key has
 * a change pending or in a batch not settled yet.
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

    /**
     * Takes what is pending as a batch for `deliver`, which starts sending it;
     * its keys stay busy until the returned promise settles.
     */
    function take(
        deliver: (target: C, batch: Record<string, V>) => Promise<unknown>
    ): Promise<void> | undefined {
        stopTimer()
        const batch = pending.value
        const keys = Object.keys(batch)
        if (!keys.length) return undefined
        const target = opts.target()
        pending.value = {}
        hold(keys, 1)
        return deliver(target, batch)
            .then(() => undefined, opts.onError)
            .finally(() => hold(keys, -1))
    }

    /** Sends what is pending now; resolves once every batch sent so far settled. */
    function flush(): Promise<void> {
        const sent = take((target, batch) => queue.then(() => send(target, batch)))
        if (sent) queue = sent
        return queue
    }

    /** Records a change; `immediate` sends it (with whatever is pending) at once. */
    function change(key: string, value: V, immediate = false) {
        pending.value = { ...pending.value, [key]: value }
        stopTimer()
        if (immediate) void flush()
        else timer = setTimeout(() => void flush(), opts.delay)
    }

    /** Whether key has a change pending or in a batch that has not settled. */
    function busy(key: string): boolean {
        return key in pending.value || inFlight.has(key)
    }

    onBeforeUnmount(() => void flush())

    // At once and outside the queue: the page may be gone before an earlier
    // batch settles. The price: if that batch carries the same key and reaches
    // the server last, its older value is what stays.
    const sendOnPageHide = opts.sendOnPageHide
    if (sendOnPageHide) {
        const onPageHide = () => void take(sendOnPageHide)
        window.addEventListener('pagehide', onPageHide)
        onBeforeUnmount(() => window.removeEventListener('pagehide', onPageHide))
    }

    return { change, flush, busy }
}
