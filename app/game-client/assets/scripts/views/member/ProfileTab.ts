// Profile: account details and the nickname.
import { EditBox, Node } from 'cc';

import { dateTime } from '../../core/format';
import { t } from '../../core/i18n';
import type { UserInfo } from '../../net/session';
import { Colors, FontSize } from '../../ui/theme';
import { button, input, label, setPos } from '../../ui/widgets';
import { CONTENT_H, Tab } from './Tab';

export class ProfileTab extends Tab {
    nicknameBox!: EditBox;
    private rows: Node[] = [];

    build(root: Node): void {
        const user = this.ctx.session.user;
        if (user) this.show(root, user);
        void this.load(root);
    }

    private async load(root: Node): Promise<void> {
        let me: UserInfo;
        try {
            me = await this.ctx.auth.me();
        } catch (err) {
            this.fail(err);
            return;
        }
        if (!this.alive()) return;
        this.ctx.session.setUser(me);
        this.show(root, me);
    }

    private show(root: Node, u: UserInfo): void {
        for (const n of this.rows) n.destroy();
        this.rows = [];
        const top = CONTENT_H / 2 - 50;
        const entries: [string, string][] = [
            [t('profile.email'), u.email],
            [t('profile.status'), u.status === 'active' ? t('status.active') : u.status === 'banned' ? t('status.banned') : u.status],
            [t('profile.twoStep'), u.totp_enabled ? t('security.on') : t('security.off')],
            [t('profile.created'), dateTime(u.created_at)],
            [t('profile.lastLogin'), dateTime(u.last_login_at)],
        ];
        entries.forEach(([k, v], i) => {
            const y = top - i * 52;
            const kl = label(root, k, { size: FontSize.body, color: Colors.textDim, align: 'left', width: 220 });
            setPos(kl.node, -400, y);
            const vl = label(root, v, { size: FontSize.body, align: 'left', width: 560 });
            setPos(vl.node, -160, y);
            this.rows.push(kl.node, vl.node);
        });

        const y = top - entries.length * 52 - 30;
        const kl = label(root, t('profile.nickname'), { size: FontSize.body, color: Colors.textDim, align: 'left', width: 220 });
        setPos(kl.node, -400, y);
        const box = input(root, t('profile.nickname'), 360, { maxLength: 32, onSubmit: () => void this.save() });
        setPos(box.node.parent!, 20, y);
        box.string = u.nickname;
        this.nicknameBox = box;
        const save = button(root, t('profile.save'), 140, 52, () => void this.save(), 'primary');
        setPos(save.node, 300, y);
        this.rows.push(kl.node, box.node.parent!, save.node);
    }

    private async save(): Promise<void> {
        const nick = this.nicknameBox.string.trim();
        const n = Array.from(nick).length;
        if (n < 2 || n > 32) {
            this.ctx.views.toast(t('profile.badNickname'), 'error');
            return;
        }
        try {
            const u = await this.ctx.auth.updateNickname(nick);
            if (!this.alive()) return;
            this.ctx.session.setUser(u);
            this.ctx.views.toast(t('profile.saved'), 'success');
        } catch (err) {
            this.fail(err);
        }
    }
}
