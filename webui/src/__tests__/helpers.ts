import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import ConfirmationService from 'primevue/confirmationservice'
import { createMemoryHistory, createRouter } from 'vue-router'
import type { Component } from 'vue'

/** An axios-shaped error carrying a problem+json response. */
export function problem(status: number, body: Record<string, unknown> = {}) {
    return Object.assign(new Error(`status ${status}`), {
        response: { status, data: { status, title: 'Problem', ...body } }
    })
}

/**
 * Options of mountWithApp: a route component by route name, the path to start at,
 * the element to attach the mount to (needed when a view teleports into an
 * element the host renders, as Teleport looks its target up in the document),
 * the query client to use, to mount with data already in its cache, and stubs
 * for the mount (`{ transition: false }` turns on real transitions, so PrimeVue
 * runs a dialog's enter and leave hooks).
 */
export interface MountOptions {
    views?: Record<string, Component>
    path?: string
    attachTo?: Element | string
    queryClient?: QueryClient
    stubs?: Record<string, boolean | Component>
}

/** A query client as the tests use it: no retries. */
export function testQueryClient() {
    return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

/**
 * Mounts a component with the app's plugins: PrimeVue, a query client (a fresh
 * one unless `opts.queryClient` is given) and a router.
 * `opts.views` replaces the placeholder component of named routes, so a host
 * rendering <RouterView> shows the real view at `opts.path`.
 */
export async function mountWithApp(
    component: Component,
    props: Record<string, unknown> = {},
    opts: MountOptions = {}
) {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/', name: 'home', component: { template: '<div />' } },
            { path: '/settings', name: 'settings', redirect: '/settings/appearance' },
            {
                path: '/settings/appearance',
                name: 'settings-appearance',
                component: { template: '<div />' }
            },
            { path: '/pipelines/:id', name: 'pipeline', component: { template: '<div />' } },
            {
                path: '/pipelines/:id/edit',
                name: 'pipeline-editor',
                meta: { fullWidth: true },
                component: { template: '<div />' }
            },
            { path: '/settings/jobs', name: 'settings-jobs', component: { template: '<div />' } },
            { path: '/settings/about', name: 'settings-about', component: { template: '<div />' } }
        ]
    })
    for (const [name, view] of Object.entries(opts.views ?? {})) {
        const record = router.getRoutes().find((r) => r.name === name)
        if (!record) throw new Error(`no route ${name}`)
        // Adding a route under an existing name replaces it.
        router.addRoute({ path: record.path, name, meta: record.meta, component: view })
    }
    if (opts.path) {
        await router.push(opts.path)
        await router.isReady()
    }
    const queryClient = opts.queryClient ?? testQueryClient()
    const wrapper = mount(component, {
        props,
        attachTo: opts.attachTo,
        global: {
            plugins: [
                PrimeVue,
                ToastService,
                ConfirmationService,
                router,
                [VueQueryPlugin, { queryClient }]
            ],
            stubs: opts.stubs
        }
    })
    await flushPromises()
    return wrapper
}

/** A fake DataTransfer: jsdom has none. `data` holds what the drag carries, by type. */
export function fakeDataTransfer(data: Record<string, string> = {}) {
    return {
        data,
        get types() {
            return Object.keys(this.data)
        },
        dropEffect: 'none',
        effectAllowed: 'all',
        setData(type: string, value: string) {
            this.data[type] = value
        },
        getData(type: string) {
            return this.data[type] ?? ''
        }
    }
}

/**
 * Dispatches a drag event on el: jsdom has no DragEvent, so it is a plain
 * cancelable Event carrying a dataTransfer and the pointer's clientY.
 * Returns the event, to check whether a handler took the drop (defaultPrevented).
 */
export function dispatchDrag(
    el: Element,
    type: string,
    dataTransfer: ReturnType<typeof fakeDataTransfer>,
    clientY = 0
) {
    const event = new Event(type, { bubbles: true, cancelable: true })
    Object.defineProperty(event, 'dataTransfer', { value: dataTransfer })
    Object.defineProperty(event, 'clientY', { value: clientY })
    el.dispatchEvent(event)
    return event
}
