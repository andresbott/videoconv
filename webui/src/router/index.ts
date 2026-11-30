import { createRouter, createWebHistory } from 'vue-router'
import HomeView from '@/views/HomeView.vue'

// History mode: the Go side serves index.html for every unknown non-API path
// (go-bumbu/http/spa), so deep links and reloads work.
const router = createRouter({
    history: createWebHistory(),
    routes: [
        { path: '/', name: 'home', component: HomeView },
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
                    path: 'pipelines',
                    name: 'settings-pipelines',
                    component: () => import('@/views/settings/PipelinesView.vue')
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
            // The editor's canvas needs the room: fullWidth drops the centred column.
            path: '/pipelines/:id',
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
