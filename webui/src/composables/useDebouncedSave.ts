import { onBeforeUnmount } from 'vue'

/** Options of useDebouncedSave. */
export interface DebouncedSaveOptions<C> {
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
}

/**
 * Collects changes by key and sends them in one batch `delay` ms after the
 * last one; a later change of a key replaces the earlier one. `flush` sends
 * what is pending at once. Batches are sent one after the other, in order, so
 * an older value never lands after a newer one. What is pending is flushed
 * when the calling component unmounts.
 */
export function useDebouncedSave<C, V>(
    send: (target: C, changes: Record<string, V>) => Promise<unknown>,
    opts: DebouncedSaveOptions<C>
) {
    let pending: Record<string, V> = {}
    let hasPending = false
    let timer: ReturnType<typeof setTimeout> | undefined
    let queue: Promise<void> = Promise.resolve()

    function stopTimer() {
        if (timer !== undefined) clearTimeout(timer)
        timer = undefined
    }

    /** Sends what is pending now; resolves once every batch sent so far settled. */
    function flush(): Promise<void> {
        stopTimer()
        if (hasPending) {
            const batch = pending
            const target = opts.target()
            pending = {}
            hasPending = false
            queue = queue.then(() => send(target, batch)).then(() => undefined, opts.onError)
        }
        return queue
    }

    /** Records a change; `immediate` sends it (with whatever is pending) at once. */
    function change(key: string, value: V, immediate = false) {
        pending = { ...pending, [key]: value }
        hasPending = true
        stopTimer()
        if (immediate) void flush()
        else timer = setTimeout(() => void flush(), opts.delay)
    }

    onBeforeUnmount(() => void flush())

    return { change, flush }
}
