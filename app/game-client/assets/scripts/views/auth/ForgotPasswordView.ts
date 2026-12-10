import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { isEmail, isOtp, isStrongPassword } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { Colors, FontSize } from '../../ui/theme';
import { button, input, label, setPos, stack } from '../../ui/widgets';
import { authLayout, FIELD_W, formError, formTop, submit } from './common';

/** Two steps: request a code by email, then reset the password with it. */
export class ForgotPasswordView extends View {
    constructor(private readonly ctx: AppContext, private readonly email = '', private readonly codeSent = false) {
        super();
    }

    build(root: Node): void {
        if (this.codeSent) {
            this.buildReset(root);
        } else {
            this.buildRequest(root);
        }
    }

    private buildRequest(root: Node): void {
        const H = 380;
        const card = authLayout(this.ctx, root, t('forgot.title'), H);
        let btn: ReturnType<typeof button>;
        const go = () => void (async () => {
            const email = emailBox.string.trim();
            if (!isEmail(email)) return formError(this.ctx, 'form.badEmail');
            await submit(this.ctx, btn, async () => {
                await this.ctx.auth.forgotPassword(email);
                this.ctx.views.show(() => new ForgotPasswordView(this.ctx, email, true));
            });
        })();
        const emailBox = input(card, t('common.email'), FIELD_W, { email: true, onSubmit: go });
        emailBox.string = this.email;
        btn = button(card, t('forgot.send'), FIELD_W, 56, go);
        const y = stack([emailBox.node.parent!, btn.node], formTop(H), 18);
        const back = button(card, t('common.back'), 200, 36, () => this.ctx.nav.login(this.email), 'link', FontSize.small);
        setPos(back.node, 0, y - 40);
    }

    private buildReset(root: Node): void {
        const H = 520;
        const card = authLayout(this.ctx, root, t('forgot.title'), H);
        const sent = label(card, t('forgot.sent', { email: this.email }), { size: FontSize.small, color: Colors.textDim, width: FIELD_W });
        setPos(sent.node, 0, formTop(H) + 4);
        let btn: ReturnType<typeof button>;
        const go = () => void (async () => {
            const code = codeBox.string.trim();
            const pw = passwordBox.string;
            if (!isOtp(code)) return formError(this.ctx, 'form.badCode');
            if (!isStrongPassword(pw)) return formError(this.ctx, 'err.WeakPassword');
            if (pw !== confirmBox.string) return formError(this.ctx, 'form.mismatch');
            await submit(this.ctx, btn, async () => {
                await this.ctx.auth.resetPassword(this.email, code, pw);
                this.ctx.views.toast(t('forgot.done'), 'success', 4);
                this.ctx.nav.login(this.email);
            });
        })();
        const codeBox = input(card, t('common.code'), FIELD_W, { numeric: true, maxLength: 6 });
        const passwordBox = input(card, t('forgot.newPassword'), FIELD_W, { password: true, maxLength: 128 });
        const confirmBox = input(card, t('common.confirmPassword'), FIELD_W, { password: true, maxLength: 128, onSubmit: go });
        btn = button(card, t('forgot.submit'), FIELD_W, 56, go);
        const y = stack([codeBox.node.parent!, passwordBox.node.parent!, confirmBox.node.parent!, btn.node], formTop(H) - 30, 14);
        const back = button(card, t('common.back'), 200, 36, () => this.ctx.nav.login(this.email), 'link', FontSize.small);
        setPos(back.node, 0, y - 36);
    }
}
