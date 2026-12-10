import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { errorText, t } from '../../core/i18n';
import { errorCode } from '../../net/errors';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { button, label, panel, setPos, UIButton } from '../../ui/widgets';

export const FIELD_W = 420;
export const CARD_W = 520;

/** Brand header, language switch and a centred card; returns the card. */
export function authLayout(ctx: AppContext, root: Node, title: string, cardH: number): Node {
    const brand = label(root, t('app.title'), { size: 44, bold: true, color: Colors.gold });
    setPos(brand.node, 0, DESIGN_H / 2 - 60);
    const note = label(root, t('app.virtual'), { size: FontSize.small, color: Colors.textDim, width: 800 });
    setPos(note.node, 0, -DESIGN_H / 2 + 28);
    const lang = button(root, t('lang.switch'), 90, 40, () => ctx.nav.toggleLang(), 'secondary', FontSize.small);
    setPos(lang.node, DESIGN_W / 2 - 70, DESIGN_H / 2 - 40);

    const card = panel(root, CARD_W, cardH);
    setPos(card, 0, -20);
    const heading = label(card, title, { size: FontSize.title, bold: true, width: CARD_W - 40 });
    setPos(heading.node, 0, cardH / 2 - 44);
    return card;
}

/** Top y for the first field of a card of height cardH. */
export function formTop(cardH: number): number {
    return cardH / 2 - 92;
}

/**
 * Runs a form action: disables the button while it runs and shows a failure
 * as a toast. Returns false when the action threw.
 */
export async function submit(ctx: AppContext, btn: UIButton, action: () => Promise<void>): Promise<boolean> {
    btn.setEnabled(false);
    try {
        await action();
        return true;
    } catch (err) {
        ctx.views.toast(errorText(errorCode(err)), 'error');
        return false;
    } finally {
        if (btn.node.isValid) btn.setEnabled(true);
    }
}

export function formError(ctx: AppContext, key: Parameters<typeof t>[0]): void {
    ctx.views.toast(t(key), 'error');
}
