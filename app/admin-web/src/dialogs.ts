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
        maskClosable: false,
    };
}

export const reasonRule = [{ required: true, whitespace: true, message: 'Give a reason: it goes to the audit log' }];
