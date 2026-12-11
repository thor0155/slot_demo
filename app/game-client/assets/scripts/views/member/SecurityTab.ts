// Security: change the password, and turn two-step verification (TOTP) on
// or off. The TOTP key is shown as text for manual entry in an
// authenticator app (no QR code: the client draws no images).
import { EditBox, Node } from 'cc';

import type { TotpSetup } from '../../api/authApi';
import { groupSecret, isOtp, isStrongPassword } from '../../core/format';
import { t } from '../../core/i18n';
import type { TokenPair, UserInfo } from '../../net/session';
import { Colors, FontSize } from '../../ui/theme';
import { button, drawBox, input, label, makeNode, setPos, UIButton } from '../../ui/widgets';
import { CONTENT_H, Tab } from './Tab';

const LEFT_X = -240;
const RIGHT_X = 240;

export class SecurityTab extends Tab {
    oldBox!: EditBox;
    newBox!: EditBox;
    confirmBox!: EditBox;
    codeBox: EditBox | null = null;
    private totp!: Node;
    private busy = false;

    build(root: Node): void {
        const top = CONTENT_H / 2 - 40;
        const h = label(root, t('security.password'), { size: FontSize.heading, bold: true });
        setPos(h.node, LEFT_X, top);
        this.oldBox = input(root, t('security.oldPassword'), 380, { password: true, maxLength: 128 });
        setPos(this.oldBox.node.parent!, LEFT_X, top - 70);
        this.newBox = input(root, t('security.newPassword'), 380, { password: true, maxLength: 128 });
        setPos(this.newBox.node.parent!, LEFT_X, top - 136);
        const hint = label(root, t('register.passwordHint'), { size: FontSize.small, color: Colors.textDim, width: 380 });
        setPos(hint.node, LEFT_X, top - 180);
        this.confirmBox = input(root, t('security.confirm'), 380, { password: true, maxLength: 128, onSubmit: () => void this.changePassword() });
        setPos(this.confirmBox.node.parent!, LEFT_X, top - 226);
        const change = button(root, t('security.change'), 380, 56, () => void this.changePassword());
        setPos(change.node, LEFT_X, top - 300);

        const divider = makeNode('Divider', root, 2, CONTENT_H - 60);
        drawBox(divider, Colors.panelBorder, 0);
        setPos(divider, 0, 0);

        this.totp = makeNode('Totp', root, 440, CONTENT_H);
        setPos(this.totp, RIGHT_X, 0);
        this.showTotp(this.ctx.session.user);
    }

    private async guard(fn: () => Promise<void>): Promise<void> {
        if (this.busy) return;
        this.busy = true;
        try {
            await fn();
        } catch (err) {
            this.fail(err);
        } finally {
            this.busy = false;
        }
    }

    private changePassword(): Promise<void> {
        const oldPw = this.oldBox.string;
        const newPw = this.newBox.string;
        if (!oldPw || !newPw || !this.confirmBox.string) {
            this.ctx.views.toast(t('form.required'), 'error');
            return Promise.resolve();
        }
        if (newPw !== this.confirmBox.string) {
            this.ctx.views.toast(t('form.mismatch'), 'error');
            return Promise.resolve();
        }
        if (!isStrongPassword(newPw)) {
            this.ctx.views.toast(t('err.WeakPassword'), 'error');
            return Promise.resolve();
        }
        return this.guard(async () => {
            const pair: TokenPair = await this.ctx.auth.changePassword(oldPw, newPw);
            // Every other session is signed out; this one continues with the new pair.
            this.ctx.session.set(pair);
            if (!this.alive()) return;
            this.oldBox.string = this.newBox.string = this.confirmBox.string = '';
            this.ctx.views.toast(t('security.changed'), 'success', 4);
        });
    }

    // ---- TOTP ----

    private showTotp(user: UserInfo | null, setup?: TotpSetup): void {
        this.totp.destroyAllChildren();
        this.codeBox = null;
        const top = CONTENT_H / 2 - 40;
        const on = !!user?.totp_enabled;
        const h = label(this.totp, `${t('security.totp')}: ${on ? t('security.on') : t('security.off')}`, { size: FontSize.heading, bold: true });
        setPos(h.node, 0, top);
        const text = on ? t('security.disableHint') : setup ? t('security.key') : t('security.totpIntro');
        const intro = label(this.totp, text, { size: FontSize.body, color: Colors.textDim, width: 400, wrap: true });
        setPos(intro.node, 0, top - 70);

        if (!on && !setup) {
            const b = button(this.totp, t('security.setup'), 300, 56, () => void this.guard(async () => {
                const s = await this.ctx.auth.totpSetup();
                if (this.alive()) this.showTotp(this.ctx.session.user, s);
            }));
            setPos(b.node, 0, top - 160);
            return;
        }
        let y = top - 140;
        if (setup) {
            const key = label(this.totp, groupSecret(setup.secret), { size: 24, bold: true, color: Colors.gold, width: 420 });
            key.node.name = 'TotpKey';
            setPos(key.node, 0, y);
            y -= 60;
        }
        this.codeBox = input(this.totp, t('common.code'), 300, { numeric: true, maxLength: 6, onSubmit: () => void this.submitCode(on) });
        setPos(this.codeBox.node.parent!, 0, y);
        const b: UIButton = button(this.totp, on ? t('security.disable') : t('security.enable'), 300, 56,
            () => void this.submitCode(on), on ? 'danger' : 'primary');
        setPos(b.node, 0, y - 70);
    }

    private submitCode(on: boolean): Promise<void> {
        const code = this.codeBox?.string.trim() ?? '';
        if (!isOtp(code)) {
            this.ctx.views.toast(t('form.badCode'), 'error');
            return Promise.resolve();
        }
        return this.guard(async () => {
            const u = on ? await this.ctx.auth.totpDisable(code) : await this.ctx.auth.totpEnable(code);
            this.ctx.session.setUser(u);
            if (!this.alive()) return;
            this.ctx.views.toast(t(u.totp_enabled ? 'security.enabled' : 'security.disabled'), 'success');
            this.showTotp(u);
        });
    }
}
