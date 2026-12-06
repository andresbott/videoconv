// The toasts of starting a pipeline's run or preview, shared by the views that
// start them, so they read the same everywhere.
import type { ToastMessageOptions } from 'primevue/toast'

/**
 * The toast group whose messages link to a pipeline's Run tab; a view that
 * adds them mounts `RunMissingValuesToast`, which renders the group.
 */
export const RUN_TOAST_GROUP = 'pipelines-run'

/** The detail of a toast in RUN_TOAST_GROUP: the pipeline and its properties with no value. */
export interface MissingValues {
    pipelineId: string
    names: string[]
}

/**
 * The toast of a run or preview refused (a 422) because properties have neither
 * a value nor a stored default: it names them and links to the pipeline's Run tab.
 */
export function missingValuesToast(
    pipelineId: string,
    summary: string,
    names: string[]
): ToastMessageOptions {
    return {
        group: RUN_TOAST_GROUP,
        severity: 'warn',
        summary,
        detail: { pipelineId, names } satisfies MissingValues,
        life: 8000
    }
}

/**
 * The toast of an accepted preview: queued, or, when `reused`, the preview of
 * the pipeline already waiting or running kept instead.
 */
export function previewStartedToast(reused: boolean): ToastMessageOptions {
    return {
        severity: reused ? 'info' : 'success',
        summary: reused ? 'Preview already running' : 'Preview queued',
        detail: reused ? 'A preview of this pipeline is already waiting or running.' : undefined,
        life: 3000
    }
}
