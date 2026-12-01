import { computed, type WritableComputedRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'

/**
 * The open tab of a page, kept in the URL as `?tab=` so it can be linked to.
 * Reading gives the tab the URL names, or `fallback` when it names none, an
 * unknown one or several. Setting a tab replaces the URL (no history entry)
 * and keeps its other query keys; setting the open tab does nothing.
 */
export function useQueryTab<T extends string>(
    tabs: readonly T[],
    fallback: T
): WritableComputedRef<T> {
    const route = useRoute()
    const router = useRouter()

    const tab = computed<T>({
        get: () => {
            const t = route.query.tab
            return tabs.find((x) => x === t) ?? fallback
        },
        set: (next) => {
            if (next !== tab.value) void router.replace({ query: { ...route.query, tab: next } })
        }
    })
    return tab
}
