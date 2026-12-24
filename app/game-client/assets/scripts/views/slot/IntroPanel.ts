// The intro shown when the game opens: three feature cards, a "Don't show
// again" tick box and Play. The cards come from slot/hints.ts.
import { Button, Label, Node } from 'cc';

import { t } from '../../core/i18n';
import { IntroCard } from '../../slot/hints';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { blocker, button, drawBox, label, makeNode, panel, setPos } from '../../ui/widgets';
import { symbolNode } from './symbols';

const W = 1040;
const H = 560;
const CARD_W = 300;
const CARD_H = 330;

export class IntroPanel {
    readonly layer: Node;
    private hide = false;

    /** onClose gets whether "Don't show again" was ticked. */
    constructor(parent: Node, cards: IntroCard[], onClose: (hide: boolean) => void) {
        this.layer = makeNode('Intro', parent, DESIGN_W, DESIGN_H);
        blocker(this.layer, DESIGN_W, DESIGN_H);
        const box = panel(this.layer, W, H);
        const title = label(box, t('intro.title'), { size: FontSize.heading, bold: true, width: 800 });
        setPos(title.node, 0, H / 2 - 44);

        cards.forEach((c, i) => {
            const card = panel(box, CARD_W, CARD_H, Colors.secondary);
            setPos(card, (i - 1) * (CARD_W + 30), 20);
            setPos(symbolNode(card, c.icon, 90), 0, CARD_H / 2 - 70);
            const ct = label(card, c.title, { size: FontSize.body, bold: true, color: Colors.gold, width: CARD_W - 30 });
            setPos(ct.node, 0, 20);
            const tx = label(card, c.text, { size: FontSize.small, width: CARD_W - 40, wrap: true });
            setPos(tx.node, 0, -80);
        });

        const y = -H / 2 + 48;
        // a tick box that shows ✓ when ticked; the box and its text both toggle it
        const tick = makeNode('Tick', box, 30, 30);
        drawBox(tick, Colors.panel, 6, Colors.textDim, 2);
        setPos(tick, -340, y);
        const mark: Label = label(tick, '', { size: FontSize.body, bold: true, color: Colors.gold, width: 30 });
        const toggle = () => {
            this.hide = !this.hide;
            mark.string = this.hide ? '✓' : '';
        };
        tick.addComponent(Button);
        tick.on(Button.EventType.CLICK, toggle);
        const hideBtn = button(box, t('intro.hide'), 200, 44, toggle, 'link', FontSize.small);
        setPos(hideBtn.node, -220, y);
        const play = button(box, t('intro.play'), 220, 56, () => {
            this.layer.destroy();
            onClose(this.hide);
        });
        setPos(play.node, W / 2 - 150, y);
    }
}
