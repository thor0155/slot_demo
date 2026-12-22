import type { Translate } from './i18n';

// What the back office's change dialogs share.

/**
 * The closing props of a dialog whose change is on its way: Cancel or Back,
 * the X, Esc and the mask do nothing until the answer comes. Closed early,
 * an adjustment's success would go unseen and its retry would come from a
 * new dialog with a new key: applied twice.
 */
export function lockWhile(pending: boolean, onCancel: () => void) {
    return {
        onCancel: () => {
            if (!pending) onCancel();
        },
        confirmLoading: pending,
        cancelButtonProps: { disabled: pending },
        closable: !pending,
        keyboard: !pending,
        mask: { closable: false },
    };
}

/** The rules of a reason field, which every change to a member or admin asks for. */
export function reasonRule(t: Translate) {
    return [{ required: true, whitespace: true, message: t('common.reasonRequired') }];
}

/**
 * An idempotency key: 32 hex characters. crypto.randomUUID needs a secure
 * context (HTTPS or localhost), and the compose stack serves the back office
 * over plain HTTP, also to other machines; getRandomValues works everywhere.
 */
export function newKey(): string {
    return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
}
