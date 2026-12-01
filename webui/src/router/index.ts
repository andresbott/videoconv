import { createRouter, createWebHistory } from 'vue-router'
import PipelinesView from '@/views/PipelinesView.vue'

// History mode: the Go side serves index.html for every unknown non-API path
// (go-bumbu/http/spa), so deep links and reloads work.
const router = createRouter({
    history: createWebHistory(),
    routes: [
        // The pipelines are the app's main object: the home page lists them.
        { path: '/', name: 'home', component: PipelinesView },
        {
            // The settings chrome is drawn once, around each settings page.
            path: '/settings',
            component: () => import('@/views/settings/SettingsShell.vue'),
            children: [
                { path: '', name: 'settings', redirect: { name: 'settings-appearance' } },
                {
                    path: 'appearance',
                    name: 'settings-appearance',
                    component: () => import('@/views/settings/AppearanceView.vue')
                },
                {
                    path: 'profiles',
                    name: 'settings-profiles',
                    component: () => import('@/views/settings/ProfilesView.vue')
                },
                {
                    path: 'jobs',
                    name: 'settings-jobs',
                    component: () => import('@/views/settings/JobsView.vue')
                },
                {
                    path: 'about',
                    name: 'settings-about',
                    component: () => import('@/views/settings/AboutView.vue')
                }
            ]
        },
        {
            // A pipeline's page: its properties, Run and its runs.
            path: '/pipelines/:id',
            name: 'pipeline',
            component: () => import('@/views/PipelineDetailView.vue')
        },
        {
            // The editor's canvas needs the room: fullWidth drops the centred column.
            path: '/pipelines/:id/edit',
            name: 'pipeline-editor',
            meta: { fullWidth: true },
            component: () => import('@/views/PipelineEditorView.vue')
        },
        {
            path: '/:pathMatch(.*)*',
            name: 'not-found',
            component: () => import('@/views/NotFoundView.vue')
        }
    ]
})

export default router
