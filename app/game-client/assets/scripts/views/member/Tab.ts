// Base class of the member center's tabs (kept apart from MemberView, which
// imports every tab: a tab importing MemberView would be a cycle).
import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { errorText } from '../../core/i18n';
import { errorCode } from '../../net/errors';

export const CONTENT_W = 940;
export const CONTENT_H = 580;

/** One tab's content. `alive()` turns false once the tab is left. */
export abstract class Tab {
    private closed = false;
    private readonly cleanups: (() => void)[] = [];

    constructor(protected readonly ctx: AppContext) {}

    abstract build(root: Node): void;

    alive(): boolean {
        return !this.closed;
    }

    protected onClose(fn: () => void): void {
        this.cleanups.push(fn);
    }

    close(): void {
        this.closed = true;
        for (const fn of this.cleanups.splice(0)) fn();
    }

    /** Shows an API error as a toast, unless the tab was left meanwhile. */
    protected fail(err: unknown): void {
        if (this.alive()) this.ctx.views.toast(errorText(errorCode(err)), 'error');
    }
}
