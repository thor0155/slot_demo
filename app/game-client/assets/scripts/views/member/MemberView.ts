// Member center: profile, security, wallet history, bet history and
// top-ups, as tabs. Each tab builds into the content panel and is rebuilt
// when it is opened again.
import { Label, Node } from 'cc';

import type { AppContext, MemberTab } from '../../core/context';
import { credits } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../../ui/theme';
import { button, drawBox, label, makeNode, panel, setPos, UIButton } from '../../ui/widgets';
import { DepositTab } from './DepositTab';
import { LedgerTab, RoundsTab } from './HistoryTabs';
import { ProfileTab } from './ProfileTab';
import { SecurityTab } from './SecurityTab';
import { CONTENT_H, CONTENT_W, Tab } from './Tab';

const TABS: MemberTab[] = ['profile', 'security', 'ledger', 'rounds', 'deposit'];

export class MemberView extends View {
    private body!: Node;
    private current: Tab | null = null;
    private buttons = new Map<MemberTab, UIButton>();
    private balance!: Label;

    constructor(private readonly ctx: AppContext, private readonly first: MemberTab) {
        super();
    }

    build(root: Node): void {
        const bar = makeNode('TopBar', root, DESIGN_W, 72);
        drawBox(bar, Colors.panel, 0);
        setPos(bar, 0, DESIGN_H / 2 - 36);
        const back = button(bar, `‹ ${t('slot.back')}`, 130, 46, () => this.ctx.nav.lobby(), 'secondary', FontSize.small);
        setPos(back.node, -DESIGN_W / 2 + 95, 0);
        const title = label(bar, t('member.title'), { size: FontSize.heading, bold: true, align: 'left' });
        setPos(title.node, -DESIGN_W / 2 + 185, 0);
        const balLabel = label(bar, t('lobby.balance'), { size: FontSize.small, color: Colors.textDim, align: 'right', width: 200 });
        setPos(balLabel.node, 420, 14);
        this.balance = label(bar, '', { size: 28, bold: true, color: Colors.gold, align: 'right' });
        setPos(this.balance.node, 420, -13);
        const lang = button(bar, t('lang.switch'), 80, 46, () => this.ctx.nav.toggleLang(), 'secondary', FontSize.small);
        setPos(lang.node, DESIGN_W / 2 - 70, 0);
        this.onDispose(this.ctx.store.subscribe((s) => { this.balance.string = credits(s.balance); }));

        TABS.forEach((tab, i) => {
            const b = button(root, t(`member.tab.${tab}` as const), 210, 56, () => this.open(tab), 'secondary', FontSize.body);
            setPos(b.node, -DESIGN_W / 2 + 135, 200 - i * 72);
            this.buttons.set(tab, b);
        });
        const box = panel(root, CONTENT_W + 40, CONTENT_H + 20);
        setPos(box, 125, -40); // between the tab buttons and the right edge
        this.body = makeNode('Body', box, CONTENT_W, CONTENT_H);
        this.onDispose(() => this.current?.close());

        void this.refreshBalance();
        this.open(this.first);
    }

    /** The current tab, for UI tests. */
    get tab(): Tab | null {
        return this.current;
    }

    open(tab: MemberTab): void {
        this.current?.close();
        this.body.destroyAllChildren();
        for (const [k, b] of this.buttons) {
            drawBox(b.node, k === tab ? Colors.primary : Colors.secondary, 56 / 2.6);
        }
        const make: Record<MemberTab, () => Tab> = {
            profile: () => new ProfileTab(this.ctx),
            security: () => new SecurityTab(this.ctx),
            ledger: () => new LedgerTab(this.ctx),
            rounds: () => new RoundsTab(this.ctx),
            deposit: () => new DepositTab(this.ctx),
        };
        this.current = make[tab]();
        const root = makeNode(`Tab:${tab}`, this.body, CONTENT_W, CONTENT_H);
        this.current.build(root);
    }

    private async refreshBalance(): Promise<void> {
        try {
            const w = await this.ctx.platform.wallet();
            if (this.root.isValid) this.ctx.store.set({ balance: w.balance });
        } catch {
            // the lobby or the socket keeps the balance otherwise
        }
    }
}
