// The id of the top bar's context region, between the brand and the actions
// (App.vue). A view puts its own header controls there with
// <Teleport defer :to="`#${APP_HEADER_CONTEXT_ID}`">, so they keep the view's
// state; the region is empty on every other page.
export const APP_HEADER_CONTEXT_ID = 'app-header-context'
