<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import ConfirmDialog from 'primevue/confirmdialog'
import Toast from 'primevue/toast'
import { APP_HEADER_CONTEXT_ID } from '@/lib/appHeader'

const route = useRoute()

const isSettings = computed(() => route.path === '/settings' || route.path.startsWith('/settings/'))
// A fullWidth route (the pipeline editor) fills the area under the top bar,
// and the bar's content spans the whole bar too.
const fullWidth = computed(() => route.meta.fullWidth === true)
</script>

<template>
    <div class="app-container">
        <header class="topbar" :class="{ 'full-width': fullWidth }">
            <div class="topbar-inner">
                <RouterLink to="/" class="topbar-brand-link" aria-label="Videoconv — home">
                    <span class="topbar-brand-icon" aria-hidden="true">
                        <i class="pi pi-video" />
                    </span>
                    <span class="topbar-title">Videoconv</span>
                </RouterLink>
                <!-- A view's own header controls (the pipeline editor's) are teleported here. -->
                <div :id="APP_HEADER_CONTEXT_ID" class="topbar-context" />
                <div class="topbar-actions">
                    <RouterLink
                        :to="{ name: 'settings' }"
                        class="topbar-btn"
                        :class="{ active: isSettings }"
                        :aria-current="isSettings ? 'page' : undefined"
                        aria-label="Settings"
                        title="Settings"
                        data-test="open-settings"
                    >
                        <i class="pi pi-cog" aria-hidden="true" />
                    </RouterLink>
                </div>
            </div>
        </header>

        <main class="main-content" :class="{ 'full-width': fullWidth }">
            <div class="content-inner">
                <RouterView />
            </div>
        </main>
        <ConfirmDialog />
        <Toast />
    </div>
</template>

<style scoped>
/* App scaffolding: a full-viewport column, the accent top bar over the one
   scroll container for views. The bar's content and the views share one
   centred column, so the brand's tile and the gear's glyph line up with the
   page's edges; a fullWidth route drops the column in both, and its bar takes
   the editor panels' side padding. */
.app-container {
    display: flex;
    flex-direction: column;
    height: 100vh;
    height: 100dvh;
    width: 100%;
    overflow: hidden;
    background-color: var(--app-background);
}

/* --- Top bar --- */
.topbar {
    --topbar-btn-size: 2.25rem;
    --topbar-icon-size: 1rem;
    flex-shrink: 0;
    height: var(--app-topbar-height);
    padding: 0 2rem;
    background: var(--app-accent);
    color: var(--c-primary-contrast-color);
    /* The same gutter as .main-content reserves for its scrollbar (none with
       overlay scrollbars), so the bar's column is as wide as the content's,
       whether the page scrolls or not. A gutter needs overflow other than
       visible; nothing in this bar draws outside it. */
    overflow: hidden;
    scrollbar-gutter: stable;
}
/* A fullWidth view scrolls itself, so there is no gutter to match; its
   header controls live in this bar, which must not clip them. */
.topbar.full-width {
    padding: 0 0.75rem;
    overflow: visible;
}

.topbar-inner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    height: 100%;
    max-width: var(--app-content-max-width);
    margin: 0 auto;
}
.topbar.full-width .topbar-inner {
    max-width: none;
}

/* Empty except on a view that teleports its header controls into it. */
.topbar-context {
    display: flex;
    flex: 1;
    align-items: center;
    min-width: 0;
    height: 100%;
}

.topbar-brand-link {
    display: inline-flex;
    align-items: center;
    gap: 0.625rem;
    min-width: 0;
    color: inherit;
    text-decoration: none;
    border-radius: var(--app-radius);
}
.topbar-brand-link:hover {
    opacity: 0.85;
}

.topbar-brand-icon {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 0.4rem;
    background: color-mix(in srgb, currentColor 18%, transparent);
    font-size: 0.95rem;
}

.topbar-title {
    font-size: 1.1rem;
    font-weight: 700;
    letter-spacing: -0.01em;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}

.topbar-actions {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    /* The gear's glyph, not its button, ends on the column's right edge. */
    margin-right: calc((var(--topbar-icon-size) - var(--topbar-btn-size)) / 2);
}

.topbar-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: var(--topbar-btn-size);
    height: var(--topbar-btn-size);
    border-radius: var(--app-radius);
    color: inherit;
    text-decoration: none;
    transition: background 0.15s;
}
.topbar-btn i {
    font-size: var(--topbar-icon-size);
}
.topbar-btn:hover,
.topbar-btn.active {
    background: color-mix(in srgb, currentColor 18%, transparent);
}

.topbar-brand-link:focus-visible,
.topbar-btn:focus-visible {
    outline: 2px solid currentColor;
    outline-offset: 2px;
}

/* --- Content --- */
.main-content {
    flex: 1;
    min-height: 0;
    padding: 2rem;
    overflow-x: hidden;
    overflow-y: auto;
    /* Matched by .topbar: see there. */
    scrollbar-gutter: stable;
}

.content-inner {
    width: 100%;
    max-width: var(--app-content-max-width);
    margin: 0 auto;
}

/* A fullWidth view gets the whole area, no padding, and scrolls itself.
   clip, not hidden: nothing can scroll this box (so it reserves no gutter
   either). */
.main-content.full-width {
    padding: 0;
    overflow: clip;
}
.main-content.full-width .content-inner {
    max-width: none;
    height: 100%;
}

@media (max-width: 640px) {
    .topbar:not(.full-width),
    .main-content:not(.full-width) {
        padding-left: 1rem;
        padding-right: 1rem;
    }
    /* A fullWidth view's header controls need the room: the brand keeps its
       icon, still a link home named by its aria-label. */
    .topbar.full-width .topbar-title {
        display: none;
    }
}
</style>
