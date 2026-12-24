// The loading screen: the game's logo while the client starts, connects and
// loads the rules. ViewManager.cover() puts it up, SlotView lifts it. Made of
// Labels only, so it fades as a whole (Graphics does not follow UIOpacity).
import { Color, Node, tween, UIOpacity } from 'cc';

import { t } from '../../core/i18n';
import { Colors, FontSize } from '../../ui/theme';
import { label, setPos } from '../../ui/widgets';

/** Crystals, a star and a black hole over the title, in the symbols' colours (symbols.ts). */
const MARKS: [string, Color][] = [
    ['◆', new Color(80, 160, 255, 255)],
    ['★', Colors.gold],
    ['◉', new Color(180, 110, 255, 255)],
    ['★', Colors.gold],
    ['◆', new Color(255, 90, 110, 255)],
];

export function loadingScreen(layer: Node): void {
    MARKS.forEach(([mark, color], i) => {
        const m = label(layer, mark, { size: 56, color });
        setPos(m.node, (i - (MARKS.length - 1) / 2) * 90, 100);
    });
    const title = label(layer, 'Cosmic Cascade', { size: 64, bold: true, color: Colors.gold });
    setPos(title.node, 0, 0);
    const loading = label(layer, t('slot.loading'), { size: FontSize.body, color: Colors.textDim, width: 400 });
    setPos(loading.node, 0, -80);
    const op = loading.node.addComponent(UIOpacity);
    tween(op).to(0.7, { opacity: 80 }).to(0.7, { opacity: 255 }).union().repeatForever().start();
}
